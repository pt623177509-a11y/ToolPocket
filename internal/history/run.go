package history

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appdir"
	"toolpocket/internal/tray"
)

// Run opens the AI history viewer (Claude Code, Codex, Gemini CLI, Qwen Code)
// as a standalone window using the shared preferences and index cache.
func Run() error {
	p := appdir.Default()
	inv := &app.Invalidator{}
	del := &app.Delivery{}
	post := func(fn func()) {
		if !del.Post(fn) {
			fn()
		}
	}
	roots := Roots{
		Claude: p.ClaudeRoot,
		Codex:  p.CodexRoot,
		Gemini: p.GeminiRoot,
		Qwen:   p.QwenRoot,
	}
	var sh *tray.Shell
	invalidate := func() {
		inv.Invalidate()
		if sh != nil {
			sh.Invalidate()
		}
	}
	m := NewWithRoots(roots, p.HistoryCache, p.HistoryPrefs, post, invalidate)
	sh = tray.New(tray.Options{
		SettingsPath: p.SettingsPath,
		FixedTool:    tray.ToolHistory,
		RenderQuick: func(string) {
			m.Activate()
			m.View()
		},
	})
	m.tray = sh
	if !sh.ClaimSingleInstance("io.toolpocket.history") {
		return nil
	}
	defer sh.Close()
	stop := app.WatchSystemAppearance(func() {
		sh.SyncSystemAppearance()
	})
	defer stop()
	err := app.RunApplication(func(a *app.Application) error {
		cfg := app.Config{
			Title:          "AI 历史",
			Width:          1360,
			Height:         900,
			MinWidth:       1080,
			MinHeight:      660,
			Invalidator:    inv,
			Delivery:       del,
			OnCloseRequest: sh.CloseRequested,
			OnActivate:     sh.MainActivated,
			OnDeactivate: func() gfx.EventResult {
				sh.MainDeactivated()
				return gfx.EventResult{}
			},
			OnClosed: func() {
				m.SavePrefs()
			},
		}
		activated := false
		view := func() {
			sh.MainWindowShortcut()
			if !activated {
				activated = true
				m.Activate()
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
	m.SavePrefs()
	return err
}
