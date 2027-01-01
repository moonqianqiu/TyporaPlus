package patcher

// 打补丁与回滚的落地流程。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"typoratool/src/asar"
	"typoratool/src/fuses"
	"typoratool/src/system"
)

// FindFirstRequire 等价于正则 /require\s*\([^)]*\)\s*;/：
// 找到第一个「完整语句」形式的 require(...); 并返回插入点（分号之后）。
// 注意：launch.dist.js 开头是 `const fs=require("fs"),path=require("path")…`，
// 那些 require 后面跟的是逗号而不是分号，正则不会命中；真正命中的是
// `Module=require("module");` —— 历史上 JS 脚本版一直把注入代码放在这里，保持一致。
func FindFirstRequire(s string) (int, int) {
	for i := 0; ; {
		idx := strings.Index(s[i:], "require")
		if idx < 0 {
			return -1, -1
		}
		start := i + idx
		// 前一个字符不能是标识符字符（避免匹配 myrequire）
		if start > 0 && isIdentByte(s[start-1]) {
			i = start + len("require")
			continue
		}
		j := start + len("require")
		for j < len(s) && isSpace(s[j]) {
			j++
		}
		if j >= len(s) || s[j] != '(' {
			i = start + len("require")
			continue
		}
		j++ // 跳过 '('
		// 参数里不允许出现 ')'，与 [^)]* 一致
		for j < len(s) && s[j] != ')' {
			j++
		}
		if j >= len(s) {
			return -1, -1
		}
		j++ // 跳过 ')'
		for j < len(s) && isSpace(s[j]) {
			j++
		}
		if j >= len(s) || s[j] != ';' {
			i = start + len("require")
			continue
		}
		return start, j + 1
	}
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func isIdentByte(b byte) bool {
	return b == '_' || b == '$' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// InjectHook 在 launch.dist.js 的第一个完整 require(...); 之后插入注入代码。
func InjectHook(launchPath string, ent Entity, debug bool) error {
	orig, err := os.ReadFile(launchPath)
	if err != nil {
		return fmt.Errorf("读取 launch.dist.js 失败: %w", err)
	}
	content := string(orig)
	if strings.Contains(content, InjectedMarker) {
		return fmt.Errorf("launch.dist.js 里已经有注入代码，请先回滚再重试")
	}
	code := BuildHookCode(ent, debug)
	idx, end := FindFirstRequire(content)
	if idx >= 0 {
		content = content[:end] + code + content[end:]
	} else {
		content = code + content
	}
	return os.WriteFile(launchPath, []byte(content), 0o644)
}

// CleanTrialData 删除 Chromium 的试用期持久化数据（首次激活前清理一次）。
func CleanTrialData() {
	if TestMode {
		return
	}
	base := filepath.Join(os.Getenv("APPDATA"), "Typora")
	for _, name := range trialDirs {
		_ = os.RemoveAll(filepath.Join(base, name))
	}
	for _, k := range trialRegValues {
		_ = system.RegDeleteValue(RegKey, k)
	}
}

// trialDirs 是试用态相关的 Chromium 存储目录名（%APPDATA%\Typora 下）。
var trialDirs = []string{
	"Local Storage", "Session Storage", "SharedStorage", "DIPS",
	"Code Cache", "Cache", "GPUCache", "DawnGraphiteCache",
	"DawnWebGPUCache", "Shared Dictionary", "Network",
}

// trialRegValues 是试用态相关的注册表值（RegKey 下，只有进入试用态才会写）。
var trialRegValues = []string{"SLicense", "IDate", "TrialStart", "TDate", "FirstLaunch", "LaunchCount"}

// runUndo 逆序执行 undo 栈，并收集所有失败的步骤。
func runUndo(undo []func() error) error {
	var failures []string
	for i := len(undo) - 1; i >= 0; i-- {
		if err := undo[i](); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s", strings.Join(failures, "；"))
	}
	return nil
}

// restoreExeFromBackup 用备份恢复 Typora.exe。
// keepBackup=true 时备份就在安装目录（同卷），可直接改名替换；
// 默认模式备份在 %TEMP%，可能与安装目录跨卷，且不能先删原 exe 再改名，
// 否则跨卷 Rename 失败会让原 exe 丢失。这里先复制到同目录临时文件，再原子替换。
func restoreExeFromBackup(dst, backup string, keepBackup bool) error {
	if keepBackup {
		return os.Rename(backup, dst)
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".restore-*")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := CopyFile(backup, tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ApplyPatch 执行完整打补丁流程。log 用于向界面输出进度。
// keepBackup 为 true 时在安装目录保留 Typora.exe.bak / app.asar.bak；
// 为 false 时只在补丁期间写临时备份（成功后清理），原 app.asar 移入
// resources\app\app.asar.orig 以便回滚，安装目录不产生 .bak 文件。
func ApplyPatch(p Paths, mi MachineInfo, email string, keepBackup bool, log func(string)) error {
	if err := p.Validate(); err != nil {
		return err
	}
	switch p.State() {
	case StatePatched:
		return fmt.Errorf("这个 Typora 已经打过补丁了；如需重新打补丁，请先执行「回滚」")
	case StateBroken:
		return fmt.Errorf("目录状态异常（app.asar 与 app 目录同时存在）；请先执行「回滚」再打补丁")
	case StateUnknown:
		return fmt.Errorf("没有找到 resources\\app.asar，无法确认这是完整的 Typora 安装目录")
	}

	// 出错时把已做的破坏性改动收回去；回滚本身失败也一并汇报
	undo := []func() error{}
	tempDir := ""
	removeTemp := func() bool {
		if tempDir == "" {
			return true
		}
		if err := os.RemoveAll(tempDir); err != nil {
			log("清理临时备份失败（保留在 " + tempDir + "）: " + err.Error())
			return false
		}
		tempDir = ""
		return true
	}
	fail := func(err error) error {
		if rbErr := runUndo(undo); rbErr != nil {
			if tempDir != "" {
				return fmt.Errorf("%w（回滚未完成：%v；临时备份保留在 %s）", err, rbErr, tempDir)
			}
			return fmt.Errorf("%w（回滚未完成：%v）", err, rbErr)
		}
		if !removeTemp() {
			return fmt.Errorf("%w（临时备份未能清理：%s）", err, tempDir)
		}
		return err
	}
	finishTemp := func() {
		if tempDir == "" {
			return
		}
		if removeTemp() {
			log("临时备份已清理")
		} else {
			log("警告：补丁已完成，但临时备份未能清理，请手动删除：" + tempDir)
		}
	}

	exeBak := p.ExeBak
	asarDest := p.AsarBak
	if !keepBackup {
		dir, err := os.MkdirTemp("", "typoratool-backup-*")
		if err != nil {
			return fmt.Errorf("创建临时备份目录失败: %w", err)
		}
		tempDir = dir
		exeBak = filepath.Join(tempDir, "Typora.exe")
		if err := CopyFile(p.Exe, exeBak); err != nil {
			removeTemp()
			return fmt.Errorf("临时备份 Typora.exe 失败: %w", err)
		}
		// app.asar 不需要复制到临时目录：后面只是把它改名到 app\app.asar.orig，
		// 原始字节始终保留，失败时 undo 直接改名还原。
		asarDest = p.AsarOrig
		log("已创建临时备份（补丁完成后自动清理）")
	}

	log("清理试用期数据…")
	CleanTrialData()

	log("解包 app.asar → resources\\app …")
	if Exists(p.AppDir) {
		if err := os.RemoveAll(p.AppDir); err != nil {
			removeTemp()
			return fmt.Errorf("删除旧的 app 目录失败: %w", err)
		}
	}
	undo = append(undo, func() error {
		if err := os.RemoveAll(p.AppDir); err != nil {
			return fmt.Errorf("清理 app 目录失败: %w", err)
		}
		return nil
	})
	ar, err := asar.Open(p.Asar)
	if err != nil {
		return fail(err)
	}
	err = ar.ExtractAll(p.AppDir)
	ar.Close()
	if err != nil {
		return fail(fmt.Errorf("解包失败: %w", err))
	}

	log("保存原始 launch.dist.js → launch.dist.orig.js …")
	if err := CopyFile(p.LaunchDist, p.LaunchOrig); err != nil {
		return fail(fmt.Errorf("保存原始 launch.dist.js 失败: %w", err))
	}
	undo = append(undo, func() error {
		if err := os.Remove(p.LaunchOrig); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("清理 launch.dist.orig.js 失败: %w", err)
		}
		return nil
	})

	if keepBackup {
		log("备份原始 app.asar → app.asar.bak …")
	} else {
		log("移出原始 app.asar → resources\\app\\app.asar.orig …")
	}
	if Exists(asarDest) {
		if err := os.Remove(asarDest); err != nil {
			return fail(fmt.Errorf("删除旧的 %s 失败: %w", filepath.Base(asarDest), err))
		}
	}
	if err := os.Rename(p.Asar, asarDest); err != nil {
		return fail(fmt.Errorf("重命名 app.asar 失败: %w", err))
	}
	undo = append(undo, func() error {
		if err := os.Rename(asarDest, p.Asar); err != nil {
			return fmt.Errorf("还原 app.asar 失败: %w", err)
		}
		return nil
	})

	if keepBackup {
		log("备份 Typora.exe 并关闭 OnlyLoadAppFromAsar 保险丝 …")
		if Exists(p.ExeBak) {
			if err := os.Remove(p.ExeBak); err != nil {
				return fail(fmt.Errorf("删除旧的 Typora.exe.bak 失败: %w", err))
			}
		}
		if err := CopyFile(p.Exe, p.ExeBak); err != nil {
			if rmErr := os.Remove(p.ExeBak); rmErr != nil && !os.IsNotExist(rmErr) {
				return fail(fmt.Errorf("备份 Typora.exe 失败: %w（清理不完整的备份失败：%v）", err, rmErr))
			}
			return fail(fmt.Errorf("备份 Typora.exe 失败: %w", err))
		}
	} else {
		log("关闭 OnlyLoadAppFromAsar 保险丝（使用临时备份 Typora.exe）…")
	}
	undo = append(undo, func() error {
		if err := restoreExeFromBackup(p.Exe, exeBak, keepBackup); err != nil {
			return fmt.Errorf("从备份恢复 Typora.exe 失败: %w", err)
		}
		return nil
	})
	if _, err := fuses.DisableOnlyLoadAppFromAsar(p.Exe); err != nil {
		return fail(fmt.Errorf("修改保险丝失败: %w", err))
	}

	log("注入授权模块 …")
	ent := Entity{
		DeviceID:    mi.L,
		Fingerprint: mi.I,
		Email:       email,
		Version:     mi.V,
		Date:        TodayStr(),
	}
	if err := InjectHook(p.LaunchDist, ent, false); err != nil {
		return fail(err)
	}

	log("写入授权信息 …")
	if TestMode {
		finishTemp()
		return nil
	}
	if err := system.RegWriteString(RegKey, "SLicense", SlicenseValue); err != nil {
		return fail(err)
	}
	undo = append(undo, func() error {
		if err := system.RegDeleteValue(RegKey, "SLicense"); err != nil {
			return fmt.Errorf("清理授权值 SLicense 失败: %w", err)
		}
		return nil
	})
	if err := system.RegWriteString(RegKey, "IDate", TodayStr()); err != nil {
		return fail(err)
	}
	undo = append(undo, func() error {
		if err := system.RegDeleteValue(RegKey, "IDate"); err != nil {
			return fmt.Errorf("清理授权值 IDate 失败: %w", err)
		}
		return nil
	})
	finishTemp()
	return nil
}

// RollbackPatch 把安装目录恢复成官方原版。
func RollbackPatch(p Paths, log func(string)) error {
	if err := p.Validate(); err != nil {
		return err
	}
	switch p.State() {
	case StateClean:
		return fmt.Errorf("这个 Typora 现在是官方原版，无需回滚")
	case StateUnknown:
		return fmt.Errorf("无法识别安装目录状态（缺 app.asar 且缺 app 目录），无法回滚")
	}
	if !Exists(p.AsarBak) && !Exists(p.AsarOrig) && !Exists(p.Asar) {
		return fmt.Errorf("未找到原始 app.asar（app.asar.bak / app\\app.asar.orig / app.asar），无法回滚")
	}

	if Exists(p.ExeBak) {
		log("还原 Typora.exe …")
		if err := os.Remove(p.Exe); err != nil {
			return fmt.Errorf("删除已修改的 Typora.exe 失败: %w", err)
		}
		if err := os.Rename(p.ExeBak, p.Exe); err != nil {
			return fmt.Errorf("还原 Typora.exe 失败: %w", err)
		}
	} else {
		log("恢复 OnlyLoadAppFromAsar 保险丝 …")
		if _, err := fuses.EnableOnlyLoadAppFromAsar(p.Exe); err != nil {
			return fmt.Errorf("恢复保险丝失败: %w", err)
		}
	}

	if Exists(p.AsarBak) {
		log("还原 app.asar …")
		if Exists(p.Asar) {
			_ = os.Remove(p.Asar)
		}
		if err := os.Rename(p.AsarBak, p.Asar); err != nil {
			return fmt.Errorf("还原 app.asar 失败: %w", err)
		}
	} else if Exists(p.AsarOrig) {
		log("还原 app.asar …")
		if Exists(p.Asar) {
			_ = os.Remove(p.Asar)
		}
		if err := os.Rename(p.AsarOrig, p.Asar); err != nil {
			return fmt.Errorf("还原 app.asar 失败: %w", err)
		}
	} else {
		log("app.asar 已在原位置，跳过还原 …")
	}

	if Exists(p.AppDir) {
		log("删除解包目录 app …")
		if err := os.RemoveAll(p.AppDir); err != nil {
			return fmt.Errorf("删除 app 目录失败: %w", err)
		}
	}
	if Exists(p.AppBakDir) {
		if err := os.RemoveAll(p.AppBakDir); err != nil {
			return fmt.Errorf("删除 app.bak 失败: %w", err)
		}
	}
	log("清理注册表中的授权信息 …")
	if TestMode {
		return nil
	}
	for _, k := range []string{"SLicense", "IDate"} {
		_ = system.RegDeleteValue(RegKey, k)
	}
	return nil
}
