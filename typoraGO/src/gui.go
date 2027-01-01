//go:build windows

package main

// 图形界面（业务层）：双击 exe 默认入口；控制台菜单加 --cli。
// Win32 原语全部封装在 ui 包，本文件只做布局与业务接线。
//
// 布局（640x520 客户区，浅色卡片式紧凑布局）：
//
//	T+  TyporaPlus
//	    ┌ 圆角输入框（无边框 EDIT） ──────────────┐ [ 浏览… ]
//	    └───────────────────────────────────────┘
//	    ● 状态: 官方原版（未打补丁） · Typora 1.14.x
//	    [ 一键激活 ] [ 回滚还原 ] [ 刷新状态 ] [ 使用教程 ]
//	    ☐ 保留回滚备份
//	    ┌ 运行日志                          复制  清空 ┐
//	    │ 就绪                                        │
//	    └─────────────────────────────────────────────┘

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
	idcPathCombo  = 1001
	idcStateLabel = 1002
	idcActivate   = 1003
	idcRollback   = 1004
	idcStatus     = 1005
	idcLog        = 1006
	idcTutorial   = 1007
	idcBrowse     = 1008
	idcKeepBackup = 1009
	idcTitle      = 1092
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
	app, err := ui.NewApp("TyporaToolMainWnd", "TyporaPlus", 640, 520, guiHandler)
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
		{X: 24, Y: 16, W: 36, H: 36, Radius: 10, Fill: ui.ColorAccent},
		{X: 24, Y: 64, W: 592, H: 72, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
		{X: 40, Y: 80, W: 448, H: 40, Radius: 10, Fill: ui.ColorCard, Border: ui.ColorInputBorder},
		{X: 24, Y: 144, W: 592, H: 42, Radius: 14, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
		{X: 42, Y: 161, W: 8, H: 8, Radius: 4, Fill: ui.ColorAccent},
		{X: 24, Y: 276, W: 592, H: 220, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
		{X: 40, Y: 308, W: 560, H: 1, Fill: ui.ColorSeparator},
	}, []ui.BackdropText{
		{Text: "T+", X: 24, Y: 16, W: 36, H: 36, Px: 16, Bold: true, Color: ui.ColorOnAccent, Align: ui.AlignCenter},
	})

	// ── 顶部品牌区 ──────────────────────────────────────────
	ctl("STATIC", ui.StyleLabel, 70, 16, 380, 36, idcTitle)
	app.SetText(idcTitle, "TyporaPlus")
	app.SetFontSize(idcTitle, 22, true)

	// ── 安装位置（标签直接由路径框与「浏览…」承担，少一行小字） ──
	ctl("EDIT", ui.StyleInput, 54, 88, 420, 24, idcPathCombo)
	app.SetFontSize(idcPathCombo, 14, false)
	app.SetMargins(idcPathCombo, 0, 0)
	app.SetPanel(idcPathCombo)
	ctl("BUTTON", ui.StyleOwnerButton, 500, 80, 100, 40, idcBrowse)
	app.SetText(idcBrowse, "浏览…")
	app.SetFontSize(idcBrowse, 13, false)
	app.SetPanel(idcBrowse)

	// ── 状态行 ──────────────────────────────────────────────
	ctl("STATIC", ui.StyleLabel, 58, 151, 540, 28, idcStateLabel)
	app.SetFontSize(idcStateLabel, 13, true)
	app.SetPanel(idcStateLabel)

	// ── 操作按钮 ────────────────────────────────────────────
	ctl("BUTTON", ui.StyleOwnerButton, 24, 198, 200, 40, idcActivate)
	app.SetText(idcActivate, "一键激活")
	app.SetPrimaryButton(idcActivate)
	app.SetFontSize(idcActivate, 14, true)
	ctl("BUTTON", ui.StyleOwnerButton, 236, 198, 124, 40, idcRollback)
	app.SetText(idcRollback, "回滚还原")
	app.SetFontSize(idcRollback, 13, false)
	ctl("BUTTON", ui.StyleOwnerButton, 372, 198, 112, 40, idcStatus)
	app.SetText(idcStatus, "刷新状态")
	app.SetFontSize(idcStatus, 13, false)
	ctl("BUTTON", ui.StyleOwnerButton, 496, 198, 120, 40, idcTutorial)
	app.SetText(idcTutorial, "使用教程")
	app.SetFontSize(idcTutorial, 13, false)

	// ── 备份选项（默认不勾：临时备份，成功后清理）────────────
	app.CheckBox(ui.S(24), ui.S(246), ui.S(592), ui.S(22), idcKeepBackup)
	app.SetText(idcKeepBackup, "保留回滚备份")
	app.SetFontSize(idcKeepBackup, 13, false)

	// ── 日志区 ──────────────────────────────────────────────
	ctl("STATIC", ui.StyleLabel, 40, 282, 200, 20, idcLogSection)
	app.SetText(idcLogSection, "运行日志")
	app.SetMutedText(idcLogSection)
	app.SetFontSize(idcLogSection, 12, true)
	app.SetPanel(idcLogSection)
	ctl("BUTTON", ui.StyleOwnerButton, 504, 280, 44, 24, idcCopyLog)
	app.SetText(idcCopyLog, "复制")
	app.SetButtonVariant(idcCopyLog, ui.ButtonGhost)
	app.SetFontSize(idcCopyLog, 12, false)
	app.SetPanel(idcCopyLog)
	ctl("BUTTON", ui.StyleOwnerButton, 556, 280, 44, 24, idcClearLog)
	app.SetText(idcClearLog, "清空")
	app.SetButtonVariant(idcClearLog, ui.ButtonGhost)
	app.SetFontSize(idcClearLog, 12, false)
	app.SetPanel(idcClearLog)
	ctl("EDIT", ui.StyleLogPlain, 40, 312, 560, 172, idcLog)
	app.SetFontSize(idcLog, 13, false)
	app.SetPanel(idcLog)
	app.SetTextPadding(idcLog, 0, 2, 0, 2)

	app.Show()

	// 预填路径 + 初始日志（不读写任何配置/缓存文件）
	if d := patcher.DetectTypora(""); d != "" {
		app.SetText(idcPathCombo, d)
	}
	refreshStateLabel()
	app.AppendText(idcLog, "就绪")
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
		app, err := ui.NewApp("TyporaToolTutorialWnd", "使用教程 — TyporaPlus", 760, 640,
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

		// ── 背景自绘：标题 Logo、六张卡片、分区强调条与步骤圆标 ──
		app.SetBackdrop([]ui.Shape{
			{X: 24, Y: 20, W: 44, H: 44, Radius: 12, Fill: ui.ColorAccent},

			{X: 24, Y: 86, W: 344, H: 196, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
			{X: 24, Y: 298, W: 344, H: 228, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
			{X: 24, Y: 542, W: 344, H: 78, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},

			{X: 392, Y: 86, W: 344, H: 196, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
			{X: 392, Y: 298, W: 344, H: 190, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},
			{X: 392, Y: 504, W: 344, H: 116, Radius: 16, Fill: ui.ColorCard, Border: ui.ColorBorder, Shadow: true},

			{X: 44, Y: 105, W: 4, H: 18, Radius: 2, Fill: ui.ColorAccent},
			{X: 44, Y: 317, W: 4, H: 18, Radius: 2, Fill: ui.ColorAccent},
			{X: 412, Y: 105, W: 4, H: 18, Radius: 2, Fill: ui.ColorAccent},
			{X: 412, Y: 317, W: 4, H: 18, Radius: 2, Fill: ui.ColorAccent},
			{X: 412, Y: 523, W: 4, H: 18, Radius: 2, Fill: ui.ColorAccent},

			{X: 44, Y: 137, W: 26, H: 26, Radius: 13, Fill: ui.ColorAccent},
			{X: 44, Y: 177, W: 26, H: 26, Radius: 13, Fill: ui.ColorAccent},
			{X: 44, Y: 217, W: 26, H: 26, Radius: 13, Fill: ui.ColorAccent},
		}, []ui.BackdropText{
			{Text: "T+", X: 24, Y: 20, W: 44, H: 44, Px: 18, Bold: true, Color: ui.ColorOnAccent, Align: ui.AlignCenter},
			{Text: "1", X: 44, Y: 137, W: 26, H: 26, Px: 12, Bold: true, Color: ui.ColorOnAccent, Align: ui.AlignCenter},
			{Text: "2", X: 44, Y: 177, W: 26, H: 26, Px: 12, Bold: true, Color: ui.ColorOnAccent, Align: ui.AlignCenter},
			{Text: "3", X: 44, Y: 217, W: 26, H: 26, Px: 12, Bold: true, Color: ui.ColorOnAccent, Align: ui.AlignCenter},
		})

		nextID := uintptr(2100)
		addText := func(style uintptr, x, y, w, h, px int32, bold bool, text string, muted, panel bool) {
			id := nextID
			nextID++
			app.Control("STATIC", style, ui.S(x), ui.S(y), ui.S(w), ui.S(h), id)
			app.SetFontSize(id, px, bold)
			if muted {
				app.SetMutedText(id)
			}
			if panel {
				app.SetPanel(id)
			}
			app.SetText(id, text)
		}
		addLabel := func(x, y, w, h, px int32, bold bool, text string, muted, panel bool) {
			addText(ui.StyleLabel, x, y, w, h, px, bold, text, muted, panel)
		}
		addPara := func(x, y, w, h, px int32, bold bool, text string, muted, panel bool) {
			addText(ui.StyleParagraph, x, y, w, h, px, bold, toCRLF(text), muted, panel)
		}

		// ── 顶部标题 ──────────────────────────────────────────
		addLabel(82, 18, 300, 32, 22, true, "使用教程", false, false)
		addLabel(84, 51, 560, 20, 12, false, "TyporaPlus · 三步完成本地激活，机器码与邮箱自动处理", true, false)

		// ── 左上：快速开始 ────────────────────────────────────
		addLabel(56, 102, 260, 24, 15, true, "快速开始", false, true)
		addLabel(82, 140, 264, 20, 13, true, "确认安装位置", false, true)
		addLabel(82, 159, 264, 18, 12, false, "默认自动检测，也可点「浏览…」选择", true, true)
		addLabel(82, 180, 264, 20, 13, true, "点击「一键激活」", false, true)
		addLabel(82, 199, 264, 18, 12, false, "等待日志显示完成，Typora 会自动打开", true, true)
		addLabel(82, 220, 264, 20, 13, true, "完成并自动打开 Typora", false, true)
		addLabel(82, 239, 264, 18, 12, false, "机器码与邮箱自动处理，无需填写", true, true)

		// ── 左下：备份与回滚 ──────────────────────────────────
		addLabel(56, 314, 260, 24, 15, true, "备份与回滚", false, true)
		addLabel(44, 348, 304, 20, 13, true, "默认模式（不勾选）", false, true)
		addPara(44, 368, 304, 38, 12, false,
			"临时备份 exe，成功后清理，不生成 .bak。\n原 app.asar 留在 resources\\app\\app.asar.orig。", true, true)
		addLabel(44, 414, 304, 20, 13, true, "保留回滚备份（勾选）", false, true)
		addPara(44, 434, 304, 38, 12, false,
			"安装目录保留 Typora.exe.bak 与 app.asar.bak。\n两种模式都可点「回滚还原」恢复官方原版。", true, true)
		addLabel(44, 486, 304, 20, 12, false, "首次激活会自动清理旧试用数据。", true, true)

		// ── 左下角：轻量便携说明 ──────────────────────────────
		addLabel(44, 552, 300, 20, 13, true, "轻量便携", false, true)
		addPara(44, 574, 304, 34, 12, false,
			"不写工具配置与日志。\n安装目录与授权注册表可用「回滚还原」恢复。", true, true)

		// ── 右上：机器码与邮箱 ────────────────────────────────
		addLabel(424, 102, 260, 24, 15, true, "机器码与邮箱", false, true)
		addLabel(412, 138, 304, 20, 13, true, "机器码", false, true)
		addPara(412, 158, 304, 38, 12, false,
			"无需填写，自动生成并在运行时校准本机指纹。\n仅需指定时用 --machine，或在 --cli 菜单修改。", true, true)
		addLabel(412, 202, 304, 20, 13, true, "邮箱", false, true)
		addPara(412, 222, 304, 38, 12, false,
			"仅影响界面显示，不会真的发送邮件。\n自定义用 --email，或 --cli 菜单修改。", true, true)

		// ── 右中：安装位置 ────────────────────────────────────
		addLabel(424, 314, 260, 24, 15, true, "安装位置", false, true)
		addPara(412, 348, 304, 38, 12, false,
			"选 Typora.exe 所在根文件夹；默认自动检测\n（注册表 App Paths → 常见安装位置）。", true, true)
		addPara(412, 388, 304, 58, 12, false,
			"√  D:\\Apps\\Typora  （正解）\n×  D:\\Apps\\Typora\\Typora.exe  （选到文件）\n×  D:\\Apps\\Typora\\resources  （选深一层）", false, true)
		addLabel(412, 452, 304, 20, 12, false, "选错层会自动纠正；非常规目录请点「浏览…」。", true, true)

		// ── 右下：常见问题 ────────────────────────────────────
		addLabel(424, 520, 260, 24, 15, true, "常见问题", false, true)
		addPara(412, 548, 304, 58, 12, false,
			"• 仍显示试用？重启 Typora，或回滚后重新激活。\n• 升级 Typora？先回滚 → 安装新版 → 再激活。\n• 杀软误报？未签名程序的常见提示，加入白名单。", true, true)

		app.Show()
		app.Run()
	}()
}

// toCRLF 把 LF 转成 CRLF（Win32 控件换行要求）。
func toCRLF(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
