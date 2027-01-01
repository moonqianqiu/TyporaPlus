package main

// 入口：控制台菜单 + 命令行开关。
//
//	typoratool.exe                       交互菜单
//	typoratool.exe --status              只读查看状态后退出
//	typoratool.exe --activate --yes      直接激活（全自动，零输入）
//	typoratool.exe --rollback --yes      直接回滚
//	typoratool.exe --dir "D:\Apps\Typora" 指定安装目录
//	typoratool.exe --machine <码> --email <邮箱>
//	typoratool.exe --keep-backup         保留 Typora.exe.bak / app.asar.bak
//	typoratool.exe --no-elevate          不自动提权（调试用）
//	typoratool.exe --no-color            关闭彩色输出

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"typoratool/src/console"
	"typoratool/src/patcher"
	"typoratool/src/system"
	"typoratool/src/ui"
)

var (
	kernel32Attach        = syscall.NewLazyDLL("kernel32.dll")
	kernel32AttachConsole = kernel32Attach.NewProc("AttachConsole")
	kernel32AllocConsole  = kernel32Attach.NewProc("AllocConsole")
)

// options 是本次运行的内存配置；不读写任何持久化配置文件。
type options struct {
	Path        string
	MachineCode string
	Email       string
	KeepBackup  bool
}

func main() {
	os.Exit(run())
}

func run() int {
	var (
		flagStatus     = flag.Bool("status", false, "只读查看状态")
		flagActivate   = flag.Bool("activate", false, "直接激活")
		flagRollback   = flag.Bool("rollback", false, "直接回滚")
		flagYes        = flag.Bool("yes", false, "跳过确认（配合 --activate / --rollback）")
		flagDir        = flag.String("dir", "", "指定 Typora 安装目录")
		flagMachine    = flag.String("machine", "", "机器码（Base64）")
		flagEmail      = flag.String("email", "", "邮箱")
		flagKeepBackup = flag.Bool("keep-backup", false, "保留回滚备份（Typora.exe.bak / app.asar.bak）")
		flagNoElev     = flag.Bool("no-elevate", false, "不自动提权")
		flagNoColor    = flag.Bool("no-color", false, "关闭彩色输出")
		flagCLI        = flag.Bool("cli", false, "用控制台菜单（默认是图形界面）")
		flagUserSID    = flag.String("user-sid", "", "提权前的用户 SID（内部参数）")
		flagUserProf   = flag.String("user-profile", "", "提权前的用户配置目录（内部参数）")
	)
	flag.Usage = usage
	flag.Parse()

	console.SetColor(!*flagNoColor)
	// 自测用：设了该环境变量就不写真实注册表、不清真实 %APPDATA%\Typora、不启动 Typora
	if os.Getenv("TYPORATOOL_TEST") == "1" {
		patcher.TestMode = true
	}

	if !*flagNoElev && !system.IsElevated() {
		identity, err := system.CurrentUserIdentity()
		if err == nil {
			err = system.RelaunchElevated(identity)
		}
		if err != nil {
			if *flagCLI || *flagStatus || *flagActivate || *flagRollback {
				console.Fail(err.Error())
				console.Pause()
			} else {
				ui.MessageBox("Typora 激活工具", err.Error()+"\n\n请右键本程序选择「以管理员身份运行」。", mbIconWarning)
			}
			return 1
		}
		if *flagCLI || *flagStatus || *flagActivate || *flagRollback {
			console.Info("已请求管理员权限，请在新窗口继续操作…")
		}
		return 0
	}
	if err := system.UseUserHive(*flagUserSID, *flagUserProf); err != nil {
		console.Warn("用户注册表重定向失败：" + err.Error())
	}
	console.SetExitHook(system.CloseCurrentUserHive)
	defer system.CloseCurrentUserHive()

	opts := &options{
		Path:        *flagDir,
		MachineCode: *flagMachine,
		Email:       *flagEmail,
		KeepBackup:  *flagKeepBackup,
	}

	switch {
	case *flagStatus:
		attachConsole()
		return runStatus(opts)
	case *flagActivate:
		attachConsole()
		return runActivate(opts, *flagYes)
	case *flagRollback:
		attachConsole()
		return runRollback(opts, *flagYes)
	case *flagCLI:
		attachConsole()
		runMenu(opts)
		return 0
	default:
		// 禁止重复启动：已有实例就把它唤到前台，然后静默退出
		if !ui.AcquireSingleInstance("Local\\TyporaTool.SingleInstance") {
			ui.FocusWindow("TyporaToolMainWnd")
			return 0
		}
		if err := RunGUI(); err != nil {
			console.Fail("创建窗口失败: " + err.Error())
			return 1
		}
		return 0
	}
}

const mbIconWarning = 0x30

// attachConsole 让命令行模式能输出到「调用它的那个控制台」。
// 本程序编译为 GUI 子系统（双击不弹 CMD 窗口），所以需要手动挂接：
// 优先复用父进程的控制台（在 cmd 里运行时就打印在同一个窗口），
// 没有父控制台时（双击带 --cli）才新开一个。
//
// 注意：输出被重定向（`| more`、`> log.txt`）时标准句柄本来就有效，
// 这时绝不能抢过来改成 CONOUT$，否则管道里什么都读不到。
func attachConsole() {
	if _, err := os.Stdout.Stat(); err == nil {
		return
	}
	const attachParentProcess = ^uintptr(0) // -1
	r, _, _ := kernel32AttachConsole.Call(attachParentProcess)
	if r == 0 {
		kernel32AllocConsole.Call()
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
		os.Stdin = f
	}
}

func usage() {
	fmt.Println("Typora 激活工具（Go 版）")
	fmt.Println()
	fmt.Println("  typoratool.exe                         交互菜单")
	fmt.Println("  typoratool.exe --status                查看状态")
	fmt.Println("  typoratool.exe --activate --yes        直接激活（零输入）")
	fmt.Println("  typoratool.exe --rollback --yes        回滚为官方原版")
	fmt.Println("  --dir <路径>   指定 Typora 安装目录")
	fmt.Println("  --machine <码> --email <邮箱>  指定机器码/邮箱（仅本次生效）")
	fmt.Println("  --keep-backup  保留 Typora.exe.bak / app.asar.bak")
	fmt.Println("  --no-elevate   不自动提权（调试）")
	fmt.Println("  --no-color     关闭彩色")
}

// ---------------------------------------------------------------- 菜单

func runMenu(opts *options) {
	for {
		console.Banner()
		showHeader(opts)
		fmt.Println()
		fmt.Println("  1. 一键激活（机器码/邮箱全自动）")
		fmt.Println("  2. 回滚还原为官方原版")
		fmt.Println("  3. 修改安装目录 / 机器码 / 邮箱")
		fmt.Println("  4. 查看当前状态")
		fmt.Println("  0. 退出")
		fmt.Println()
		fmt.Print("  请选择: ")
		switch console.ReadLine() {
		case "1":
			doActivate(opts, false)
			console.Pause()
		case "2":
			doRollback(opts, false)
			console.Pause()
		case "3":
			doConfig(opts)
			console.Pause()
		case "4":
			doStatus(opts)
			console.Pause()
		case "0", "q", "exit":
			return
		case "":
			// 直接回车：重绘菜单
		default:
			console.Fail("没有这个选项")
		}
	}
}

// showHeader 显示当前目录与本次运行的参数（不落盘）。
func showHeader(opts *options) {
	if opts.Path == "" {
		if d := patcher.DetectTypora(""); d != "" {
			opts.Path = d
			console.Info("自动检测到 Typora：" + d)
		}
	}
	dir := opts.Path
	if dir == "" {
		dir = "（未找到，请用菜单 3 手动指定）"
	}
	fmt.Printf("\n  安装目录: %s\n", console.Paint(console.ColorCyan, dir))
	if opts.Path != "" {
		p := patcher.NewPaths(opts.Path)
		fmt.Printf("  当前状态: %s\n", p.Describe())
	}
	mc, em := "自动生成（仅本次）", "自动生成（仅本次）"
	if opts.MachineCode != "" {
		mc = "已指定（仅本次）"
	}
	if opts.Email != "" {
		em = opts.Email
	}
	backup := "不保留（临时备份，成功后清理）"
	if opts.KeepBackup {
		backup = "保留 Typora.exe.bak / app.asar.bak"
	}
	fmt.Printf("  机器码: %s    邮箱: %s\n", mc, em)
	fmt.Printf("  备份  : %s\n", backup)
}

// ---------------------------------------------------------------- 命令行包装

func runStatus(opts *options) int {
	if opts.Path == "" {
		opts.Path = patcher.DetectTypora("")
	}
	doStatus(opts)
	if opts.Path == "" {
		return 1
	}
	return 0
}

func runActivate(opts *options, yes bool) int {
	if err := activate(opts, yes); err != nil {
		console.Fail(err.Error())
		return 1
	}
	return 0
}

func runRollback(opts *options, yes bool) int {
	if err := rollback(opts, yes); err != nil {
		console.Fail(err.Error())
		return 1
	}
	return 0
}

// ---------------------------------------------------------------- 具体动作

// ensureDir 确定并校验安装目录；识别结果只保存在本次运行内存中。
func ensureDir(opts *options) (patcher.Paths, error) {
	if opts.Path != "" {
		p := patcher.NewPaths(opts.Path)
		if p.Validate() == nil {
			return p, nil
		}
		console.Warn("指定的目录已失效：" + opts.Path)
		opts.Path = ""
	}
	if d := patcher.DetectTypora(""); d != "" {
		// 自动检测到就直接用，不再反问（真·一键）
		console.Info("自动检测到 Typora：" + d)
		opts.Path = d
		return patcher.NewPaths(d), nil
	}
	for {
		d := console.Ask("请输入 Typora 安装目录（含 Typora.exe）", "")
		d = strings.Trim(d, `"`)
		if d == "" {
			return patcher.Paths{}, fmt.Errorf("未提供安装目录")
		}
		p := patcher.NewPaths(filepath.Clean(d))
		if err := p.Validate(); err != nil {
			console.Fail(err.Error())
			continue
		}
		opts.Path = p.Root
		return p, nil
	}
}

func doActivate(opts *options, assumeYes bool) {
	if err := activate(opts, assumeYes); err != nil {
		console.Fail(err.Error())
	}
}

func activate(opts *options, assumeYes bool) error {
	p, err := ensureDir(opts)
	if err != nil {
		return err
	}
	fmt.Printf("\n  安装目录: %s\n  当前状态: %s\n\n", p.Root, p.Describe())
	if p.State() == patcher.StatePatched {
		return fmt.Errorf("已经是打过补丁的状态；要重打请先执行「回滚」")
	}

	// 机器码/邮箱：显式指定优先，没有就自动生成；不落盘（见 resolveActivation）。
	mi, email, err := resolveActivation(p, opts.MachineCode, opts.Email)
	if err != nil {
		return err
	}

	fmt.Println()
	console.Info("deviceId   : " + mi.L)
	console.Info("fingerprint: " + mi.I)
	console.Info("version    : " + mi.V)
	console.Info("email      : " + email)
	if opts.KeepBackup {
		console.Info("备份策略   : 保留 Typora.exe.bak / app.asar.bak")
	} else {
		console.Info("备份策略   : 临时备份，补丁成功后自动清理")
	}
	fmt.Println()

	// 真·一键：选 1 即开始，不再确认； Typora 在运行时才问一次（防丢未保存内容）
	if err := system.MustKillTypora(true, assumeYes, console.Confirm); err != nil {
		return err
	}

	fmt.Println()
	err = patcher.ApplyPatch(p, mi, email, opts.KeepBackup, func(s string) { console.Info(s) })
	if err != nil {
		fmt.Println()
		console.Fail("激活失败：" + err.Error())
		return fmt.Errorf("激活未完成")
	}
	fmt.Println()
	console.Ok("激活完成！")
	if opts.KeepBackup {
		console.Info("已保留回滚备份：Typora.exe.bak / app.asar.bak")
	} else {
		console.Info("未保留 .bak 备份（临时备份已清理）")
	}
	fmt.Println("  提示：首次启动较慢属正常；若 Typora 提示更新，选择「跳过此版本」即可。")
	launchTypora(p)
	return nil
}

func doRollback(opts *options, assumeYes bool) {
	if err := rollback(opts, assumeYes); err != nil {
		console.Fail(err.Error())
	}
}

func rollback(opts *options, assumeYes bool) error {
	p, err := ensureDir(opts)
	if err != nil {
		return err
	}
	fmt.Printf("\n  安装目录: %s\n  当前状态: %s\n\n", p.Root, p.Describe())
	if p.State() == patcher.StateClean {
		return fmt.Errorf("现在是官方原版，无需回滚")
	}
	if !assumeYes && !console.Confirm("回滚会删除补丁并恢复官方文件，继续？", false) {
		return fmt.Errorf("已取消")
	}
	if err := system.MustKillTypora(true, assumeYes, console.Confirm); err != nil {
		return err
	}
	fmt.Println()
	if err := patcher.RollbackPatch(p, func(s string) { console.Info(s) }); err != nil {
		console.Fail("回滚失败：" + err.Error())
		return fmt.Errorf("回滚未完成")
	}
	fmt.Println()
	console.Ok("已恢复为官方原版")
	return nil
}

func doStatus(opts *options) {
	if opts.Path == "" {
		opts.Path = patcher.DetectTypora("")
	}
	if opts.Path == "" {
		console.Warn("没有找到 Typora 安装目录（可用菜单 3 手动指定）")
		return
	}
	p := patcher.NewPaths(opts.Path)
	fmt.Printf("\n  安装目录  : %s\n", p.Root)
	s := inspect(p)
	if !s.Valid {
		console.Fail(s.Describe)
		return
	}
	fmt.Printf("  安装状态  : %s\n", s.Describe)
	if s.Version != "" {
		fmt.Printf("  Typora 版本: %s\n", s.Version)
	}
	fmt.Printf("  app.asar  : %s\n", existsText(s.Asar))
	fmt.Printf("  app.asar.bak: %s\n", existsText(s.AsarBak))
	fmt.Printf("  app.asar.orig: %s\n", existsText(s.AsarOrig))
	fmt.Printf("  app 目录  : %s\n", existsText(s.App))
	fmt.Printf("  exe 备份  : %s\n", existsText(s.ExeBak))
	if s.FuseKnown {
		txt := "开启（原版）"
		if s.FuseState == '0' {
			txt = "关闭（已打补丁）"
		}
		fmt.Printf("  OnlyLoadAppFromAsar: %s\n", txt)
	}
	if s.HasInject {
		if s.Injected {
			fmt.Printf("  注入代码  : 已注入\n")
		} else {
			fmt.Printf("  注入代码  : 未注入\n")
		}
	}
	fmt.Printf("  注册表 SLicense: %s\n", valueText(s.SLicense, s.HasS))
	fmt.Printf("  注册表 IDate   : %s\n", valueText(s.IDate, s.HasI))
	if opts.MachineCode != "" {
		if mi, err := patcher.DecodeMachineCode(opts.MachineCode); err == nil {
			fmt.Printf("  本次指定机器码: fingerprint=%s version=%s\n", mi.I, mi.V)
		}
	} else {
		fmt.Printf("  机器码    : 自动生成（不落盘）\n")
	}
	if opts.Email != "" {
		fmt.Printf("  本次指定邮箱: %s\n", opts.Email)
	} else {
		fmt.Printf("  邮箱      : 自动生成（不落盘）\n")
	}
	fmt.Println()
}

func existsText(exists bool) string {
	if exists {
		return "存在"
	}
	return "不存在"
}

func valueText(v string, ok bool) string {
	if !ok {
		return "不存在"
	}
	return v
}

// doConfig 修改本次运行使用的安装目录 / 机器码 / 邮箱（不写磁盘）。
func doConfig(opts *options) {
	fmt.Println()
	fmt.Println("  1. 修改安装目录")
	fmt.Println("  2. 修改机器码")
	fmt.Println("  3. 修改邮箱")
	fmt.Println("  0. 返回")
	fmt.Print("  请选择: ")
	switch console.ReadLine() {
	case "1":
		d := console.Ask("新的 Typora 安装目录", opts.Path)
		d = strings.Trim(d, `"`)
		if d == "" {
			return
		}
		p := patcher.NewPaths(filepath.Clean(d))
		if err := p.Validate(); err != nil {
			console.Fail(err.Error())
			return
		}
		opts.Path = p.Root
		console.Ok("安装目录已设置（仅本次运行生效）")
	case "2":
		mc := console.Ask("机器码（留空则不修改）", "")
		if mc == "" {
			return
		}
		mi, err := patcher.DecodeMachineCode(mc)
		if err != nil {
			console.Fail(err.Error())
			return
		}
		opts.MachineCode = mc
		console.Ok("机器码已设置（仅本次运行生效）：fingerprint=" + mi.I)
	case "3":
		em := console.Ask("邮箱", opts.Email)
		if em == "" {
			return
		}
		opts.Email = em
		console.Ok("邮箱已设置（仅本次运行生效）")
	}
}

// launchTypora 以分离进程启动 Typora（DETACHED_PROCESS：不继承控制台与标准句柄，
// 管道/脚本调用时不会因句柄被占而卡住；双击场景照常弹 GUI）。
func launchTypora(p patcher.Paths) {
	if patcher.TestMode {
		console.Info("测试模式：跳过启动 Typora")
		return
	}
	cmd := exec.Command(p.Exe)
	cmd.Dir = p.Root
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008} // DETACHED_PROCESS
	if err := cmd.Start(); err != nil {
		console.Warn("启动 Typora 失败：" + err.Error())
		return
	}
	console.Info("已启动 Typora")
	// 不 Wait：让 Typora 独立于本工具运行，工具随时可退出
	go func() { _ = cmd.Wait() }()
}
