package main

// Layout of the two pages and the mouse interaction for the self-drawn title
// bar.

import (
	"unsafe"

	"kvmemdesktop/internal/kvhost"
)

const className = "KVMemWindow"

var (
	procTrackMouseEvent = kvhost.User32.NewProc("TrackMouseEvent")
	procGetCursorPos    = kvhost.User32.NewProc("GetCursorPos")
)

const (
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	tmeLeave      = 0x00000002
)

func showChild(hwnd uintptr, visible bool) {
	if hwnd == 0 {
		return
	}
	cmd := 0 // SW_HIDE
	if visible {
		cmd = kvhost.SwShow
	}
	kvhost.ShowWindow(hwnd, int32(cmd))
}

// layoutChildren positions the web surface and the metric column.
func (a *app) layoutChildren() {
	if a.hwnd == 0 {
		return
	}
	client := kvhost.ClientRect(a.hwnd)
	layout := a.titleLayout(client.Right)
	top := layout.height

	a.web.layout(a, client, top)
}

func (a *app) onMouseMove(hwnd uintptr, lparam uintptr) {
	x := int32(int16(uint16(lparam & 0xFFFF)))
	y := int32(int16(uint16((lparam >> 16) & 0xFFFF)))
	client := kvhost.ClientRect(hwnd)
	layout := a.titleLayout(client.Right)
	hover := int(-1)
	if y < layout.height {
		hover = a.buttonAt(layout, x, y)
	}
	if hover != a.ui.hover {
		a.ui.hover = hover
		procInvalidateRect.Call(hwnd, 0, 0)
	}
	tme := struct {
		cbSize  uint32
		dwFlags uint32
		hwnd    uintptr
	}{cbSize: uint32(unsafe.Sizeof(struct {
		cbSize  uint32
		dwFlags uint32
		hwnd    uintptr
	}{})), dwFlags: tmeLeave, hwnd: hwnd}
	procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
}

func (a *app) onMouseLeave(hwnd uintptr) {
	if a.ui.hover != -1 {
		a.ui.hover = -1
		procInvalidateRect.Call(hwnd, 0, 0)
	}
}

func (a *app) onLButtonDown(hwnd uintptr, lparam uintptr) {
	x := int32(int16(uint16(lparam & 0xFFFF)))
	y := int32(int16(uint16((lparam >> 16) & 0xFFFF)))
	client := kvhost.ClientRect(hwnd)
	layout := a.titleLayout(client.Right)
	a.ui.pressed = a.buttonAt(layout, x, y)
}

func (a *app) onLButtonUp(hwnd uintptr, lparam uintptr) {
	x := int32(int16(uint16(lparam & 0xFFFF)))
	y := int32(int16(uint16((lparam >> 16) & 0xFFFF)))
	client := kvhost.ClientRect(hwnd)
	layout := a.titleLayout(client.Right)
	if id := a.buttonAt(layout, x, y); id >= 0 && id == a.ui.pressed {
		a.ui.pressed = -1
		a.onCommand(id)
		return
	}
	a.ui.pressed = -1

	if inside(a.retryRect, x, y) {
		if a.consolePhaseNow() != phaseReady {
			a.ensureConsole()
		} else {
			a.web.open(a, a.pageURL())
		}
	}
}

func inside(r kvhost.WinRect, x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}
