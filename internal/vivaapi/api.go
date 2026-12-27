package vivaapi

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"toolpocket/internal/store"
	"toolpocket/internal/tray"
)

// App is the VivaAPI page hosted inside the unified window.
type App struct {
	m *model
}

// New builds the VivaAPI page from the workspace at path.
func New(path string, sec store.SecretStore) *App {
	return &App{m: newModel(path, sec)}
}

// View paints the page; it is called by the window's page function while the
// VivaAPI tab is active.
func (a *App) View() { a.m.page() }

func (a *App) Invalidator() *app.Invalidator { return &a.m.invalidator }

// AddInvalidator wakes another window (the quick window) on repaints.
func (a *App) AddInvalidator(inv *app.Invalidator) { a.m.addInvalidator(inv) }

// RemoveInvalidator stops waking a closed quick window.
func (a *App) RemoveInvalidator(inv *app.Invalidator) { a.m.removeInvalidator(inv) }

// Repaint wakes the main window and every attached quick window.
func (a *App) Repaint() { a.m.notify() }

// SettingsView paints VivaAPI's own settings section inside another settings
// dialog (ToolPocket's VivaAPI tab).
func (a *App) SettingsView(theme gfx.Theme) { a.m.vivaapiSettingsView(theme) }

// SyncSettings refreshes the settings dialog's text fields from the workspace.
func (a *App) SyncSettings() { a.m.syncDialogFields() }

// SetTray connects the page's settings dialog to a tray shell.
func (a *App) SetTray(sh *tray.Shell)  { a.m.tray = sh }
func (a *App) Delivery() *app.Delivery { return &a.m.delivery }
func (a *App) Theme() *gfx.Theme       { return &a.m.theme }

// OnClosed flushes pending workspace saves.
func (a *App) OnClosed() { a.m.flushSave() }

// CloseOwnShortcut closes VivaAPI's active right-side tab; it reports false
// when no tab is open, so the window's close shortcut can close the window.
func (a *App) CloseOwnShortcut() bool { return a.m.closeOwnShortcut() }

// HandleKey forwards window keys (Esc cancels an in-flight request).
func (a *App) HandleKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		if id := a.m.ws.ActiveTabKey(); id != "" {
			if run := a.m.runs[id]; run != nil && run.sending {
				a.m.cancelRequest(id)
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	}
	return gfx.EventResult{}
}

// InitTheme applies the stored theme and syncs the native appearance. It runs
// on the window thread at startup.
func (a *App) InitTheme() {
	a.m.systemSynced = true
	a.m.syncSystemAppearance()
	a.m.applyTheme()
	a.m.syncNativeAppearance()
}

// SystemAppearanceChanged re-reads the system look when following it.
func (a *App) SystemAppearanceChanged() {
	a.m.systemSynced = true
	a.m.syncSystemAppearance()
	a.m.syncNativeAppearance()
}

// Skin returns the selected skin identifier.
func (a *App) Skin() string { return a.m.skin() }

// SetSkin applies a skin and wakes every window. Persistence belongs to the
// caller (the tray shell stores the choice in the shared settings).
func (a *App) SetSkin(id string) { a.m.setSkinID(id) }

// ThemeMode returns the shared theme choice (system, light or dark).
func (a *App) ThemeMode() string { return a.m.ws.Settings.Theme }

// SetThemeMode stores and applies the shared theme choice.
func (a *App) SetThemeMode(mode string) {
	if mode != store.ThemeSystem && mode != store.ThemeLight && mode != store.ThemeDark {
		mode = store.ThemeSystem
	}
	if a.m.ws.Settings.Theme == mode {
		return
	}
	a.m.ws.Settings.Theme = mode
	a.m.applyTheme()
	a.m.syncNativeAppearance()
	a.m.persist()
}
