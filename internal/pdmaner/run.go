package pdmaner

import (
	"path/filepath"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appdir"
)

// Run opens the PDManer viewer/editor as a standalone window.
func Run() error {
	m := NewWithPrefs(filepath.Join(appdir.Default().Root, "pdma-files.json"))
	inv := &app.Invalidator{}
	cfg := app.Config{
		Title:       "Pdma",
		Width:       1360,
		Height:      900,
		MinWidth:    1080,
		MinHeight:   660,
		Invalidator: inv,
		OnClosed:    m.OnClosed,
	}
	return desktop.Run(cfg, ui.PageConfig{View: m.View, FollowSystemTheme: true})
}
