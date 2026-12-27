package vivaapi

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appdir"
	"toolpocket/internal/tray"
)

// Run opens VivaAPI as a standalone window using the shared workspace.
func Run() error {
	p := appdir.Default()
	m := newModel(p.VivaAPIWorkspace, nil)
	sh := tray.New(tray.Options{
		SettingsPath: p.SettingsPath,
		FixedTool:    tray.ToolAPI,
		RenderQuick:  func(string) { m.page() },
		QuickTheme:   func() *gfx.Theme { return &m.theme },
		ThemeMode:    func() string { return m.ws.Settings.Theme },
		SetThemeMode: func(mode string) {
			m.ws.Settings.Theme = mode
			m.applyTheme()
			m.syncNativeAppearance()
			m.persist()
		},
		Skin:         func() string { return m.skin() },
		SetSkin:      func(id string) { m.setSkinID(id) },
		OnQuickOpen:  func(q *app.Invalidator) { m.addInvalidator(q) },
		OnQuickClose: func(q *app.Invalidator) { m.removeInvalidator(q) },
	})
	m.tray = sh
	m.setSkinID(sh.Settings().Skin)
	if !sh.ClaimSingleInstance("dev.vivaapi.app") {
		return nil
	}
	defer sh.Close()
	stop := app.WatchSystemAppearance(func() {
		m.systemSynced = true
		m.syncSystemAppearance()
		sh.Invalidate()
	})
	defer stop()
	err := app.RunApplication(func(a *app.Application) error {
		cfg := config(m)
		cfg.OnCloseRequest = sh.CloseRequested
		cfg.OnActivate = sh.MainActivated
		cfg.OnDeactivate = func() gfx.EventResult {
			sh.MainDeactivated()
			return gfx.EventResult{}
		}
		page := pageConfig(m)
		baseView := page.View
		page.View = func() {
			sh.MainWindowShortcutWith(m.closeOwnShortcut)
			baseView()
		}
		w, err := desktop.OpenWindow(a, cfg, page)
		if err != nil {
			return err
		}
		sh.Attach(a, w, &m.invalidator)
		return nil
	})
	m.flushSave()
	return err
}
