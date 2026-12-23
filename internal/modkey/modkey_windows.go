//go:build windows

// Package modkey reports whether the platform's primary shortcut modifier
// (Command on macOS, Control on Windows) is currently held down.
package modkey

import "syscall"

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	getAsyncKeyState = user32.NewProc("GetAsyncKeyState")
)

func down(vk uintptr) bool {
	r, _, _ := getAsyncKeyState.Call(vk)
	return uint16(r)&0x8000 != 0
}

// Held reports whether either Control key is held.
func Held() bool {
	const (
		vkControl  = 0x11
		vkLControl = 0xA2
		vkRControl = 0xA3
	)
	return down(vkControl) || down(vkLControl) || down(vkRControl)
}
