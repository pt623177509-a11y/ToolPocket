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
	m := newModel(eng)
	// Ctrl+C / kill from a terminal ends the services too.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		eng.StopAllSync()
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
		cfg.OnClosed = func() {
			m.saveUIState()
			eng.StopAllSync()
		}
		w, err := desktop.OpenWindow(a, cfg, ui.PageConfig{View: m.page, FollowSystemTheme: true})
		if err != nil {
			return err
		}
		m.win = w
		return nil
	})
	eng.StopAllSync()
	return err
}
