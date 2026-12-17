package kvhost

// Thin Win32 bindings shared by both executables. No cgo and no import
// libraries: every entry point is resolved by name from the system DLLs.

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	Kernel32 = syscall.NewLazyDLL("kernel32.dll")
	User32   = syscall.NewLazyDLL("user32.dll")
	Shell32  = syscall.NewLazyDLL("shell32.dll")
	Dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	Ole32    = syscall.NewLazyDLL("ole32.dll")
	Advapi32 = syscall.NewLazyDLL("advapi32.dll")
	Gdi32    = syscall.NewLazyDLL("gdi32.dll")

	ProcSleep            = Kernel32.NewProc("Sleep")
	ProcAttachConsole    = Kernel32.NewProc("AttachConsole")
	ProcCreateMutexW     = Kernel32.NewProc("CreateMutexW")
	ProcGetModuleHandleW = Kernel32.NewProc("GetModuleHandleW")
	ProcGetLastError     = Kernel32.NewProc("GetLastError")
	ProcPeekMessageW     = User32.NewProc("PeekMessageW")
	ProcTranslateMessage = User32.NewProc("TranslateMessage")
	ProcDispatchMessageW = User32.NewProc("DispatchMessageW")
	ProcGetMessageW      = User32.NewProc("GetMessageW")
	ProcPostQuitMessage  = User32.NewProc("PostQuitMessage")
	ProcMessageBoxW      = User32.NewProc("MessageBoxW")
	ProcShellExecuteW    = Shell32.NewProc("ShellExecuteW")
	ProcDwmSetWindowAttr = Dwmapi.NewProc("DwmSetWindowAttribute")
	ProcCoInitializeEx   = Ole32.NewProc("CoInitializeEx")
	ProcCoUninitialize   = Ole32.NewProc("CoUninitialize")
	ProcCoTaskMemFree    = Ole32.NewProc("CoTaskMemFree")
	ProcRegOpenKeyExW    = Advapi32.NewProc("RegOpenKeyExW")
	ProcRegQueryValueExW = Advapi32.NewProc("RegQueryValueExW")
	ProcRegCloseKey      = Advapi32.NewProc("RegCloseKey")
	ProcGetKeyState      = User32.NewProc("GetKeyState")
)

// VK_CONTROL is the Control virtual-key code.
const VK_CONTROL = 0x11

// KeyDown reports whether a virtual key is currently held.
func KeyDown(vk uintptr) bool {
	r, _, _ := ProcGetKeyState.Call(vk)
	return int32(int16(uint16(r))) < 0
}

const (
	HkeyCurrentUser  = 0x80000001
	HkeyLocalMachine = 0x80000002

	KeyQueryValue       = 0x0001
	KeyWow6432Key       = 0x0200
	RegSZ               = 1
	RegDWORD            = 4
	AttachParentProcess = 0xFFFFFFFF
	PMRemove            = 0x0001
	CoInitApartment     = 2

	MbOK        = 0x00000000
	MbIconError = 0x00000010
	MbIconInfo  = 0x00000040
	MbYesNo     = 0x00000004
	MbYes       = 6
	MbNo        = 7

	WmDestroy    = 0x0002
	WmMove       = 0x0003
	WmSize       = 0x0005
	WmClose      = 0x0010
	WmQuit       = 0x0012
	WmCommand    = 0x0111
	WmSysCommand = 0x0112
	WmTimer      = 0x0113
	WmApp        = 0x8000

	SizeRestored  = 0
	SizeMinimized = 1
	SizeMaximized = 2

	SwHide           = 0
	SwShowNormal     = 1
	SwShowMax        = 3
	SwShow           = 5
	SwMinimize       = 6
	SwShowNoActivate = 4
	SwRestore        = 9

	CsVRedraw = 0x0001
	CsHRedraw = 0x0002

	WmMouseMove     = 0x0200
	WmLButtonDown   = 0x0201
	WmLButtonUp     = 0x0202
	WmRButtonUp     = 0x0205
	WmLButtonDblClk = 0x0203
	WmMouseWheel    = 0x020A
	WmMouseLeave    = 0x02A3

	IdcArrow       = 32512
	ImageIcon      = 1
	LrLoadFromFile = 0x0010
)

// Msg mirrors the Win32 MSG structure for the x64 ABI.
type Msg struct {
	Hwnd    uintptr
	Message uint32
	_       uint32
	Wparam  uintptr
	Lparam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

func SleepMS(ms uint32) { ProcSleep.Call(uintptr(ms)) }

// PumpMessages dispatches everything queued on this thread. WebView2 completes
// its asynchronous create calls on this thread's message queue.
func PumpMessages() {
	var m Msg
	for {
		r, _, _ := ProcPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, PMRemove)
		if r == 0 {
			return
		}
		ProcTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		ProcDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// AttachParentConsole gives a windowsgui build a place to print.
func AttachParentConsole() {
	if r, _, _ := ProcAttachConsole.Call(AttachParentProcess, 0, 0); r == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
}

func MessageBox(title, text string, flags uint32) {
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(text)
	ProcMessageBoxW.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), uintptr(flags))
}

func AskYesNo(title, text string) bool {
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := ProcMessageBoxW.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), MbYesNo)
	return r == MbYes
}

// ShellOpen opens a file, folder or URL with the user's default handler.
func ShellOpen(target string) error {
	t, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	op, _ := syscall.UTF16PtrFromString("open")
	r, _, _ := ProcShellExecuteW.Call(0,
		uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(t)), 0, 0, 1)
	if r <= 32 {
		return &Error{Op: "ShellExecute " + target, Code: uint32(r)}
	}
	return nil
}

func CoInitialize() bool {
	r, _, _ := ProcCoInitializeEx.Call(0, CoInitApartment)
	code := int32(uint32(r))
	return code >= 0 || code == 1 // S_OK or S_FALSE
}

func CoUninitialize() { ProcCoUninitialize.Call() }

func CoTaskMemFree(p uintptr) {
	if p != 0 {
		ProcCoTaskMemFree.Call(p)
	}
}

// ReadRegString reads one REG_SZ value, trying the 32-bit registry view first
// because that is where EdgeUpdate registers the WebView2 runtime.
func ReadRegString(root uintptr, path, name string) (string, bool) {
	sub, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", false
	}
	valueName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", false
	}
	for _, sam := range []uintptr{KeyQueryValue | KeyWow6432Key, KeyQueryValue} {
		var key uintptr
		r, _, _ := ProcRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(sub)), 0, sam, uintptr(unsafe.Pointer(&key)))
		if int32(uint32(r)) != 0 {
			continue
		}
		var buf [1024]uint16
		cb := uint32(len(buf) * 2)
		var typ uint32
		r, _, _ = ProcRegQueryValueExW.Call(key,
			uintptr(unsafe.Pointer(valueName)), 0,
			uintptr(unsafe.Pointer(&typ)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&cb)))
		ProcRegCloseKey.Call(key)
		if int32(uint32(r)) != 0 || typ != RegSZ {
			continue
		}
		units := int(cb / 2)
		if units > len(buf) {
			units = len(buf)
		}
		for units > 0 && buf[units-1] == 0 {
			units--
		}
		if units == 0 {
			continue
		}
		return syscall.UTF16ToString(buf[:units]), true
	}
	return "", false
}

// Error carries a Win32/HRESULT style failure.
type Error struct {
	Op   string
	Code uint32
}

func (e *Error) Error() string {
	return e.Op + ": 0x" + hex32(e.Code)
}

func hex32(v uint32) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		out[i] = digits[v&0xf]
		v >>= 4
	}
	return string(out)
}

// Utf16PtrToString copies a NUL-terminated UTF-16 string out of memory the
// system owns.
func Utf16PtrToString(p uintptr, max int) string {
	if p == 0 {
		return ""
	}
	buf := make([]uint16, 0, 64)
	for i := 0; i < max; i++ {
		u := *(*uint16)(unsafe.Pointer(p + uintptr(i*2)))
		if u == 0 {
			break
		}
		buf = append(buf, u)
	}
	return syscall.UTF16ToString(buf)
}

// EnableHighDPIAwareness asks for per-monitor v2, falling back gracefully.
func EnableHighDPIAwareness() {
	const perMonitorV2 = uintptr(0xFFFFFFFFFFFFFFFC)
	proc := User32.NewProc("SetProcessDpiAwarenessContext")
	if err := proc.Find(); err == nil {
		if r, _, _ := proc.Call(perMonitorV2); r != 0 {
			return
		}
	}
	if shcore := syscall.NewLazyDLL("shcore.dll"); shcore.Load() == nil {
		p := shcore.NewProc("SetProcessDpiAwareness")
		if r, _, _ := p.Call(2); r == 0 {
			return
		}
	}
	User32.NewProc("SetProcessDPIAware").Call()
}
