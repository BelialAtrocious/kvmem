// Package webhost embeds the system Edge WebView2 runtime in a child window.
//
// It deliberately knows nothing about KVMem: it discovers the installed runtime,
// creates an environment and a controller for a parent HWND, and drives one
// page. No WebView2Loader.dll and no NuGet package are involved: the runtime's
// own client library exports CreateWebViewEnvironmentWithOptionsInternal, which
// is what this package calls.
package webhost

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"kvmemdesktop/internal/kvhost"
)

// RuntimeInfo describes the installed WebView2 runtime.
type RuntimeInfo struct {
	Dir       string
	ClientDLL string
	Version   string
	Type      int
}

const (
	browserExe    = "msedgewebview2.exe"
	clientDLL     = "EmbeddedBrowserWebView.dll"
	typeInstalled = 0
	typeFixed     = 1
)

var channels = []string{
	"{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}", // stable
	"{2CD8A007-E189-409D-A2C8-9AF4EF3C72AA}", // beta
	"{0D50BFEC-CD6A-4F9A-964C-C7416E3ACB10}", // dev
	"{65C35B14-6C1D-4122-AC46-7148CC9D6497}", // canary
}

// SetBrowserArguments sets the extra Chromium switches for this process.
func SetBrowserArguments(args string) {
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", args)
}

func clientDLLFor(dir string) string {
	if dir == "" || !kvhost.FileExists(filepath.Join(dir, browserExe)) {
		return ""
	}
	arch := "x64"
	if strings.Contains(os.Getenv("PROCESSOR_ARCHITECTURE"), "ARM64") {
		arch = "arm64"
	}
	dll := filepath.Join(dir, "EBWebView", arch, clientDLL)
	if !kvhost.FileExists(dll) {
		return ""
	}
	return dll
}

func runtimeAt(dir string, kind int) (RuntimeInfo, bool) {
	dll := clientDLLFor(dir)
	if dll == "" {
		return RuntimeInfo{}, false
	}
	return RuntimeInfo{Dir: dir, ClientDLL: dll, Version: filepath.Base(dir), Type: kind}, true
}

func parseVersion(s string) []int {
	var out []int
	for _, part := range strings.Split(s, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func compareVersions(a, b []int) int {
	for i := 0; i < len(a) || i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// FindRuntime locates the installed WebView2 runtime.
func FindRuntime() (RuntimeInfo, error) {
	if fixed := os.Getenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER"); fixed != "" {
		if rt, ok := runtimeAt(fixed, typeFixed); ok {
			return rt, nil
		}
		return RuntimeInfo{}, fmt.Errorf("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER=%s 不是有效的 WebView2 运行时", fixed)
	}
	for _, channel := range channels {
		for _, root := range []uintptr{kvhost.HkeyLocalMachine, kvhost.HkeyCurrentUser} {
			if folder, ok := kvhost.ReadRegString(root, `SOFTWARE\Microsoft\EdgeUpdate\ClientState\`+channel, "EBWebView"); ok {
				if rt, ok := runtimeAt(folder, typeInstalled); ok {
					return rt, nil
				}
			}
			key := `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + channel
			version, okVersion := kvhost.ReadRegString(root, key, "pv")
			location, okLocation := kvhost.ReadRegString(root, key, "location")
			if okVersion && okLocation {
				if rt, ok := runtimeAt(filepath.Join(location, version), typeInstalled); ok {
					return rt, nil
				}
			}
		}
	}
	var candidates []string
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		if base == "" {
			continue
		}
		appDir := filepath.Join(base, "Microsoft", "EdgeWebView", "Application")
		entries, err := os.ReadDir(appDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				candidates = append(candidates, filepath.Join(appDir, entry.Name()))
			}
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return compareVersions(parseVersion(filepath.Base(candidates[i])), parseVersion(filepath.Base(candidates[j]))) > 0
	})
	for _, dir := range candidates {
		if rt, ok := runtimeAt(dir, typeInstalled); ok {
			return rt, nil
		}
	}
	return RuntimeInfo{}, errors.New("未安装 Microsoft Edge WebView2 运行时；请安装后重试")
}

// ---------------------------------------------------------------------- COM --

const (
	sOK          = 0
	eNoInterface = 0x80004002
	ePointer     = 0x80004003
)

type comProc uintptr

type iUnknownVtbl struct {
	QueryInterface comProc
	AddRef         comProc
	Release        comProc
}

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	iidUnknown       = guid{0x00000000, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidEnvCompleted  = guid{0x4E8A3389, 0xC9D8, 0x4BD2, [8]byte{0xB6, 0xB5, 0x12, 0x4F, 0xEE, 0x6C, 0xC1, 0x4D}}
	iidCtrlCompleted = guid{0x6C4819F3, 0xC9B7, 0x4260, [8]byte{0x81, 0x27, 0xC9, 0xF5, 0xBD, 0xE7, 0xF6, 0x8C}}
)

type comHeader struct {
	vtbl unsafe.Pointer
	refs int32
}

var liveObjects []any

func keepAlive(o any) { liveObjects = append(liveObjects, o) }

func readGUID(p uintptr) guid { return *(*guid)(unsafe.Pointer(p)) }

func isOurIID(g guid) bool {
	return g == iidUnknown || g == iidEnvCompleted || g == iidCtrlCompleted
}

func comQueryInterface(this, riid, ppv uintptr) uintptr {
	if ppv == 0 {
		return ePointer
	}
	if !isOurIID(readGUID(riid)) {
		*(*uintptr)(unsafe.Pointer(ppv)) = 0
		return eNoInterface
	}
	*(*uintptr)(unsafe.Pointer(ppv)) = this
	comAddRef(this)
	return sOK
}

func comAddRef(this uintptr) uintptr {
	h := (*comHeader)(unsafe.Pointer(this))
	h.refs++
	return uintptr(h.refs)
}

func comRelease(this uintptr) uintptr {
	h := (*comHeader)(unsafe.Pointer(this))
	if h.refs > 0 {
		h.refs--
	}
	return uintptr(h.refs)
}

func utf16At(p uintptr, max int) string {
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

func charAt(hr uintptr) error {
	return fmt.Errorf("WebView2 调用失败 (HRESULT 0x%08x)", uint32(hr))
}

// borrowReference takes our own reference on an object the runtime hands to a
// completion handler: that reference is released when Invoke returns.
func borrowReference(obj uintptr) uintptr {
	if obj == 0 {
		return 0
	}
	vtable := *(*uintptr)(unsafe.Pointer(obj))
	if vtable == 0 {
		return 0
	}
	addRef := *(*uintptr)(unsafe.Pointer(vtable + 8))
	if addRef == 0 {
		return 0
	}
	syscall.SyscallN(addRef, obj)
	return obj
}

// --------------------------------------------------------------- interfaces --

type environmentVtbl struct {
	iUnknownVtbl
	CreateCoreWebView2Controller     comProc
	CreateWebResourceResponse        comProc
	GetBrowserVersionString          comProc
	AddNewBrowserVersionAvailable    comProc
	RemoveNewBrowserVersionAvailable comProc
}

type Environment struct {
	vtbl *environmentVtbl
}

func (e *Environment) Release() {
	if e != nil && e.vtbl != nil {
		syscall.SyscallN(uintptr(e.vtbl.Release), uintptr(unsafe.Pointer(e)))
	}
}

// BrowserVersion returns the runtime version string.
func (e *Environment) BrowserVersion() string {
	var p uintptr
	r, _, _ := syscall.SyscallN(uintptr(e.vtbl.GetBrowserVersionString),
		uintptr(unsafe.Pointer(e)), uintptr(unsafe.Pointer(&p)))
	if int32(uint32(r)) < 0 || p == 0 {
		return ""
	}
	defer kvhost.CoTaskMemFree(p)
	return utf16At(p, 256)
}

// Rect is a Win32 rectangle.
type Rect struct {
	Left, Top, Right, Bottom int32
}

// Controller drives one WebView2 view inside a parent HWND.
type Controller struct {
	vtbl *controllerVtbl
}

type controllerVtbl struct {
	iUnknownVtbl
	GetIsVisible                      comProc
	PutIsVisible                      comProc
	GetBounds                         comProc
	PutBounds                         comProc
	GetZoomFactor                     comProc
	PutZoomFactor                     comProc
	AddZoomFactorChanged              comProc
	RemoveZoomFactorChanged           comProc
	SetBoundsAndZoomFactor            comProc
	MoveFocus                         comProc
	AddMoveFocusRequested             comProc
	RemoveMoveFocusRequested          comProc
	AddGotFocus                       comProc
	RemoveGotFocus                    comProc
	AddLostFocus                      comProc
	RemoveLostFocus                   comProc
	AddAcceleratorKeyPressed          comProc
	RemoveAcceleratorKeyPressed       comProc
	GetParentWindow                   comProc
	PutParentWindow                   comProc
	NotifyParentWindowPositionChanged comProc
	Close                             comProc
	GetCoreWebView2                   comProc
}

func (c *Controller) PutBounds(r Rect) {
	if c == nil {
		return
	}
	syscall.SyscallN(uintptr(c.vtbl.PutBounds), uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&r)))
}

func (c *Controller) PutIsVisible(visible bool) {
	if c == nil {
		return
	}
	v := uintptr(0)
	if visible {
		v = 1
	}
	syscall.SyscallN(uintptr(c.vtbl.PutIsVisible), uintptr(unsafe.Pointer(c)), v)
}

func (c *Controller) MoveFocus(reason uint32) {
	if c == nil {
		return
	}
	syscall.SyscallN(uintptr(c.vtbl.MoveFocus), uintptr(unsafe.Pointer(c)), uintptr(reason))
}

func (c *Controller) NotifyParentWindowPositionChanged() {
	if c == nil {
		return
	}
	syscall.SyscallN(uintptr(c.vtbl.NotifyParentWindowPositionChanged), uintptr(unsafe.Pointer(c)))
}

func (c *Controller) Close() {
	if c == nil {
		return
	}
	syscall.SyscallN(uintptr(c.vtbl.Close), uintptr(unsafe.Pointer(c)))
}

// Core returns the ICoreWebView2 behind the controller.
func (c *Controller) Core() *WebView {
	if c == nil {
		return nil
	}
	var view *WebView
	syscall.SyscallN(uintptr(c.vtbl.GetCoreWebView2), uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&view)))
	return view
}

// WebView is the page itself.
type WebView struct {
	vtbl *webViewVtbl
}

type webViewVtbl struct {
	iUnknownVtbl
	GetSettings                            comProc
	GetSource                              comProc
	Navigate                               comProc
	NavigateToString                       comProc
	AddNavigationStarting                  comProc
	RemoveNavigationStarting               comProc
	AddContentLoading                      comProc
	RemoveContentLoading                   comProc
	AddSourceChanged                       comProc
	RemoveSourceChanged                    comProc
	AddHistoryChanged                      comProc
	RemoveHistoryChanged                   comProc
	AddNavigationCompleted                 comProc
	RemoveNavigationCompleted              comProc
	AddFrameNavigationStarting             comProc
	RemoveFrameNavigationStarting          comProc
	AddFrameNavigationCompleted            comProc
	RemoveFrameNavigationCompleted         comProc
	AddScriptDialogOpening                 comProc
	RemoveScriptDialogOpening              comProc
	AddPermissionRequested                 comProc
	RemovePermissionRequested              comProc
	AddProcessFailed                       comProc
	RemoveProcessFailed                    comProc
	AddScriptToExecuteOnDocumentCreated    comProc
	RemoveScriptToExecuteOnDocumentCreated comProc
	ExecuteScript                          comProc
	CapturePreview                         comProc
	Reload                                 comProc
	PostWebMessageAsJSON                   comProc
	PostWebMessageAsString                 comProc
	AddWebMessageReceived                  comProc
	RemoveWebMessageReceived               comProc
	CallDevToolsProtocolMethod             comProc
	GetBrowserProcessID                    comProc
	GetCanGoBack                           comProc
	GetCanGoForward                        comProc
	GoBack                                 comProc
	GoForward                              comProc
	GetDevToolsProtocolEventReceiver       comProc
	Stop                                   comProc
	AddNewWindowRequested                  comProc
	RemoveNewWindowRequested               comProc
	AddDocumentTitleChanged                comProc
	RemoveDocumentTitleChanged             comProc
	GetDocumentTitle                       comProc
	AddHostObjectToScript                  comProc
	RemoveHostObjectFromScript             comProc
	OpenDevToolsWindow                     comProc
	AddContainsFullScreenElementChanged    comProc
	RemoveContainsFullScreenElementChanged comProc
	GetContainsFullScreenElement           comProc
	AddWebResourceRequested                comProc
	RemoveWebResourceRequested             comProc
	AddWebResourceRequestedFilter          comProc
	RemoveWebResourceRequestedFilter       comProc
	AddWindowCloseRequested                comProc
	RemoveWindowCloseRequested             comProc
}

func (w *WebView) Navigate(url string) error {
	if w == nil {
		return errors.New("WebView2 未就绪")
	}
	u, err := syscall.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	r, _, _ := syscall.SyscallN(uintptr(w.vtbl.Navigate),
		uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(u)))
	if int32(uint32(r)) < 0 {
		return charAt(r)
	}
	return nil
}

func (w *WebView) Reload() {
	if w != nil {
		syscall.SyscallN(uintptr(w.vtbl.Reload), uintptr(unsafe.Pointer(w)))
	}
}

func (w *WebView) DocumentTitle() string {
	if w == nil {
		return ""
	}
	var p uintptr
	syscall.SyscallN(uintptr(w.vtbl.GetDocumentTitle), uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&p)))
	if p == 0 {
		return ""
	}
	defer kvhost.CoTaskMemFree(p)
	return utf16At(p, 512)
}

func (w *WebView) SourceURL() string {
	if w == nil {
		return ""
	}
	var p uintptr
	syscall.SyscallN(uintptr(w.vtbl.GetSource), uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&p)))
	if p == 0 {
		return ""
	}
	defer kvhost.CoTaskMemFree(p)
	return utf16At(p, 2048)
}

// ExecuteScript runs JavaScript in the page; failures are ignored.
func (w *WebView) ExecuteScript(script string) {
	if w == nil {
		return
	}
	js, err := syscall.UTF16PtrFromString(script)
	if err != nil {
		return
	}
	handler := &scriptHandler{refs: 1}
	handler.vtbl = &scriptHandlerTable
	keepAlive(handler)
	syscall.SyscallN(uintptr(w.vtbl.ExecuteScript),
		uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(js)), uintptr(unsafe.Pointer(handler)))
}

// Settings is ICoreWebView2Settings.
func (w *WebView) Settings() *Settings {
	if w == nil {
		return nil
	}
	var s *Settings
	syscall.SyscallN(uintptr(w.vtbl.GetSettings), uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&s)))
	return s
}

type Settings struct {
	vtbl *settingsVtbl
}

type settingsVtbl struct {
	iUnknownVtbl
	GetIsScriptEnabled                comProc
	PutIsScriptEnabled                comProc
	GetIsWebMessageEnabled            comProc
	PutIsWebMessageEnabled            comProc
	GetAreDefaultScriptDialogsEnabled comProc
	PutAreDefaultScriptDialogsEnabled comProc
	GetIsStatusBarEnabled             comProc
	PutIsStatusBarEnabled             comProc
	GetAreDevToolsEnabled             comProc
	PutAreDevToolsEnabled             comProc
	GetAreDefaultContextMenusEnabled  comProc
	PutAreDefaultContextMenusEnabled  comProc
	GetAreHostObjectsAllowed          comProc
	PutAreHostObjectsAllowed          comProc
	GetIsZoomControlEnabled           comProc
	PutIsZoomControlEnabled           comProc
	GetIsBuiltInErrorPageEnabled      comProc
	PutIsBuiltInErrorPageEnabled      comProc
}

func (s *Settings) put(proc comProc, value bool) {
	if s == nil {
		return
	}
	v := uintptr(0)
	if value {
		v = 1
	}
	syscall.SyscallN(uintptr(proc), uintptr(unsafe.Pointer(s)), v)
}

func (s *Settings) DisableDevTools() { s.put(s.vtbl.PutAreDevToolsEnabled, false) }
func (s *Settings) HideStatusBar()   { s.put(s.vtbl.PutIsStatusBarEnabled, false) }
func (s *Settings) KeepContextMenus(enabled bool) {
	s.put(s.vtbl.PutAreDefaultContextMenusEnabled, enabled)
}
func (s *Settings) KeepZoom(enabled bool) { s.put(s.vtbl.PutIsZoomControlEnabled, enabled) }

// ---------------------------------------------------------------- handlers --

type envHandlerVtbl struct {
	iUnknownVtbl
	Invoke comProc
}

type envHandler struct {
	vtbl *envHandlerVtbl
	refs int32
	hr   uintptr
	env  *Environment
	done uint32
}

var envHandlerTable = envHandlerVtbl{
	iUnknownVtbl: iUnknownVtbl{
		QueryInterface: comProc(syscall.NewCallback(comQueryInterface)),
		AddRef:         comProc(syscall.NewCallback(comAddRef)),
		Release:        comProc(syscall.NewCallback(comRelease)),
	},
	Invoke: comProc(syscall.NewCallback(envInvoke)),
}

func envInvoke(this, hr, env uintptr) uintptr {
	h := (*envHandler)(unsafe.Pointer(this))
	h.hr = hr
	h.env = (*Environment)(unsafe.Pointer(borrowReference(env)))
	h.done = 1
	return sOK
}

type ctrlHandlerVtbl struct {
	iUnknownVtbl
	Invoke comProc
}

type ctrlHandler struct {
	vtbl *ctrlHandlerVtbl
	refs int32
	hr   uintptr
	ctrl *Controller
	done uint32
}

var ctrlHandlerTable = ctrlHandlerVtbl{
	iUnknownVtbl: iUnknownVtbl{
		QueryInterface: comProc(syscall.NewCallback(comQueryInterface)),
		AddRef:         comProc(syscall.NewCallback(comAddRef)),
		Release:        comProc(syscall.NewCallback(comRelease)),
	},
	Invoke: comProc(syscall.NewCallback(ctrlInvoke)),
}

func ctrlInvoke(this, hr, ctrl uintptr) uintptr {
	h := (*ctrlHandler)(unsafe.Pointer(this))
	h.hr = hr
	h.ctrl = (*Controller)(unsafe.Pointer(borrowReference(ctrl)))
	h.done = 1
	return sOK
}

type scriptHandlerVtbl struct {
	iUnknownVtbl
	Invoke comProc
}

type scriptHandler struct {
	vtbl *scriptHandlerVtbl
	refs int32
	done bool
	hr   uintptr
}

var scriptHandlerTable = scriptHandlerVtbl{
	iUnknownVtbl: iUnknownVtbl{
		QueryInterface: comProc(syscall.NewCallback(comQueryInterface)),
		AddRef:         comProc(syscall.NewCallback(comAddRef)),
		Release:        comProc(syscall.NewCallback(comRelease)),
	},
	Invoke: comProc(syscall.NewCallback(scriptInvoke)),
}

func scriptInvoke(this, hr, result uintptr) uintptr {
	h := (*scriptHandler)(unsafe.Pointer(this))
	h.hr, h.done = hr, true
	return sOK
}

// AddDocumentScript installs the manager before the launcher's first fetch,
// and on reloads. Wait for registration before navigating.
func (w *WebView) AddDocumentScript(script string) error {
	js, err := syscall.UTF16PtrFromString(script)
	if err != nil {
		return err
	}
	h := &scriptHandler{vtbl: &scriptHandlerTable, refs: 1}
	keepAlive(h)
	r, _, _ := syscall.SyscallN(uintptr(w.vtbl.AddScriptToExecuteOnDocumentCreated),
		uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(js)), uintptr(unsafe.Pointer(h)))
	if int32(uint32(r)) < 0 {
		return charAt(r)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !h.done {
		kvhost.PumpMessages()
		if time.Now().After(deadline) {
			return errors.New("注册管理器页面脚本超时")
		}
		kvhost.SleepMS(5)
	}
	if int32(uint32(h.hr)) < 0 {
		return charAt(h.hr)
	}
	return nil
}

// --------------------------------------------------------------- creation --

// CreateEnvironment starts a WebView2 environment. The completion handler runs
// on this thread's message queue, so it is pumped while waiting.
func CreateEnvironment(rt RuntimeInfo, userDataDir string) (*Environment, error) {
	if err := os.MkdirAll(userDataDir, 0o755); err != nil {
		return nil, err
	}
	client := syscall.NewLazyDLL(rt.ClientDLL)
	if err := client.Load(); err != nil {
		return nil, fmt.Errorf("加载 %s 失败: %w", rt.ClientDLL, err)
	}
	create := client.NewProc("CreateWebViewEnvironmentWithOptionsInternal")

	h := &envHandler{refs: 1}
	h.vtbl = &envHandlerTable
	keepAlive(h)

	folder, err := syscall.UTF16PtrFromString(userDataDir)
	if err != nil {
		return nil, err
	}
	r, _, _ := create.Call(
		1,                // fromClientDll
		uintptr(rt.Type), // installed runtime
		uintptr(unsafe.Pointer(folder)),
		0, // no options object: arguments come from the env var
		uintptr(unsafe.Pointer(h)))
	if int32(uint32(r)) < 0 {
		return nil, charAt(r)
	}
	deadline := time.Now().Add(60 * time.Second)
	for h.done == 0 {
		kvhost.PumpMessages()
		if time.Now().After(deadline) {
			return nil, errors.New("创建 WebView2 环境超时")
		}
		kvhost.SleepMS(5)
	}
	if int32(uint32(h.hr)) < 0 {
		return nil, charAt(h.hr)
	}
	if h.env == nil {
		return nil, errors.New("WebView2 环境为空")
	}
	return h.env, nil
}

// CreateController attaches a WebView2 view to a parent window.
func (e *Environment) CreateController(parent uintptr) (*Controller, error) {
	if e == nil {
		return nil, errors.New("WebView2 环境未创建")
	}
	h := &ctrlHandler{refs: 1}
	h.vtbl = &ctrlHandlerTable
	keepAlive(h)
	r, _, _ := syscall.SyscallN(uintptr(e.vtbl.CreateCoreWebView2Controller),
		uintptr(unsafe.Pointer(e)), parent, uintptr(unsafe.Pointer(h)))
	if int32(uint32(r)) < 0 {
		return nil, charAt(r)
	}
	deadline := time.Now().Add(60 * time.Second)
	for h.done == 0 {
		kvhost.PumpMessages()
		if time.Now().After(deadline) {
			return nil, errors.New("创建 WebView2 控制器超时")
		}
		kvhost.SleepMS(5)
	}
	if int32(uint32(h.hr)) < 0 {
		return nil, charAt(h.hr)
	}
	if h.ctrl == nil {
		return nil, errors.New("WebView2 控制器为空")
	}
	return h.ctrl, nil
}
