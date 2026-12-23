package tray

import "github.com/vivaui/viva/app"

var closeQuickWindow = (*app.Window).Close

// resizeQuickWindow resizes the frameless quick panel. Platforms where
// Window.SetSize works keep this default; macOS replaces it in native_darwin.go
// because a borderless panel ignores programmatic SetSize there.
var resizeQuickWindow = func(window *app.Window, width, height int) {
	if window != nil {
		_ = window.SetSize(width, height)
	}
}
