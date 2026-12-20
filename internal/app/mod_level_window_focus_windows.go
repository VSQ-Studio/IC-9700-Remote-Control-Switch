//go:build windows

package app

import (
	"syscall"
	"unsafe"
)

var modLevelUser32 = syscall.NewLazyDLL("user32.dll")
var (
	modLevelFindWindowW   = modLevelUser32.NewProc("FindWindowW")
	modLevelShowWindow    = modLevelUser32.NewProc("ShowWindow")
	modLevelSetForeground = modLevelUser32.NewProc("SetForegroundWindow")
)

func focusModLevelWindow() bool {
	title, err := syscall.UTF16PtrFromString("IC-9700 / IC-705 MOD LEVEL")
	if err != nil {
		return false
	}
	hwnd, _, _ := modLevelFindWindowW.Call(0, uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		return false
	}
	_, _, _ = modLevelShowWindow.Call(hwnd, 9)
	ret, _, _ := modLevelSetForeground.Call(hwnd)
	return ret != 0
}
