package main

// KVMem Manager embeds the launcher, monitoring and logs in a system window.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"kvmemdesktop/internal/kvapi"
	"kvmemdesktop/internal/kvhost"
)

const appName = "KVMem"

// appVersion is reported by --version and --self-test.
const appVersion = "1.3.0-manager"

const (
	wmAppTray    = kvhost.WmApp + 1
	wmAppState   = kvhost.WmApp + 2
	wmAppConsole = kvhost.WmApp + 4

	wmMouseMove     = 0x0200
	wmShowWindowMsg = 0x0018
	wmKeyDownMsg    = 0x0100
	scMinimize      = 0xF020

	vkEscape = 0x1B
	vkTab    = 0x09
	vkF5     = 0x74
	vk1      = 0x31
	vk2      = 0x32
)

const pageConsole = 0

// The console is connected after the window is up, never before it.
const (
	phaseIdle = iota
	phaseStarting
	phaseReady
	phaseFailed
)

type app struct {
	hwnd uintptr

	settings   kvhost.Settings
	root       string
	apiMu      sync.Mutex
	api        *kvapi.Client
	port       int
	language   string
	consoleURL string
	draft      json.RawMessage

	consolePhase int
	consoleErr   string
	webPending   bool

	dpi   int32
	scale float32
	fonts *fontSet

	ui struct {
		hover   int
		pressed int
	}

	mu sync.Mutex
	m  metrics

	page int
	web  webSurface

	sideX int32
	sideY int32
	sideW int32
	sideH int32

	retryRect kvhost.WinRect

	tray       trayIcon
	pollCancel context.CancelFunc
	status     string
	statusAt   time.Time

	smoke       bool
	renderShot  bool
	shotLive    string
	webTest     string
	ticks       int
	quitting    bool
	minimized   bool
	lastMessage uintptr
}

func (a *app) maximized() bool { return kvhost.IsZoomed(a.hwnd) }

func (a *app) serviceState() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.m.state
}

func (a *app) setStatus(text string) {
	a.status = text
	a.statusAt = time.Now()
	if a.hwnd != 0 {
		procInvalidateRect.Call(a.hwnd, 0, 1)
	}
}

func (a *app) logf(format string, args ...any) {
	kvhost.LogTo(kvhost.PanelLogPath(), format, args...)
}

type flags struct {
	selfTest      bool
	smoke         bool
	renderShot    string
	consoleURL    string
	shotLive      string
	webTest       string
	page          string
	allowMultiple bool
	version       bool
}

func parseFlags(args []string) flags {
	var f flags
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--version", "-v":
			f.version = true
		case "--page":
			if i+1 < len(args) {
				f.page = args[i+1]
				i++
			}
		case "--self-test":
			f.selfTest = true
		case "--smoke":
			f.smoke = true
		case "--allow-multiple":
			f.allowMultiple = true
		case "--render-shot":
			if i+1 < len(args) {
				f.renderShot = args[i+1]
				i++
			}
		case "--console-url":
			if i+1 < len(args) {
				f.consoleURL = args[i+1]
				i++
			}
		case "--shot-live":
			if i+1 < len(args) {
				f.shotLive = args[i+1]
				f.smoke = true
				i++
			}
		case "--web-test":
			if i+1 < len(args) {
				f.webTest = args[i+1]
				f.smoke = true
				i++
			}
		}
	}
	return f
}

func main() {
	runtime.LockOSThread()
	f := parseFlags(os.Args[1:])
	if f.version {
		printLine(fmt.Sprintf("%s native desktop client %s", appName, appVersion))
		os.Exit(0)
	}
	if f.selfTest {
		os.Exit(selfTest(f))
	}
	os.Exit(run(f))
}

// printLine writes to stdout, falling back to the parent console for a
// windowsgui build whose stdout is not connected to anything.
func printLine(text string) {
	if _, err := fmt.Fprintln(os.Stdout, text); err == nil {
		return
	}
	kvhost.AttachParentConsole()
	_, _ = fmt.Fprintln(os.Stdout, text)
}

// ------------------------------------------------------------------ startup --

func run(f flags) int {
	kvhost.AttachParentConsole()

	owner, first := acquireSingleInstance(f.allowMultiple || f.selfTest || f.renderShot != "")
	if !first {
		kvhost.LogTo(kvhost.PanelLogPath(), "another instance is running; woke it and exiting")
		return 0
	}
	if owner != nil {
		defer owner.release()
	}

	if err := os.MkdirAll(kvhost.AppDataDir(), 0o755); err != nil {
		messageBox(appName, "无法创建数据目录："+kvhost.AppDataDir())
		return 1
	}
	a := &app{smoke: f.smoke, renderShot: f.renderShot != "", consoleURL: f.consoleURL,
		shotLive: f.shotLive, webTest: f.webTest}
	if f.page == "console" {
		a.page = pageConsole
	}
	a.logf("starting %s (smoke=%t web=%q)", appVersion, a.smoke, a.webTest)

	if kvhost.CoInitialize() {
		defer kvhost.CoUninitialize()
	}
	kvhost.EnableHighDPIAwareness()

	s := kvhost.LoadSettings()
	root := s.PackageRoot
	// Explicit URLs are also used for frontend-only verification without an
	// installed inference package. Normal launches still select the package.
	if f.consoleURL == "" {
		var ok bool
		root, ok = kvhost.LocatePackage(&s)
		if !ok {
			return 1
		}
	}
	a.settings = s
	a.root = root
	a.language = s.Language
	a.logf("package %s port=%d console-url=%q", root, s.Port, f.consoleURL)

	if f.renderShot != "" {
		a.port = s.Port
		a.m = demoMetrics()
	}

	panelApp = a
	a.dpi = 96
	a.setScale()
	// The legacy manager's black Strata mark is embedded in the executable, so
	// the window (taskbar, Alt-Tab, previews) and the tray all use it.
	icon := kvhost.LoadAppIcon()
	if icon == 0 {
		icon = kvhost.LoadIconFromFile(filepath.Join(root, "ui", "dist", "favicon.ico"))
	}
	if code := kvhost.RegisterWindowClass(className, 0x0001|0x0002, icon,
		syscall.NewCallback(windowProcTrampoline), 6); code != 0 {
		a.logf("RegisterClassExW failed: %d", code)
		messageBox(appName, "窗口类注册失败。")
		return 1
	}

	x, y, w, h := s.PanelX, s.PanelY, s.PanelWidth, s.PanelHeight
	if w < 640 || h < 480 {
		w, h = 1280, 820
	}
	if x == 0 && y == 0 {
		x = int((kvhost.ScreenWidth() - int32(w)) / 2)
		y = int((kvhost.ScreenHeight() - int32(h)) / 3)
		if x < 0 {
			x = 0
		}
		if y < 0 {
			y = 0
		}
	}
	a.hwnd = createPanelWindow(icon, className, "KVMem", int32(x), int32(y), int32(w), int32(h))
	if a.hwnd == 0 {
		a.logf("CreateWindowExW failed")
		messageBox(appName, "窗口创建失败。")
		return 1
	}
	kvhost.SetWindowIcon(a.hwnd, icon)
	a.dpi = kvhost.DpiForWindow(a.hwnd)
	a.setScale()
	a.applySystemTheme()
	kvhost.ProcSetWindowPos.Call(a.hwnd, 0, 0, 0, 0, 0, 0x0037)
	a.layoutChildren()
	a.logf("window %#x at %d,%d %dx%d dpi=%d", a.hwnd, x, y, w, h, a.dpi)

	if a.renderShot {
		return a.renderShotTo(f.renderShot)
	}

	// Same black Strata mark for the tray.
	a.tray.add(a.hwnd, icon, "KVMem")
	if s.StartHidden {
		kvhost.ShowWindow(a.hwnd, kvhost.SwShowNormal)
		a.hideToTray(true)
	} else {
		a.showWindow()
	}
	a.logf("window shown")
	// The window is up: connect (or start) the console from here, never before.
	if a.smoke {
		a.connectConsoleSync()
	}
	a.ensureConsole()
	if a.smoke {
		kvhost.ProcSetTimer.Call(a.hwnd, 1, 3000, 0)
	}

	var message kvhost.Msg
	for {
		r, _, _ := kvhost.ProcGetMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(uint32(r)) <= 0 {
			break
		}
		// Shortcuts must work even while the WebView2 child has focus: the
		// queue belongs to this thread, so intercept before dispatching.
		if message.Message == wmKeyDownMsg && a.handleShortcut(message.Wparam) {
			continue
		}
		kvhost.ProcTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		kvhost.ProcDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
	}
	a.web.close(a)
	a.tray.remove()
	a.stopPolling()
	a.logf("exit")
	return 0
}

// handleShortcut consumes global keyboard shortcuts; it returns true when the
// message must not be dispatched.
func (a *app) handleShortcut(key uintptr) bool {
	switch key {
	case vkF5:
		a.web.rebuild(a)
		return true
	}
	return false
}

func (a *app) setScale() {
	a.scale = float32(a.dpi) / 96.0
	if a.fonts != nil {
		a.fonts.close()
	}
	a.fonts = newFonts(a.dpi)
}

// client returns the console client, or nil while it is not connected.
func (a *app) client() *kvapi.Client {
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	return a.api
}

func (a *app) consolePort() int {
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	return a.port
}

func (a *app) draftConfig() json.RawMessage {
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	return append(json.RawMessage(nil), a.draft...)
}

func (a *app) setClient(client *kvapi.Client, draft json.RawMessage, port int) {
	a.apiMu.Lock()
	a.api = client
	if draft != nil {
		a.draft = draft
	}
	if port > 0 {
		a.port = port
	}
	a.apiMu.Unlock()
}

func (a *app) consolePhaseNow() int {
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	return a.consolePhase
}

func (a *app) setPhase(phase int, errText string) {
	a.apiMu.Lock()
	a.consolePhase = phase
	a.consoleErr = errText
	a.apiMu.Unlock()
}

func (a *app) isQuitting() bool { return a.quitting }

// ensureConsole starts or reuses the console in the background.
func (a *app) ensureConsole() {
	switch a.consolePhaseNow() {
	case phaseStarting, phaseReady:
		return
	}
	a.setPhase(phaseStarting, "")
	a.setStatus("正在启动本地控制台…")
	a.logf("starting console")
	go a.connectWorker()
}

func (a *app) connectWorker() {
	client, draft, port, err := a.connectBlocking()
	if err != nil {
		a.logf("console: %v", err)
		a.setPhase(phaseFailed, err.Error())
		if a.hwnd != 0 {
			kvhost.PostMessage(a.hwnd, wmAppConsole, 0, 0)
		}
		return
	}
	a.setClient(client, draft, port)
	a.setPhase(phaseReady, "")
	a.logf("console ready on port %d", port)
	if a.hwnd != 0 {
		kvhost.PostMessage(a.hwnd, wmAppConsole, 0, 0)
	}
}

// connectConsoleSync is the deterministic path used by the automated tests.
func (a *app) connectConsoleSync() {
	client, draft, port, err := a.connectBlocking()
	if err != nil {
		a.logf("console: %v", err)
		a.setPhase(phaseFailed, err.Error())
		a.setStatus(err.Error())
		return
	}
	a.setClient(client, draft, port)
	a.setPhase(phaseReady, "")
	a.logf("console ready on port %d", port)
	a.pollOnce()
	a.web.open(a, a.pageURL())
}

func (a *app) connectBlocking() (*kvapi.Client, json.RawMessage, int, error) {
	if a.consoleURL != "" {
		client := &kvapi.Client{Base: a.consoleURL}
		info, err := client.Info()
		if err != nil {
			return nil, nil, 0, fmt.Errorf("控制台连接失败：%v", err)
		}
		client.Token = info.Token
		return client, info.Draft, a.settings.Port, nil
	}
	if client, info, port, found := a.findConsole(); found {
		a.logf("reusing console on port %d", port)
		return client, info.Draft, port, nil
	}
	port := kvapi.PickPort(a.settings.Port)
	a.logf("starting console on port %d", port)
	cmd, err := kvhost.StartConsole(a.root, port, a.language, kvhost.ConsoleLogPath())
	if err != nil {
		return nil, nil, 0, fmt.Errorf("无法启动本地控制台：%v", err)
	}
	go func() { _ = cmd.Wait() }()
	base := kvapi.BaseForPort(port)
	a.logf("waiting for console on %s", base)
	started := time.Now()
	client, info, err := kvapi.WaitConsole(base, 120*time.Second, a.isQuitting)
	if err != nil {
		a.logf("wait console failed after %s: %v", time.Since(started).Round(time.Millisecond), err)
		return nil, nil, 0, fmt.Errorf("本地控制台没有启动成功，详见 %s", kvhost.ConsoleLogPath())
	}
	a.logf("console answered after %s", time.Since(started).Round(time.Millisecond))
	return &client, info.Draft, port, nil
}

// findConsole reuses a running console of this installation. When the preferred
// port is free there is nothing to find, so the (slow) port scan is skipped.
func (a *app) findConsole() (*kvapi.Client, kvapi.Info, int, bool) {
	if kvapi.PortFree(a.settings.Port) {
		return nil, kvapi.Info{}, 0, false
	}
	client, info, port, found := kvapi.FindConsole(a.root, a.settings.Port)
	if found {
		return client, info, port, true
	}
	return nil, kvapi.Info{}, 0, false
}

// onConsoleReady runs on the UI thread after the connector finished.
func (a *app) onConsoleReady() {
	phase := a.consolePhaseNow()
	a.apiMu.Lock()
	errText := a.consoleErr
	a.apiMu.Unlock()
	switch phase {
	case phaseReady:
		a.setStatus("")
		a.pollOnce()
		a.web.open(a, a.pageURL())
	case phaseFailed:
		a.setStatus(errText)
		a.web.state = consoleError
		a.web.errText = errText
	}
	if a.hwnd != 0 {
		procInvalidateRect.Call(a.hwnd, 0, 1)
	}
}

// pageURL is the console page shown by the current tab.
func (a *app) pageURL() string {
	client := a.client()
	if client == nil {
		return ""
	}
	return client.Base + "/monitor/#config"
}

// ------------------------------------------------------------------- pages --

func (a *app) switchPage(page int) {
	if page == a.page {
		return
	}
	a.page = page
	a.web.closePage(a)
	a.web.open(a, a.pageURL())
	a.layoutChildren()
	if a.hwnd != 0 {
		procInvalidateRect.Call(a.hwnd, 0, 0)
	}
	a.logf("page -> %d (last msg %#x)", page, a.lastMessage)
}

// -------------------------------------------------------------- window flow --

func (a *app) showWindow() {
	if a.hwnd == 0 {
		return
	}
	kvhost.ShowWindow(a.hwnd, kvhost.SwShow)
	kvhost.SetForeground(a.hwnd)
	a.startPolling()
}

func (a *app) hideToTray(firstTime bool) {
	if a.hwnd == 0 {
		return
	}
	kvhost.ShowWindow(a.hwnd, 0)
	a.stopPolling()
	releaseMemory()
	a.logf("window hidden")
	if firstTime && !a.settings.TrayHintShown {
		a.tray.balloon("KVMem", "已收进托盘：左键唤回窗口，右键打开菜单。")
		a.settings.TrayHintShown = true
		_ = kvhost.SaveSettings(a.settings)
	}
}

func (a *app) toggleWindow() {
	if kvhost.IsWindowVisible(a.hwnd) {
		a.hideToTray(true)
	} else {
		a.showWindow()
	}
}

func releaseMemory() {
	runtime.GC()
	debug.FreeOSMemory()
	trimWorkingSet()
}

func trimWorkingSet() {
	proc := kvhost.Kernel32.NewProc("SetProcessWorkingSetSize")
	proc.Call(^uintptr(0), ^uintptr(0), ^uintptr(0))
}

func (a *app) quit() {
	if a.quitting {
		return
	}
	a.quitting = true
	state := a.serviceState()
	action := a.settings.CloseAction
	if a.smoke {
		action = "keep"
	}
	if state == "ready" || state == "starting" {
		stop := false
		if action == "ask" {
			switch askQuit() {
			case 2:
				a.quitting = false
				return
			case 6:
				stop = true
			}
		} else if action == "stop" {
			stop = true
		}
		if stop {
			a.stopServiceNow()
		}
	}
	a.saveGeometry()
	a.stopPolling()
	a.web.close(a)
	a.tray.remove()
	kvhost.DestroyWindow(a.hwnd)
}

func (a *app) saveGeometry() {
	if a.hwnd == 0 {
		return
	}
	r := kvhost.WindowRect(a.hwnd)
	if r.Right > r.Left && r.Bottom > r.Top {
		a.settings.PanelX = int(r.Left)
		a.settings.PanelY = int(r.Top)
		a.settings.PanelWidth = int(r.Right - r.Left)
		a.settings.PanelHeight = int(r.Bottom - r.Top)
	}
	a.settings.PanelMaximized = kvhost.IsZoomed(a.hwnd)
	_ = kvhost.SaveSettings(a.settings)
}

// ---------------------------------------------------------------- messages --

func (a *app) onMessage(hwnd, msg, wparam, lparam uintptr) (uintptr, bool) {
	a.lastMessage = msg
	switch msg {
	case 0x001A, 0x031A: // WM_SETTINGCHANGE / WM_THEMECHANGED
		a.applySystemTheme()
		return 0, false
	case wmGetMinMaxInfo:
		if lparam != 0 {
			info := (*minMaxInfo)(unsafe.Pointer(lparam))
			info.ptMinTrackSize = pointT{X: a.px(900), Y: a.px(600)}
		}
		return 0, true
	case wmEraseBkgnd:
		return 1, true
	case wmPaint:
		a.onPaint(hwnd)
		return 0, true
	case kvhost.WmSize:
		a.layoutChildren()
		if wparam == kvhost.SizeMinimized {
			a.minimized = true
			a.stopPolling()
			releaseMemory()
			a.logf("minimized to taskbar; polling stopped")
		} else if a.minimized {
			a.minimized = false
			a.startPolling()
			a.pollOnce()
			a.logf("restored from taskbar; polling resumed")
		}
		procInvalidateRect.Call(hwnd, 0, 0)
		return 0, true
	case kvhost.WmMove:
		if a.web.ctrl != nil {
			a.web.ctrl.NotifyParentWindowPositionChanged()
		}
		procInvalidateRect.Call(hwnd, 0, 0)
		return 0, true
	case wmDPIChanged:
		a.dpi = int32(uint16(wparam & 0xFFFF))
		a.setScale()
		if lparam != 0 {
			rect := (*kvhost.WinRect)(unsafe.Pointer(lparam))
			kvhost.ProcSetWindowPos.Call(hwnd, 0,
				uintptr(rect.Left), uintptr(rect.Top),
				uintptr(rect.Right-rect.Left), uintptr(rect.Bottom-rect.Top), 0x0014)
		}
		a.layoutChildren()
		return 0, true
	case wmShowWindowMsg:
		if wparam != 0 {
			a.startPolling()
			procInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0, true
	case kvhost.WmSysCommand:
		return 0, false
	case wmMouseMove:
		a.onMouseMove(hwnd, lparam)
		return 0, true
	case kvhost.WmMouseLeave:
		a.onMouseLeave(hwnd)
		return 0, true
	case kvhost.WmLButtonDown:
		a.onLButtonDown(hwnd, lparam)
		return 0, true
	case kvhost.WmLButtonUp:
		a.onLButtonUp(hwnd, lparam)
		return 0, true
	case kvhost.WmLButtonDblClk:
		a.onLButtonDown(hwnd, lparam)
		a.onLButtonUp(hwnd, lparam)
		return 0, true
	case kvhost.WmClose:
		a.hideToTray(true)
		return 0, true
	case kvhost.WmDestroy:
		kvhost.ProcPostQuitMessage.Call(0)
		return 0, true
	case kvhost.WmTimer:
		if wparam == 3 {
			a.web.tick(a)
			return 0, true
		}
		if a.smoke && wparam == 1 {
			a.smokeTick(hwnd)
		}
		return 0, true
	case wmAppState:
		procInvalidateRect.Call(hwnd, 0, 0)
		a.updateTrayTip()
		return 0, true
	case wmAppConsole:
		a.onConsoleReady()
		return 0, true
	case wmAppTray:
		a.onTrayMessage(lparam)
		return 0, true
	case kvhost.WmCommand:
		id := int(wparam & 0xFFFF)
		code := int(wparam >> 16)
		if code == 0 {
			a.onCommand(id)
			return 0, true
		}
		return 0, false
	}
	if a.tray.createdMessage != 0 && msg == uintptr(a.tray.createdMessage) {
		a.tray.add(a.hwnd, a.tray.icon, "KVMem")
		return 0, true
	}
	return 0, false
}

func (a *app) onPaint(hwnd uintptr) {
	var ps struct {
		hdc         uintptr
		fErase      int32
		rcPaint     kvhost.WinRect
		fRestore    int32
		fIncUpdate  int32
		rgbReserved [32]byte
	}
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	a.paintAll(hwnd, hdc)
	procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

func (a *app) onCommand(id int) {
	switch id {
	case tabConsole:
		a.switchPage(pageConsole)
	case menuShow:
		a.toggleWindow()
	case btnStart, menuStart:
		a.startService()
	case btnStop, menuStop:
		a.stopService()
	case menuDataDir:
		_ = kvhost.ShellOpen(kvhost.AppDataDir())
	case btnQuit, menuQuit:
		a.quit()
	case btnMin:
		kvhost.ShowWindow(a.hwnd, kvhost.SwMinimize)
	case btnMax:
		if a.maximized() {
			kvhost.ShowWindow(a.hwnd, kvhost.SwRestore)
		} else {
			kvhost.ShowWindow(a.hwnd, kvhost.SwShowMax)
		}
		a.layoutChildren()
	case btnClose:
		a.hideToTray(true)
	}
}

func (a *app) updateTrayTip() {
	m := a.snapshotMetrics()
	text := "KVMem · " + stateLabel(m.state)
	if m.state == "" && a.consolePhaseNow() == phaseStarting {
		text = "KVMem · 启动中"
	} else if m.decode > 0 {
		text = fmt.Sprintf("KVMem · %s · %.1f tok/s", stateLabel(m.state), m.decode)
	}
	a.tray.updateTip(a.hwnd, truncate(text, 120))
}

func truncate(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return text[:max]
}

// ---------------------------------------------------------------- commands --

func (a *app) startService() {
	state := a.serviceState()
	if state == "ready" || state == "starting" {
		a.setStatus("模型已在运行或正在启动。")
		return
	}
	client := a.client()
	if client == nil {
		if a.consolePhaseNow() == phaseStarting {
			a.setStatus("控制台还在启动，请稍候再试。")
		} else {
			a.setStatus("控制台未连接，正在重试…")
			a.ensureConsole()
		}
		return
	}
	a.setStatus("正在启动模型…")
	go func() {
		// The embedded launcher may have saved a newer draft since connection.
		info, err := client.Info()
		if err != nil {
			a.setStatus("读取已保存配置失败：" + err.Error())
			return
		}
		a.setClient(client, info.Draft, 0)
		if err := client.Start(info.Draft); err != nil {
			a.logf("start service: %v", err)
			a.setStatus("启动失败：" + err.Error())
			return
		}
		a.setStatus("")
		a.pollOnce()
	}()
}

func (a *app) stopServiceNow() {
	if client := a.client(); client != nil {
		if err := client.Stop(); err != nil {
			a.logf("stop service: %v", err)
		}
	}
}

func (a *app) stopService() {
	state := a.serviceState()
	if state != "ready" && state != "starting" {
		a.tray.balloon("KVMem", "当前没有正在运行的服务。")
		return
	}
	go func() {
		client := a.client()
		if client == nil {
			return
		}
		if err := client.Stop(); err != nil {
			a.logf("stop service: %v", err)
			a.setStatus("关闭服务失败：" + err.Error())
			return
		}
		a.pollOnce()
	}()
}

func messageBox(title, text string) {
	kvhost.MessageBox(title, text, kvhost.MbOK|kvhost.MbIconError)
}

func askQuit() int {
	title, _ := syscall.UTF16PtrFromString(appName)
	text, _ := syscall.UTF16PtrFromString(
		"模型服务仍在运行。\n\n" +
			"是：停止推理服务并退出\n" +
			"否：保留服务，只退出客户端\n" +
			"取消：不退出")
	if r, _, _ := kvhost.ProcMessageBoxW.Call(0,
		uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 3|0x00000030); r != 0 {
		return int(r)
	}
	return 2
}

// smokeTick scripts the automated checks.
func (a *app) smokeTick(hwnd uintptr) {
	a.ticks++
	m := a.snapshotMetrics()
	a.logf("smoke tick %d: page=%d web=%d state=%s decode=%.1f visible=%t minimized=%t polling=%t",
		a.ticks, a.page, a.web.state, m.state, m.decode, kvhost.IsWindowVisible(hwnd), a.minimized, a.pollCancel != nil)

	if a.webTest != "" {
		switch a.ticks {
		case 1:
			a.switchPage(pageConsole)
		case 2:
			a.logf("web title=%q src=%q", a.web.title(a), a.web.source(a))
		case 3:
			a.web.rebuild(a)
		case 4:
			a.logf("web title after rebuild=%q src=%q", a.web.title(a), a.web.source(a))
			a.captureIfAsked(hwnd, a.webTest)
		case 5:
			a.logf("manager console remains active")
		case 6:
			kvhost.ProcKillTimer.Call(hwnd, 1)
			a.quitting = true
			kvhost.DestroyWindow(hwnd)
		}
		return
	}

	switch a.ticks {
	case 1:
		a.web.rebuild(a)
	case 2:
		kvhost.ShowWindow(hwnd, kvhost.SwMinimize)
	case 3:
		kvhost.ShowWindow(hwnd, kvhost.SwRestore)
		a.captureIfAsked(hwnd, a.shotLive)
	case 4:
		a.hideToTray(false)
	case 5:
		kvhost.ProcKillTimer.Call(hwnd, 1)
		a.quitting = true
		kvhost.DestroyWindow(hwnd)
	}
}

func (a *app) captureIfAsked(hwnd uintptr, path string) {
	if path == "" {
		return
	}
	if err := captureWindow(hwnd, path); err != nil {
		a.logf("capture: %v", err)
		return
	}
	a.logf("captured %s", path)
}
