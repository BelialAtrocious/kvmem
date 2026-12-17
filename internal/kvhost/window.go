package kvhost

// Window, menu, icon and common-dialog helpers shared by both executables.

import (
	"syscall"
	"unsafe"
)

const (
	tpmLeftAlign   = 0x0000
	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	wsPopup        = 0x80000000
	wsThickFrame   = 0x00040000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsClipChildren = 0x02000000
	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsMaximizeBox  = 0x00010000
	wsBorder       = 0x00800000
	wsDlgFrame     = 0x00400000
)

var (
	ProcRegisterClassExW     = User32.NewProc("RegisterClassExW")
	ProcCreateWindowExW      = User32.NewProc("CreateWindowExW")
	ProcDefWindowProcW       = User32.NewProc("DefWindowProcW")
	ProcShowWindow           = User32.NewProc("ShowWindow")
	ProcUpdateWindow         = User32.NewProc("UpdateWindow")
	ProcIsWindowVisible      = User32.NewProc("IsWindowVisible")
	ProcGetClientRect        = User32.NewProc("GetClientRect")
	ProcGetWindowRect        = User32.NewProc("GetWindowRect")
	ProcSetWindowPos         = User32.NewProc("SetWindowPos")
	ProcDestroyWindow        = User32.NewProc("DestroyWindow")
	ProcCreateMenu           = User32.NewProc("CreateMenu")
	ProcCreatePopupMenu      = User32.NewProc("CreatePopupMenu")
	ProcAppendMenuW          = User32.NewProc("AppendMenuW")
	ProcSetMenu              = User32.NewProc("SetMenu")
	ProcDrawMenuBar          = User32.NewProc("DrawMenuBar")
	ProcTrackPopupMenu       = User32.NewProc("TrackPopupMenu")
	ProcLoadImageW           = User32.NewProc("LoadImageW")
	ProcLoadCursorW          = User32.NewProc("LoadCursorW")
	ProcLoadIconW            = User32.NewProc("LoadIconW")
	ProcSetForegroundWindow  = User32.NewProc("SetForegroundWindow")
	ProcFindWindowW          = User32.NewProc("FindWindowW")
	ProcGetModuleFileNameW   = Kernel32.NewProc("GetModuleFileNameW")
	ProcPostMessageW         = User32.NewProc("PostMessageW")
	ProcSendMessageW         = User32.NewProc("SendMessageW")
	ProcIsZoomed             = User32.NewProc("IsZoomed")
	ProcSetTimer             = User32.NewProc("SetTimer")
	ProcKillTimer            = User32.NewProc("KillTimer")
	ProcGetDpiForWindow      = User32.NewProc("GetDpiForWindow")
	ProcShBrowseForFolderW   = Shell32.NewProc("SHBrowseForFolderW")
	ProcShGetPathFromIDListW = Shell32.NewProc("SHGetPathFromIDListW")
)

// WinRect is a Win32 RECT.
type WinRect struct {
	Left, Top, Right, Bottom int32
}

func (r WinRect) Width() int32  { return r.Right - r.Left }
func (r WinRect) Height() int32 { return r.Bottom - r.Top }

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

func ClientRect(hwnd uintptr) WinRect {
	var r WinRect
	ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

func WindowRect(hwnd uintptr) WinRect {
	var r WinRect
	ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

func ShowWindow(hwnd uintptr, cmd int32) { ProcShowWindow.Call(hwnd, uintptr(cmd)) }
func UpdateWindow(hwnd uintptr)          { ProcUpdateWindow.Call(hwnd) }
func DestroyWindow(hwnd uintptr)         { ProcDestroyWindow.Call(hwnd) }
func SetForeground(hwnd uintptr)         { ProcSetForegroundWindow.Call(hwnd) }
func IsWindowVisible(hwnd uintptr) bool {
	r, _, _ := ProcIsWindowVisible.Call(hwnd)
	return r != 0
}

func PostMessage(hwnd uintptr, msg uint32, wparam, lparam uintptr) {
	ProcPostMessageW.Call(hwnd, uintptr(msg), wparam, lparam)
}

func IsZoomed(hwnd uintptr) bool {
	r, _, _ := ProcIsZoomed.Call(hwnd)
	return r != 0
}

// SetWindowIcon overrides the window's big and small icons; the taskbar,
// Alt-Tab and previews all use these handles.
func SetWindowIcon(hwnd, icon uintptr) {
	if hwnd == 0 || icon == 0 {
		return
	}
	ProcSendMessageW.Call(hwnd, 0x0080 /* WM_SETICON */, 1 /* ICON_BIG */, icon)
	ProcSendMessageW.Call(hwnd, 0x0080, 0 /* ICON_SMALL */, icon)
}

// LoadAppIcon loads resource 1 embedded in the executable, independent of the package.
func LoadAppIcon() uintptr {
	instance, _, _ := ProcGetModuleHandleW.Call(0)
	h, _, _ := ProcLoadIconW.Call(instance, 1)
	return h
}

// LoadIconFromFile returns an HICON for an .ico, or 0.
func LoadIconFromFile(path string) uintptr {
	if path == "" || !FileExists(path) {
		return 0
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	h, _, _ := ProcLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), ImageIcon, 0, 0, LrLoadFromFile)
	return h
}

func FindWindow(className, title string) uintptr {
	var classPtr, titlePtr uintptr
	if className != "" {
		if p, err := syscall.UTF16PtrFromString(className); err == nil {
			classPtr = uintptr(unsafe.Pointer(p))
		}
	}
	if title != "" {
		if p, err := syscall.UTF16PtrFromString(title); err == nil {
			titlePtr = uintptr(unsafe.Pointer(p))
		}
	}
	h, _, _ := ProcFindWindowW.Call(classPtr, titlePtr)
	return h
}

func NewMenu() uintptr {
	h, _, _ := ProcCreateMenu.Call()
	return h
}

func NewPopupMenu() uintptr {
	h, _, _ := ProcCreatePopupMenu.Call()
	return h
}

func AppendMenu(menu uintptr, flags uintptr, id uintptr, label string) {
	var ptr uintptr
	if label != "" {
		if p, err := syscall.UTF16PtrFromString(label); err == nil {
			ptr = uintptr(unsafe.Pointer(p))
		}
	}
	ProcAppendMenuW.Call(menu, flags, id, ptr)
}

func SetMenu(hwnd, menu uintptr) {
	ProcSetMenu.Call(hwnd, menu)
	ProcDrawMenuBar.Call(hwnd)
}

// TrackPopupMenu shows a context menu; SetForeground must be called first and
// a WM_NULL posted afterwards, or the menu will not close when clicked away.
func TrackPopupMenu(menu uintptr, x, y int32, hwnd uintptr) {
	ProcTrackPopupMenu.Call(menu, tpmLeftAlign|tpmRightButton|tpmBottomAlign,
		uintptr(x), uintptr(y), 0, hwnd, 0)
}

// DarkTitleBar asks DWM for the immersive dark caption.
func DarkTitleBar(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	on := int32(1)
	for _, attr := range []uintptr{20, 19} {
		if r, _, _ := ProcDwmSetWindowAttr.Call(hwnd, attr, uintptr(unsafe.Pointer(&on)), 4); int32(uint32(r)) >= 0 {
			return
		}
	}
}

// DpiForWindow returns the window DPI, or 96 when the API is unavailable.
func DpiForWindow(hwnd uintptr) int32 {
	if err := ProcGetDpiForWindow.Find(); err == nil {
		if v, _, _ := ProcGetDpiForWindow.Call(hwnd); v != 0 {
			return int32(v)
		}
	}
	return 96
}

// ChooseFolder shows the classic folder picker and returns "" when cancelled.
func ChooseFolder(title string) string {
	display := make([]uint16, 260)
	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return ""
	}
	info := browseInfo{
		pszDisplayName: &display[0],
		lpszTitle:      titlePtr,
		ulFlags:        0x0001 | 0x0040, // RETURNONLYFSDIRS | NEWDIALOGSTYLE
	}
	pidl, _, _ := ProcShBrowseForFolderW.Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return ""
	}
	defer CoTaskMemFree(pidl)
	buf := make([]uint16, 260)
	ok, _, _ := ProcShGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// ExecutableDir returns the folder holding this executable.
func ExecutableDir() string {
	buf := make([]uint16, 512)
	n, _, _ := ProcGetModuleFileNameW.Call(0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	path := syscall.UTF16ToString(buf[:n])
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '\\' || path[i] == '/' {
			return path[:i]
		}
	}
	return ""
}

// ScreenWidth/ScreenHeight return the primary monitor size.
func ScreenWidth() int32 {
	v, _, _ := User32.NewProc("GetSystemMetrics").Call(0)
	return int32(v)
}

func ScreenHeight() int32 {
	v, _, _ := User32.NewProc("GetSystemMetrics").Call(1)
	return int32(v)
}

// WndClassEx mirrors WNDCLASSEXW.
type WndClassEx struct {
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

// RegisterWindowClass registers a window class and returns 0 or the Win32
// error code.
func RegisterWindowClass(className string, style uint32, icon, wndProc, background uintptr) uintptr {
	name, err := syscall.UTF16PtrFromString(className)
	if err != nil {
		return 87
	}
	instance, _, _ := ProcGetModuleHandleW.Call(0)
	cursor, _, _ := ProcLoadCursorW.Call(0, IdcArrow)
	class := WndClassEx{
		style:         style,
		lpfnWndProc:   wndProc,
		hInstance:     instance,
		hIcon:         icon,
		hCursor:       cursor,
		hbrBackground: background,
		lpszClassName: name,
	}
	class.cbSize = uint32(unsafe.Sizeof(class))
	r, _, lastErr := ProcRegisterClassExW.Call(uintptr(unsafe.Pointer(&class)))
	if r != 0 {
		return 0
	}
	if errno, ok := lastErr.(syscall.Errno); ok {
		return uintptr(errno)
	}
	return 1
}

// CreateWindow creates a top-level window; menu may be 0.
func CreateWindow(className, title string, style uintptr, x, y, width, height int32, menu uintptr) uintptr {
	class, err := syscall.UTF16PtrFromString(className)
	if err != nil {
		return 0
	}
	text, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	instance, _, _ := ProcGetModuleHandleW.Call(0)
	h, _, _ := ProcCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(text)),
		style,
		uintptr(x), uintptr(y), uintptr(width), uintptr(height),
		0, menu, instance, 0)
	return h
}
