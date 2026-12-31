// Package main 提供 RotateVideoTools 的 Windows 图形界面。
// 界面直接用 Win32 API 实现,不依赖第三方 GUI 库,只调用 core.RotateVideos 完成实际工作。
// 视觉风格全部使用系统自带能力:comctl32 v6 视觉样式(见 app.manifest)、
// DWM 圆角窗口、浅色标题栏;文字与卡片由 GDI 在实底渐变上绘制,保证高分屏下依然清晰。
package main

import (
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"RotateVideoTools/core"
)

const (
	windowTitle    = "视频旋转工具"
	appSubtitle    = "批量把文件夹里的视频旋转 90°,优先使用显卡硬件编码"
	btnBrowse      = "浏览"
	btnStart       = "开始执行"
	btnRunning     = "处理中..."
	btnStop        = "终止"
	btnStopping    = "正在终止..."
	statusStopping = "已收到终止请求,等待当前视频处理并替换完成..."
	statusStopped  = "已终止,剩余视频未处理"
	labelPath      = "视频文件夹"
	labelRight     = "顺时针旋转 90°"
	hintRight      = "画面顶部会转到右侧"
	labelLeft      = "逆时针旋转 90°"
	hintLeft       = "画面顶部会转到左侧"
	labelLog       = "运行日志"
	statusIdle     = "等待开始,请选择文件夹后点击“开始执行”"
	statusDone     = "执行完毕"
	logMaxLines    = 500
	cardRadius     = 10
	buttonRadius   = 8
)

// 界面配色,COLORREF 为 0x00BBGGRR
const (
	clrTextPrimary    = 0x00202020
	clrTextSecondary  = 0x006B6B6B
	clrOnAccent       = 0x00FFFFFF
	clrAccent         = 0x005FAC23 // #23AC5F 绿色主按钮
	clrAccentHover    = 0x0070BE2F // #2FBE70
	clrAccentPressed  = 0x004B8917 // #17894B
	clrAccentDisabled = 0x00BCBCBC
	clrCard           = 0x00FFFFFF
	clrCardBorder     = 0x00E6E6E6
	clrSurfaceTop     = 0x00FFFDFC // 没有毛玻璃时的背景渐变:上浅下深的冷白
	clrSurfaceBottom  = 0x00F7F1ED
	clrSecondaryHover = 0x00F8F8F8
	clrSecondaryDown  = 0x00EDEDED
	clrWhite          = 0x00FFFFFF
)

// 窗口样式
const (
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsMaximizeBox  = 0x00010000
	wsThickFrame   = 0x00040000
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	wsTabStop      = 0x00010000
	wsClipChildren = 0x02000000
	wsExClientEdge = 0x00000200
)

// 控件样式
const (
	esAutoHScroll     = 0x0080
	esMultiline       = 0x0004
	esAutoVScroll     = 0x0040
	esReadOnly        = 0x0800
	bsAutoRadioButton = 0x00000009
	bsOwnerDraw       = 0x0000000B
	wsVScroll         = 0x00200000
)

// 窗口类样式
const (
	csHRedraw = 0x0002
	csVRedraw = 0x0001
)

// 消息与通知码
const (
	wmSetFont        = 0x0030
	wmSize           = 0x0005
	wmDestroy        = 0x0002
	wmPaint          = 0x000F
	wmGetMinMaxInfo  = 0x0024
	wmDpiChanged     = 0x02E0
	wmEraseBkgnd     = 0x0014
	wmDrawItem       = 0x002B
	wmMouseMove      = 0x0200
	wmMouseLeave     = 0x02A3
	wmPrintClient    = 0x0318
	wmCommand        = 0x0111
	wmVScroll        = 0x0115
	sizeMinimized    = 0x0001
	wmCtlColorBtn    = 0x0135
	wmCtlColorStatic = 0x0138
	sbBottom         = 7
	wmApp            = 0x8000
	wmRunDone        = wmApp + 1 // 旋转任务结束
	wmLogLine        = wmApp + 2 // 有一条日志需要显示到状态栏
	bmGetCheck       = 0x00F0
	bmSetCheck       = 0x00F1
	bstChecked       = 1
	bstUnchecked     = 0
	bnClicked        = 0
	odsSelected      = 0x0001
	odsDisabled      = 0x0004
)

// 其它 Win32 常量
const (
	cwUseDefault        = 0x80000000
	swpNoZOrder         = 0x0004
	swpNoActivate       = 0x0010
	spiGetWorkArea      = 0x0030
	logPixelsX          = 88
	baseDpi             = 96
	swShow              = 5
	swHide              = 0
	idcArrow            = 32512
	idiApplication      = 32512
	imageIcon           = 1
	lrDefaultColor      = 0
	smCxIcon            = 11
	smCyIcon            = 12
	smCxSmIcon          = 49
	smCySmIcon          = 50
	fwNormal            = 400
	fwSemiBold          = 600
	defaultCharset      = 1
	clearTypeQuality    = 5
	psSolid             = 0
	mbIconWarning       = 0x00000030
	bifReturnOnlyFSDirs = 0x00000001
	bifNewDialogStyle   = 0x00000040

	bkTransparent        = 1
	nullBrush            = 5
	gwlpWndProc          = ^uintptr(3) // GWLP_WNDPROC = -4
	tmeLeave             = 0x00000002
	dtLeft               = 0x0000
	dtCenter             = 0x0001
	dtVCenter            = 0x0004
	dtSingleLine         = 0x0020
	dtNoPrefix           = 0x0800
	gradientFillVertical = 1
	dwmwaDarkMode        = 20 // DWMWA_USE_IMMERSIVE_DARK_MODE
	dwmwaCorner          = 33 // DWMWA_WINDOW_CORNER_PREFERENCE
	dwmcpRound           = 2
	win11Build           = 22000
)

// 界面基准尺寸(96 DPI 下的逻辑像素),实际布局按屏幕 DPI 缩放后计算
const (
	clientWidth  = 640
	clientHeight = 536
)

// 控件 ID
const (
	idPathEdit     = 1001
	idBrowseButton = 1002
	idRightRadio   = 1003
	idLeftRadio    = 1004
	idStartButton  = 1005
	idLogWindow    = 1006
	idStopButton   = 1007
)

// 外部依赖的下载地址与说明,显示在自检弹窗里
const (
	ffmpegDownloadPage    = "https://www.gyan.dev/ffmpeg/builds/"
	ffmpegDownloadHint    = "下载 release essentials 的 zip 包,解压后取 bin 文件夹里的 ffmpeg.exe"
	mediaInfoDownloadPage = "https://mediaarea.net/zh-CN/MediaInfo/Download/Windows"
	mediaInfoDownloadHint = "下载 CLI 版本(不是 GUI 版),解压后取 mediainfo.exe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	msimg32  = syscall.NewLazyDLL("msimg32.dll")

	procRegisterClassEx     = user32.NewProc("RegisterClassExW")
	procCreateWindowEx      = user32.NewProc("CreateWindowExW")
	procDefWindowProc       = user32.NewProc("DefWindowProcW")
	procCallWindowProc      = user32.NewProc("CallWindowProcW")
	procGetMessage          = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessage     = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessage         = user32.NewProc("PostMessageW")
	procSendMessage         = user32.NewProc("SendMessageW")
	procSetWindowText       = user32.NewProc("SetWindowTextW")
	procGetWindowText       = user32.NewProc("GetWindowTextW")
	procGetWindowTextLength = user32.NewProc("GetWindowTextLengthW")
	procSetWindowLongPtr    = user32.NewProc("SetWindowLongPtrW")
	procEnableWindow        = user32.NewProc("EnableWindow")
	procShowWindow          = user32.NewProc("ShowWindow")
	procUpdateWindow        = user32.NewProc("UpdateWindow")
	procInvalidateRect      = user32.NewProc("InvalidateRect")
	procMessageBox          = user32.NewProc("MessageBoxW")
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procLoadCursor          = user32.NewProc("LoadCursorW")
	procLoadIcon            = user32.NewProc("LoadIconW")
	procLoadImage           = user32.NewProc("LoadImageW")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procAdjustWindowRect    = user32.NewProc("AdjustWindowRect")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	procGetDpiForSystem     = user32.NewProc("GetDpiForSystem")
	procSystemParameters    = user32.NewProc("SystemParametersInfoW")
	procSetFocus            = user32.NewProc("SetFocus")
	procIsDialogMessage     = user32.NewProc("IsDialogMessageW")
	procTrackMouseEvent     = user32.NewProc("TrackMouseEvent")
	procDrawText            = user32.NewProc("DrawTextW")
	procFillRect            = user32.NewProc("FillRect")

	procCreateFont       = gdi32.NewProc("CreateFontW")
	procCreatePen        = gdi32.NewProc("CreatePen")
	procGetDeviceCaps    = gdi32.NewProc("GetDeviceCaps")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procGetStockObject   = gdi32.NewProc("GetStockObject")
	procRoundRect        = gdi32.NewProc("RoundRect")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procSetTextColor     = gdi32.NewProc("SetTextColor")

	procSHBrowseForFolder   = shell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDList = shell32.NewProc("SHGetPathFromIDListW")
	procCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
	procCoInitialize        = ole32.NewProc("CoInitialize")

	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	procAllocConsole     = kernel32.NewProc("AllocConsole")
	procGetConsoleWindow = kernel32.NewProc("GetConsoleWindow")
	procRtlGetVersion    = ntdll.NewProc("RtlGetVersion")

	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")

	procGradientFill = msimg32.NewProc("GradientFill")

	// 按钮子类化回调必须一直存活,否则会被垃圾回收
	buttonProc = syscall.NewCallback(subclassButtonProc)
)

// 窗口与控件句柄
var (
	instanceHandle uintptr
	fontTitle      uintptr
	fontBody       uintptr
	fontSmall      uintptr
	fontButton     uintptr
	whiteBrush     uintptr
	mainHwnd       uintptr
	editHwnd       uintptr
	browseHwnd     uintptr
	rightHwnd      uintptr
	leftHwnd       uintptr
	startHwnd      uintptr
	stopHwnd       uintptr
	logHwnd        uintptr
	running        bool
	stopRequested  atomic.Bool
)

// 当前缩放比例:uiDpi 为窗口所在显示器的 DPI,uiScale 为相对 96 DPI 的倍数
var (
	uiDpi      uint32  = baseDpi
	uiScale    float64 = 1
	minWindowW int32
	minWindowH int32
)

// lay 保存当前客户区尺寸下各控件与文字的位置,WM_SIZE、WM_DPICHANGED 时重新计算
var lay uiLayout

// 自绘按钮的悬停状态与原始窗口过程
var (
	buttonHover    = map[uintptr]bool{}
	buttonOrigProc = map[uintptr]uintptr{}
)

// 滚动日志窗口保存的内容
var (
	logMu    sync.Mutex
	logLines []string
)

type winRect struct {
	left, top, right, bottom int32
}

type point struct {
	x, y int32
}

// minMaxInfo 对应 MINMAXINFO,用于限制窗口最小尺寸
type minMaxInfo struct {
	ptReserved     point
	ptMaxSize      point
	ptMaxPosition  point
	ptMinTrackSize point
	ptMaxTrackSize point
}

// uiLayout 保存一个客户区尺寸下所有控件与文字的位置
type uiLayout struct {
	client    winRect
	title     winRect
	subtitle  winRect
	pathLabel winRect
	edit      winRect
	browse    winRect
	cards     [2]winRect
	radios    [2]winRect
	hints     [2]winRect
	start     winRect
	stop      winRect
	logLabel  winRect
	log       winRect
}

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     winRect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type browseInfo struct {
	hwndOwner      uintptr
	pidlRoot       uintptr
	pszDisplayName *uint16
	lpszTitle      *uint16
	ulFlags        uint32
	lpfn           uintptr
	lParam         uintptr
	iImage         int32
}

type drawItemStruct struct {
	ctlType    uint32
	ctlID      uint32
	itemID     uint32
	itemAction uint32
	itemState  uint32
	_          uint32 // 64 位下的对齐填充
	hwndItem   uintptr
	hdc        uintptr
	rcItem     winRect
	itemData   uintptr
}

type triVertex struct {
	x, y                    int32
	red, green, blue, alpha uint16
}

type gradientRect struct {
	upperLeft, lowerRight uint32
}

type trackMouseEvent struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

type osVersionInfo struct {
	size         uint32
	majorVersion uint32
	minorVersion uint32
	buildNumber  uint32
	platformID   uint32
	csdVersion   [128]uint16
}

// statusWriter 把 core 包产生的日志同步到最后一行日志上,由窗口线程刷新到状态栏
type statusWriter struct{}

// Write 把 core 包输出的每行日志收进内存,由窗口线程刷新到日志窗口
func (statusWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(string(p), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		logMu.Lock()
		logLines = append(logLines, line)
		if len(logLines) > logMaxLines {
			logLines = logLines[len(logLines)-logMaxLines:]
		}
		logMu.Unlock()
		if mainHwnd != 0 {
			procPostMessage.Call(mainHwnd, wmLogLine, 0, 0)
		}
	}
	return len(p), nil
}

func main() {
	// 窗口必须在同一个 OS 线程上创建并泵消息:
	// Go 的 goroutine 会在 OS 线程间迁移,一旦消息循环被调度到别的线程,
	// GetMessage 就会等在新线程的空消息队列上,窗口表现为“未响应”。
	runtime.LockOSThread()

	log.SetFlags(0)
	// Windows GUI 程序可能没有有效的 stderr 句柄。日志只交给界面 writer,
	// 不能同时写 os.Stderr,否则 exec.Cmd 会把输出复制错误当成命令执行失败。
	log.SetOutput(statusWriter{})
	hideOwnConsole()

	// 启动自检:缺 ffmpeg 直接弹窗说明并退出,不带着一个必然失败的程序进界面
	if !checkDependencies() {
		os.Exit(1)
	}

	procCoInitialize.Call(0)

	hInstance, _, _ := procGetModuleHandle.Call(0)
	instanceHandle = hInstance
	className, _ := syscall.UTF16PtrFromString("RotateVideoToolsWindow")
	cursor, _, _ := procLoadCursor.Call(0, idcArrow)
	icon := loadAppIcon(smCxIcon)
	iconSm := loadAppIcon(smCxSmIcon)
	// 先按系统 DPI 定出缩放比例和窗口大小,窗口创建后再用所在显示器的 DPI 校正一次
	setDpi(systemDpi())
	whiteBrush, _, _ = procCreateSolidBrush.Call(clrWhite)

	wc := wndClassEx{
		style:       csHRedraw | csVRedraw,
		lpfnWndProc: syscall.NewCallback(wndProc),
		hInstance:   hInstance,
		hIcon:       icon,
		hCursor:     cursor,
		// 背景由窗口自己绘制,不使用系统画刷,避免毛玻璃区域被刷成实色
		lpszClassName: className,
		hIconSm:       iconSm,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if ret, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); ret == 0 {
		log.Fatalf("注册窗口类失败:%v\n", err)
	}

	style := windowStyle()
	windowRect := winRect{0, 0, sc(clientWidth), sc(clientHeight)}
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&windowRect)), style, 0)
	// 高缩放下按基准尺寸算出的窗口可能超出屏幕,收紧到工作区内
	winW := windowRect.right - windowRect.left
	winH := windowRect.bottom - windowRect.top
	work := workArea()
	if work.right-work.left < winW {
		winW = work.right - work.left
	}
	if work.bottom-work.top < winH {
		winH = work.bottom - work.top
	}

	title, _ := syscall.UTF16PtrFromString(windowTitle)
	mainHwnd, _, _ = procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		style|wsClipChildren,
		cwUseDefault, cwUseDefault,
		uintptr(winW), uintptr(winH),
		0, 0, hInstance, 0,
	)
	if mainHwnd == 0 {
		log.Fatalf("创建主窗口失败\n")
	}

	applyModernEffects(mainHwnd)
	if d := windowDpi(mainHwnd); d != uiDpi {
		setDpi(d)
	}
	createControls()
	applyLayout()
	procShowWindow.Call(mainHwnd, swShow)
	procUpdateWindow.Call(mainHwnd)
	procSetFocus.Call(editHwnd)

	var msg msgStruct
	for {
		ret, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		// 交给对话框管理器处理 Tab 切换、空格按下按钮等按键
		if handled, _, _ := procIsDialogMessage.Call(mainHwnd, uintptr(unsafe.Pointer(&msg))); handled != 0 {
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// checkDependencies 在窗口出现之前确认外部工具是否可用。
// 缺 ffmpeg 属于致命问题:弹窗给出安装说明后退出,不让用户进到一个必然失败的界面;
// 缺 mediainfo 只是没有进度条,提示一次后继续运行。
func checkDependencies() bool {
	core.PrependExeDir()
	problems := core.CheckDependencies()
	var missing []core.DepProblem
	for _, p := range problems {
		if p.NeedIt {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		// 有致命问题时把缺的次要工具也一起列出,让用户一次装齐,不必来回两趟
		showDependencyHelp(problems)
		return false
	}
	if len(problems) > 0 {
		showOptionalNote()
	}
	return true
}

// showDependencyHelp 弹出缺少组件时的说明:缺什么、去哪下载、放在哪个文件夹、环境变量怎么配。
// 每行都手工断过,避免消息框自动折行把句子和路径拆得七零八落。
func showDependencyHelp(problems []core.DepProblem) {
	var b strings.Builder
	b.WriteString("本程序需要下面的外部工具,但这台电脑上还不能用:\r\n\r\n")
	for _, p := range problems {
		line := "    " + p.Tool + ": " + p.Problem + "\r\n"
		b.WriteString(line)
	}

	b.WriteString("\r\n一、下载(都是免费软件)\r\n")
	for _, p := range problems {
		switch p.Tool {
		case core.ToolFFmpeg:
			block := "    ffmpeg\r\n    " + ffmpegDownloadPage + "\r\n    " + ffmpegDownloadHint + "\r\n\r\n"
			b.WriteString(block)
		case core.ToolMediaInfo:
			block := "    mediainfo\r\n    " + mediaInfoDownloadPage + "\r\n    " + mediaInfoDownloadHint + "\r\n\r\n"
			b.WriteString(block)
		}
	}

	b.WriteString("二、放到哪里(两种方式选一种)\r\n\r\n")
	b.WriteString("方式一:不用改环境变量(推荐)\r\n")
	b.WriteString("    把 ")
	b.WriteString(toolFiles(problems))
	b.WriteString(" 直接放进\r\n")
	b.WriteString("    本程序所在的文件夹:\r\n")
	b.WriteString("    ")
	b.WriteString(appDir())
	b.WriteString("\r\n")
	b.WriteString("    放好后重新双击本程序即可。\r\n\r\n")
	b.WriteString("方式二:装进系统,以后所有程序都能用\r\n")
	b.WriteString("    1. 把解压出来的文件夹挪到固定位置,\r\n")
	b.WriteString("       例如 C:\\Tools\\ffmpeg\r\n")
	b.WriteString("    2. 按 Win+R 打开\"运行\",输入 sysdm.cpl 回车\r\n")
	b.WriteString("    3. 依次点\"高级\" → \"环境变量\"\r\n")
	b.WriteString("    4. 在下面的\"系统变量\"里找到 Path,双击打开\r\n")
	b.WriteString("    5. 点\"新建\",粘贴 exe 所在的目录,\r\n")
	b.WriteString("       例如 C:\\Tools\\ffmpeg\\bin\r\n")
	b.WriteString("    6. 一路点\"确定\",再重新打开本程序\r\n")
	b.WriteString("       (已经开着的窗口不会生效)")

	showWarning(b.String())
}

// showOptionalNote 提示缺少 mediainfo:只是没有进度条,不影响旋转结果
func showOptionalNote() {
	showWarning("没有找到 mediainfo.exe,进度条不会显示。\r\n" +
		"视频仍然可以正常旋转,结果不受影响。\r\n\r\n" +
		"想补上的话:\r\n" +
		"1. 打开 " + mediaInfoDownloadPage + "\r\n" +
		"2. " + mediaInfoDownloadHint + "\r\n" +
		"3. 把 mediainfo.exe 放进本程序所在的文件夹:\r\n" +
		"   " + appDir())
}

// appDir 返回本程序所在目录,弹窗里用它告诉用户 exe 应该放在哪
func appDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "(本程序所在文件夹)"
	}
	return filepath.Dir(exe)
}

// toolFiles 把缺失的工具拼成 "ffmpeg.exe 和 mediainfo.exe" 这样的说明
func toolFiles(problems []core.DepProblem) string {
	names := make([]string, 0, len(problems))
	for _, p := range problems {
		names = append(names, p.Tool+".exe")
	}
	return strings.Join(names, " 和 ")
}

// hideOwnConsole 给进程分配一个隐藏的控制台窗口。
// 子进程(ffmpeg 等控制台程序)会复用这个控制台,
// 从而不再各自弹出一个空白的黑色终端窗口。
func hideOwnConsole() {
	if hwnd, _, _ := procGetConsoleWindow.Call(); hwnd != 0 {
		procShowWindow.Call(hwnd, swHide)
		return
	}
	procAllocConsole.Call()
	if hwnd, _, _ := procGetConsoleWindow.Call(); hwnd != 0 {
		procShowWindow.Call(hwnd, swHide)
	}
}

// loadAppIcon 从内嵌资源里按指定尺寸加载应用图标,取不到时退回系统默认图标
func loadAppIcon(sizeMetric uintptr) uintptr {
	size, _, _ := procGetSystemMetrics.Call(sizeMetric)
	// 图标组的资源 ID 由 rsrc 分配(与清单共存时从 2 开始),这里依次尝试几个 ID,
	// 避免改动资源内容后编号变化导致图标静默丢失
	for id := uintptr(1); id <= 4; id++ {
		if icon, _, _ := procLoadImage.Call(instanceHandle, id, imageIcon, size, size, lrDefaultColor); icon != 0 {
			return icon
		}
	}
	icon, _, _ := procLoadIcon.Call(0, idiApplication)
	return icon
}

// createFont 创建界面使用的字体,size 为负值表示字符高度(96 DPI 下的逻辑值,内部按 DPI 放大)
func createFont(size int32, weight int32) uintptr {
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	font, _, _ := procCreateFont.Call(
		uintptr(sc(size)), 0, 0, 0,
		uintptr(weight), 0, 0, 0,
		defaultCharset, 0, 0, clearTypeQuality, 0,
		uintptr(unsafe.Pointer(face)),
	)
	return font
}

// sc 把 96 DPI 下的逻辑像素换算成当前 DPI 下的物理像素
func sc(v int32) int32 {
	return int32(math.Round(float64(v) * uiScale))
}

// windowStyle 主窗口的样式:可调整大小、可最大化,但不出现在任务栏之外的行为差异
func windowStyle() uintptr {
	return wsCaption | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame
}

// systemDpi 返回系统 DPI;Win10 1607 之前没有 GetDpiForSystem,改用屏幕 DC 的 LOGPIXELSX
func systemDpi() uint32 {
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d != 0 {
			return uint32(d)
		}
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return baseDpi
	}
	defer procReleaseDC.Call(0, hdc)
	d, _, _ := procGetDeviceCaps.Call(hdc, logPixelsX)
	if d == 0 {
		return baseDpi
	}
	return uint32(d)
}

// windowDpi 返回窗口当前所在显示器的 DPI
func windowDpi(hwnd uintptr) uint32 {
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(hwnd); d != 0 {
			return uint32(d)
		}
	}
	return systemDpi()
}

// setDpi 应用新的缩放比例,并重建字体、更新最小窗口尺寸
func setDpi(d uint32) {
	if d == 0 {
		d = baseDpi
	}
	uiDpi = d
	uiScale = float64(d) / baseDpi
	rebuildFonts()
	updateMinSize()
}

// rebuildFonts 按当前 DPI 重新创建字体,并套用到已经存在的控件上
func rebuildFonts() {
	for _, old := range []uintptr{fontTitle, fontBody, fontSmall, fontButton} {
		if old != 0 {
			procDeleteObject.Call(old)
		}
	}
	fontTitle = createFont(-28, fwSemiBold)
	fontBody = createFont(-16, fwNormal)
	fontSmall = createFont(-14, fwNormal)
	fontButton = createFont(-16, fwSemiBold)

	for _, hwnd := range []uintptr{editHwnd, rightHwnd, leftHwnd, logHwnd} {
		if hwnd != 0 {
			procSendMessage.Call(hwnd, wmSetFont, fontBody, 1)
		}
	}
	for _, hwnd := range []uintptr{browseHwnd, startHwnd, stopHwnd} {
		if hwnd != 0 {
			procSendMessage.Call(hwnd, wmSetFont, fontButton, 1)
		}
	}
}

// updateMinSize 计算窗口最小尺寸,保证高缩放下布局不会被压扁
func updateMinSize() {
	r := winRect{0, 0, sc(clientWidth), sc(clientHeight)}
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&r)), windowStyle(), 0)
	minWindowW = r.right - r.left
	minWindowH = r.bottom - r.top
}

// workArea 返回主显示器工作区(不含任务栏),用于限制初始窗口尺寸
func workArea() winRect {
	var r winRect
	if ret, _, _ := procSystemParameters.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0); ret == 0 {
		return winRect{0, 0, sc(clientWidth), sc(clientHeight)}
	}
	return r
}

// computeLayout 按客户区大小算出所有控件的位置,尺寸全部经过 DPI 缩放
func computeLayout(cx, cy int32) uiLayout {
	pad := sc(28)
	gap := sc(12)
	var l uiLayout
	l.client = winRect{0, 0, cx, cy}
	l.title = winRect{pad, sc(8), cx - pad, sc(48)}
	l.subtitle = winRect{pad, sc(48), cx - pad, sc(68)}
	l.pathLabel = winRect{pad, sc(90), cx - pad, sc(110)}

	right := cx - pad
	l.browse = winRect{right - sc(120), sc(116), right, sc(150)}
	l.edit = winRect{pad, sc(116), l.browse.left - gap, sc(150)}

	cardGap := sc(16)
	cardWidth := (cx - pad*2 - cardGap) / 2
	l.cards[0] = winRect{pad, sc(172), pad + cardWidth, sc(268)}
	l.cards[1] = winRect{l.cards[0].right + cardGap, sc(172), l.cards[0].right + cardGap + cardWidth, sc(268)}
	for i, card := range l.cards {
		l.radios[i] = winRect{card.left + sc(20), sc(190), card.right - sc(20), sc(216)}
		l.hints[i] = winRect{card.left + sc(20), sc(220), card.right - sc(20), sc(240)}
	}

	startWidth := sc(220)
	stopWidth := sc(120)
	buttonGap := sc(12)
	buttonsWidth := startWidth + buttonGap + stopWidth
	buttonsLeft := (cx - buttonsWidth) / 2
	l.start = winRect{buttonsLeft, sc(292), buttonsLeft + startWidth, sc(340)}
	l.stop = winRect{l.start.right + buttonGap, sc(292), l.start.right + buttonGap + stopWidth, sc(340)}
	l.logLabel = winRect{pad, sc(358), cx - pad, sc(378)}
	// 日志框占据剩余高度,窗口最大化时自然变高
	l.log = winRect{pad, sc(382), cx - pad, cy - pad}
	if l.log.bottom-l.log.top < sc(60) {
		l.log.bottom = l.log.top + sc(60)
	}
	return l
}

// applyLayout 读取当前客户区大小,重新计算布局并摆放控件
func applyLayout() {
	if mainHwnd == 0 {
		return
	}
	var rc winRect
	procGetClientRect.Call(mainHwnd, uintptr(unsafe.Pointer(&rc)))
	if rc.right <= 0 || rc.bottom <= 0 {
		return
	}
	lay = computeLayout(rc.right, rc.bottom)

	moveControl(editHwnd, lay.edit)
	moveControl(browseHwnd, lay.browse)
	moveControl(rightHwnd, lay.radios[0])
	moveControl(leftHwnd, lay.radios[1])
	moveControl(startHwnd, lay.start)
	moveControl(stopHwnd, lay.stop)
	moveControl(logHwnd, lay.log)
	procInvalidateRect.Call(mainHwnd, 0, 1)
}

// moveControl 把控件移动到布局矩形上
func moveControl(hwnd uintptr, r winRect) {
	if hwnd == 0 {
		return
	}
	procSetWindowPos.Call(hwnd, 0,
		uintptr(r.left), uintptr(r.top),
		uintptr(r.right-r.left), uintptr(r.bottom-r.top),
		swpNoZOrder|swpNoActivate,
	)
}

// windowsBuild 返回系统内部版本号,用于判断可用的 DWM 特性
func windowsBuild() uint32 {
	info := osVersionInfo{size: uint32(unsafe.Sizeof(osVersionInfo{}))}
	if ret, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&info))); ret == 0 {
		return info.buildNumber
	}
	return 0
}

// applyModernEffects 打开系统原生的现代视觉效果:Win11 启用圆角窗口,界面固定浅色标题栏。
// 工作区始终用自绘的浅色渐变实底填充:一旦让 DWM 把工作区做成透明材质
// (DwmExtendFrameIntoClientArea),GDI 画出的文字和色块就会参与 alpha 合成,
// 半透明像素让文字发虚、颜色被冲淡,高缩放下几乎无法阅读,所以这里不做毛玻璃。
func applyModernEffects(hwnd uintptr) {
	// 界面整体采用浅色设计,固定浅色标题栏,避免系统深色模式下黑白割裂
	light := int32(0)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaDarkMode, uintptr(unsafe.Pointer(&light)), unsafe.Sizeof(light))

	if windowsBuild() < win11Build {
		return
	}

	corner := int32(dwmcpRound)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaCorner, uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner))
}

// createControls 创建路径输入框、浏览按钮、方向单选按钮、开始按钮和日志窗口。
// 标题、说明文字等静态文本直接在 WM_PAINT 里绘制,避免控件背景把毛玻璃盖住。
// 控件先以零尺寸创建,位置统一由 applyLayout 按当前 DPI 摆放。
func createControls() {
	editHwnd = newControl("EDIT", "", wsChild|wsVisible|wsTabStop|esAutoHScroll, wsExClientEdge, 0, 0, 0, 0, idPathEdit)
	browseHwnd = newControlFont("BUTTON", btnBrowse, wsChild|wsVisible|wsTabStop|bsOwnerDraw, 0, 0, 0, 0, 0, idBrowseButton, fontButton)

	rightHwnd = newControl("BUTTON", labelRight, wsChild|wsVisible|wsTabStop|bsAutoRadioButton, 0, 0, 0, 0, 0, idRightRadio)
	leftHwnd = newControl("BUTTON", labelLeft, wsChild|wsVisible|wsTabStop|bsAutoRadioButton, 0, 0, 0, 0, 0, idLeftRadio)

	startHwnd = newControlFont("BUTTON", btnStart, wsChild|wsVisible|wsTabStop|bsOwnerDraw, 0, 0, 0, 0, 0, idStartButton, fontButton)
	stopHwnd = newControlFont("BUTTON", btnStop, wsChild|wsVisible|wsTabStop|bsOwnerDraw, 0, 0, 0, 0, 0, idStopButton, fontButton)
	procEnableWindow.Call(stopHwnd, 0)

	logHwnd = newControl("EDIT", "",
		wsChild|wsVisible|wsVScroll|esMultiline|esAutoVScroll|esReadOnly,
		wsExClientEdge, 0, 0, 0, 0, idLogWindow)

	procSendMessage.Call(rightHwnd, bmSetCheck, bstChecked, 0)
	setStatus(statusIdle)
}

// newControl 创建使用正文字体的子控件
func newControl(class, text string, style, exStyle uintptr, x, y, width, height int32, id uintptr) uintptr {
	return newControlFont(class, text, style, exStyle, x, y, width, height, id, fontBody)
}

// newControlFont 创建子控件并套用指定字体
func newControlFont(class, text string, style, exStyle uintptr, x, y, width, height int32, id uintptr, font uintptr) uintptr {
	className, _ := syscall.UTF16PtrFromString(class)
	textPtr, _ := syscall.UTF16PtrFromString(text)
	hwnd, _, _ := procCreateWindowEx.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(textPtr)),
		style,
		uintptr(x), uintptr(y), uintptr(width), uintptr(height),
		mainHwnd, id, instanceHandle, 0,
	)
	if hwnd != 0 && font != 0 {
		procSendMessage.Call(hwnd, wmSetFont, font, 1)
	}
	if hwnd != 0 && style&bsOwnerDraw != 0 {
		hookButton(hwnd)
	}
	return hwnd
}

// messagePointer 把消息里携带的指针参数还原成指针。
// 该地址由系统在消息中直接给出、不指向 Go 堆对象,
// 这里是唯一必须做 uintptr 还原的位置,go vet 的 unsafeptr 检查会误报。
func messagePointer(lParam uintptr) unsafe.Pointer {
	return unsafe.Add(nil, lParam)
}

// wndProc 主窗口消息处理
func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmCommand:
		handleCommand(uint16(wParam&0xFFFF), uint16((wParam>>16)&0xFFFF))
		return 0
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			paintBackground(hdc)
			paintLabels(hdc)
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmSize:
		// 最小化时客户区为 0,保持上一次布局
		if wParam != sizeMinimized {
			applyLayout()
		}
		return 0
	case wmGetMinMaxInfo:
		info := (*minMaxInfo)(messagePointer(lParam))
		info.ptMinTrackSize.x = minWindowW
		info.ptMinTrackSize.y = minWindowH
		return 0
	case wmDpiChanged:
		onDpiChanged(hwnd, uint32(wParam&0xFFFF), (*winRect)(messagePointer(lParam)))
		return 0
	case wmPrintClient:
		// 主题控件会用 WM_PRINTCLIENT 让父窗口画它脚下的背景
		paintBackground(wParam)
		return 0
	case wmEraseBkgnd:
		fillGradient(wParam, lay.client, clrSurfaceTop, clrSurfaceBottom)
		return 1
	case wmCtlColorStatic, wmCtlColorBtn:
		return controlColor(wParam, lParam)
	case wmDrawItem:
		drawOwnedButton((*drawItemStruct)(messagePointer(lParam)))
		return 1
	case wmLogLine:
		flushLogLine()
		return 0
	case wmRunDone:
		finishRotate(wParam != 0)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// onDpiChanged 窗口被拖到不同缩放的显示器时,重建字体并按系统建议的尺寸重新布局,
// 避免窗口被位图拉伸导致文字发虚
func onDpiChanged(hwnd uintptr, d uint32, suggested *winRect) {
	setDpi(d)
	if suggested != nil {
		procSetWindowPos.Call(hwnd, 0,
			uintptr(suggested.left), uintptr(suggested.top),
			uintptr(suggested.right-suggested.left), uintptr(suggested.bottom-suggested.top),
			swpNoZOrder|swpNoActivate,
		)
	}
	applyLayout()
}

// controlColor 让单选按钮透出自己的背景,毛玻璃才不会被刷成色块
func controlColor(hdc, hwnd uintptr) uintptr {
	if hwnd == logHwnd {
		// 只读多行 EDIT 也走 WM_CTLCOLORSTATIC,必须给实心画刷,否则文字会残留重影
		procSetTextColor.Call(hdc, uintptr(clrTextPrimary))
		return whiteBrush
	}
	procSetBkMode.Call(hdc, bkTransparent)
	procSetTextColor.Call(hdc, uintptr(clrTextPrimary))
	brush, _, _ := procGetStockObject.Call(nullBrush)
	return brush
}

// paintBackground 绘制底色与两张方向卡片
func paintBackground(hdc uintptr) {
	fillGradient(hdc, lay.client, clrSurfaceTop, clrSurfaceBottom)
	for _, card := range lay.cards {
		roundRectFill(hdc, card, sc(cardRadius), clrCard, clrCardBorder)
	}
}

// paintLabels 直接绘制标题、说明等静态文字,文字下面不铺任何色块
func paintLabels(hdc uintptr) {
	drawText(hdc, windowTitle, lay.title, fontTitle, clrTextPrimary, dtLeft)
	drawText(hdc, appSubtitle, lay.subtitle, fontSmall, clrTextSecondary, dtLeft)
	drawText(hdc, labelPath, lay.pathLabel, fontSmall, clrTextSecondary, dtLeft)
	drawText(hdc, hintRight, lay.hints[0], fontSmall, clrTextSecondary, dtLeft)
	drawText(hdc, hintLeft, lay.hints[1], fontSmall, clrTextSecondary, dtLeft)
	drawText(hdc, labelLog, lay.logLabel, fontSmall, clrTextSecondary, dtLeft)
}

// fillGradient 自上而下绘制竖直渐变,让没有毛玻璃时的背景也有层次
func fillGradient(hdc uintptr, r winRect, top, bottom uint32) {
	vertices := [2]triVertex{
		{x: r.left, y: r.top, red: colorChannel(top, 0), green: colorChannel(top, 8), blue: colorChannel(top, 16), alpha: 0xFFFF},
		{x: r.right, y: r.bottom, red: colorChannel(bottom, 0), green: colorChannel(bottom, 8), blue: colorChannel(bottom, 16), alpha: 0xFFFF},
	}
	rect := gradientRect{upperLeft: 0, lowerRight: 1}
	procGradientFill.Call(hdc,
		uintptr(unsafe.Pointer(&vertices[0])), 2,
		uintptr(unsafe.Pointer(&rect)), 1,
		gradientFillVertical,
	)
}

// colorChannel 取出 COLORREF 中的某一路分量并扩展成 TRIVERTEX 需要的 16 位值
func colorChannel(color uint32, shift uint) uint16 {
	return uint16((color>>shift)&0xFF) * 0x0101
}

// roundRectFill 绘制带描边的圆角矩形
func roundRectFill(hdc uintptr, r winRect, radius int32, fill, border uint32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(fill))
	pen, _, _ := procCreatePen.Call(psSolid, 1, uintptr(border))
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	procRoundRect.Call(hdc,
		uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom),
		uintptr(radius*2), uintptr(radius*2),
	)
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)
}

// drawText 在矩形内绘制一行文字,flags 决定左对齐还是居中
func drawText(hdc uintptr, text string, r winRect, font uintptr, color uint32, flags uintptr) {
	old, _, _ := procSelectObject.Call(hdc, font)
	procSetBkMode.Call(hdc, bkTransparent)
	procSetTextColor.Call(hdc, uintptr(color))
	ptr, _ := syscall.UTF16PtrFromString(text)
	procDrawText.Call(hdc,
		uintptr(unsafe.Pointer(ptr)), ^uintptr(0),
		uintptr(unsafe.Pointer(&r)),
		flags|dtVCenter|dtSingleLine|dtNoPrefix,
	)
	procSelectObject.Call(hdc, old)
}

// drawOwnedButton 自绘开始按钮(强调色)与浏览按钮(次要样式)
func drawOwnedButton(ds *drawItemStruct) {
	if ds == nil || ds.hdc == 0 {
		return
	}
	r := ds.rcItem
	radius := sc(buttonRadius)
	disabled := ds.itemState&odsDisabled != 0
	pressed := ds.itemState&odsSelected != 0
	hot := buttonHover[ds.hwndItem]

	if ds.ctlID == idStartButton {
		fill := uint32(clrAccent)
		switch {
		case disabled:
			fill = clrAccentDisabled
		case pressed:
			fill = clrAccentPressed
		case hot:
			fill = clrAccentHover
		}
		roundRectFill(ds.hdc, r, radius, fill, fill)
		drawText(ds.hdc, controlText(ds.hwndItem), r, fontButton, clrOnAccent, dtCenter)
		return
	}

	fill := uint32(clrCard)
	textColor := uint32(clrTextPrimary)
	switch {
	case disabled:
		fill = clrSecondaryDown
		textColor = clrTextSecondary
	case pressed:
		fill = clrSecondaryDown
	case hot:
		fill = clrSecondaryHover
	}
	roundRectFill(ds.hdc, r, radius, fill, clrCardBorder)
	drawText(ds.hdc, controlText(ds.hwndItem), r, fontButton, textColor, dtCenter)
}

// hookButton 子类化自绘按钮,补上系统不提供的悬停反馈
func hookButton(hwnd uintptr) {
	orig, _, _ := procSetWindowLongPtr.Call(hwnd, gwlpWndProc, buttonProc)
	if orig != 0 {
		buttonOrigProc[hwnd] = orig
	}
}

// subclassButtonProc 处理自绘按钮的鼠标进入/离开
func subclassButtonProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmMouseMove:
		if !buttonHover[hwnd] {
			buttonHover[hwnd] = true
			track := trackMouseEvent{cbSize: uint32(unsafe.Sizeof(trackMouseEvent{})), dwFlags: tmeLeave, hwndTrack: hwnd}
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&track)))
			procInvalidateRect.Call(hwnd, 0, 1)
		}
	case wmMouseLeave:
		if buttonHover[hwnd] {
			buttonHover[hwnd] = false
			procInvalidateRect.Call(hwnd, 0, 1)
		}
	case wmDestroy:
		delete(buttonHover, hwnd)
		delete(buttonOrigProc, hwnd)
	}
	if orig, ok := buttonOrigProc[hwnd]; ok {
		ret, _, _ := procCallWindowProc.Call(orig, hwnd, uintptr(msg), wParam, lParam)
		return ret
	}
	ret, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// handleCommand 处理按钮点击
func handleCommand(id, notify uint16) {
	if notify != bnClicked {
		return
	}
	switch id {
	case idBrowseButton:
		if path := browseFolder(); path != "" {
			setControlText(editHwnd, path)
			setStatus("已选择文件夹:" + path)
		}
	case idStartButton:
		startRotate()
	case idStopButton:
		requestStop()
	case idRightRadio:
		// 只取消另一个按钮,被点击的按钮由系统自动选中,避免重入自身
		procSendMessage.Call(leftHwnd, bmSetCheck, bstUnchecked, 0)
	case idLeftRadio:
		procSendMessage.Call(rightHwnd, bmSetCheck, bstUnchecked, 0)
	}
}

// browseFolder 弹出选择文件夹对话框,取消时返回空字符串
func browseFolder() string {
	title, _ := syscall.UTF16PtrFromString("请选择视频所在文件夹")
	var displayName [260]uint16
	info := browseInfo{
		hwndOwner:      mainHwnd,
		pszDisplayName: &displayName[0],
		lpszTitle:      title,
		ulFlags:        bifReturnOnlyFSDirs | bifNewDialogStyle,
	}
	pidl, _, _ := procSHBrowseForFolder.Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(pidl)

	var path [260]uint16
	ok, _, _ := procSHGetPathFromIDList.Call(pidl, uintptr(unsafe.Pointer(&path[0])))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(path[:])
}

// startRotate 读取界面输入并在后台调用 core.RotateVideos
func startRotate() {
	if running {
		return
	}
	src := controlText(editHwnd)
	if src == "" {
		showWarning("请先输入或点击“浏览”选择文件夹路径")
		return
	}
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		showWarning("路径不存在或不是文件夹:" + src)
		return
	}
	direction := core.ToRight
	if isChecked(leftHwnd) {
		direction = core.ToLeft
	}
	stopRequested.Store(false)
	running = true
	procEnableWindow.Call(startHwnd, 0)
	procEnableWindow.Call(stopHwnd, 1)
	setControlText(startHwnd, btnRunning)
	setControlText(stopHwnd, btnStop)
	setStatus("正在处理,请稍候...")
	go func() {
		stopped := core.RotateVideosWithStop(src, direction, stopRequested.Load)
		result := uintptr(0)
		if stopped {
			result = 1
		}
		procPostMessage.Call(mainHwnd, wmRunDone, result, 0)
	}()
}

// requestStop 只设置终止标记,不结束 ffmpeg,也不直接修改后台任务状态
func requestStop() {
	if !running || stopRequested.Load() {
		return
	}
	stopRequested.Store(true)
	procEnableWindow.Call(stopHwnd, 0)
	setControlText(stopHwnd, btnStopping)
	setStatus(statusStopping)
}

// finishRotate 任务结束后恢复界面状态
func finishRotate(stopped bool) {
	running = false
	procEnableWindow.Call(startHwnd, 1)
	procEnableWindow.Call(stopHwnd, 0)
	setControlText(startHwnd, btnStart)
	setControlText(stopHwnd, btnStop)
	if stopped {
		setStatus(statusStopped)
	} else {
		setStatus(statusDone)
	}
}

// flushLogLine 把新增日志刷新到日志窗口,并滚动到最底部
func flushLogLine() {
	if logHwnd == 0 {
		return
	}
	logMu.Lock()
	lines := make([]string, len(logLines))
	copy(lines, logLines)
	logMu.Unlock()
	setControlText(logHwnd, strings.Join(lines, "\r\n"))
	procSendMessage.Call(logHwnd, wmVScroll, sbBottom, 0)
}

// isChecked 判断单选按钮是否选中
func isChecked(hwnd uintptr) bool {
	ret, _, _ := procSendMessage.Call(hwnd, bmGetCheck, 0, 0)
	return ret == bstChecked
}

// controlText 读取控件文本
func controlText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLength.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	procGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), length+1)
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

// setControlText 设置控件文本
func setControlText(hwnd uintptr, text string) {
	textPtr, _ := syscall.UTF16PtrFromString(text)
	procSetWindowText.Call(hwnd, uintptr(unsafe.Pointer(textPtr)))
}

// setStatus 往日志窗口追加一行,并立即刷新显示
func setStatus(text string) {
	logMu.Lock()
	logLines = append(logLines, text)
	if len(logLines) > logMaxLines {
		logLines = logLines[len(logLines)-logMaxLines:]
	}
	logMu.Unlock()
	flushLogLine()
}

// showWarning 弹出警告对话框
func showWarning(text string) {
	textPtr, _ := syscall.UTF16PtrFromString(text)
	titlePtr, _ := syscall.UTF16PtrFromString(windowTitle)
	procMessageBox.Call(mainHwnd, uintptr(unsafe.Pointer(textPtr)), uintptr(unsafe.Pointer(titlePtr)), mbIconWarning)
}
