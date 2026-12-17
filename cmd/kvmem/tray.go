package main

// The tray icon: Shell_NotifyIcon wrapper plus the context menu that brings the
// window back, starts/stops the model, or quits.

import (
	"syscall"
	"unsafe"

	"kvmemdesktop/internal/kvhost"
)

const (
	nimAdd    = 0
	nimModify = 1
	nimDelete = 2

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo = 0x00000001

	mfString    = 0x0000
	mfSeparator = 0x0800
)

// notifyIconData mirrors NOTIFYICONDATAW: 976 bytes on x64.
type notifyIconData struct {
	cbSize           uint32
	_                uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	_                uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

var (
	procShellNotifyIconW       = kvhost.Shell32.NewProc("Shell_NotifyIconW")
	procRegisterWindowMessageW = kvhost.User32.NewProc("RegisterWindowMessageW")
)

type trayIcon struct {
	icon           uintptr
	hwnd           uintptr
	createdMessage uint32
	added          bool
	tip            string
}

func (t *trayIcon) data(flags uint32) notifyIconData {
	data := notifyIconData{
		hWnd:             t.hwnd,
		uID:              1,
		uFlags:           flags,
		uCallbackMessage: uint32(wmAppTray), // must match the window's handler
		hIcon:            t.icon,
	}
	data.cbSize = uint32(unsafe.Sizeof(notifyIconData{}))
	return data
}

func (t *trayIcon) add(hwnd, icon uintptr, tip string) {
	t.hwnd = hwnd
	if icon != 0 {
		t.icon = icon
	}
	if t.createdMessage == 0 {
		name, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		id, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
		t.createdMessage = uint32(id)
	}
	data := t.data(nifMessage | nifIcon | nifTip)
	copyUTF16(data.szTip[:], tip)
	t.tip = tip
	if t.added {
		procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&data)))
		return
	}
	if r, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&data))); r != 0 {
		t.added = true
	}
}

func (t *trayIcon) updateTip(hwnd uintptr, tip string) {
	if !t.added || (tip == t.tip && hwnd == t.hwnd) {
		return
	}
	t.hwnd = hwnd
	data := t.data(nifTip)
	copyUTF16(data.szTip[:], tip)
	t.tip = tip
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&data)))
}

func (t *trayIcon) balloon(title, text string) {
	if !t.added {
		return
	}
	data := t.data(nifInfo)
	copyUTF16(data.szInfoTitle[:], title)
	copyUTF16(data.szInfo[:], text)
	data.dwInfoFlags = niifInfo
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&data)))
}

func (t *trayIcon) remove() {
	if t.added {
		data := t.data(0)
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
		t.added = false
	}
}

func copyUTF16(dst []uint16, text string) {
	if text == "" {
		return
	}
	units, err := syscall.UTF16FromString(text)
	if err != nil {
		return
	}
	for i := 0; i < len(units) && i < len(dst); i++ {
		dst[i] = units[i]
	}
}

// onTrayMessage handles mouse events delivered by the tray icon.
func (a *app) onTrayMessage(lparam uintptr) {
	switch lparam {
	case kvhost.WmLButtonUp, kvhost.WmLButtonDblClk:
		a.logf("tray: left click")
		a.showWindow()
	case kvhost.WmRButtonUp:
		a.logf("tray: context menu")
		a.showTrayMenu()
	}
}

func (a *app) showTrayMenu() {
	menu := kvhost.NewPopupMenu()
	if kvhost.IsWindowVisible(a.hwnd) {
		kvhost.AppendMenu(menu, mfString, menuShow, "隐藏窗口")
	} else {
		kvhost.AppendMenu(menu, mfString, menuShow, "显示窗口")
	}
	kvhost.AppendMenu(menu, mfString, menuStart, "启动上次配置")
	kvhost.AppendMenu(menu, mfString, menuStop, "关闭服务")
	kvhost.AppendMenu(menu, mfSeparator, 0, "")
	kvhost.AppendMenu(menu, mfString, menuDataDir, "打开数据目录")
	kvhost.AppendMenu(menu, mfString, menuQuit, "退出")

	kvhost.SetForeground(a.hwnd)
	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	kvhost.TrackPopupMenu(menu, pt.X, pt.Y, a.hwnd)
	// Without this the menu stays up until the next click elsewhere.
	kvhost.PostMessage(a.hwnd, 0, 0, 0)
}
