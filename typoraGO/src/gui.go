//go:build windows

package main

// 图形界面（业务层）：双击 exe 默认入口；控制台菜单加 --cli。
// Win32 原语全部封装在 ui 包，本文件只做布局与业务接线。
//
// 布局（640x600 客户区，浅色卡片式）：
//
//	T+  TyporaPlus                              [本地运行 · 零依赖]
//	    安装位置
//	    ┌ 圆角输入框（无边框 EDIT） ──────────────┐ [ 浏览… ]
//	    └───────────────────────────────────────┘
//	    ● 状态: 官方原版（未打补丁） · Typora 1.14.x
//	    [ 一键激活 ] [ 回滚还原 ] [ 刷新状态 ] [ 使用教程 ]
//	    ☐ 保留回滚备份（生成 Typora.exe.bak / app.asar.bak）
//	    ┌ 运行日志                          复制  清空 ┐
//	    │ 欢迎使用 TyporaPlus…                        │
//	    └─────────────────────────────────────────────┘
//	        机器码与邮箱自动处理 · 默认临时备份成功后清理，勾选才保留 .bak

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"typoratool/src/patcher"
	"typoratool/src/system"
	"typoratool/src/ui"
)

// 控件 ID
const (
	idcPathLabel  = 1090
	idcPathCombo  = 1001
	idcStateLabel = 1002
	idcActivate   = 1003
	idcRollback   = 1004
	idcStatus     = 1005
	idcLog        = 1006
	idcTutorial   = 1007
	idcBrowse     = 1008
	idcKeepBackup = 1009
	idcHint       = 1091
	idcTitle      = 1092
	idcSubtitle   = 1093
	idcLogSection = 1094
	idcCopyLog    = 1010
	idcClearLog   = 1011
)

// 工作线程 → UI 线程的自定义消息
const (
	msgProgress   = 0x0400 + 1
	msgDone       = 0x0400 + 2
	msgFailed     = 0x0400 + 3
	msgState      = 0x0400 + 4
	msgStatusDone = 0x0400 + 5
)

const (
	wmCommand = 0x0111
	wmDestroy = 0x0002
)

var actionControlIDs = []uintptr{
	idcActivate, idcRollback, idcStatus, idcPathCombo, idcTutorial, idcBrowse, idcKeepBackup,
}

var (
	guiApp  *ui.App
	guiOnce sync.Once
	// actionMutex 保证同一时刻只跑一个动作
	actionMutex sync.Mutex
)

// RunGUI 进入图形界面。
//
// ⚠️ 必须 runtime.LockOSThread：窗口属于创建它的那个 OS 线程，
// 消息循环也必须在同一线程上跑；Go 调度器一旦把 goroutine 换到别的线程，
// GetMessage 就再也收不到这个消息队列的消息 → 窗口白屏 +「未响应」。
func RunGUI() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var setupErr error
	guiOnce.Do(func() { setupErr = setupGUI() })
	if setupErr != nil {
		return setupErr
	}
	if guiApp != nil {
		guiApp.Run()
	}
	return nil
}

func setupGUI() error {
	app, err := ui.NewApp("TyporaToolMainWnd", "TyporaPlus", 640, 600, guiHandler)
	if err != nil {
		return err
	}
	guiApp = app

	// 所有坐标都是 96 DPI 基准，ui.S() 按实际 DPI 换算，避免高缩放屏上糊/错位
	ctl := func(class string, style uintptr, x, y, w, h int32, id uintptr) {
		app.Control(class, style, ui.S(x), ui.S(y), ui.S(w), ui.S(h), id)
	}

	// ── 背景自绘：卡片、输入框外框、分隔线与品牌元素 ──────────
	app.SetBackdrop([]ui.Shape{
		{X: 28, Y: 24, W: 44, H: 44, Radius: 12, Fill: ui.ColorAccent},
		{X: 500, Y: 34, W: 116, H: 26, Radius: 13, Fill: ui.ColorAccentSoft},
		{X: 24, Y: 100, W: 592, H: 114, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
		{X: 44, Y: 142, W: 452, H: 48, Radius: 10, Fill: ui.ColorCard, Border: ui.ColorInputBorder},
		{X: 24, Y: 226, W: 592, H: 64, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
		{X: 44, Y: 252, W: 10, H: 10, Radius: 5, Fill: ui.ColorAccent},
		{X: 24, Y: 400, W: 592, H: 164, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
		{X: 44, Y: 438, W: 552, H: 1, Fill: ui.ColorSeparator},
	}, []ui.BackdropText{
		{Text: "T+", X: 28, Y: 24, W: 44, H: 44, Px: 18, Bold: true, Color: ui.ColorOnAccent, Align: ui.AlignCenter},
		{Text: "本地运行 · 零依赖", X: 500, Y: 34, W: 116, H: 26, Px: 11, Color: ui.ColorAccent, Align: ui.AlignCenter},
	})

	// ── 顶部品牌区 ──────────────────────────────────────────
	ctl("STATIC", ui.StyleLabel, 86, 20, 380, 30, idcTitle)
	app.SetText(idcTitle, "TyporaPlus")
	app.SetFontSize(idcTitle, 22, true)
	ctl("STATIC", ui.StyleLabel, 86, 52, 380, 18, idcSubtitle)
	app.SetText(idcSubtitle, "Typora 本地补丁工具")
	app.SetMutedText(idcSubtitle)
	app.SetFontSize(idcSubtitle, 12, false)

	// ── 安装位置 ────────────────────────────────────────────
	ctl("STATIC", ui.StyleLabel, 44, 112, 400, 18, idcPathLabel)
	app.SetText(idcPathLabel, "安装位置")
	app.SetMutedText(idcPathLabel)
	app.SetFontSize(idcPathLabel, 12, true)
	app.SetPanel(idcPathLabel)
	ctl("EDIT", ui.StyleInput, 58, 154, 424, 24, idcPathCombo)
	app.SetFontSize(idcPathCombo, 14, false)
	app.SetMargins(idcPathCombo, 0, 0)
	app.SetPanel(idcPathCombo)
	ctl("BUTTON", ui.StyleOwnerButton, 508, 142, 88, 48, idcBrowse)
	app.SetText(idcBrowse, "浏览…")
	app.SetFontSize(idcBrowse, 13, false)
	app.SetPanel(idcBrowse)

	// ── 状态行 ──────────────────────────────────────────────
	ctl("STATIC", ui.StyleLabel, 60, 244, 536, 28, idcStateLabel)
	app.SetFontSize(idcStateLabel, 14, true)
	app.SetPanel(idcStateLabel)

	// ── 操作按钮 ────────────────────────────────────────────
	ctl("BUTTON", ui.StyleOwnerButton, 24, 304, 200, 46, idcActivate)
	app.SetText(idcActivate, "一键激活")
	app.SetPrimaryButton(idcActivate)
	app.SetFontSize(idcActivate, 14, true)
	ctl("BUTTON", ui.StyleOwnerButton, 236, 304, 124, 46, idcRollback)
	app.SetText(idcRollback, "回滚还原")
	app.SetFontSize(idcRollback, 13, false)
	ctl("BUTTON", ui.StyleOwnerButton, 372, 304, 112, 46, idcStatus)
	app.SetText(idcStatus, "刷新状态")
	app.SetFontSize(idcStatus, 13, false)
	ctl("BUTTON", ui.StyleOwnerButton, 496, 304, 120, 46, idcTutorial)
	app.SetText(idcTutorial, "使用教程")
	app.SetFontSize(idcTutorial, 13, false)

	// ── 备份选项（默认不勾：临时备份，成功后清理）────────────
	app.CheckBox(ui.S(24), ui.S(362), ui.S(592), ui.S(24), idcKeepBackup)
	app.SetText(idcKeepBackup, "保留回滚备份（生成 Typora.exe.bak / app.asar.bak）")
	app.SetFontSize(idcKeepBackup, 13, false)

	// ── 日志区 ──────────────────────────────────────────────
	ctl("STATIC", ui.StyleLabel, 44, 410, 200, 20, idcLogSection)
	app.SetText(idcLogSection, "运行日志")
	app.SetMutedText(idcLogSection)
	app.SetFontSize(idcLogSection, 12, true)
	app.SetPanel(idcLogSection)
	ctl("BUTTON", ui.StyleOwnerButton, 500, 406, 44, 28, idcCopyLog)
	app.SetText(idcCopyLog, "复制")
	app.SetButtonVariant(idcCopyLog, ui.ButtonGhost)
	app.SetFontSize(idcCopyLog, 12, false)
	app.SetPanel(idcCopyLog)
	ctl("BUTTON", ui.StyleOwnerButton, 552, 406, 44, 28, idcClearLog)
	app.SetText(idcClearLog, "清空")
	app.SetButtonVariant(idcClearLog, ui.ButtonGhost)
	app.SetFontSize(idcClearLog, 12, false)
	app.SetPanel(idcClearLog)
	ctl("EDIT", ui.StyleLogPlain, 44, 444, 552, 108, idcLog)
	app.SetFontSize(idcLog, 13, false)
	app.SetPanel(idcLog)
	app.SetTextPadding(idcLog, 0, 4, 0, 4)

	// ── 底部提示 ────────────────────────────────────────────
	ctl("STATIC", ui.StyleLabelCenter, 24, 574, 592, 18, idcHint)
	app.SetText(idcHint, "机器码与邮箱自动处理 · 默认临时备份成功后清理，勾选才保留 .bak")
	app.SetMutedText(idcHint)
	app.SetFontSize(idcHint, 11, false)

	app.Show()

	// 预填路径 + 初始日志（不读写任何配置/缓存文件）
	if d := patcher.DetectTypora(""); d != "" {
		app.SetText(idcPathCombo, d)
	}
	refreshStateLabel()
	app.AppendText(idcLog, "欢迎使用 TyporaPlus")
	app.AppendText(idcLog, "点「一键激活」即可，机器码与邮箱自动处理。")
	app.AppendText(idcLog, "默认不保留 .bak 备份；需要留档可勾选「保留回滚备份」。")
	app.AppendText(idcLog, "")
	return nil
}

// guiHandler 主窗口消息路由；返回 true 表示已处理。
func guiHandler(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) bool {
	switch msg {
	case wmCommand:
		id := wParam & 0xFFFF
		notif := wParam >> 16
		if notif != 0 { // 只响应按钮点击（BN_CLICKED=0）
			return false
		}
		switch id {
		case idcActivate:
			startAction(true)
			return true
		case idcRollback:
			startAction(false)
			return true
		case idcStatus:
			onStatusClicked()
			return true
		case idcTutorial:
			showTutorial()
			return true
		case idcCopyLog:
			ui.SetClipboardText(guiApp.Text(idcLog))
			return true
		case idcClearLog:
			guiApp.SetText(idcLog, "")
			return true
		case idcBrowse:
			// 系统文件夹选择框（用户自己挑 Typora 安装目录）
			if dir, ok := ui.PickFolder(guiApp.Hwnd, "选择 Typora 安装目录（要含 Typora.exe）"); ok {
				guiApp.SetText(idcPathCombo, dir)
				refreshStateLabel()
				guiApp.AppendText(idcLog, "已选择目录："+dir)
			}
			return true
		}
		return false
	case msgState:
		guiApp.SetText(idcStateLabel, ui.TakeString(wParam))
		return true
	case msgProgress:
		guiApp.AppendText(idcLog, ui.TakeString(wParam))
		return true
	case msgDone:
		finishAction(ui.TakeString(wParam), 0)
		return true
	case msgFailed:
		finishAction("✗ "+ui.TakeString(wParam), 0xFFFFFFFF)
		return true
	case msgStatusDone:
		setBusy(false)
		return true
	case wmDestroy:
		ui.PostQuit()
		return true
	}
	return false
}

func finishAction(logLine string, beep uint32) {
	guiApp.AppendText(idcLog, logLine)
	guiApp.SetButtonsEnabled(actionControlIDs, true)
	refreshStateLabel()
	ui.Beep(beep)
}

// postMessage 异步投递（PostMessage + 消息表）：立即返回，不阻塞工作线程，
// 也不会因为 UI 线程忙而卡住。
func postMessage(kind uint32, s string) {
	if guiApp == nil {
		return
	}
	ui.PostMessage(guiApp.Hwnd, kind, ui.PutString(s), 0)
}

func postProgress(s string) { postMessage(msgProgress, s) }
func postDone(s string)     { postMessage(msgDone, s) }
func postFailed(s string)   { postMessage(msgFailed, s) }

// ---------------------------------------------------------------- 动作

func setBusy(busy bool) {
	guiApp.SetButtonsEnabled(actionControlIDs, !busy)
}

// startAction 启动激活/回滚工作线程（两枚按钮逻辑完全相同，只有方向不同）。
func startAction(activate bool) {
	if !actionMutex.TryLock() {
		return
	}
	setBusy(true)
	keepBackup := false
	if activate {
		keepBackup = guiApp.Checked(idcKeepBackup)
		guiApp.AppendText(idcLog, "── 开始激活 ──")
	} else {
		guiApp.AppendText(idcLog, "── 开始回滚 ──")
	}
	go func() {
		defer actionMutex.Unlock()
		defer func() {
			if r := recover(); r != nil {
				postFailed(fmt.Sprintf("内部错误: %v", r))
			}
		}()
		runAction(activate, keepBackup)
	}()
}

func onStatusClicked() {
	if !actionMutex.TryLock() {
		return
	}
	setBusy(true)
	go func() {
		defer func() {
			actionMutex.Unlock()
			if r := recover(); r != nil {
				postProgress(fmt.Sprintf("内部错误: %v", r))
			}
			if guiApp != nil {
				ui.PostMessage(guiApp.Hwnd, msgStatusDone, 0, 0)
			}
		}()
		p, err := currentPaths()
		if err != nil {
			postProgress(err.Error())
			return
		}
		s := inspect(p)
		postProgress("状态: " + s.Describe)
		if s.Version != "" {
			postProgress("版本: Typora " + s.Version)
		}
		if s.FuseKnown {
			if s.FuseState == '0' {
				postProgress("保险丝 OnlyLoadAppFromAsar: 关闭（已打补丁）")
			} else {
				postProgress("保险丝 OnlyLoadAppFromAsar: 开启（原版）")
			}
		}
		if s.HasInject {
			if s.Injected {
				postProgress("注入代码: 已注入")
			} else {
				postProgress("注入代码: 未注入")
			}
		}
	}()
}

func currentPaths() (patcher.Paths, error) {
	dir := strings.Trim(strings.TrimSpace(guiApp.Text(idcPathCombo)), `"`)
	if dir == "" {
		if d := patcher.DetectTypora(""); d != "" {
			dir = d
			guiApp.SetText(idcPathCombo, dir)
		}
	}
	if dir == "" {
		return patcher.Paths{}, fmt.Errorf("没有找到 Typora 安装目录；请在路径框填写 Typora.exe 所在文件夹")
	}
	p := patcher.NewPaths(filepath.Clean(dir))
	if err := p.Validate(); err != nil {
		return patcher.Paths{}, err
	}
	return p, nil
}

func runAction(activate bool, keepBackup bool) {
	p, err := currentPaths()
	if err != nil {
		postFailed(err.Error())
		return
	}

	st := p.State()
	if activate {
		if st == patcher.StatePatched {
			postFailed("这个 Typora 已经打过补丁了；要重打请先「回滚还原」")
			return
		}
		if st != patcher.StateClean {
			postFailed("目录状态异常（" + p.Describe() + "）；请先「回滚还原」再激活")
			return
		}
		if err := system.MustKillTypora(false, true, func(string, bool) bool { return true }); err != nil {
			postFailed(err.Error())
			return
		}
		// 全自动：机器码/邮箱仅本次生成或使用，不落盘——与 --activate 共用 resolveActivation
		mi, email, err := resolveActivation(p, "", "")
		if err != nil {
			postFailed(err.Error())
			return
		}
		postProgress(fmt.Sprintf("目标: %s", p.Root))
		if keepBackup {
			postProgress("备份策略: 保留 Typora.exe.bak / app.asar.bak")
		} else {
			postProgress("备份策略: 临时备份，补丁成功后自动清理")
		}
		err = patcher.ApplyPatch(p, mi, email, keepBackup, func(s string) { postProgress(s) })
		if err != nil {
			postFailed("激活失败: " + err.Error())
			return
		}
		if ver := patcher.ReadTyporaVersion(p); ver != "" {
			postProgress("版本: Typora " + ver)
		}
		if keepBackup {
			postProgress("已保留回滚备份：Typora.exe.bak / app.asar.bak")
		} else {
			postProgress("安装目录无 .bak 文件")
		}
		postDone("激活完成！Typora 已可用（自动更新已被拦截，升级请先回滚）")
		launchTypora(p)
	} else {
		if st == patcher.StateClean {
			postFailed("现在是官方原版，无需回滚")
			return
		}
		if err := system.MustKillTypora(false, true, func(string, bool) bool { return true }); err != nil {
			postFailed(err.Error())
			return
		}
		if err := patcher.RollbackPatch(p, func(s string) { postProgress(s) }); err != nil {
			postFailed("回滚失败: " + err.Error())
			return
		}
		postDone("已恢复为官方原版")
	}
}

// refreshStateLabel 立刻用「路径 + 状态」更新标签，版本号在后台线程查完后补上
// （版本号要读 asar/package.json，不能让 UI 线程等 IO）。
func refreshStateLabel() {
	dir := strings.Trim(strings.TrimSpace(guiApp.Text(idcPathCombo)), `"`)
	if dir == "" {
		guiApp.SetText(idcStateLabel, "状态: （未检测到，请填路径或点「使用教程」）")
		return
	}
	p := patcher.NewPaths(dir)
	if err := p.Validate(); err != nil {
		guiApp.SetText(idcStateLabel, "状态: 路径无效（没有 Typora.exe）")
		return
	}
	guiApp.SetText(idcStateLabel, "状态: "+p.Describe())
	go func() {
		ver := patcher.ReadTyporaVersion(p)
		if ver == "" {
			return
		}
		p := patcher.NewPaths(dir)
		ui.PostMessage(guiApp.Hwnd, msgState, ui.PutString("状态: "+p.Describe()+" · Typora "+ver), 0)
	}()
}

// ---------------------------------------------------------------- 教程窗口

// showTutorial 在独立线程开教程窗口：窗口与其消息循环必须同一个 OS 线程
// （否则主窗口会被它的消息循环卡成「未响应」）。
func showTutorial() {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		app, err := ui.NewApp("TyporaToolTutorialWnd", "使用教程 — TyporaPlus", 760, 660,
			func(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) bool {
				if msg == wmDestroy {
					ui.PostQuit()
					return true
				}
				return false
			})
		if err != nil {
			return
		}
		app.Control("EDIT", ui.StyleLogEdit, ui.S(12), ui.S(12), ui.S(722), ui.S(598), 2001)
		app.SetPanel(2001)
		// Win32 多行 EDIT 只认 \r\n，纯 \n 会被显示成一行，必须先转换
		app.SetText(2001, toCRLF(tutorialText))
		app.Show()
		app.Run()
	}()
}

// toCRLF 把 LF 转成 CRLF（Win32 控件换行要求）。
func toCRLF(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

const tutorialText = `【一键激活 · 三步走】

  1. 点主窗口的「一键激活」按钮
  2. 等 10~30 秒（进度会显示在日志区）
  3. 看到「激活完成」即可，Typora 会自动打开

  机器码和邮箱都不用填 —— 工具会自动处理：
  · 机器码：工具按你本机信息自动生成，激活时自动校准到本机真实指纹
  · 邮箱：自动生成一个展示用邮箱（只影响激活页面显示什么邮箱，收不到邮件）

──────────────────────────────────────────────

【机器码是什么？去哪找？】

  机器码是 Typora 根据你的电脑硬件生成的一段编号，官方用它来签发许可证。

  位置：打开 Typora → 菜单「帮助」→「我的许可证」→ 点「离线激活」
  就能看到一串很长的字符（Base64 样子，可能带 + / = 号）。

  ※ 本工具不需要你手动粘贴它 —— 只有当你想用「某个特定机器码」时才需要：
    在命令行用 --machine 参数传入，或在控制台菜单（--cli）里选 3 手动填。

──────────────────────────────────────────────

【邮箱怎么写？】

  随便写。这个邮箱只是激活实体里的一个显示字段，Typora 不会真的发邮件过去。
  工具自动生成 <你的用户名>@local.device；想自定义的话：
  命令行 --email "you@example.com"，或控制台菜单（--cli）选 3。

──────────────────────────────────────────────

【安装路径怎么选？】

  要选「装了 Typora 的那个根文件夹」—— 也就是里面能直接看到 Typora.exe 的那一层。

    D:\Apps\Typora                 ✅ 正解（里面有 Typora.exe）
    D:\Apps\Typora\Typora.exe      ⚠️ 选到文件了 → 会自动纠正成上一层
    D:\Apps\Typora\resources       ⚠️ 选深了一层 → 会自动纠正
    D:\Apps\Typora\resources\app   ⚠️ 更深 → 也会自动纠正（往上找三层）

  一般不用你管：工具会先读注册表自己找到（官方安装包装的，装哪个盘都能找到）。
  绿色版 / 免安装版 / 装在非常规目录时，点「浏览…」选择本次使用的目录（不写配置或缓存）。

  自动检测顺序：注册表 App Paths（HKLM 再 HKCU）→ 常见安装位置；手选目录仅在本次运行内有效。

──────────────────────────────────────────────

【备份与回滚】

  · 默认不勾「保留回滚备份」：
    补丁期间在系统临时目录创建临时备份，补丁成功后自动清理；安装目录不产生 .bak 文件。
    回滚依靠恢复 OnlyLoadAppFromAsar 保险丝并还原 app\app.asar.orig 完成。
  · 勾选「保留回滚备份」：
    在安装目录保留 Typora.exe.bak / app.asar.bak，适合想手动留一份原文件的场景。
  · 无论是否保留 .bak，点「回滚还原」都会恢复官方原版文件并清理临时文件。

──────────────────────────────────────────────

【常见问题】

  Q: 激活后 Typora 还是显示试用？
  A: ① 关掉 Typora 重新打开（补丁在启动时生效）
     ② 确认日志区没有红色报错
     ③ 如果之前装过别的版本 Typora，可能有旧试用数据残留 ——
        工具激活时会自动清理；还不行就先「回滚还原」再「一键激活」一次。

  Q: 打开就弹「未激活」并且每次都弹？
  A: 这是老版本 Typora 的试用残留（B 站反馈过的那个问题）。
     点「回滚还原」，然后重新「一键激活」。

  Q: 要升级 Typora 官方新版本？
  A: 本补丁已拦截自动更新。想手动升级：先「回滚还原」→ 安装新版 → 再「一键激活」。

  Q: 被杀毒软件拦截？
  A: 未签名 exe 的常见误报，把本工具加入白名单即可。

  Q: 想恢复原版？
  A: 点「回滚还原」，所有改动与备份文件都会自动还原并清理干净。

──────────────────────────────────────────────

  仅供学习与个人研究使用，请支持正版 Typora。
`
