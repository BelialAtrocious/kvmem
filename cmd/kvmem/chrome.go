package main

// Borderless window with a self-drawn title bar: non-client area removal, hit
// testing for drag/resize, and maximize geometry that respects the work area.

import (
	"unsafe"

	"kvmemdesktop/internal/kvhost"
)

const (
	wmNCCalcSize      = 0x0083
	wmNCHitTest       = 0x0084
	wmNCActivate      = 0x0086
	wmGetMinMaxInfo   = 0x0024
	wmNCLButtonDblClk = 0x00A3
	wmPaint           = 0x000F
	wmEraseBkgnd      = 0x0014
	wmSetCursor       = 0x0020
	wmActivate        = 0x0006
	wmDPIChanged      = 0x02E0
	wmKeyDown         = 0x0100
	wmNCLButtonDown   = 0x00A1
	wmNCRButtonDown   = 0x00A4
	wmCancelMode      = 0x001F

	htClient      = 1
	htCaption     = 2
	htLeft        = 10
	htRight       = 11
	htTop         = 12
	htTopLeft     = 13
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17

	smCXSizeFrame    = 32
	smCYSizeFrame    = 33
	smCXPaddedBorder = 92

	monitorDefaultToNearest = 2
)

var (
	procScreenToClient    = kvhost.User32.NewProc("ScreenToClient")
	procGetMonitorInfoW   = kvhost.User32.NewProc("GetMonitorInfoW")
	procMonitorFromWindow = kvhost.User32.NewProc("MonitorFromWindow")
	procGetSystemMetrics  = kvhost.User32.NewProc("GetSystemMetrics")
	procCallWindowProcW   = kvhost.User32.NewProc("CallWindowProcW")
	procSetWindowLongPtrW = kvhost.User32.NewProc("SetWindowLongPtrW")
	procGetKeyState       = kvhost.User32.NewProc("GetKeyState")
	procSetFocus          = kvhost.User32.NewProc("SetFocus")
	procGetFocus          = kvhost.User32.NewProc("GetFocus")
)

type pointT struct {
	X, Y int32
}

type nccalcSizeParams struct {
	rgrc  [3]kvhost.WinRect
	lppos unsafe.Pointer
}

type minMaxInfo struct {
	ptReserved     pointT
	ptMaxSize      pointT
	ptMaxPosition  pointT
	ptMinTrackSize pointT
	ptMaxTrackSize pointT
}

type monitorInfo struct {
	cbSize    uint32
	rcMonitor kvhost.WinRect
	rcWork    kvhost.WinRect
	dwFlags   uint32
}

func sysMetric(index int32) int32 {
	v, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int32(v)
}

func frameX() int32 { return sysMetric(smCXSizeFrame) + sysMetric(smCXPaddedBorder) }
func frameY() int32 { return sysMetric(smCYSizeFrame) + sysMetric(smCXPaddedBorder) }

func screenToClient(hwnd uintptr, x, y int32) (int32, int32) {
	pt := pointT{X: x, Y: y}
	procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y
}

// windowProc forwards to the app and falls back to DefWindowProc.
var panelApp *app

func windowProcTrampoline(hwnd, msg, wparam, lparam uintptr) uintptr {
	if panelApp != nil {
		if result, handled := panelApp.onMessage(hwnd, msg, wparam, lparam); handled {
			return result
		}
	}
	r, _, _ := kvhost.ProcDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

// createPanelWindow creates a hidden window with the custom frame.
func createPanelWindow(icon uintptr, className, title string, x, y, w, h int32) uintptr {
	const (
		wsOverlappedWindow = 0x00CF0000
		wsClipChildren     = 0x02000000
	)
	style := uintptr(wsOverlappedWindow | wsClipChildren)
	hwnd := kvhost.CreateWindow(className, title, style, x, y, w, h, 0)
	return hwnd
}

// calcFrameSize answers WM_NCCALCSIZE: the client covers the whole window,
// inset by the invisible resize frame while maximized.
func calcFrameSize(hwnd uintptr, wparam, lparam uintptr) (uintptr, bool) {
	if wparam == 0 {
		return 0, false
	}
	params := (*nccalcSizeParams)(unsafe.Pointer(lparam))
	rect := &params.rgrc[0]
	if kvhost.IsZoomed(hwnd) {
		rect.Left += frameX()
		rect.Top += frameY()
		rect.Right -= frameX()
		rect.Bottom -= frameY()
	}
	return 0, true
}

// hitTestAnswers returns the HT* code for a screen point.
func hitTestAnswer(a *app, hwnd uintptr, lparam uintptr) uintptr {
	x := int32(int16(uint16(lparam & 0xFFFF)))
	y := int32(int16(uint16((lparam >> 16) & 0xFFFF)))
	cx, cy := screenToClient(hwnd, x, y)
	client := kvhost.ClientRect(hwnd)

	border := a.px(6)
	if !kvhost.IsZoomed(hwnd) {
		switch {
		case cx < border && cy < border:
			return htTopLeft
		case cx >= client.Right-border && cy < border:
			return htTopRight
		case cx < border && cy >= client.Bottom-border:
			return htBottomLeft
		case cx >= client.Right-border && cy >= client.Bottom-border:
			return htBottomRight
		case cx < border:
			return htLeft
		case cx >= client.Right-border:
			return htRight
		case cy < border:
			return htTop
		case cy >= client.Bottom-border:
			return htBottom
		}
	}
	layout := a.titleLayout(client.Right)
	if cy < layout.height {
		if a.buttonAt(layout, cx, cy) >= 0 {
			return htClient
		}
		return htCaption
	}
	return htClient
}

// adjustMaxInfo answers WM_GETMINMAXINFO for the custom frame.
func adjustMaxInfo(hwnd uintptr, lparam uintptr) {
	if lparam == 0 {
		return
	}
	info := (*minMaxInfo)(unsafe.Pointer(lparam))
	monitor, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if monitor == 0 {
		return
	}
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if r, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return
	}
	fx, fy := frameX(), frameY()
	info.ptMaxPosition.X = mi.rcWork.Left - fx
	info.ptMaxPosition.Y = mi.rcWork.Top - fy
	info.ptMaxSize.X = mi.rcWork.Right - mi.rcWork.Left + 2*fx
	info.ptMaxSize.Y = mi.rcWork.Bottom - mi.rcWork.Top + 2*fy
	info.ptMinTrackSize.X = 900
	info.ptMinTrackSize.Y = 600
}
