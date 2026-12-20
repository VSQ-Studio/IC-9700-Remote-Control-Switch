//go:build windows

package app

import (
	"syscall"
	"unsafe"
)

var preampUser32 = syscall.NewLazyDLL("user32.dll")
var (
	preampFindWindowW   = preampUser32.NewProc("FindWindowW")
	preampShowWindow    = preampUser32.NewProc("ShowWindow")
	preampSetForeground = preampUser32.NewProc("SetForegroundWindow")
)

func focusPreampWindow() bool {
	title, err := syscall.UTF16PtrFromString("IC-9700 / IC-705 PREAMP")
	if err != nil {
		return false
	}
	hwnd, _, _ := preampFindWindowW.Call(0, uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		return false
	}
	_, _, _ = preampShowWindow.Call(hwnd, 9)
	ret, _, _ := preampSetForeground.Call(hwnd)
	return ret != 0
}
