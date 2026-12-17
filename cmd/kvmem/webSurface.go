package main

// The embedded console pages: the console's own chat (/chat/view/) and the
// launcher/monitor (/monitor/#config). One surface at a time: it is created
// when a page opens and destroyed when the page is left or rebuilt (F5).

import (
	_ "embed"
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"kvmemdesktop/internal/kvhost"
	"kvmemdesktop/internal/webhost"
)

const (
	consoleIdle = iota
	consoleLoading
	consoleReady
	consoleError
)

type webSurface struct {
	container uintptr
	env       *webhost.Environment
	ctrl      *webhost.Controller
	web       *webhost.WebView
	state     int
	errText   string
	url       string
	kind      int
	injected  bool
	tries     int
}

//go:embed manager.js
var managerScript string

func pageScript(kind int) string {
	return managerScript
}

// tick runs the one-time page tweak after the document has loaded.
func (w *webSurface) tick(a *app) {
	if w.state != consoleReady || w.web == nil {
		kvhost.ProcKillTimer.Call(a.hwnd, 3)
		return
	}
	w.tries++
	if !w.injected && w.web.DocumentTitle() != "" {
		w.web.ExecuteScript(pageScript(w.kind))
		w.injected = true
		kvhost.ProcKillTimer.Call(a.hwnd, 3)
		a.logf("web: page ready %s", w.web.SourceURL())
	} else if w.tries > 40 {
		kvhost.ProcKillTimer.Call(a.hwnd, 3)
	}
}

// open shows url, reusing nothing: a different page always rebuilds.
func (w *webSurface) open(a *app, url string) {
	if url == "" {
		w.closePage(a)
		return
	}
	if (w.state == consoleReady || w.state == consoleLoading) && w.kind == a.page {
		return
	}
	if w.state != consoleIdle {
		w.teardown(a)
		w.state = consoleIdle
	}
	w.url = url
	w.kind = a.page
	if a.consolePhaseNow() != phaseReady {
		a.webPending = true
		w.state = consoleIdle
		a.ensureConsole()
		return
	}
	w.state = consoleLoading
	w.errText = ""
	if err := w.setup(a, url); err != nil {
		w.fail(a, err.Error())
		return
	}
	w.state = consoleReady
	w.injected = false
	w.tries = 0
	kvhost.ProcSetTimer.Call(a.hwnd, 3, 300, 0)
	a.logf("web: ready %s", url)
	a.layoutChildren()
	if a.hwnd != 0 {
		procInvalidateRect.Call(a.hwnd, 0, 1)
	}
}

func (w *webSurface) setup(a *app, url string) error {
	rt, err := webhost.FindRuntime()
	if err != nil {
		return err
	}
	w.container = w.createContainer(a)
	if w.container == 0 {
		return errors.New("无法创建网页容器窗口")
	}
	webhost.SetBrowserArguments("--no-first-run --disable-features=msEdgeAutofill,msEdgeSidebarV2 --disable-gpu --disable-gpu-compositing")
	env, err := webhost.CreateEnvironment(rt, kvhost.WebviewDataDir())
	if err != nil {
		return fmt.Errorf("创建 WebView2 环境失败：%v", err)
	}
	w.env = env
	ctrl, err := env.CreateController(w.container)
	if err != nil {
		return fmt.Errorf("创建 WebView2 控制器失败：%v", err)
	}
	w.ctrl = ctrl
	w.web = ctrl.Core()
	if err := w.web.AddDocumentScript(managerScript); err != nil {
		return fmt.Errorf("安装管理器界面失败：%v", err)
	}
	if settings := w.web.Settings(); settings != nil {
		settings.DisableDevTools()
		settings.HideStatusBar()
		settings.KeepContextMenus(true)
		settings.KeepZoom(true)
	}
	w.resize(a)
	ctrl.PutIsVisible(true)
	ctrl.MoveFocus(0)
	if err := w.web.Navigate(url); err != nil {
		return fmt.Errorf("导航失败：%v", err)
	}
	return nil
}

func (w *webSurface) fail(a *app, text string) {
	w.errText = text
	w.state = consoleError
	w.teardown(a)
	a.logf("web: %s", text)
	if a.hwnd != 0 {
		procInvalidateRect.Call(a.hwnd, 0, 1)
	}
}

// close releases everything (used on quit).
func (w *webSurface) close(a *app) {
	if w.state == consoleIdle && w.container == 0 {
		return
	}
	w.teardown(a)
	w.state = consoleIdle
	w.errText = ""
	releaseMemory()
	a.logf("web: closed")
}

// closePage releases the surface but keeps it ready for another page.
func (w *webSurface) closePage(a *app) {
	if w.state == consoleIdle && w.container == 0 {
		return
	}
	w.teardown(a)
	w.state = consoleIdle
	w.errText = ""
	releaseMemory()
	a.logf("web: released")
}

func (w *webSurface) teardown(a *app) {
	kvhost.ProcKillTimer.Call(a.hwnd, 3)
	if w.ctrl != nil {
		w.ctrl.Close()
		w.ctrl = nil
	}
	w.web = nil
	if w.env != nil {
		w.env.Release()
		w.env = nil
	}
	if w.container != 0 {
		kvhost.DestroyWindow(w.container)
		w.container = 0
	}
}

// rebuild is the F5 path: tear everything down and create it again.
func (w *webSurface) rebuild(a *app) {
	if w.state == consoleLoading {
		return
	}
	a.logf("web: rebuild requested")
	w.teardown(a)
	w.state = consoleIdle
	releaseMemory()
	w.open(a, a.pageURL())
}

func (w *webSurface) createContainer(a *app) uintptr {
	class, err := syscall.UTF16PtrFromString("STATIC")
	if err != nil {
		return 0
	}
	instance, _, _ := kvhost.ProcGetModuleHandleW.Call(0)
	client := kvhost.ClientRect(a.hwnd)
	layout := a.titleLayout(client.Right)
	const (
		wsChild        = 0x40000000
		wsVisible      = 0x10000000
		wsClipChildren = 0x02000000
	)
	h, _, _ := kvhost.ProcCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(class)), 0,
		wsChild|wsVisible|wsClipChildren,
		uintptr(a.px(12)), uintptr(layout.height+a.px(10)),
		uintptr(client.Right-a.px(24)), uintptr(client.Bottom-layout.height-a.px(20)),
		a.hwnd, 0, instance, 0)
	return h
}

// layout keeps the container sized for the current page.
func (w *webSurface) layout(a *app, client kvhost.WinRect, top int32) {
	if w.container == 0 {
		return
	}
	x := a.px(12)
	y := top + a.px(10)
	right := client.Right - a.px(12)
	width := right - x
	height := client.Bottom - y - a.px(10)
	if width < a.px(200) {
		width = a.px(200)
	}
	if height < a.px(120) {
		height = a.px(120)
	}
	kvhost.ProcSetWindowPos.Call(w.container, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), swpNoZOrder|swpNoActivate)
	w.resize(a)
}

func (w *webSurface) resize(a *app) {
	if w.container == 0 || w.ctrl == nil {
		return
	}
	inner := kvhost.ClientRect(w.container)
	w.ctrl.PutBounds(webhost.Rect{Left: 0, Top: 0, Right: inner.Right, Bottom: inner.Bottom})
}

func (w *webSurface) title(a *app) string {
	if w.web == nil {
		return ""
	}
	return w.web.DocumentTitle()
}

func (w *webSurface) source(a *app) string {
	if w.web == nil {
		return ""
	}
	return w.web.SourceURL()
}
