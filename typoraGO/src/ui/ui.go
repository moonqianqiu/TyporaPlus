// Package ui 封装本项目用到的 Win32 控件与窗口原语（纯 syscall，零第三方依赖）。
// 业务代码只跟 App / Control 打交道，不直接碰 Win32 常量。
// 按钮统一走 owner-draw 自绘（圆角、悬停/按下/禁用三态配色），窗口与标签背景统一走浅色调色板。
package ui

import (
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var classSeq atomic.Uint64

// 窗口类与窗口实例登记表：
//   - 同一基类名只注册一次窗口类，后续窗口复用同一类，避免重复注册累积；
//   - 所有窗口共用一个 WndProc 回调，按 HWND 分派到对应 App，互不串 handler。
var (
	classMu      sync.Mutex
	classNames   = map[string]string{} // 请求类名 → 实际注册类名
	appMu        sync.RWMutex
	apps         = map[syscall.Handle]*App{}
	wndProcEntry uintptr
)

// ---- Win32 常量（本包内部使用）----

const (
	wsChild   = 0x40000000
	wsVisible = 0x10000000
	wsVScroll = 0x00200000
	wsBorder  = 0x00800000
	wsTabStop = 0x00010000
	wsCaption = 0x00C00000
	wsSysMenu = 0x00080000
	wsMinBox  = 0x00020000

	wsOverlappedWindow = wsCaption | wsSysMenu | wsMinBox | 0x00030000 // + THICKFRAME

	esMulti       = 0x0004
	esAutoV       = 0x0040
	esAutoHScroll = 0x0080
	esReadOnly    = 0x0800
	esWantRet     = 0x1000

	cbsDropdown = 0x0002
	cbsAutoH    = 0x0040

	wmSetText     = 0x000C
	wmSetFont     = 0x0030
	wmNcDestroy   = 0x0082
	wmCommand     = 0x0111
	emSetSel      = 0x00B1
	emSetRect     = 0x00B3
	emReplSel     = 0x00C2
	emSetMargins  = 0x00D3
	ecLeftMargin  = 0x0001
	ecRightMargin = 0x0002
	wmDrawItem    = 0x002B
	bmGetCheck    = 0x00F0
	bnClicked     = 0

	wmCtlColorEdit   = 0x0133
	wmCtlColorBtn    = 0x0135
	wmCtlColorStatic = 0x0138

	odsSelected = 0x0001 // 按钮处于按下状态
	odsDisabled = 0x0004 // 按钮被禁用

	dtCenter     = 0x0001
	dtVCenter    = 0x0004
	dtSingleLine = 0x0020

	bkTransparent = 1
	psSolid       = 0

	swShow    = 5
	swRestore = 9
)

// ---- 调色板（COLORREF = 0x00BBGGRR）----

const (
	colorBg             uintptr = 0x00FAF7F5 // 窗口/标签背景 #F5F7FA
	colorPanel          uintptr = 0x00FFFFFF // 日志区/输入区白底
	colorText           uintptr = 0x00271811 // 正文 #111827
	colorTextMuted      uintptr = 0x008B7464 // 次要文字 #64748B
	colorBorder         uintptr = 0x00E3DBD5 // 次要按钮/输入框描边 #D5DBE3
	colorAccent         uintptr = 0x00EB6325 // 强调按钮底色 #2563EB
	colorAccentPressed  uintptr = 0x00D84E1D // 强调按钮按下 #1D4ED8
	colorAccentDisabled uintptr = 0x00F5C1A9 // 强调按钮禁用 #A9C1F5
	colorOnAccent       uintptr = 0x00FFFFFF // 强调按钮文字
	colorBtnPressedBg   uintptr = 0x00F7F2EE // 次要按钮按下底色 #EEF2F7
	colorBtnDisabledBg  uintptr = 0x00F9F5F1 // 次要按钮禁用底色 #F1F5F9
)

var (
	paletteOnce sync.Once
	bgBrush     uintptr
	panelBrush  uintptr
)

func initPalette() {
	paletteOnce.Do(func() {
		bgBrush, _, _ = pCreateSolidBrush.Call(colorBg)
		panelBrush, _, _ = pCreateSolidBrush.Call(colorPanel)
	})
}

// ---- Win32 API ----

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	k32    = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassExW = user32.NewProc("RegisterClassExW")
	pCreateWindowExW  = user32.NewProc("CreateWindowExW")
	pShowWindow       = user32.NewProc("ShowWindow")
	pGetMessageW      = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessageW = user32.NewProc("DispatchMessageW")
	pDefWindowProcW   = user32.NewProc("DefWindowProcW")
	pSendMessageW     = user32.NewProc("SendMessageW")
	pSetWindowTextW   = user32.NewProc("SetWindowTextW")
	pGetWindowTextW   = user32.NewProc("GetWindowTextW")
	pGetDlgItem       = user32.NewProc("GetDlgItem")
	pEnableWindow     = user32.NewProc("EnableWindow")
	pPostQuitMessage  = user32.NewProc("PostQuitMessage")
	pGetModuleHandleW = k32.NewProc("GetModuleHandleW")
	pCreateMutexW     = k32.NewProc("CreateMutexW")
	pExtractIconExW   = shell32.NewProc("ExtractIconExW")
	pFindWindowW      = user32.NewProc("FindWindowW")
	pSetForegroundNW  = user32.NewProc("SetForegroundWindow")
	pGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	pDrawTextW        = user32.NewProc("DrawTextW")
	pCreateFontW      = gdi32.NewProc("CreateFontW")
	pCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	pCreatePen        = gdi32.NewProc("CreatePen")
	pSelectObject     = gdi32.NewProc("SelectObject")
	pDeleteObject     = gdi32.NewProc("DeleteObject")
	pRoundRect        = gdi32.NewProc("RoundRect")
	pSetBkMode        = gdi32.NewProc("SetBkMode")
	pSetTextColor     = gdi32.NewProc("SetTextColor")
	pSetBkColor       = gdi32.NewProc("SetBkColor")
	pMessageBeep      = user32.NewProc("MessageBeep")
	pPostMessageW     = user32.NewProc("PostMessageW")
	pMessageBoxW      = user32.NewProc("MessageBoxW")
	pAdjustWindowRect = user32.NewProc("AdjustWindowRectEx")
	pGetClientRect    = user32.NewProc("GetClientRect")
	pInvalidateRect   = user32.NewProc("InvalidateRect")
	pMoveToEx         = gdi32.NewProc("MoveToEx")
	pLineTo           = gdi32.NewProc("LineTo")

	// DPI 相关
	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	pGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	pGetDC                         = user32.NewProc("GetDC")
	pReleaseDC                     = user32.NewProc("ReleaseDC")
	pGetDeviceCaps                 = gdi32.NewProc("GetDeviceCaps")
)

const (
	smCXScreen = 0
	smCYScreen = 1

	dpiAwarenessPerMonitorV2 = ^uintptr(3) // (HANDLE)-4
	logPixelsX               = 88

	// 设计基准：96 DPI（100% 缩放）下的尺寸
	baseFontHeight = 14
)

// dpiScale 是本进程的 DPI 缩放系数（1.0 = 100%）。所有界面尺寸都乘它。
var dpiScale = 1.0
var dpiReady bool

// InitDPI 声明本进程为 Per-Monitor V2 DPI 感知并算出缩放系数。
// 必须在创建任何窗口之前调用；否则 Windows 会把界面位图拉伸 → 糊。
func InitDPI() {
	if dpiReady {
		return
	}
	dpiReady = true
	// 首选 Per-Monitor V2（Win10 1703+），失败退回系统级 DPI 感知
	if r, _, _ := pSetProcessDpiAwarenessContext.Call(dpiAwarenessPerMonitorV2); r == 0 {
		pSetProcessDPIAware.Call()
	}
	dpi := int(getSystemDPI())
	if dpi <= 0 {
		dpi = 96
	}
	dpiScale = float64(dpi) / 96.0
	if dpiScale < 1 {
		dpiScale = 1
	}
}

func getSystemDPI() uintptr {
	if r, _, _ := pGetDpiForSystem.Call(); r > 0 {
		return r
	}
	// 退回老 API：GetDeviceCaps(screenDC, LOGPIXELSX)
	hdc, _, _ := pGetDC.Call(0)
	if hdc == 0 {
		return 96
	}
	defer pReleaseDC.Call(0, hdc)
	r, _, _ := pGetDeviceCaps.Call(hdc, logPixelsX)
	if r == 0 {
		return 96
	}
	return r
}

// S 把设计尺寸（96 DPI 基准）换算成当前 DPI 的实际像素。
func S(v int32) int32 {
	f := float64(v) * dpiScale
	if f < 0 {
		f -= 0.5
	} else {
		f += 0.5
	}
	return int32(f)
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   syscall.Handle
	Icon       syscall.Handle
	Cursor     syscall.Handle
	Background syscall.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     syscall.Handle
}

type msgStruct struct {
	Hwnd    syscall.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

// drawItemStruct 对应 Win32 DRAWITEMSTRUCT（WM_DRAWITEM 的 lParam）。
type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	itemID     uint32
	itemAction uint32
	itemState  uint32
	hwndItem   syscall.Handle
	hDC        syscall.Handle
	rcItem     rect
	itemData   uintptr
}

type rect struct{ Left, Top, Right, Bottom int32 }

func w16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// ---- 对外 API ----

// Handler 是窗口过程回调：返回 true 表示已处理消息。
type Handler func(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) bool

type fontSpec struct {
	px   int32
	bold bool
}

// App 管理一个主窗口与其控件。
type App struct {
	Hwnd    syscall.Handle
	handler Handler
	font    uintptr
	fonts   map[fontSpec]uintptr
	items   map[uintptr]syscall.Handle

	// 自绘与配色状态（均以控件句柄为键）
	ownerBtns  map[syscall.Handle]bool
	primary    map[syscall.Handle]bool
	checkBoxes map[syscall.Handle]bool
	checks     map[syscall.Handle]bool
	panels     map[syscall.Handle]bool
	textColors map[syscall.Handle]uintptr
}

func init() {
	wndProcEntry = syscall.NewCallback(globalWndProc)
}

// globalWndProc 是所有窗口共用的窗口过程，按 HWND 找到对应 App 再分派消息。
func globalWndProc(hwnd syscall.Handle, msg uint32, wp uintptr, lp unsafe.Pointer) uintptr {
	if msg == wmNcDestroy {
		appMu.Lock()
		a := apps[hwnd]
		delete(apps, hwnd)
		appMu.Unlock()
		if a != nil {
			for _, f := range a.fonts {
				pDeleteObject.Call(f)
			}
			a.fonts = nil
			a.font = 0
		}
		r, _, _ := pDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wp, uintptr(lp))
		return r
	}
	appMu.RLock()
	a := apps[hwnd]
	appMu.RUnlock()
	if a != nil {
		if r, handled := a.intercept(msg, wp, lp); handled {
			return r
		}
		if a.handler != nil && a.handler(hwnd, msg, wp, uintptr(lp)) {
			return 0
		}
	}
	r, _, _ := pDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wp, uintptr(lp))
	return r
}

// registerWindowClass 按需注册窗口类并缓存；同一基类名重复创建时复用该类。
// 同名类已存在（ERROR_CLASS_ALREADY_EXISTS=1410）时注册唯一类名，避免撞上外部类。
func registerWindowClass(class string, wc *wndClassEx) (string, error) {
	classMu.Lock()
	defer classMu.Unlock()
	if name, ok := classNames[class]; ok {
		wc.ClassName = w16(name)
		return name, nil
	}
	name := class
	for attempt := 0; attempt < 256; attempt++ {
		wc.ClassName = w16(name)
		r, _, callErr := pRegisterClassExW.Call(uintptr(unsafe.Pointer(wc)))
		if r != 0 {
			classNames[class] = name
			return name, nil
		}
		if callErr == nil || callErr != syscall.Errno(1410) {
			if callErr == nil {
				callErr = syscall.EINVAL
			}
			return "", callErr
		}
		name = class + "#" + strconv.FormatUint(classSeq.Add(1), 10)
	}
	return "", syscall.Errno(1410)
}

// NewApp 创建主窗口（居中显示，微软雅黑字体）。
// class 是首选窗口类名；若已被占用会自动追加唯一后缀，title 是窗口标题；handler 是消息回调（可传 nil）。
// width/height 是客户区设计尺寸（96 DPI），非客户区由系统额外加上。
func NewApp(class, title string, width, height int32, handler Handler) (*App, error) {
	InitDPI()
	initPalette()
	inst, _, _ := pGetModuleHandleW.Call(0)

	a := &App{
		handler:    handler,
		fonts:      map[fontSpec]uintptr{},
		items:      map[uintptr]syscall.Handle{},
		ownerBtns:  map[syscall.Handle]bool{},
		primary:    map[syscall.Handle]bool{},
		checkBoxes: map[syscall.Handle]bool{},
		checks:     map[syscall.Handle]bool{},
		panels:     map[syscall.Handle]bool{},
		textColors: map[syscall.Handle]uintptr{},
	}

	var wc wndClassEx
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.WndProc = wndProcEntry
	wc.Instance = syscall.Handle(inst)
	wc.Background = syscall.Handle(bgBrush)
	// 窗口/任务栏图标：从 exe 自身的图标资源按索引取（不依赖资源 ID），
	// 不设的话 Windows 会给默认的通用图标。
	if exe, err := os.Executable(); err == nil {
		var large, small uintptr
		n, _, _ := pExtractIconExW.Call(
			uintptr(unsafe.Pointer(w16(exe))), 0,
			uintptr(unsafe.Pointer(&large)), uintptr(unsafe.Pointer(&small)), 1)
		if n > 0 {
			wc.Icon = syscall.Handle(large)
			wc.IconSm = syscall.Handle(small)
		}
	}
	className, err := registerWindowClass(class, &wc)
	if err != nil {
		return nil, err
	}

	width, height = S(width), S(height)
	// 传入的宽高按客户区计算，补上标题栏/边框后再居中，避免底部控件被裁切
	cw, ch := width, height
	wr := rect{0, 0, width, height}
	pAdjustWindowRect.Call(uintptr(unsafe.Pointer(&wr)), uintptr(wsOverlappedWindow), 0, 0)
	width, height = wr.Right-wr.Left, wr.Bottom-wr.Top
	if width <= 0 || height <= 0 {
		width, height = cw, ch
	}
	// 按屏幕尺寸居中
	sw, _, _ := pGetSystemMetrics.Call(smCXScreen)
	sh, _, _ := pGetSystemMetrics.Call(smCYScreen)
	x := (int32(sw) - width) / 2
	y := (int32(sh) - height) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}

	h, _, err := pCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(w16(className))),
		uintptr(unsafe.Pointer(w16(title))),
		uintptr(wsOverlappedWindow),
		uintptr(x), uintptr(y), uintptr(width), uintptr(height),
		0, 0, inst, 0)
	if h == 0 {
		return nil, err
	}
	a.Hwnd = syscall.Handle(h)
	appMu.Lock()
	apps[a.Hwnd] = a
	appMu.Unlock()
	a.font = a.fontFor(baseFontHeight, false)
	return a, nil
}

// fontFor 按设计字号（96 DPI 像素）和粗细创建/复用字体。
func (a *App) fontFor(px int32, bold bool) uintptr {
	spec := fontSpec{px: px, bold: bold}
	if f, ok := a.fonts[spec]; ok {
		return f
	}
	weight := uintptr(400)
	if bold {
		weight = 600
	}
	fontH := int32(-(float64(px) * dpiScale))
	f, _, _ := pCreateFontW.Call(
		uintptr(int64(fontH)), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(w16("Microsoft YaHei UI"))))
	if f != 0 {
		a.fonts[spec] = f
	}
	return f
}

// intercept 处理自绘按钮与控件配色消息；返回 (结果, 是否已处理)。
// lp 是 Windows 原样传入的 lParam 指针（WM_DRAWITEM 时为 DRAWITEMSTRUCT*），仅在回调期间读取。
func (a *App) intercept(msg uint32, wp uintptr, lp unsafe.Pointer) (uintptr, bool) {
	switch msg {
	case wmDrawItem:
		dis := (*drawItemStruct)(lp)
		if dis != nil {
			if a.checkBoxes[dis.hwndItem] {
				drawOwnerCheckBox(dis, a.checks[dis.hwndItem])
				return 1, true
			}
			if a.ownerBtns[dis.hwndItem] {
				drawOwnerButton(dis, a.primary[dis.hwndItem])
				return 1, true
			}
		}
	case wmCommand:
		hwndCtl := syscall.Handle(lp)
		if a.checkBoxes[hwndCtl] && uint32(wp>>16) == bnClicked {
			a.checks[hwndCtl] = !a.checks[hwndCtl]
			pInvalidateRect.Call(uintptr(hwndCtl), 0, 1)
			return 0, true
		}
	case wmCtlColorStatic, wmCtlColorEdit:
		return a.ctlColor(syscall.Handle(wp), syscall.Handle(lp)), true
	case wmCtlColorBtn:
		// 分组框/自绘控件背景与窗口一致
		pSetBkColor.Call(wp, colorBg)
		return bgBrush, true
	}
	return 0, false
}

// ctlColor 为标签/按钮/只读编辑框设置背景与文字色，返回背景画刷。
func (a *App) ctlColor(hdc, hwnd syscall.Handle) uintptr {
	bg, br := colorBg, bgBrush
	if a.panels[hwnd] {
		bg, br = colorPanel, panelBrush
	}
	fg := colorText
	if c, ok := a.textColors[hwnd]; ok {
		fg = c
	}
	pSetBkColor.Call(uintptr(hdc), bg)
	pSetTextColor.Call(uintptr(hdc), fg)
	return br
}

// drawOwnerButton 按按钮角色（强调/次要）与状态（正常/按下/禁用）自绘圆角按钮。
func drawOwnerButton(dis *drawItemStruct, primary bool) {
	disabled := dis.itemState&odsDisabled != 0
	pressed := dis.itemState&odsSelected != 0

	var bg, border, fg uintptr
	switch {
	case primary && disabled:
		bg, border, fg = colorAccentDisabled, colorAccentDisabled, colorOnAccent
	case primary && pressed:
		bg, border, fg = colorAccentPressed, colorAccentPressed, colorOnAccent
	case primary:
		bg, border, fg = colorAccent, colorAccent, colorOnAccent
	case disabled:
		bg, border, fg = colorBtnDisabledBg, colorBtnPressedBg, colorTextMuted
	case pressed:
		bg, border, fg = colorBtnPressedBg, colorBorder, colorText
	default:
		bg, border, fg = colorPanel, colorBorder, colorText
	}

	br, _, _ := pCreateSolidBrush.Call(bg)
	pen, _, _ := pCreatePen.Call(psSolid, 1, border)
	oldBr, _, _ := pSelectObject.Call(uintptr(dis.hDC), br)
	oldPen, _, _ := pSelectObject.Call(uintptr(dis.hDC), pen)
	r := dis.rcItem
	// 内缩 1px 让 1px 描边完整落在控件矩形内
	round := uintptr(S(12))
	pRoundRect.Call(uintptr(dis.hDC),
		uintptr(r.Left+1), uintptr(r.Top+1), uintptr(r.Right-1), uintptr(r.Bottom-1), round, round)
	pSelectObject.Call(uintptr(dis.hDC), oldBr)
	pSelectObject.Call(uintptr(dis.hDC), oldPen)
	pDeleteObject.Call(br)
	pDeleteObject.Call(pen)

	rc := dis.rcItem
	if pressed {
		rc.Top++
		rc.Bottom++
	}
	text := windowText(dis.hwndItem)
	pSetBkMode.Call(uintptr(dis.hDC), bkTransparent)
	pSetTextColor.Call(uintptr(dis.hDC), fg)
	pDrawTextW.Call(uintptr(dis.hDC), uintptr(unsafe.Pointer(w16(text))), ^uintptr(0),
		uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingleLine)
}

// drawOwnerCheckBox 自绘复选框：圆角方框 + 对勾，避免无视觉样式时退化成经典灰框。
func drawOwnerCheckBox(dis *drawItemStruct, checked bool) {
	r := dis.rcItem
	hdc := dis.hDC
	disabled := dis.itemState&odsDisabled != 0

	box := S(18)
	left := r.Left + S(2)
	top := r.Top + (r.Bottom-r.Top-box)/2

	border, bg := colorBorder, colorPanel
	if checked {
		bg = colorAccent
		border = colorAccent
		if disabled {
			bg = colorAccentDisabled
			border = colorAccentDisabled
		}
	}
	br, _, _ := pCreateSolidBrush.Call(bg)
	pen, _, _ := pCreatePen.Call(psSolid, 1, border)
	oldBr, _, _ := pSelectObject.Call(uintptr(hdc), br)
	oldPen, _, _ := pSelectObject.Call(uintptr(hdc), pen)
	pRoundRect.Call(uintptr(hdc),
		uintptr(left), uintptr(top), uintptr(left+box), uintptr(top+box),
		uintptr(S(8)), uintptr(S(8)))
	pSelectObject.Call(uintptr(hdc), oldBr)
	pSelectObject.Call(uintptr(hdc), oldPen)
	pDeleteObject.Call(br)
	pDeleteObject.Call(pen)

	if checked {
		checkPen, _, _ := pCreatePen.Call(psSolid, uintptr(maxInt32(2, S(2))), colorOnAccent)
		old, _, _ := pSelectObject.Call(uintptr(hdc), checkPen)
		pMoveToEx.Call(uintptr(hdc), uintptr(left+S(4)), uintptr(top+S(9)), 0)
		pLineTo.Call(uintptr(hdc), uintptr(left+S(8)), uintptr(top+S(13)))
		pLineTo.Call(uintptr(hdc), uintptr(left+S(14)), uintptr(top+S(5)))
		pSelectObject.Call(uintptr(hdc), old)
		pDeleteObject.Call(checkPen)
	}

	textRect := r
	textRect.Left = left + box + S(8)
	fg := colorText
	if disabled {
		fg = colorTextMuted
	}
	pSetBkMode.Call(uintptr(hdc), bkTransparent)
	pSetTextColor.Call(uintptr(hdc), fg)
	text := windowText(dis.hwndItem)
	pDrawTextW.Call(uintptr(hdc), uintptr(unsafe.Pointer(w16(text))), ^uintptr(0),
		uintptr(unsafe.Pointer(&textRect)), dtVCenter|dtSingleLine)
}

func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func windowText(h syscall.Handle) string {
	buf := make([]uint16, 256)
	pGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

// Show 显示主窗口。
func (a *App) Show() { pShowWindow.Call(uintptr(a.Hwnd), swShow) }

// Control 创建一个子控件并返回其句柄。
// id 用于后续 Get()/事件路由；styleExtra 追加控件专属样式。
func (a *App) Control(class string, styleExtra uintptr, x, y, width, height int32, id uintptr) syscall.Handle {
	h, _, _ := pCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(w16(class))),
		0,
		wsChild|wsVisible|wsTabStop|styleExtra,
		uintptr(x), uintptr(y), uintptr(width), uintptr(height),
		uintptr(a.Hwnd), id, uintptr(a.Instance()), 0)
	if h != 0 && a.font != 0 {
		pSendMessageW.Call(h, wmSetFont, a.font, 1)
	}
	if h != 0 {
		a.items[id] = syscall.Handle(h)
		if styleExtra == StyleOwnerButton {
			a.ownerBtns[syscall.Handle(h)] = true
		}
	}
	return syscall.Handle(h)
}

// SetPrimaryButton 把按钮设为强调按钮（主色实心，用于「一键激活」）。
func (a *App) SetPrimaryButton(id uintptr) {
	if h := a.Get(id); h != 0 {
		a.primary[h] = true
	}
}

// CheckBox 创建自绘复选框（先用 BS_OWNERDRAW 创建，再挂到复选框绘制表）。
func (a *App) CheckBox(x, y, width, height int32, id uintptr) syscall.Handle {
	h := a.Control("BUTTON", StyleOwnerButton, x, y, width, height, id)
	if h != 0 {
		delete(a.ownerBtns, h)
		a.checkBoxes[h] = true
	}
	return h
}

// SetFontSize 给指定控件设置字号与加粗（px 为 96 DPI 下的像素字号）。
func (a *App) SetFontSize(id uintptr, px int32, bold bool) {
	h := a.Get(id)
	if h == 0 {
		return
	}
	if f := a.fontFor(px, bold); f != 0 {
		pSendMessageW.Call(uintptr(h), wmSetFont, f, 1)
	}
}

// SetMargins 设置单行输入框左右内边距。
func (a *App) SetMargins(id uintptr, left, right int32) {
	h := a.Get(id)
	if h == 0 {
		return
	}
	lr := uint32(S(left))&0xFFFF | (uint32(S(right))&0xFFFF)<<16
	pSendMessageW.Call(uintptr(h), emSetMargins, ecLeftMargin|ecRightMargin, uintptr(lr))
}

// SetTextPadding 设置多行编辑框内容与边框之间的内边距。
func (a *App) SetTextPadding(id uintptr, left, top, right, bottom int32) {
	h := a.Get(id)
	if h == 0 {
		return
	}
	var rc rect
	pGetClientRect.Call(uintptr(h), uintptr(unsafe.Pointer(&rc)))
	rc.Left += S(left)
	rc.Top += S(top)
	rc.Right -= S(right)
	rc.Bottom -= S(bottom)
	pSendMessageW.Call(uintptr(h), emSetRect, 0, uintptr(unsafe.Pointer(&rc)))
}

// SetPanel 把控件设为白底面板（日志区/教程正文）。
func (a *App) SetPanel(id uintptr) {
	if h := a.Get(id); h != 0 {
		a.panels[h] = true
	}
}

// SetMutedText 把标签文字设为次要灰色（底部提示等）。
func (a *App) SetMutedText(id uintptr) {
	if h := a.Get(id); h != 0 {
		a.textColors[h] = colorTextMuted
	}
}

// Instance 返回模块句柄。
func (a *App) Instance() syscall.Handle {
	h, _, _ := pGetModuleHandleW.Call(0)
	return syscall.Handle(h)
}

// Get 按 id 取控件句柄。
func (a *App) Get(id uintptr) syscall.Handle {
	if h, ok := a.items[id]; ok {
		return h
	}
	h, _, _ := pGetDlgItem.Call(uintptr(a.Hwnd), id)
	if h != 0 {
		a.items[id] = syscall.Handle(h)
	}
	return syscall.Handle(h)
}

// SetText 设置控件文本（用 SetWindowTextW，不走自消息，避免重入）。
func (a *App) SetText(id uintptr, text string) {
	if h := a.Get(id); h != 0 {
		pSetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(w16(text))))
	}
}

// Checked 读取复选框状态（自绘复选框读本地状态，原生复选框读 BM_GETCHECK）。
func (a *App) Checked(id uintptr) bool {
	h := a.Get(id)
	if h == 0 {
		return false
	}
	if _, ok := a.checkBoxes[h]; ok {
		return a.checks[h]
	}
	r, _, _ := pSendMessageW.Call(uintptr(h), bmGetCheck, 0, 0)
	return r == 1
}

// Text 读取控件文本（用 GetWindowTextW，不向自身发消息 —— SendMessage 到自己的
// 窗口会触发 Go 回调重入，实测会卡死 UI 线程）。
func (a *App) Text(id uintptr) string {
	h := a.Get(id)
	if h == 0 {
		return ""
	}
	return windowText(h)
}

// AppendText 向多行编辑框末尾追加一行。
func (a *App) AppendText(id uintptr, line string) {
	h := a.Get(id)
	if h == 0 {
		return
	}
	pSendMessageW.Call(uintptr(h), emSetSel, ^uintptr(0), ^uintptr(0))
	pSendMessageW.Call(uintptr(h), emReplSel, 0, uintptr(unsafe.Pointer(w16(line+"\r\n"))))
}

// Enable 启用/禁用控件。
func (a *App) Enable(id uintptr, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	if h := a.Get(id); h != 0 {
		pEnableWindow.Call(uintptr(h), v)
	}
}

// SetButtonsEnabled 批量启用/禁用。
func (a *App) SetButtonsEnabled(ids []uintptr, on bool) {
	for _, id := range ids {
		a.Enable(id, on)
	}
}

// Beep 提示音（0=OK，-1=错误）。
func Beep(kind uint32) { pMessageBeep.Call(uintptr(int32(kind))) }

// PostMessage 投递消息（异步，立即返回）。跨线程通知一律用它，避免死锁。
func PostMessage(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) {
	pPostMessageW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
}

// PostQuit 结束消息循环。
func PostQuit() { pPostQuitMessage.Call(0) }

// ---- 单实例锁（PID 锁）----

var singleMutex syscall.Handle

// AcquireSingleInstance 用命名互斥体做单实例锁：返回 false 表示已有实例在跑。
// 句柄故意不释放，进程退出时由系统回收。
func AcquireSingleInstance(name string) bool {
	h, _, err := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(w16(name))))
	if h == 0 {
		return true // 创建失败就不拦，放行
	}
	if errno, ok := err.(syscall.Errno); ok && errno == 183 { // ERROR_ALREADY_EXISTS
		return false
	}
	singleMutex = syscall.Handle(h)
	return true
}

// FocusWindow 把已存在的同类名窗口恢复并激活到前台。
func FocusWindow(class string) bool {
	h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(w16(class))), 0)
	if h == 0 {
		return false
	}
	pShowWindow.Call(h, swRestore)
	pSetForegroundNW.Call(h)
	return true
}

// ---- 文件夹选择框 ----

var (
	shell32               = syscall.NewLazyDLL("shell32.dll")
	ole32                 = syscall.NewLazyDLL("ole32.dll")
	pSHBrowseForFolderW   = shell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromIDListW = shell32.NewProc("SHGetPathFromIDListW")
	pCoTaskMemFree        = ole32.NewProc("CoTaskMemFree")
)

type browseInfoW struct {
	HwndOwner      syscall.Handle
	PidlRoot       uintptr
	PszDisplayName *uint16
	LpszTitle      *uint16
	UlFlags        uint32
	Lpfn           uintptr
	LParam         uintptr
	IImage         int32
}

// PickFolder 弹出系统「选择文件夹」对话框；用户取消时 ok=false。
func PickFolder(owner syscall.Handle, title string) (string, bool) {
	const (
		bifReturnOnlyFSDirs = 0x0001
		bifNewDialogStyle   = 0x0040
		bifEditBox          = 0x0010
	)
	display := make([]uint16, 260)
	var bi browseInfoW
	bi.HwndOwner = owner
	bi.PszDisplayName = &display[0]
	bi.LpszTitle = w16(title)
	bi.UlFlags = bifReturnOnlyFSDirs | bifNewDialogStyle | bifEditBox

	pidl, _, _ := pSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return "", false
	}
	defer pCoTaskMemFree.Call(pidl)

	buf := make([]uint16, 1024)
	r, _, _ := pSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&buf[0])))
	if r == 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

// ---- 跨线程字符串传递（PostMessage 用）----

var (
	strMu    sync.Mutex
	strSeq   uintptr
	strStore = map[uintptr]string{}
)

// PutString 登记一个字符串，返回 ID；配合 TakeString 在 UI 线程取出。
func PutString(s string) uintptr {
	strMu.Lock()
	defer strMu.Unlock()
	strSeq++
	id := strSeq
	strStore[id] = s
	return id
}

// TakeString 取出并删除 PutString 登记的字符串。
func TakeString(id uintptr) string {
	strMu.Lock()
	defer strMu.Unlock()
	s := strStore[id]
	delete(strStore, id)
	return s
}

// MessageBox 弹提示框（0=信息，0x30=警告，0x10=错误）。
func MessageBox(title, text string, icon uintptr) {
	pMessageBoxW.Call(0,
		uintptr(unsafe.Pointer(w16(text))),
		uintptr(unsafe.Pointer(w16(title))),
		icon)
}

// Run 进入消息循环（阻塞到窗口关闭）。
func (a *App) Run() {
	var m msgStruct
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// ---- 样式常量（导出给业务层拼控件）----

const (
	// 按钮（BUTTON + BS_OWNERDRAW）：统一走本包自绘
	StyleOwnerButton = 0x000B

	// 分组框（BUTTON + BS_GROUPBOX）
	StyleGroupBox = 0x0007 | wsGroup

	// Label（STATIC）
	StyleLabel = 0

	// 单行路径输入框（EDIT）
	StyleInput = wsBorder | esAutoHScroll

	// 多行只读日志（EDIT）
	StyleLogEdit = wsVScroll | esMulti | esAutoV | esReadOnly | esWantRet | wsBorder

	// 下拉框（COMBOBOX）
	StyleCombo = wsVScroll | cbsDropdown | cbsAutoH
)

const wsGroup = 0x00020000
