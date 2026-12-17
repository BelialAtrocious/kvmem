package main

import (
	"syscall"
	"unsafe"

	"kvmemdesktop/internal/kvhost"
)

// Refresh when Windows broadcasts an appearance change. The caption, resize
// border, snap controls and system menu are all drawn by Windows.
func (a *app) applySystemTheme() {
	key, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	name, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
	light, size := uint32(1), uint32(4)
	syscall.NewLazyDLL("advapi32.dll").NewProc("RegGetValueW").Call(
		0x80000001, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(name)),
		0x10, 0, uintptr(unsafe.Pointer(&light)), uintptr(unsafe.Pointer(&size)))
	dark := int32(0)
	if light == 0 {
		dark = 1
		colorBg, colorSurface, colorSoft = rgb(14, 17, 19), rgb(22, 26, 29), rgb(29, 34, 38)
		colorLine, colorLineSoft = rgb(42, 48, 54), rgb(34, 39, 44)
		colorInk, colorMuted, colorAccent = rgb(238, 241, 243), rgb(142, 151, 159), rgb(52, 211, 153)
		colorErrorText, colorErrorTint = rgb(255, 138, 152), rgb(54, 31, 37)
	} else {
		colorBg, colorSurface, colorSoft = rgb(243, 243, 243), rgb(250, 250, 250), rgb(230, 232, 234)
		colorLine, colorLineSoft = rgb(210, 214, 218), rgb(228, 230, 232)
		colorInk, colorMuted, colorAccent = rgb(27, 30, 33), rgb(95, 104, 112), rgb(0, 125, 90)
		colorErrorText, colorErrorTint = rgb(180, 35, 55), rgb(255, 228, 232)
	}
	if a.hwnd != 0 {
		for _, attr := range []uintptr{20, 19} {
			if r, _, _ := kvhost.ProcDwmSetWindowAttr.Call(a.hwnd, attr, uintptr(unsafe.Pointer(&dark)), 4); int32(uint32(r)) >= 0 {
				break
			}
		}
		procInvalidateRect.Call(a.hwnd, 0, 1)
	}
}
