//go:build windows

package ui

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32Loc                 = windows.NewLazySystemDLL("kernel32.dll")
	procGetUserDefaultLocaleName = kernel32Loc.NewProc("GetUserDefaultLocaleName")
)

func detectSystemLocale() string {
	var buf [85]uint16
	r, _, _ := procGetUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r > 0 {
		return windows.UTF16ToString(buf[:r])
	}
	return "en"
}
