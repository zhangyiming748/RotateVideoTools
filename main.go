// Package main 提供 RotateVideoTools 的 Windows 图形界面。
// 界面直接用 Win32 API 实现,不依赖第三方 GUI 库,只调用 core.RotateVideos 完成实际工作。
package main

import (
	"io"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"RotateVideoTools/core"
)

const (
	windowTitle = "视频旋转工具"
	btnBrowse   = "浏览"
	btnStart    = "开始执行"
	btnRunning  = "处理中..."
	labelPath   = "视频文件夹:"
	labelRight  = "顺时针旋转 90°"
	labelLeft   = "逆时针旋转 90°"
	statusIdle  = "等待开始,请选择文件夹后点击“开始执行”"
	statusDone  = "执行完毕"
	labelLog    = "运行日志:"
	logMaxLines = 500
)

// 窗口样式
const (
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	wsTabStop      = 0x00010000
	wsBorder       = 0x00800000
	wsGroup        = 0x00020000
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
	ssCenterImage     = 0x0200
	wsVScroll         = 0x00200000
)

// 窗口类样式
const (
	csHRedraw = 0x0002
	csVRedraw = 0x0001
)

// 消息与通知码
const (
	wmSetFont    = 0x0030
	wmDestroy    = 0x0002
	wmPaint      = 0x000F
	wmCommand    = 0x0111
	wmVScroll    = 0x0115
	sbBottom     = 7
	wmApp        = 0x8000
	wmRunDone    = wmApp + 1 // 旋转任务结束
	wmLogLine    = wmApp + 2 // 有一条日志需要显示到状态栏
	bmGetCheck   = 0x00F0
	bmSetCheck   = 0x00F1
	bstChecked   = 1
	bstUnchecked = 0
	bnClicked    = 0
)

// 其它 Win32 常量
const (
	cwUseDefault        = 0x80000000
	swShow              = 5
	swHide              = 0
	colorWindow         = 5
	idcArrow            = 32512
	idiApplication      = 32512
	fwNormal            = 400
	defaultCharset      = 1
	psSolid             = 0
	clrFrame            = 0x00A0A0A0 // COLORREF 为 0x00BBGGRR
	mbIconWarning       = 0x00000030
	bifReturnOnlyFSDirs = 0x00000001
	bifNewDialogStyle   = 0x00000040
)

// 界面布局
const (
	clientWidth  = 620
	clientHeight = 430
)

// 控件 ID
const (
	idPathEdit     = 1001
	idBrowseButton = 1002
	idRightRadio   = 1003
	idLeftRadio    = 1004
	idStartButton  = 1005
	idLogWindow    = 1006
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx     = user32.NewProc("RegisterClassExW")
	procCreateWindowEx      = user32.NewProc("CreateWindowExW")
	procDefWindowProc       = user32.NewProc("DefWindowProcW")
	procGetMessage          = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessage     = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessage         = user32.NewProc("PostMessageW")
	procSendMessage         = user32.NewProc("SendMessageW")
	procSetWindowText       = user32.NewProc("SetWindowTextW")
	procGetWindowText       = user32.NewProc("GetWindowTextW")
	procGetWindowTextLength = user32.NewProc("GetWindowTextLengthW")
	procEnableWindow        = user32.NewProc("EnableWindow")
	procShowWindow          = user32.NewProc("ShowWindow")
	procUpdateWindow        = user32.NewProc("UpdateWindow")
	procMessageBox          = user32.NewProc("MessageBoxW")
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procLoadCursor          = user32.NewProc("LoadCursorW")
	procLoadIcon            = user32.NewProc("LoadIconW")
	procAdjustWindowRect    = user32.NewProc("AdjustWindowRect")
	procSetProcessDPIAware  = user32.NewProc("SetProcessDPIAware")
	procSetFocus            = user32.NewProc("SetFocus")
	procIsDialogMessage     = user32.NewProc("IsDialogMessageW")

	procCreateFont   = gdi32.NewProc("CreateFontW")
	procCreatePen    = gdi32.NewProc("CreatePen")
	procSelectObject = gdi32.NewProc("SelectObject")
	procDeleteObject = gdi32.NewProc("DeleteObject")
	procRectangle    = gdi32.NewProc("Rectangle")

	procSHBrowseForFolder   = shell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDList = shell32.NewProc("SHGetPathFromIDListW")
	procCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
	procCoInitialize        = ole32.NewProc("CoInitialize")

	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	procAllocConsole     = kernel32.NewProc("AllocConsole")
	procGetConsoleWindow = kernel32.NewProc("GetConsoleWindow")
)

// 窗口与控件句柄
var (
	instanceHandle uintptr
	uiFont         uintptr
	mainHwnd       uintptr
	editHwnd       uintptr
	browseHwnd     uintptr
	rightHwnd      uintptr
	leftHwnd       uintptr
	startHwnd      uintptr
	logHwnd        uintptr
	running        bool
)

// 两个旋转方向选项的矩形框,在 WM_PAINT 中绘制
var optionBoxes = []winRect{
	{30, 72, 300, 168},
	{320, 72, 590, 168},
}

// 滚动日志窗口保存的内容
var (
	logMu    sync.Mutex
	logLines []string
)

type winRect struct {
	left, top, right, bottom int32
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
	// statusWriter 必须放在前面:io.MultiWriter 遇到第一个写失败的 writer 就会中断,
	// 而 GUI 程序没有控制台,os.Stderr 是无效句柄
	log.SetOutput(io.MultiWriter(statusWriter{}, os.Stderr))
	hideOwnConsole()

	procCoInitialize.Call(0)
	if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}

	hInstance, _, _ := procGetModuleHandle.Call(0)
	instanceHandle = hInstance
	className, _ := syscall.UTF16PtrFromString("RotateVideoToolsWindow")
	cursor, _, _ := procLoadCursor.Call(0, idcArrow)
	icon, _, _ := procLoadIcon.Call(0, idiApplication)
	uiFont = createUIFont()

	wc := wndClassEx{
		style:         csHRedraw | csVRedraw,
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInstance,
		hIcon:         icon,
		hCursor:       cursor,
		hbrBackground: colorWindow + 1,
		lpszClassName: className,
		hIconSm:       icon,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if ret, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); ret == 0 {
		log.Fatalf("注册窗口类失败:%v\n", err)
	}

	style := uintptr(wsCaption | wsSysMenu | wsMinimizeBox)
	windowRect := winRect{0, 0, clientWidth, clientHeight}
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&windowRect)), style, 0)

	title, _ := syscall.UTF16PtrFromString(windowTitle)
	mainHwnd, _, _ = procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		style|wsClipChildren,
		cwUseDefault, cwUseDefault,
		uintptr(windowRect.right-windowRect.left),
		uintptr(windowRect.bottom-windowRect.top),
		0, 0, hInstance, 0,
	)
	if mainHwnd == 0 {
		log.Fatalf("创建主窗口失败\n")
	}

	createControls()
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

// hideOwnConsole 给进程分配一个隐藏的控制台窗口。
// 子进程(ffmpeg、mediainfo 等控制台程序)会复用这个控制台,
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

// createUIFont 创建界面统一使用的字体
func createUIFont() uintptr {
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	fontHeight := int32(-15)
	font, _, _ := procCreateFont.Call(
		uintptr(fontHeight), 0, 0, 0,
		fwNormal, 0, 0, 0,
		defaultCharset, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(face)),
	)
	return font
}

// createControls 创建路径输入框、浏览按钮、方向单选按钮、开始按钮和日志窗口
func createControls() {
	editHwnd = newControl("EDIT", "", wsChild|wsVisible|wsBorder|wsTabStop|esAutoHScroll, wsExClientEdge, 135, 18, 365, 28, idPathEdit)
	newControl("STATIC", labelPath, wsChild|wsVisible|ssCenterImage, 0, 20, 18, 110, 28, 0)
	browseHwnd = newControl("BUTTON", btnBrowse, wsChild|wsVisible|wsTabStop, 0, 508, 18, 92, 28, idBrowseButton)
	rightHwnd = newControl("BUTTON", labelRight, wsChild|wsVisible|wsTabStop|wsGroup|bsAutoRadioButton, 0, 46, 107, 170, 26, idRightRadio)
	leftHwnd = newControl("BUTTON", labelLeft, wsChild|wsVisible|wsTabStop|bsAutoRadioButton, 0, 336, 107, 170, 26, idLeftRadio)
	startHwnd = newControl("BUTTON", btnStart, wsChild|wsVisible|wsTabStop, 0, 160, 200, 300, 44, idStartButton)
	newControl("STATIC", labelLog, wsChild|wsVisible|ssCenterImage, 0, 20, 256, 90, 22, 0)
	logHwnd = newControl("EDIT", "",
		wsChild|wsVisible|wsBorder|wsVScroll|esMultiline|esAutoVScroll|esReadOnly,
		wsExClientEdge, 20, 280, 580, 132, idLogWindow)
	procSendMessage.Call(rightHwnd, bmSetCheck, bstChecked, 0)
	setStatus(statusIdle)
}

// newControl 创建子控件并套用统一字体
func newControl(class, text string, style, exStyle uintptr, x, y, width, height int32, id uintptr) uintptr {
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
	if hwnd != 0 && uiFont != 0 {
		procSendMessage.Call(hwnd, wmSetFont, uiFont, 1)
	}
	return hwnd
}

// wndProc 主窗口消息处理
func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmCommand:
		handleCommand(uint16(wParam&0xFFFF), uint16((wParam>>16)&0xFFFF))
		return 0
	case wmPaint:
		paintWindow(hwnd)
		return 0
	case wmLogLine:
		flushLogLine()
		return 0
	case wmRunDone:
		finishRotate()
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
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
	case idRightRadio:
		// 只取消另一个按钮,被点击的按钮由系统自动选中,避免重入自身
		procSendMessage.Call(leftHwnd, bmSetCheck, bstUnchecked, 0)
	case idLeftRadio:
		procSendMessage.Call(rightHwnd, bmSetCheck, bstUnchecked, 0)
	}
}

// paintWindow 绘制两个旋转方向选项的矩形边框
func paintWindow(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc != 0 {
		pen, _, _ := procCreatePen.Call(psSolid, 2, clrFrame)
		old, _, _ := procSelectObject.Call(hdc, pen)
		for _, box := range optionBoxes {
			procRectangle.Call(hdc,
				uintptr(box.left), uintptr(box.top),
				uintptr(box.right)-1, uintptr(box.bottom)-1,
			)
		}
		procSelectObject.Call(hdc, old)
		procDeleteObject.Call(pen)
	}
	procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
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
	running = true
	procEnableWindow.Call(startHwnd, 0)
	setControlText(startHwnd, btnRunning)
	setStatus("正在处理,请稍候...")
	go func() {
		core.RotateVideos(src, direction)
		procPostMessage.Call(mainHwnd, wmRunDone, 0, 0)
	}()
}

// finishRotate 任务结束后恢复界面状态
func finishRotate() {
	running = false
	procEnableWindow.Call(startHwnd, 1)
	setControlText(startHwnd, btnStart)
	setStatus(statusDone)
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
