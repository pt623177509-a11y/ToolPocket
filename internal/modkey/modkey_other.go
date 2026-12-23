//go:build !darwin && !windows

// Package modkey reports whether the platform's primary shortcut modifier
// (Command on macOS, Control on Windows) is currently held down.
package modkey

// Held is not implemented on this platform.
func Held() bool { return false }
