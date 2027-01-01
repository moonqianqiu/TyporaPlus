// releasecheck：Typora 新版本安装包的文件级兼容性核查工具（给 typoratool 发布前用）。
//
// 它只做静态检查 + 临时目录内的激活/回滚演练：
//   - 不解包安装器（由外层 check-release.ps1 用 innoextract 解包）
//   - 不启动 Typora，不写真实注册表，不碰 %APPDATA%\Typora（强制 patcher.TestMode）
//   - 只在临时工作目录复制出的最小 fixture 上执行 ApplyPatch / RollbackPatch
//
// 用法（在 typoraGO 目录下）：
//
//	go run ./tools/releasecheck -root <解包出的安装根目录> \
//	    -baseline <docs/REVERSE-1.14.10/jsc-strings.txt> \
//	    -report <report.md> -work <临时工作目录> [-keep]
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"typoratool/src/asar"
	"typoratool/src/fuses"
	"typoratool/src/patcher"
)

// baselineLauncherSHA 是 Typora 1.14.10 与 1.14.18 完全一致的 launch.dist.js SHA256。
// 仅作为提示：不同不代表不能打补丁，只要注入点仍命中即可。
const baselineLauncherSHA = "3ec9df885d96feaa030b2e34f02007a1b0659971624f043726ce12ce8d97b81b"

// anchor 是 jsc 字符串表里的授权/更新链路锚点。
type anchor struct {
	Key      string
	Meaning  string
	Required bool
}

var anchors = []anchor{
	{"publicDecrypt", "RSA 公钥解密主 Hook 点（crypto.publicDecrypt）", true},
	{"api/client", "在线激活/续期接口路径（网络 Hook 拦截）", true},
	{"license.machineCode", "机器码 IPC handler（指纹预热与实时取值）", true},
	{"[L] pass", "本地授权校验通过日志锚点", true},
	{"typora-update", "自动更新拦截 URL 特征", true},
	{"InstallDate", "安装日期存取锚点", true},
	{"installDate", "安装日期日志/字段锚点", true},
	{"privateDecrypt", "备用解密 Hook 点（可选）", false},
	{"renewLicense", "授权续期锚点（可选）", false},
	{"onUnfillLicense", "清空授权回调锚点（可选）", false},
}

// exeAPI 是 Typora.exe（Electron 运行时）里必须仍存在的内部属性/API 字符串。
var exeAPI = []struct {
	Key     string
	Meaning string
}{
	{"_invokeHandlers", "ipcMain._invokeHandlers（指纹预热依赖的私有属性）"},
	{"ipcMain", "Electron ipcMain"},
	{"protocol.handle", "Electron protocol.handle（https 请求拦截 Hook）"},
	{"net.fetch", "Electron net.fetch（主进程网络 Hook）"},
}

type checkRow struct {
	Name   string
	Status string // PASS / FAIL / WARN
	Detail string
}

type report struct {
	rows         []checkRow
	fails        int
	warns        int
	md           strings.Builder
	started      time.Time
	root         string
	version      string
	fixture      string
	baseline     string
	installer    string
	installerSHA string
	installerSig string
}

func (r *report) record(name, status, detail string) {
	r.rows = append(r.rows, checkRow{name, status, detail})
	fmt.Printf("[%s] %s %s\n", status, name, detail)
}

func (r *report) add(name string, ok bool, detail string) {
	st := "PASS"
	if !ok {
		st = "FAIL"
		r.fails++
	}
	r.record(name, st, detail)
}

func (r *report) warn(name, detail string) {
	r.warns++
	r.record(name, "WARN", detail)
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sha256Bytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// printableStrings 提取长度 >= minLen 的可打印 ASCII 连续片段（去重）。
func printableStrings(data []byte, minLen int) map[string]bool {
	out := map[string]bool{}
	start := -1
	for i := 0; i <= len(data); i++ {
		printable := i < len(data) && data[i] >= 32 && data[i] < 127
		if printable {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= minLen {
			out[string(data[start:i])] = true
		}
		start = -1
	}
	return out
}

// fileContainsStream 分块扫描大文件是否包含 needle（不把整个 exe 读进内存）。
func fileContainsStream(path string, needle []byte) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	const chunk = 4 << 20
	overlap := int64(len(needle) - 1)
	buf := make([]byte, chunk+overlap)
	var pos int64
	for {
		n, err := f.ReadAt(buf, pos)
		if n > 0 {
			if bytes.Contains(buf[:n], needle) {
				return true, nil
			}
		}
		if err == io.EOF || n == 0 {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if int64(n) < overlap {
			return false, nil
		}
		// 前进 chunk - overlap + 1，后续会重叠覆盖边界
		pos += int64(n) - overlap
	}
}

func listAsarFiles(a *asar.Archive) []string {
	var rows []string
	var walk func(prefix string, files map[string]*asar.Entry)
	walk = func(prefix string, files map[string]*asar.Entry) {
		names := make([]string, 0, len(files))
		for n := range files {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			e := files[n]
			if e == nil {
				continue
			}
			rel := n
			if prefix != "" {
				rel = prefix + "/" + n
			}
			if e.Files != nil {
				walk(rel, e.Files)
				continue
			}
			flag := ""
			if e.Unpacked {
				flag = " [unpacked]"
			}
			rows = append(rows, fmt.Sprintf("%s (%d B)%s", rel, e.Size, flag))
		}
	}
	walk("", a.Files)
	sort.Strings(rows)
	return rows
}

func main() {
	root := flag.String("root", "", "解包出的 Typora 安装根目录（含 Typora.exe 与 resources\\app.asar）")
	baselinePath := flag.String("baseline", "", "基线 jsc 字符串表（例如 docs/REVERSE-1.14.10/jsc-strings.txt）")
	reportPath := flag.String("report", "", "Markdown 报告输出路径（留空则只打印终端摘要）")
	workDir := flag.String("work", "", "临时工作目录（存放最小 fixture 与解包对照；默认系统临时目录）")
	keep := flag.Bool("keep", false, "保留临时工作目录（排查用）")
	installer := flag.String("installer", "", "安装包路径（仅写入报告）")
	installerSHA := flag.String("installer-sha", "", "安装包 SHA256（仅写入报告）")
	installerSig := flag.String("installer-sig", "", "安装包签名信息（仅写入报告）")
	flag.Parse()

	if *root == "" {
		fmt.Fprintln(os.Stderr, "缺少 -root")
		os.Exit(2)
	}
	rep := &report{started: time.Now(), root: *root, baseline: *baselinePath}
	rep.installer, rep.installerSHA, rep.installerSig = *installer, *installerSHA, *installerSig
	p := patcher.NewPaths(*root)
	if err := p.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "FATAL:", err)
		os.Exit(2)
	}
	if !patcher.Exists(p.Asar) {
		fmt.Fprintln(os.Stderr, "FATAL: 找不到 resources\\app.asar（需要传入未打补丁的原始安装目录）")
		os.Exit(2)
	}

	// ---------- 1. 基本信息 ----------
	type distPkg struct {
		Version   string `json:"version"`
		ReleaseID string `json:"releaseId"`
		Main      string `json:"main"`
		Name      string `json:"name"`
	}
	var pkg distPkg
	pkgPath := filepath.Join(p.Resources, "package.json")
	if b, err := os.ReadFile(pkgPath); err == nil {
		_ = json.Unmarshal(b, &pkg)
	}
	version := pkg.Version
	if version == "" {
		version = patcher.ReadTyporaVersion(p)
	}
	rep.version = version
	electronVer := ""
	if b, err := os.ReadFile(filepath.Join(p.Root, "version")); err == nil {
		electronVer = strings.TrimSpace(string(b))
	}
	exeSHA, _ := sha256File(p.Exe)
	asarSHA, _ := sha256File(p.Asar)
	fmt.Printf("root=%s version=%s electron=%s exe_sha256=%s asar_sha256=%s\n", p.Root, version, electronVer, exeSHA, asarSHA)

	// ---------- 2. asar 结构与 launch.dist.js ----------
	ar, err := asar.Open(p.Asar)
	if err != nil {
		fmt.Fprintln(os.Stderr, "FATAL: 打开 app.asar 失败:", err)
		os.Exit(2)
	}
	files := listAsarFiles(ar)
	hasLauncher := ar.Lookup("launch.dist.js") != nil
	hasJSC := ar.Lookup("atom.compiled.dist.jsc") != nil
	rep.add("app.asar 可解析", true, fmt.Sprintf("内含 %d 个文件：%s", len(files), strings.Join(files, "; ")))
	rep.add("app.asar 含 launch.dist.js", hasLauncher, "")
	rep.add("app.asar 含 atom.compiled.dist.jsc", hasJSC, "")
	if !hasLauncher || !hasJSC {
		fmt.Fprintln(os.Stderr, "FATAL: app.asar 结构不符合预期，无法继续")
		os.Exit(1)
	}
	launchBytes, err := ar.ReadFile("launch.dist.js")
	if err != nil {
		fmt.Fprintln(os.Stderr, "FATAL: 读取 launch.dist.js 失败:", err)
		os.Exit(2)
	}
	launchSHA := sha256Bytes(launchBytes)
	injectIdx, injectEnd := patcher.FindFirstRequire(string(launchBytes))
	rep.add("launch.dist.js 注入点命中", injectIdx >= 0, fmt.Sprintf("FindFirstRequire idx=%d end=%d 命中片段=%q", injectIdx, injectEnd, snippet(string(launchBytes), injectIdx, injectEnd)))
	if launchSHA == baselineLauncherSHA {
		rep.add("launch.dist.js 与 1.14.10 基线一致", true, "sha256="+launchSHA)
	} else {
		rep.warn("launch.dist.js 与 1.14.10 基线不同", fmt.Sprintf("sha256=%s（基线 %s）；只要注入点仍命中通常可打补丁，但请人工核对加载器改动", launchSHA, baselineLauncherSHA))
	}

	jscBytes, err := ar.ReadFile("atom.compiled.dist.jsc")
	if err != nil {
		fmt.Fprintln(os.Stderr, "FATAL: 读取 atom.compiled.dist.jsc 失败:", err)
		os.Exit(2)
	}
	ar.Close()
	jscSHA := sha256Bytes(jscBytes)
	strSet := printableStrings(jscBytes, 8)
	fmt.Printf("jsc size=%d strings(unique,>=8)=%d sha256=%s\n", len(jscBytes), len(strSet), jscSHA)

	// ---------- 3. 字符串基线比对 ----------
	type diffInfo struct {
		baselineCount int
		added         []string
		removed       []string
		loaded        bool
		baseSet       map[string]bool
	}
	var diff diffInfo
	if *baselinePath != "" {
		if b, err := os.ReadFile(*baselinePath); err == nil {
			old := map[string]bool{}
			for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
				if line != "" {
					old[line] = true
				}
			}
			diff.baseSet = old
			diff.baselineCount = len(old)
			diff.loaded = true
			for s := range strSet {
				if !old[s] {
					diff.added = append(diff.added, s)
				}
			}
			for s := range old {
				if !strSet[s] {
					diff.removed = append(diff.removed, s)
				}
			}
			sort.Strings(diff.added)
			sort.Strings(diff.removed)
			rep.add("jsc 字符串基线比对", true, fmt.Sprintf("基线 %d 条 → 新版 %d 条；新增 %d 条，减少 %d 条", diff.baselineCount, len(strSet), len(diff.added), len(diff.removed)))
		} else {
			rep.warn("基线字符串表不可读", err.Error())
		}
	}

	// 基线锚点计数（用于提示数量变化）
	countAnchor := func(set map[string]bool, key string) int {
		c := 0
		for s := range set {
			if strings.Contains(s, key) {
				c++
			}
		}
		return c
	}
	for _, a := range anchors {
		cNew := countAnchor(strSet, a.Key)
		cOld := 0
		hasOld := diff.loaded
		if hasOld {
			cOld = countAnchor(diff.baseSet, a.Key)
		}
		detail := fmt.Sprintf("新版 %d 条", cNew)
		if hasOld {
			detail += fmt.Sprintf("，基线 %d 条", cOld)
		}
		detail += " — " + a.Meaning
		switch {
		case cNew == 0 && a.Required:
			rep.add("锚点 "+a.Key, false, detail)
		case cNew == 0 && !a.Required:
			if hasOld && cOld == 0 {
				rep.add("锚点 "+a.Key+"（可选）", true, detail+" — 基线也未出现，可忽略")
			} else {
				rep.warn("锚点 "+a.Key+"（可选）缺失", detail)
			}
		case hasOld && cOld != cNew:
			rep.warn("锚点 "+a.Key+" 数量变化", detail)
		default:
			rep.add("锚点 "+a.Key, true, detail)
		}
	}

	// ---------- 4. Typora.exe 里 Electron API 字符串 ----------
	for _, n := range exeAPI {
		found, err := fileContainsStream(p.Exe, []byte(n.Key))
		if err != nil {
			rep.add("exe 含 "+n.Key, false, err.Error())
			continue
		}
		rep.add("exe 含 "+n.Key, found, n.Meaning)
	}

	// ---------- 5. Electron fuses ----------
	fuseInfos, err := fuses.Read(p.Exe)
	if err != nil {
		rep.add("fuses 可读", false, err.Error())
	} else {
		ok := len(fuseInfos) >= 1 && len(fuseInfos) <= 2
		parts := make([]string, 0, len(fuseInfos))
		for i, fi := range fuseInfos {
			parts = append(parts, fmt.Sprintf("#%d pos=%d version=%d wireLen=%d wire=%q", i, fi.Pos, fi.Version, len(fi.Wire), string(fi.Wire)))
			if int(fi.Version) != 1 || len(fi.Wire) <= 5 {
				ok = false
			}
		}
		state, serr := fuses.OnlyLoadAppFromAsarState(p.Exe)
		ok = ok && serr == nil && (state == '0' || state == '1' || state == 'r')
		rep.add("fuses 可读且 OnlyLoadAppFromAsar 可识别", ok, fmt.Sprintf("哨兵 %d 处；%s；当前值=%q", len(fuseInfos), strings.Join(parts, " | "), string(rune(state))))
	}

	// ---------- 6. 隔离 fixture：ApplyPatch → 断言 → RollbackPatch ----------
	work := *workDir
	if work == "" {
		dir, err := os.MkdirTemp("", "typoratool-releasecheck-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "FATAL: 创建临时目录失败:", err)
			os.Exit(2)
		}
		work = dir
	} else {
		if err := os.MkdirAll(work, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "FATAL: 创建工作目录失败:", err)
			os.Exit(2)
		}
	}
	fixture := filepath.Join(work, "fixture")
	rep.fixture = fixture
	_ = os.RemoveAll(fixture)
	fixtureOK := true
	for _, item := range []struct{ src, rel string }{
		{p.Exe, "Typora.exe"},
		{p.Asar, filepath.Join("resources", "app.asar")},
		{pkgPath, filepath.Join("resources", "package.json")},
	} {
		if !patcher.Exists(item.src) {
			if strings.HasSuffix(item.src, "package.json") {
				continue // 可选
			}
			fixtureOK = false
			rep.add("fixture 准备", false, "缺少 "+item.src)
			break
		}
		if err := copyFile(item.src, filepath.Join(fixture, item.rel)); err != nil {
			fixtureOK = false
			rep.add("fixture 准备", false, err.Error())
			break
		}
	}

	if fixtureOK {
		patcher.TestMode = true // 强制：不写注册表、不清理 %APPDATA%\Typora
		fp := patcher.NewPaths(fixture)
		origLaunchContent := string(launchBytes)
		cutIdx, cutEnd := patcher.FindFirstRequire(origLaunchContent)

		mi := patcher.MachineInfo{L: "testdevice000001", I: "fp-auto-test", V: version}
		var applyLogs []string
		applyErr := patcher.ApplyPatch(fp, mi, "tester@local.device", false, func(s string) { applyLogs = append(applyLogs, s) })
		if applyErr != nil {
			rep.add("ApplyPatch", false, applyErr.Error())
		} else {
			rep.add("ApplyPatch（默认不保留 .bak）", true, strings.Join(applyLogs, " → "))
			rep.add("激活后状态=已打补丁", fp.State() == patcher.StatePatched, fmt.Sprintf("state=%d %s", fp.State(), fp.Describe()))
			rep.add("app.asar 已移入 app\\app.asar.orig，且无 .bak", !patcher.Exists(fp.Asar) && patcher.Exists(fp.AsarOrig) && !patcher.Exists(fp.AsarBak) && !patcher.Exists(fp.ExeBak), "")
			if b, err := sha256File(fp.AsarOrig); err == nil {
				rep.add("app.asar.orig 与原件一致", b == asarSHA, b)
			}
			appReady := patcher.IsDir(fp.AppDir) && patcher.Exists(fp.LaunchDist) && patcher.Exists(fp.LaunchOrig) && patcher.Exists(filepath.Join(fp.AppDir, "package.json"))
			rep.add("resources/app 已解包并保存 launch.dist.orig.js", appReady, "")
			if b, err := sha256File(fp.LaunchOrig); err == nil {
				rep.add("launch.dist.orig.js 与原件一致", b == launchSHA, "")
			}
			rep.add("未生成旧 app.bak 目录", !patcher.IsDir(fp.AppBakDir), "")
			if b, err := sha256File(fp.Exe); err == nil {
				rep.add("Typora.exe 已被修改（fuse 翻转）", b != exeSHA, "")
			}
			if st, err := fuses.OnlyLoadAppFromAsarState(fp.Exe); err == nil {
				rep.add("激活后 OnlyLoadAppFromAsar 为 '0'", st == '0', fmt.Sprintf("value=%q", string(rune(st))))
			}
			if injected, err := os.ReadFile(fp.LaunchDist); err == nil {
				s := string(injected)
				rep.add("launch.dist.js 含注入标记", strings.Contains(s, patcher.InjectedMarker), patcher.InjectedMarker)
				entOK := strings.Contains(s, `"deviceId":"testdevice000001"`) && strings.Contains(s, `"fingerprint":"fp-auto-test"`) && strings.Contains(s, `"email":"tester@local.device"`) && version != "" && strings.Contains(s, `"version":"`+version+`"`)
				rep.add("注入实体 JSON 字段完整", entOK, "deviceId/fingerprint/email/version")
				if cutIdx >= 0 {
					prefixOK := len(s) >= cutEnd && s[:cutEnd] == origLaunchContent[:cutEnd]
					tailOK := strings.HasSuffix(s, origLaunchContent[cutEnd:])
					rep.add("注入位置=原 loader 注入点之后（前缀逐字节一致）", prefixOK, fmt.Sprintf("cut=%d", cutEnd))
					rep.add("注入后原 loader 尾部完整保留", tailOK, "")
				}
			} else {
				rep.add("读取注入后的 launch.dist.js", false, err.Error())
			}

			var rbLogs []string
			rbErr := patcher.RollbackPatch(fp, func(s string) { rbLogs = append(rbLogs, s) })
			if rbErr != nil {
				rep.add("RollbackPatch", false, rbErr.Error())
			} else {
				rep.add("RollbackPatch", true, strings.Join(rbLogs, " → "))
			}
			rep.add("回滚后状态=官方原版", fp.State() == patcher.StateClean, fmt.Sprintf("state=%d %s", fp.State(), fp.Describe()))
			if b, err := sha256File(fp.Exe); err == nil {
				rep.add("回滚后 Typora.exe 哈希还原", b == exeSHA, "")
			}
			if b, err := sha256File(fp.Asar); err == nil {
				rep.add("回滚后 app.asar 哈希还原", b == asarSHA, "")
			}
			leftover := patcher.Exists(fp.AppDir) || patcher.Exists(fp.AppBakDir) || patcher.Exists(fp.ExeBak) || patcher.Exists(fp.AsarBak) || patcher.Exists(fp.AsarOrig)
			rep.add("回滚后无残留目录/备份", !leftover, "")

			if rbErr == nil && fp.State() == patcher.StateClean {
				var keepLogs []string
				keepErr := patcher.ApplyPatch(fp, mi, "tester@local.device", true, func(s string) { keepLogs = append(keepLogs, s) })
				if keepErr != nil {
					rep.add("ApplyPatch（--keep-backup）", false, keepErr.Error())
				} else {
					rep.add("ApplyPatch（--keep-backup）", true, strings.Join(keepLogs, " → "))
					rep.add("保留备份模式生成 Typora.exe.bak / app.asar.bak，不生成 app\\app.asar.orig", patcher.Exists(fp.ExeBak) && patcher.Exists(fp.AsarBak) && !patcher.Exists(fp.AsarOrig) && !patcher.Exists(fp.Asar), "")
					if b, err := sha256File(fp.ExeBak); err == nil {
						rep.add("Typora.exe.bak 与原件一致", b == exeSHA, b)
					}
					if b, err := sha256File(fp.AsarBak); err == nil {
						rep.add("app.asar.bak 与原件一致", b == asarSHA, b)
					}
					var keepRbLogs []string
					keepRbErr := patcher.RollbackPatch(fp, func(s string) { keepRbLogs = append(keepRbLogs, s) })
					if keepRbErr != nil {
						rep.add("RollbackPatch（--keep-backup）", false, keepRbErr.Error())
					} else {
						rep.add("RollbackPatch（--keep-backup）", true, strings.Join(keepRbLogs, " → "))
					}
					rep.add("保留备份模式回滚后状态=官方原版", fp.State() == patcher.StateClean, fmt.Sprintf("state=%d %s", fp.State(), fp.Describe()))
					if b, err := sha256File(fp.Exe); err == nil {
						rep.add("保留备份模式回滚后 Typora.exe 哈希还原", b == exeSHA, "")
					}
					if b, err := sha256File(fp.Asar); err == nil {
						rep.add("保留备份模式回滚后 app.asar 哈希还原", b == asarSHA, "")
					}
					leftoverKeep := patcher.Exists(fp.AppDir) || patcher.Exists(fp.AppBakDir) || patcher.Exists(fp.ExeBak) || patcher.Exists(fp.AsarBak) || patcher.Exists(fp.AsarOrig)
					rep.add("保留备份模式回滚后无残留目录/备份", !leftoverKeep, "")
				}
			}
		}
	}

	// ---------- 7. 写报告 ----------
	verdict := "文件级兼容（全部检查通过）"
	if rep.fails > 0 {
		verdict = fmt.Sprintf("存在 %d 项 FAIL，需要人工复核（可能不兼容）", rep.fails)
	} else if rep.warns > 0 {
		verdict = fmt.Sprintf("文件级兼容，但有 %d 项 WARN 建议人工核对", rep.warns)
	}
	writeReport(&rep.md, rep, version, electronVer, exeSHA, asarSHA, launchSHA, jscSHA, files, diff.added, diff.removed, verdict)
	md := rep.md.String()
	if *reportPath != "" {
		if err := os.MkdirAll(filepath.Dir(*reportPath), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "WARN: 创建报告目录失败:", err)
		} else if err := os.WriteFile(*reportPath, []byte(md), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "WARN: 写报告失败:", err)
		} else {
			fmt.Printf("report=%s\n", *reportPath)
		}
	}
	if *workDir == "" && !*keep {
		_ = os.RemoveAll(work)
	}
	fmt.Printf("RESULT: %s (PASS=%d FAIL=%d WARN=%d)\n", verdict, len(rep.rows)-rep.fails-rep.warns, rep.fails, rep.warns)
	if rep.fails > 0 {
		os.Exit(1)
	}
}

func snippet(s string, idx, end int) string {
	if idx < 0 || end < 0 || end > len(s) {
		return ""
	}
	out := s[idx:end]
	if len(out) > 80 {
		out = out[:80] + "…"
	}
	return out
}

func writeReport(md *strings.Builder, rep *report, version, electronVer, exeSHA, asarSHA, launchSHA, jscSHA string, files, added, removed []string, verdict string) {
	fmt.Fprintf(md, "# Typora 兼容性核查报告\n\n")
	fmt.Fprintf(md, "- 生成时间：%s\n", rep.started.Format("2006-01-02 15:04:05"))
	if rep.installer != "" {
		fmt.Fprintf(md, "- 安装包：`%s`\n", rep.installer)
	}
	if rep.installerSHA != "" {
		fmt.Fprintf(md, "- 安装包 SHA256：`%s`\n", rep.installerSHA)
	}
	if rep.installerSig != "" {
		fmt.Fprintf(md, "- 安装包签名：%s\n", rep.installerSig)
	}
	fmt.Fprintf(md, "- 检查对象：`%s`\n", rep.root)
	fmt.Fprintf(md, "- Typora 版本：`%s`（resources/package.json）\n", version)
	fmt.Fprintf(md, "- Electron 版本（version 文件）：`%s`\n", electronVer)
	fmt.Fprintf(md, "- 基线字符串表：`%s`\n", rep.baseline)
	fmt.Fprintf(md, "- 临时 fixture：`%s`\n\n", rep.fixture)
	fmt.Fprintf(md, "## 一、文件哈希\n\n")
	fmt.Fprintf(md, "| 文件 | SHA256 |\n|---|---|\n")
	fmt.Fprintf(md, "| `Typora.exe` | `%s` |\n", exeSHA)
	fmt.Fprintf(md, "| `resources/app.asar` | `%s` |\n", asarSHA)
	fmt.Fprintf(md, "| `launch.dist.js` | `%s` |\n", launchSHA)
	fmt.Fprintf(md, "| `atom.compiled.dist.jsc` | `%s` |\n\n", jscSHA)
	fmt.Fprintf(md, "`app.asar` 内容：%s\n\n", strings.Join(files, "；"))
	fmt.Fprintf(md, "## 二、检查结果\n\n| 检查项 | 结果 | 说明 |\n|---|---|---|\n")
	for _, r := range rep.rows {
		detail := strings.ReplaceAll(r.Detail, "|", "\\|")
		detail = strings.ReplaceAll(detail, "\r", "")
		detail = strings.ReplaceAll(detail, "\n", " ")
		fmt.Fprintf(md, "| %s | %s | %s |\n", r.Name, r.Status, detail)
	}
	fmt.Fprintf(md, "\n## 三、jsc 字符串差异（相对基线）\n\n")
	if len(added) == 0 && len(removed) == 0 {
		fmt.Fprintf(md, "无差异。\n")
	} else {
		fmt.Fprintf(md, "- 新增 %d 条", len(added))
		if len(added) > 0 {
			fmt.Fprintf(md, "：%s", strings.Join(quoteList(added, 40), "、"))
		}
		fmt.Fprintf(md, "\n- 减少 %d 条", len(removed))
		if len(removed) > 0 {
			fmt.Fprintf(md, "：%s", strings.Join(quoteList(removed, 40), "、"))
		}
		fmt.Fprintf(md, "\n")
	}
	fmt.Fprintf(md, "\n## 四、未验证项（本工具不启动 Typora，不写真实系统）\n\n")
	fmt.Fprintf(md, "- 运行期 `typora.log` 是否出现 `[L] pass`\n")
	fmt.Fprintf(md, "- 约 530 秒的 `2nd` 二次校验拦截是否仍准确\n")
	fmt.Fprintf(md, "- 自动更新拦截在真实网络请求下是否生效\n")
	fmt.Fprintf(md, "- 换机器时指纹预热（`__warmRealFp` + `MFp` 缓存）是否生效\n")
	fmt.Fprintf(md, "- 界面/编辑器功能是否正常（Mermaid 等）\n\n")
	fmt.Fprintf(md, "以上需要在本机隔离目录打补丁后真实启动 Typora 人工验证；本工具全程未运行安装器、未启动 Typora、未写注册表或 `%%APPDATA%%\\Typora`。\n\n")
	fmt.Fprintf(md, "## 结论\n\n**%s**（PASS=%d FAIL=%d WARN=%d）\n", verdict, len(rep.rows)-rep.fails-rep.warns, rep.fails, rep.warns)
}

func quoteList(list []string, max int) []string {
	n := len(list)
	if n > max {
		n = max
	}
	out := make([]string, 0, n+1)
	for i := 0; i < n; i++ {
		out = append(out, "`"+strings.ReplaceAll(list[i], "`", "'")+"`")
	}
	if len(list) > max {
		out = append(out, fmt.Sprintf("…其余 %d 条", len(list)-max))
	}
	return out
}
