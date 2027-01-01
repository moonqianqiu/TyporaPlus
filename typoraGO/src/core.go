package main

// 控制台菜单（--cli）与图形界面共用的业务核心：
// 机器码/邮箱解析（自动生成 + 缓存）与安装目录状态检查。

import (
	"fmt"
	"os"
	"strings"
	"syscall"

	"typoratool/src/fuses"
	"typoratool/src/patcher"
	"typoratool/src/system"
)

// resolveActivation 解析机器码与邮箱：缓存优先，缺失或无效时自动生成，并写回缓存。
//
// 依据：本地校验只比对 fingerprint，而 fingerprint 运行时由注入代码取本机真实值覆盖；
// deviceId 不参与比对（2026-10-23 分离变量实验定案），所以自动生成完全等效。
func resolveActivation(p patcher.Paths, cache *patcher.Cache) (patcher.MachineInfo, string, error) {
	var mi patcher.MachineInfo
	mc := cache.MachineCode
	if mc != "" {
		if m, err := patcher.DecodeMachineCode(mc); err == nil {
			mi = m
		} else {
			mc = ""
		}
	}
	if mi.I == "" {
		var err error
		mc, mi, err = patcher.AutoMachineCode(p)
		if err != nil {
			return mi, "", fmt.Errorf("自动生成机器码失败：%w", err)
		}
	}
	email := cache.Email
	if email == "" {
		email = patcher.AutoEmail()
	}
	cache.MachineCode = mc
	cache.Email = email
	_ = patcher.SaveCache(*cache) // 保存失败不影响激活
	return mi, email, nil
}

// statusInfo 汇总安装目录的状态检查结果（--status 与图形界面「刷新状态」共用）。
type statusInfo struct {
	Valid     bool
	Describe  string
	Version   string
	Asar      bool
	AsarBak   bool
	App       bool
	AppBak    bool
	ExeBak    bool
	FuseKnown bool
	FuseState byte // '0' = 关闭（已打补丁），'1' = 开启（原版）
	HasInject bool
	Injected  bool
	SLicense  string
	HasS      bool
	IDate     string
	HasI      bool
}

// inspect 只读检查一个 Typora 安装目录：状态、版本、备份文件、保险丝、注入标记、注册表。
func inspect(p patcher.Paths) statusInfo {
	var s statusInfo
	if err := p.Validate(); err != nil {
		s.Describe = err.Error()
		return s
	}
	s.Valid = true
	s.Describe = p.Describe()
	s.Version = patcher.ReadTyporaVersion(p)
	s.Asar = patcher.Exists(p.Asar)
	s.AsarBak = patcher.Exists(p.AsarBak)
	s.App = patcher.IsDir(p.AppDir)
	s.AppBak = patcher.IsDir(p.AppBakDir)
	s.ExeBak = patcher.Exists(p.ExeBak)
	if st, err := fuses.OnlyLoadAppFromAsarState(p.Exe); err == nil {
		s.FuseKnown, s.FuseState = true, st
	}
	s.HasInject = patcher.Exists(p.LaunchDist)
	if s.HasInject {
		b, _ := os.ReadFile(p.LaunchDist)
		s.Injected = strings.Contains(string(b), patcher.InjectedMarker)
	}
	s.SLicense, s.HasS = system.RegReadString(syscall.HKEY_CURRENT_USER, patcher.RegKey, "SLicense")
	s.IDate, s.HasI = system.RegReadString(syscall.HKEY_CURRENT_USER, patcher.RegKey, "IDate")
	return s
}
