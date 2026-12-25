package pdmaner

import (
	"path/filepath"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appdir"
	"toolpocket/internal/tray"
)

// Run opens the PDManer viewer/editor as a standalone window.
func Run() error {
	p := appdir.Default()
	m := NewWithPrefs(filepath.Join(p.Root, "pdma-files.json"))
	inv := &app.Invalidator{}
	var sh *tray.Shell
	sh = tray.New(tray.Options{
		SettingsPath: p.SettingsPath,
		FixedTool:    tray.ToolPDMA,
		RenderQuick:  func(string) { m.View() },
	})
	m.tray = sh
	if !sh.ClaimSingleInstance("io.toolpocket.pdma") {
		return nil
	}
	defer sh.Close()
	stop := app.WatchSystemAppearance(func() {
		sh.SyncSystemAppearance()
	})
	defer stop()
	err := app.RunApplication(func(a *app.Application) error {
		cfg := app.Config{
			Title:          "Pdma",
			Width:          1360,
			Height:         900,
			MinWidth:       1080,
			MinHeight:      660,
			Invalidator:    inv,
			OnCloseRequest: sh.CloseRequested,
			OnActivate:     sh.MainActivated,
			OnDeactivate: func() gfx.EventResult {
				sh.MainDeactivated()
				return gfx.EventResult{}
			},
			OnClosed: m.OnClosed,
		}
		first := true
		view := func() {
			sh.MainWindowShortcut()
			if first {
				first = false
				sh.SyncSystemAppearance()
			}
			m.View()
		}
		w, err := desktop.OpenWindow(a, cfg, ui.PageConfig{View: view, Theme: sh.Theme()})
		if err != nil {
			return err
		}
		sh.Attach(a, w, inv)
		return nil
	})
	m.OnClosed()
	return err
}
