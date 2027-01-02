package ignite

import (
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appdir"
	"toolpocket/internal/tray"
)

// Run opens Ignite as a standalone window. Its data lives in the shared
// ToolPocket folder unless SVC_HOME overrides it.
func Run() error {
	dataDir := strings.TrimSpace(os.Getenv("SVC_HOME"))
	if dataDir == "" {
		dataDir = appdir.Default().IgniteDir
	}
	eng := newEngine(dataDir, "")
	inv := &app.Invalidator{}
	eng.SetInvalidator(inv)
	var m *model
	sh := tray.New(tray.Options{
		SettingsPath: appdir.Default().SettingsPath,
		FixedTool:    tray.ToolIgnite,
		RenderQuick:  func(string) { m.page() },
		OnQuickOpen:  func(q *app.Invalidator) { eng.AddInvalidator(q) },
		OnQuickClose: func(q *app.Invalidator) { eng.RemoveInvalidator(q) },
		ExtraSettings: func(t gfx.Theme) {
			m.SettingsView(t)
		},
	})
	m = newModel(eng)
	m.tray = sh
	if !sh.ClaimSingleInstance("io.toolpocket.ignite") {
		return nil
	}
	defer sh.Close()
	stop := app.WatchSystemAppearance(func() {
		sh.SyncSystemAppearance()
	})
	defer stop()
	// Ctrl+C / kill from a terminal quits Ignite; services follow the
	// "退出时保留服务运行" setting.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		m.onExit()
		os.Exit(0)
	}()
	err := app.RunApplication(func(a *app.Application) error {
		cfg := config()
		if f := m.savedFrame; f != nil && f.Width >= 600 && f.Height >= 400 {
			cfg.Width, cfg.Height = int(f.Width), int(f.Height)
			if f.X != 0 || f.Y != 0 {
				cfg.Origin = &gfx.Point{X: f.X, Y: f.Y}
			}
		}
		cfg.Invalidator = inv
		cfg.OnFrameChange = func(frame gfx.Rect) {
			m.lastFrame = &frameState{X: frame.X, Y: frame.Y, Width: frame.Width, Height: frame.Height}
		}
		cfg.OnCloseRequest = sh.CloseRequested
		cfg.OnActivate = sh.MainActivated
		cfg.OnDeactivate = func() gfx.EventResult {
			sh.MainDeactivated()
			return gfx.EventResult{}
		}
		cfg.OnClosed = func() {
			m.onExit()
		}
		first := true
		view := func() {
			sh.MainWindowShortcut()
			if first {
				first = false
				sh.SyncSystemAppearance()
			}
			m.page()
		}
		w, err := desktop.OpenWindow(a, cfg, ui.PageConfig{View: view, Theme: sh.Theme()})
		if err != nil {
			return err
		}
		m.win = w
		sh.Attach(a, w, inv)
		return nil
	})
	m.onExit()
	return err
}
