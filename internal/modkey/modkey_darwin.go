//go:build darwin

// Package modkey reports whether the platform's primary shortcut modifier
// (Command on macOS, Control on Windows) is currently held down.
package modkey

import (
	"sync"

	"github.com/ebitengine/purego"
)

var (
	modOnce sync.Once
	cgFlags func(uint32) uint64
)

func load() {
	modOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&cgFlags, lib, "CGEventSourceFlagsState")
	})
}

// Held reports whether Command is held.
func Held() bool {
	load()
	if cgFlags == nil {
		return false
	}
	const (
		combinedSession = 0
		maskCommand     = 1 << 20 // kCGEventFlagMaskCommand
	)
	return cgFlags(combinedSession)&maskCommand != 0
}
