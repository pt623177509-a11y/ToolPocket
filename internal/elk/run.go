package elk

import (
	"sync"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appdir"
	"toolpocket/internal/tray"
)

// Run opens Elk as a standalone window (Elk.app).
func Run() error {
	p := appdir.Default()
	inv := &app.Invalidator{}
	var delivery app.Delivery
	var invMu sync.Mutex
	var quickInvs []*app.Invalidator
	post := func(fn func()) {
		wrapped := func() {
			fn()
			invMu.Lock()
			for _, q := range quickInvs {
				q.Invalidate()
			}
			invMu.Unlock()
		}
		if !delivery.Post(wrapped) {
			wrapped()
		}
	}
	m := NewWithCache(p.ElkConfig, p.ElkCache, post)
	var sh *tray.Shell
	sh = tray.New(tray.Options{
		SettingsPath: p.SettingsPath,
		FixedTool:    tray.ToolELK,
		RenderQuick:  func(string) { m.View() },
		OnQuickOpen: func(q *app.Invalidator) {
			invMu.Lock()
			quickInvs = append(quickInvs, q)
			invMu.Unlock()
		},
		OnQuickClose: func(q *app.Invalidator) {
			invMu.Lock()
			for i, x := range quickInvs {
				if x == q {
					quickInvs = append(quickInvs[:i], quickInvs[i+1:]...)
					break
				}
			}
			invMu.Unlock()
		},
	})
	m.SetTray(sh)
	if !sh.ClaimSingleInstance("io.toolpocket.elk") {
		return nil
	}
	defer sh.Close()
	stop := app.WatchSystemAppearance(func() {
		sh.SyncSystemAppearance()
	})
	defer stop()
	err := app.RunApplication(func(a *app.Application) error {
		cfg := app.Config{
			Title:          "Elk",
			Width:          1360,
			Height:         900,
			MinWidth:       1080,
			MinHeight:      660,
			Invalidator:    inv,
			Delivery:       &delivery,
			OnCloseRequest: sh.CloseRequested,
			OnActivate:     sh.MainActivated,
			OnDeactivate: func() gfx.EventResult {
				sh.MainDeactivated()
				return gfx.EventResult{}
			},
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
	return err
}
