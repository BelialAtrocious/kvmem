package main

// Self-test and the screenshot mode used to verify the self-drawn UI.

import (
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"

	"kvmemdesktop/internal/kvhost"
	"kvmemdesktop/internal/webhost"
)

// demoMetrics gives the screenshot mode realistic numbers.
func demoMetrics() metrics {
	return metrics{
		connected: true,
		state:     "ready",
		model:     "Qwen4-35B-A3B-Q4_K_M.gguf",
		backend:   "polystrata",
		port:      18199,
		hasGPU:    true,
		gpuName:   "NVIDIA GeForce RTX 5070 Ti",
		gpuUtil:   62,
		gpuUsed:   6.6 * 1024 * 1024 * 1024,
		gpuTotal:  17.0 * 1024 * 1024 * 1024,
		gpuTemp:   61,
		gpuPower:  182,
		cpu:       23,
		ramUsed:   18.6 * 1024 * 1024 * 1024,
		ramTotal:  32 * 1024 * 1024 * 1024,
		decode:    37.4,
		prefill:   412,
		prompt:    18342,
		generated: 2048,
		limit:     262144,
		queued:    1,
		hits:      128,
		misses:    12,
		recent: []recentRow{
			{status: "completed", tokens: 2048, decode: 37.4, elapsed: 58 * time.Second},
			{status: "completed", tokens: 512, decode: 41.2, elapsed: 14 * time.Second},
			{status: "error", tokens: 0, decode: 0, elapsed: 2 * time.Second},
			{status: "completed", tokens: 1024, decode: 35.9, elapsed: 31 * time.Second},
			{status: "disconnected", tokens: 256, decode: 33.1, elapsed: 9 * time.Second},
		},
		history: demoHistory(),
		updated: time.Now(),
	}
}

func demoHistory() []sample {
	out := make([]sample, 0, 60)
	for i := 0; i < 60; i++ {
		value := 30 + 8*float64((i*7)%11)/11
		if i > 40 {
			value += 1.5
		}
		out = append(out, sample{decode: value, prefill: 400})
	}
	return out
}

// selfTest checks the pieces that only break at runtime: window class, layout,
// tray registration, and the WebView2 host.
func selfTest(f flags) int {
	kvhost.AttachParentConsole()
	line := func(format string, args ...any) {
		fmt.Printf(format+"\n", args...)
		kvhost.LogTo(kvhost.PanelLogPath(), "self-test: "+format, args...)
	}
	line("%s %s self-test", appName, appVersion)

	traySize := unsafe.Sizeof(notifyIconData{})
	line("sizeof NOTIFYICONDATAW = %d (want 976)", traySize)
	if traySize != 976 {
		line("FAIL: struct layout mismatch")
		return 1
	}

	if os.Getenv("LOCALAPPDATA") == "" {
		line("FAIL: LOCALAPPDATA is not set")
		return 1
	}

	a := &app{}
	a.dpi = 96
	a.setScale()
	panelApp = a
	icon := kvhost.LoadAppIcon()
	if icon == 0 {
		line("FAIL: embedded application icon")
		return 1
	}
	line("embedded application icon ok")
	classCode := kvhost.RegisterWindowClass(className, 0x0001|0x0002, icon, syscall.NewCallback(windowProcTrampoline), 6)
	if classCode != 0 {
		line("FAIL: RegisterClassExW %d", classCode)
		return 1
	}
	a.hwnd = createPanelWindow(0, className, "KVMem self-test", 0, 0, 1280, 820)
	if a.hwnd == 0 {
		line("FAIL: CreateWindowExW")
		return 1
	}
	defer kvhost.DestroyWindow(a.hwnd)
	a.dpi = kvhost.DpiForWindow(a.hwnd)
	a.setScale()
	line("window ok, dpi = %d", a.dpi)

	a.m = demoMetrics()
	a.layoutChildren()
	line("layout ok: sidebar %d..%d, page=%d web=%d", a.sideX, a.sideX+a.sideW, a.page, a.web.state)
	if a.titleLayout(1280).height <= 0 || len(a.titleLayout(1280).tabs) != 0 {
		line("FAIL: manager toolbar geometry")
		return 1
	}
	if a.pageURL() != "" {
		line("FAIL: page URL without a console")
		return 1
	}

	// WebView2 host: runtime discovery + environment creation + version.
	if !kvhost.CoInitialize() {
		line("FAIL: CoInitializeEx")
		return 1
	}
	if rt, err := webhost.FindRuntime(); err != nil {
		line("FAIL: webview2 runtime: %v", err)
		return 1
	} else {
		line("webview2 runtime %s", rt.Version)
		webhost.SetBrowserArguments("--disable-gpu")
		if env, err := webhost.CreateEnvironment(rt, kvhost.WebviewDataDir()); err != nil {
			line("FAIL: webview2 environment: %v", err)
			return 1
		} else {
			line("webview2 browser %s", env.BrowserVersion())
			env.Release()
		}
	}
	kvhost.CoUninitialize()

	a.tray.add(a.hwnd, icon, "KVMem self-test")
	if !a.tray.added {
		line("FAIL: Shell_NotifyIcon(NIM_ADD)")
		return 1
	}
	line("tray icon ok (TaskbarCreated=%d)", a.tray.createdMessage)

	// The tray must post the same message this window handles, and a click must
	// bring a hidden window back.
	data := a.tray.data(nifMessage | nifIcon | nifTip)
	line("tray callback message %#x (want %#x)", data.uCallbackMessage, wmAppTray)
	if data.uCallbackMessage != uint32(wmAppTray) {
		line("FAIL: tray callback message mismatch")
		return 1
	}
	kvhost.ShowWindow(a.hwnd, kvhost.SwHide)
	kvhost.PostMessage(a.hwnd, wmAppTray, 0, kvhost.WmLButtonUp)
	for i := 0; i < 20; i++ {
		kvhost.PumpMessages()
		if kvhost.IsWindowVisible(a.hwnd) {
			break
		}
		kvhost.SleepMS(10)
	}
	if !kvhost.IsWindowVisible(a.hwnd) {
		line("FAIL: a tray click did not restore the window")
		return 1
	}
	line("tray click restores the window")
	kvhost.ShowWindow(a.hwnd, kvhost.SwHide)
	a.tray.remove()

	a.stopPolling()
	line("SELFTEST OK")
	return 0
}

func classNameOf(hwnd uintptr) string {
	buf := make([]uint16, 128)
	n, _, _ := kvhost.User32.NewProc("GetClassNameW").Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "?"
	}
	return syscall.UTF16ToString(buf[:n])
}

// renderShotTo renders one frame into a bitmap and writes it as a BMP.
func (a *app) renderShotTo(path string) int {
	a.m = demoMetrics()
	a.layoutChildren()
	dc, _, _ := procGetDC.Call(a.hwnd)
	if dc == 0 {
		a.logf("shot: GetDC failed")
		return 1
	}
	defer procReleaseDC.Call(a.hwnd, dc)
	client := kvhost.ClientRect(a.hwnd)
	p := newPaint(a.hwnd, dc, client.Right, client.Bottom, a.dpi)
	a.paintContent(p, client.Right, client.Bottom)
	err := p.shot(path)
	p.close()
	if err != nil {
		a.logf("shot: %v", err)
		fmt.Println("FAIL shot:", err)
		return 1
	}
	fmt.Printf("wrote %s (%dx%d)\n", path, client.Right, client.Bottom)
	a.logf("wrote %s (%dx%d)", path, client.Right, client.Bottom)
	return 0
}
