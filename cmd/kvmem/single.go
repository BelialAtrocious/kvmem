package main

// One instance only: a named mutex decides which process runs, and a second
// launch just brings the existing window forward.

import (
	"syscall"
	"time"
	"unsafe"

	"kvmemdesktop/internal/kvhost"
)

const instanceMutexName = `Local\KVMem.SingleInstance.v1`

const errorAlreadyExists = 183

var (
	procCreateMutexW = kvhost.Kernel32.NewProc("CreateMutexW")
	procCloseHandle  = kvhost.Kernel32.NewProc("CloseHandle")
	procIsIconic     = kvhost.User32.NewProc("IsIconic")
	procFlashWindow  = kvhost.User32.NewProc("FlashWindow")
)

type singleInstance struct {
	handle uintptr
}

// acquireSingleInstance returns (owner, true) for the first process and
// (nil, false) when another instance already holds the mutex.
func acquireSingleInstance(allowMultiple bool) (*singleInstance, bool) {
	if allowMultiple {
		return nil, true
	}
	name, err := syscall.UTF16PtrFromString(instanceMutexName)
	if err != nil {
		return nil, true
	}
	handle, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		// Cannot tell whether another instance exists; running is the safer
		// failure mode for a single-user desktop tool.
		return nil, true
	}
	if errno, ok := lastErr.(syscall.Errno); ok && uintptr(errno) == errorAlreadyExists {
		procCloseHandle.Call(handle)
		wakeExistingWindow(3 * time.Second)
		return nil, false
	}
	return &singleInstance{handle: handle}, true
}

func (s *singleInstance) release() {
	if s != nil && s.handle != 0 {
		procCloseHandle.Call(s.handle)
		s.handle = 0
	}
}

// wakeExistingWindow brings the running instance forward, restoring it from the
// taskbar or from the tray.
func wakeExistingWindow(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if hwnd := kvhost.FindWindow(className, ""); hwnd != 0 {
			if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
				kvhost.ShowWindow(hwnd, kvhost.SwRestore)
			}
			kvhost.ShowWindow(hwnd, kvhost.SwShow)
			kvhost.SetForeground(hwnd)
			procFlashWindow.Call(hwnd, 1)
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		kvhost.SleepMS(100)
	}
}
