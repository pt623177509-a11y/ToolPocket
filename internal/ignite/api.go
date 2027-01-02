package ignite

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// App is the Ignite page hosted inside the unified window.
type App struct {
	m   *model
	eng *Engine
}

// New builds the Ignite page using dataDir for services.json and ui.json.
func New(dataDir string, inv *app.Invalidator) *App {
	eng := newEngine(dataDir, "")
	eng.SetInvalidator(inv)
	m := newModel(eng)
	m.hosted = true
	return &App{m: m, eng: eng}
}

// View paints the page; it is called by the window's page function while the
// Ignite tab is active.
func (a *App) View() { a.m.page() }

// OnClosed saves UI state; running services are left running unless the
// "退出时保留服务运行" setting is off.
func (a *App) OnClosed() {
	a.m.onExit()
}

// OnSignalExit saves UI state on SIGINT/SIGTERM, honoring the same setting.
func (a *App) OnSignalExit() {
	a.m.onExit()
}

// SettingsView is Ignite's settings page in ToolPocket's settings dialog.
func (a *App) SettingsView(t gfx.Theme) {
	a.m.SettingsView(t)
}

// StopAllSync stops every service started by Ignite.
func (a *App) StopAllSync() { a.eng.StopAllSync() }

// AddInvalidator wakes another window (the quick window) on engine updates.
func (a *App) AddInvalidator(inv *app.Invalidator) { a.eng.AddInvalidator(inv) }

// RemoveInvalidator stops waking a closed quick window.
func (a *App) RemoveInvalidator(inv *app.Invalidator) { a.eng.RemoveInvalidator(inv) }

// SavedFrame returns the stored window frame, if any.
func (a *App) SavedFrame() (gfx.Rect, bool) {
	if f := a.m.savedFrame; f != nil && f.Width >= 600 && f.Height >= 400 {
		return gfx.Rect{X: f.X, Y: f.Y, Width: f.Width, Height: f.Height}, true
	}
	return gfx.Rect{}, false
}

// OnFrameChange records the window frame for the next start.
func (a *App) OnFrameChange(frame gfx.Rect) {
	a.m.lastFrame = &frameState{X: frame.X, Y: frame.Y, Width: frame.Width, Height: frame.Height}
}
