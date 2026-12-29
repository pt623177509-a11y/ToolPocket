// Package tray integrates the menu bar / system tray icon, the quick window
// it opens and the shared settings dialog with each ToolPocket app.
package tray

import (
	"bytes"
	"embed"
	"image/png"
	"os"
	"runtime"
	"sync/atomic"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/singleinstance"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appconfig"
	"toolpocket/internal/skin"
)

// Tool identifiers shared by the suite and the standalone apps.
const (
	ToolToolbox = "toolbox"
	ToolIgnite  = "ignite"
	ToolAPI     = "vivaapi"
	ToolPDMA    = "pdma"
	ToolHistory = "history"
	ToolELK     = "elk"
)

// Tool is one entry of the quick-window tool picker.
type Tool struct {
	ID    string
	Title string
}

// SuiteTools are the choices in the suite's "click tray icon opens" setting.
var SuiteTools = []Tool{
	{ToolToolbox, "工具箱"},
	{ToolIgnite, "Ignite"},
	{ToolAPI, "VivaAPI"},
	{ToolPDMA, "Pdma"},
	{ToolHistory, "AI 历史"},
	{ToolELK, "Elk"},
}

// Theme mode values, matching the workspace settings.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// DefaultSize returns the initial quick-window size for a tool.
func DefaultSize(tool string) appconfig.QuickSize {
	switch tool {
	case ToolToolbox:
		return appconfig.QuickSize{Width: 560, Height: 600}
	case ToolIgnite:
		return appconfig.QuickSize{Width: 640, Height: 700}
	case ToolHistory:
		return appconfig.QuickSize{Width: 1100, Height: 700}
	case ToolELK:
		return appconfig.QuickSize{Width: 1200, Height: 760}
	default:
		return appconfig.QuickSize{Width: 960, Height: 680}
	}
}

// Options configures a Shell for one application.
type Options struct {
	SettingsPath string
	// Suite enables the tool picker and uses ToolPocket's own tray icon.
	Suite bool
	// FixedTool is the tool shown by a standalone app's quick window.
	FixedTool string
	// Tools overrides SuiteTools when non-empty.
	Tools []Tool
	// RenderQuick paints the tool's page inside the quick window.
	RenderQuick func(tool string)
	// QuickTheme returns the theme pointer shared with the quick window. When
	// nil the shell's own theme (follow system / light / dark) is used.
	QuickTheme func() *gfx.Theme
	// ThemeMode / SetThemeMode connect the dialog to an app-owned theme (such
	// as VivaAPI's workspace setting). When nil the shell stores the mode in
	// its shared settings file.
	ThemeMode    func() string
	SetThemeMode func(string)
	// Skin / SetSkin connect the dialog to an app-owned skin choice. When nil
	// the shell stores the skin in its shared settings file.
	Skin    func() string
	SetSkin func(string)
	// OnQuickOpen / OnQuickClose let the app route background repaints to the
	// quick window.
	OnQuickOpen  func(inv *app.Invalidator)
	OnQuickClose func(inv *app.Invalidator)
	// ExtraSettings declares app-specific controls at the end of the settings
	// dialog (used by the suite for toolbox preferences).
	ExtraSettings func(t gfx.Theme)
	// ExtraTabs adds app-specific left tabs to the settings dialog, placed
	// after the app's own tab.
	ExtraTabs []SettingsTab
	// OnSettingsOpen runs when the dialog is opened, before its first paint.
	OnSettingsOpen func()
}

// SettingsTab is one extra left tab of the shared settings dialog.
type SettingsTab struct {
	Name string
	View func(t gfx.Theme)
}

// Shell owns the tray icon, quick window and settings state for an app.
type Shell struct {
	opts   Options
	config appconfig.Settings

	application *app.Application
	main        *app.Window
	mainInv     *app.Invalidator
	// mainActive says whether the main window is the active window; the app
	// reports it through MainActivated / MainDeactivated.
	mainActive bool

	status    *app.StatusItem
	hasStatus bool

	quick        *app.Window
	quickInv     *app.Invalidator
	quickClosing bool
	quickW       int
	quickH       int
	quickTool    string

	claim       *singleinstance.Instance
	pendingShow atomic.Bool

	settingsOpen         bool
	closeShortcutDraft   string
	closeShortcutInvalid bool
	quickShortcutDraft   string
	quickShortcutInvalid bool
	quickShortcutNote    string
	quickShortcutStop    func()
	quickAnchor          app.StatusAnchor
	settingsTab          string

	theme      gfx.Theme
	systemDark bool

	resizing   bool
	resizeMode uint8
	dragStartX float32
	dragStartY float32
	dragStartW int
	dragStartH int
}

// New loads the shared settings and returns a shell ready to attach to an
// application.
func New(opts Options) *Shell {
	if len(opts.Tools) == 0 {
		opts.Tools = SuiteTools
	}
	s := &Shell{opts: opts, config: appconfig.Load(opts.SettingsPath)}
	s.closeShortcutDraft = s.config.CloseShortcut
	s.quickShortcutDraft = s.config.QuickShortcut
	s.theme = gfx.LightTheme()
	if opts.SetThemeMode == nil {
		s.applyTheme()
	}
	return s
}

// Settings returns the shared settings for the owning app to read/write.
func (s *Shell) Settings() *appconfig.Settings { return &s.config }

// Suite reports whether this shell belongs to the merged ToolPocket app.
func (s *Shell) Suite() bool { return s.opts.Suite }

// Save writes the shared settings file.
func (s *Shell) Save() {
	if s.opts.SettingsPath != "" {
		appconfig.Save(s.opts.SettingsPath, s.config)
	}
}

// ClaimSingleInstance keeps the app to one running copy. A later launch hands
// its arguments to this copy, shows the main window and returns false to the
// second process so it can exit.
func (s *Shell) ClaimSingleInstance(id string) bool {
	if id == "" {
		return true
	}
	claim, primary, err := singleinstance.SingleInstance(id, os.Args[1:], func(singleinstance.Launch) {
		if s.application != nil {
			if !s.application.Delivery().Post(func() { s.ShowMain() }) {
				s.pendingShow.Store(true)
			}
			return
		}
		s.pendingShow.Store(true)
	})
	if err != nil {
		return true
	}
	if !primary {
		claim.Close()
		return false
	}
	s.claim = claim
	return true
}

// Close releases the single-instance claim.
func (s *Shell) Close() {
	if s.quickShortcutStop != nil {
		s.quickShortcutStop()
		s.quickShortcutStop = nil
	}
	if s.claim != nil {
		s.claim.Close()
		s.claim = nil
	}
}

// Attach connects the shell to the running application and main window,
// installing the tray icon when it is enabled.
func (s *Shell) Attach(a *app.Application, main *app.Window, mainInv *app.Invalidator) {
	s.application = a
	s.main = main
	s.mainInv = mainInv
	if a != nil {
		a.OnReopen(func() { s.ShowMain() })
	}
	if s.pendingShow.Swap(false) {
		s.ShowMain()
	}
	s.SyncStatusItem()
	s.refreshQuickShortcut()
}

// CloseRequested is the main window's OnCloseRequest handler. With
// "close hides to tray" active and an icon installed it hides the window;
// otherwise it lets the window close.
func (s *Shell) CloseRequested(allow func()) {
	if s.config.CloseHidesToTray() && s.hasStatus && s.main != nil {
		s.main.Hide()
		return
	}
	s.closeQuick()
	allow()
}

// ShowMain brings the main window back to the front.
func (s *Shell) ShowMain() {
	if s.main != nil {
		s.main.Show()
	}
}

// MainActivated and MainDeactivated report whether the main window is the
// active window; wire them to the main window's app.Config.OnActivate and
// OnDeactivate so the global shortcut can tell a window in front from one that
// is only visible behind another app.
func (s *Shell) MainActivated()   { s.mainActive = true }
func (s *Shell) MainDeactivated() { s.mainActive = false }

// toggleMain shows the main window, and hides it when it is already the window
// in front: the shortcut opens and hides in turn.
func (s *Shell) toggleMain() {
	if s.main == nil || s.main.Closed() {
		return
	}
	if !s.main.Hidden() && !s.main.Minimized() && s.mainActive {
		s.mainActive = false
		s.main.Hide()
		return
	}
	s.ShowMain()
}

// OpenSettings opens the settings dialog (showing the main window first when
// the dialog was requested from the tray menu).
func (s *Shell) OpenSettings() {
	s.ShowMain()
	s.settingsOpen = true
	if s.opts.OnSettingsOpen != nil {
		s.opts.OnSettingsOpen()
	}
	s.Invalidate()
}

// Quit ends the application.
func (s *Shell) Quit() {
	s.Close()
	if s.application != nil {
		s.application.Quit()
	}
}

// Invalidate repaints the main window and the quick window when open.
func (s *Shell) Invalidate() {
	if s.mainInv != nil {
		s.mainInv.Invalidate()
	}
	if s.quickInv != nil {
		s.quickInv.Invalidate()
	}
}

// SyncStatusItem adds or removes the tray icon to match the current settings.
func (s *Shell) SyncStatusItem() {
	want := s.application != nil && s.config.TrayIconEnabled()
	if want && !s.hasStatus {
		s.addStatusItem()
		return
	}
	if !want && s.hasStatus {
		s.closeQuick()
		if s.status != nil {
			s.status.Remove()
		}
		s.status = nil
		s.hasStatus = false
	}
}

func (s *Shell) trayIconTool() string {
	if s.opts.Suite {
		return ToolToolbox
	}
	return s.opts.FixedTool
}

func (s *Shell) toolTitle(id string) string {
	for _, t := range s.opts.Tools {
		if t.ID == id {
			return t.Title
		}
	}
	switch id {
	case ToolToolbox:
		return "工具箱"
	case ToolIgnite:
		return "Ignite"
	case ToolAPI:
		return "VivaAPI"
	case ToolPDMA:
		return "Pdma"
	case ToolHistory:
		return "AI 历史"
	case ToolELK:
		return "Elk"
	}
	return "ToolPocket"
}

func (s *Shell) activeTool() string {
	if !s.opts.Suite {
		return s.opts.FixedTool
	}
	for _, t := range s.opts.Tools {
		if t.ID == s.config.TrayTool {
			return t.ID
		}
	}
	return ToolToolbox
}

// sharedQuickSize returns the size used by every tool's quick window. Older
// settings stored one size per tool; the active tool's size seeds the shared
// value once, after which adjusting any tool applies to all.
func (s *Shell) sharedQuickSize() appconfig.QuickSize {
	def := appconfig.QuickSize{Width: 960, Height: 680}
	if q := s.config.SharedSize(appconfig.QuickSize{}); q.Width >= 280 && q.Height >= 240 {
		return q
	}
	if q, ok := s.config.QuickSizes[s.activeTool()]; ok && q.Width >= 280 && q.Height >= 240 {
		return q
	}
	for _, tool := range s.opts.Tools {
		if q, ok := s.config.QuickSizes[tool.ID]; ok && q.Width >= 280 && q.Height >= 240 {
			return q
		}
	}
	return def
}

func (s *Shell) addStatusItem() {
	iconTool := s.trayIconTool()
	if s.opts.Suite {
		iconTool = "toolpocket"
	}
	icon, err := statusIcon(iconTool)
	if err != nil {
		return
	}
	title := s.toolTitle(s.trayIconTool())
	if s.opts.Suite {
		title = "ToolPocket"
	}
	item, err := s.application.AddStatusItem(app.StatusItemConfig{
		Tooltip: title,
		Icon:    icon,
		OnClick: s.handleStatusClick,
		Menu: func() []app.MenuItem {
			return []app.MenuItem{
				{Title: "打开主窗口", ID: "open-main", OnSelect: s.ShowMain},
				{Title: "设置…", ID: "settings", OnSelect: s.OpenSettings},
				{Separator: true},
				{Title: "退出", ID: "quit", OnSelect: s.Quit},
			}
		},
	})
	if err != nil {
		// Linux without a StatusNotifier host: stay usable without an icon.
		return
	}
	s.status = item
	s.hasStatus = true
}

func (s *Shell) handleStatusClick(click app.StatusClick) {
	s.quickAnchor = click.Anchor
	if s.config.TrayOpensMain() {
		s.closeQuick()
		s.ShowMain()
		return
	}
	if s.quick != nil {
		s.closeQuick()
		return
	}
	if !click.PanelDismissed {
		s.openQuick(click.Anchor)
	}
}

func (s *Shell) openQuick(anchor app.StatusAnchor) {
	if s.application == nil || s.opts.RenderQuick == nil || s.quickInv != nil {
		return
	}
	tool := s.activeTool()
	s.quickTool = tool
	size := s.sharedQuickSize()
	inv := &app.Invalidator{}
	s.quickInv = inv
	s.quickW, s.quickH = size.Width, size.Height
	cfg := app.Config{
		Title:       s.toolTitle(tool),
		Width:       size.Width,
		Height:      size.Height,
		WindowMode:  app.WindowPanel,
		Anchor:      anchor,
		Invalidator: inv,
		OnPointer:   s.handleQuickPointer,
		OnKey: func(event gfx.KeyEvent) gfx.EventResult {
			if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
				s.closeQuick()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{}
		},
		OnDeactivate: func() gfx.EventResult {
			s.closeQuick()
			return gfx.EventResult{}
		},
		OnClosed: s.detachQuick,
	}
	page := ui.PageConfig{View: func() {
		current := s.currentQuickTool()
		s.windowShortcut(s.closeQuick)
		s.quickView(current)
	}, Theme: s.QuickTheme()}
	w, err := desktop.OpenWindow(s.application, cfg, page)
	if err != nil {
		s.detachQuick()
		return
	}
	s.quick = w
	if s.opts.OnQuickOpen != nil {
		s.opts.OnQuickOpen(inv)
	}
}

func (s *Shell) detachQuick() {
	if s.quickInv != nil {
		if s.opts.OnQuickClose != nil {
			s.opts.OnQuickClose(s.quickInv)
		}
		s.quickInv = nil
	}
	s.quick = nil
	s.quickClosing = false
	s.quickW, s.quickH = 0, 0
	s.quickTool = ""
	s.resizing = false
	s.resizeMode = 0
}

func (s *Shell) closeQuick() {
	if s.quick.Closed() || s.quickClosing {
		return
	}
	// 原生关闭是异步的；收到 OnClosed 前不能再建一个面板。
	s.quickClosing = true
	closeQuickWindow(s.quick)
}

// QuickTheme is the theme shared with the quick window.
func (s *Shell) QuickTheme() *gfx.Theme {
	if s.opts.QuickTheme != nil {
		return s.opts.QuickTheme()
	}
	return &s.theme
}

// Theme returns the shell-owned theme pointer (standalone apps).
func (s *Shell) Theme() *gfx.Theme { return &s.theme }

// SyncSystemAppearance updates the shell-owned theme from the system look.
func (s *Shell) SyncSystemAppearance() {
	dark := app.SystemAppearance() == app.AppearanceDark
	if dark == s.systemDark {
		return
	}
	s.systemDark = dark
	if s.themeMode() == ThemeSystem {
		s.applyTheme()
		s.Invalidate()
	}
}

func (s *Shell) themeMode() string {
	if s.opts.ThemeMode != nil {
		return s.opts.ThemeMode()
	}
	switch s.config.ThemeMode {
	case ThemeLight, ThemeDark:
		return s.config.ThemeMode
	default:
		return ThemeSystem
	}
}

// darkNow reports whether the shell is drawing its dark appearance.
func (s *Shell) darkNow() bool {
	switch s.themeMode() {
	case ThemeDark:
		return true
	case ThemeLight:
		return false
	default:
		return s.systemDark
	}
}

// skinID returns the selected skin identifier, falling back to classic.
func (s *Shell) skinID() string {
	if s.opts.Skin != nil {
		return skin.Normalize(s.opts.Skin())
	}
	return skin.Normalize(s.config.Skin)
}

// Skin returns the selected skin identifier.
func (s *Shell) Skin() string { return s.skinID() }

// Dark reports whether the current appearance mode resolves to dark.
func (s *Shell) Dark() bool { return s.darkNow() }

func (s *Shell) applyTheme() {
	id := s.skinID()
	s.theme = skin.Theme(id, s.darkNow())
	skin.Activate(id)
}

// SetSkin applies and stores a skin choice.
func (s *Shell) SetSkin(id string) { s.setSkin(id) }

func (s *Shell) setSkin(id string) {
	id = skin.Normalize(id)
	if s.opts.SetSkin != nil {
		s.opts.SetSkin(id)
		s.config.Skin = id
	} else {
		s.config.Skin = id
		s.applyTheme()
	}
	s.Save()
	s.Invalidate()
}

// SkinControl declares the skin selector and its colour preview, for settings
// dialogs hosted by the shell or by an app.
func (s *Shell) SkinControl(t gfx.Theme) {
	SkinPicker(t, s.skinID(), s.darkNow(), s.setSkin)
}

// SkinPicker declares the "皮肤" select and a row of colour swatches showing
// the selected skin in the current appearance.
func SkinPicker(t gfx.Theme, current string, dark bool, pick func(string)) {
	ui.Column().Gap(4).Children(func() {
		ui.Text("皮肤").FontSize(12).Color(t.MutedForeground)
		chosen := skin.Normalize(current)
		if ui.Select(&chosen, skin.IDs(), skin.Name).Width(200).Label("皮肤").Changed() {
			pick(chosen)
		}
		SkinSwatches(skin.Get(current), dark)
	})
}

// SkinSwatches paints a small preview of the skin's main colours.
func SkinSwatches(s *skin.Skin, dark bool) {
	p := s.Theme(dark)
	swatch := func(c gfx.Color) ui.Box {
		return ui.Column().Size(16, 16).Radius(skin.Radius(4)).Background(c).Border(1, p.Border).Children(func() {})
	}
	ui.Row().Gap(4).Items(ui.Center).Children(func() {
		swatch(p.Background)
		swatch(p.Card)
		swatch(p.Primary)
		swatch(p.Foreground)
		swatch(p.Selection)
		ui.Text(s.Name).FontSize(11).Color(p.MutedForeground)
	})
}

func (s *Shell) setThemeMode(mode string) {
	if mode != ThemeSystem && mode != ThemeLight && mode != ThemeDark {
		mode = ThemeSystem
	}
	if s.opts.SetThemeMode != nil {
		s.opts.SetThemeMode(mode)
	} else {
		s.config.ThemeMode = mode
		s.applyTheme()
		s.Save()
	}
	s.Invalidate()
}

// currentQuickTool returns the tool shown by the open quick window.
func (s *Shell) currentQuickTool() string {
	if s.quickTool != "" {
		return s.quickTool
	}
	return s.activeTool()
}

// switchQuickTool changes the app shown by the open quick window. Every tool
// shares one quick-window size, so switching keeps the current size.
func (s *Shell) switchQuickTool(id string) {
	if !s.opts.Suite || s.quickTool == id {
		return
	}
	found := false
	for _, tool := range s.opts.Tools {
		if tool.ID == id {
			found = true
			break
		}
	}
	if !found {
		return
	}
	s.quickTool = id
	if s.quick != nil {
		_ = s.quick.SetTitle(s.toolTitle(id))
	}
	if s.quickInv != nil {
		s.quickInv.Invalidate()
	}
}

// quickTabStrip declares the app tabs at the top of the suite's quick window.
func (s *Shell) quickTabStrip(t gfx.Theme, current string) {
	if !s.opts.Suite || len(s.opts.Tools) <= 1 {
		return
	}
	ui.Row().FillWidth().Height(40).PadSides(0, 8, 0, 8).Gap(4).Items(ui.Center).Background(t.Card).
		DrawOver(func(d *ui.DrawContext) {
			r := d.Rect
			d.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y + r.Height - 1, Width: r.Width, Height: 1}, t.Border)
		}).Children(func() {
		for _, tool := range s.opts.Tools {
			tt := tool
			selected := current == tt.ID
			ui.Key("quick-tab:" + tt.ID)
			ink := t.Foreground
			weight := float32(gfx.WeightRegular)
			if selected {
				weight = 600
			} else {
				ink.Alpha *= 0.65
			}
			row := ui.Row().Height(28).PadSides(0, 10, 0, 10).Radius(skin.Radius(8)).Items(ui.Center).Grow(0).Shrink(0).
				Background(func() gfx.Color {
					if selected {
						return t.Primary.WithAlpha(0.12)
					}
					return gfx.Color{}
				}()).Transition().Hover(ui.Look{}.Background(t.Hover)).
				HitWith(ui.ID(), "快速切换 "+tt.Title, gfx.HitOptions{Role: gfx.RoleTab, Value: tt.Title, Selected: selected}).
				Children(func() {
					ui.Text(tt.Title).FontSize(12).Weight(weight).Color(ink)
				})
			if row.Clicked() {
				s.switchQuickTool(tt.ID)
			}
		}
		ui.Spacer()
	})
}

func (s *Shell) quickView(tool string) {
	t := *s.QuickTheme()
	ui.Stack().Fill().Background(t.Background).Children(func() {
		ui.Column().Fill().Children(func() {
			s.quickTabStrip(t, tool)
			ui.Column().Grow(1).FillWidth().Children(func() {
				if s.opts.RenderQuick != nil {
					s.opts.RenderQuick(tool)
				}
			})
		})
		// The right edge, bottom edge and bottom-right corner resize the
		// frameless panel; the corner carries a small always-visible grip.
		ui.Column().Absolute().Right(0).Top(0).Bottom(20).Width(6).
			HitWith(ui.ID(), "调整快速窗口宽度", gfx.HitOptions{Cursor: gfx.PointerCursorResizeHorizontal}).
			Children(func() {})
		ui.Column().Absolute().Left(0).Right(20).Bottom(0).Height(6).
			HitWith(ui.ID(), "调整快速窗口高度", gfx.HitOptions{Cursor: gfx.PointerCursorResizeVertical}).
			Children(func() {})
		ui.Column().Absolute().Right(0).Bottom(0).Size(20, 20).
			HitWith(ui.ID(), "调整快速窗口大小", gfx.HitOptions{Cursor: gfx.PointerCursorResizeNWSE}).
			DrawOver(func(d *ui.DrawContext) {
				c := t.MutedForeground.WithAlpha(0.38)
				if d.State.Hovered || d.State.Pressed || s.resizing {
					c = t.Foreground.WithAlpha(0.72)
				}
				for i := 0; i < 3; i++ {
					off := float32(5 + i*4)
					x := d.Rect.X + d.Rect.Width - off
					y := d.Rect.Y + d.Rect.Height - off
					d.Canvas.Rounded(ui.Rect{X: x, Y: y, Width: 3, Height: 3}, 1.5, c)
				}
			}).Children(func() {})
	})
}

func (s *Shell) handleQuickPointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		w := s.quickW
		h := s.quickH
		if w <= 0 {
			w = int(event.Viewport.Width)
		}
		if h <= 0 {
			h = int(event.Viewport.Height)
		}
		wf, hf := float32(w), float32(h)
		mode := uint8(0)
		switch {
		case event.X >= wf-20 && event.Y >= hf-20:
			mode = 3
		case event.X >= wf-6:
			mode = 1
		case event.Y >= hf-6:
			mode = 2
		}
		if mode != 0 {
			s.resizing = true
			s.resizeMode = mode
			s.dragStartX, s.dragStartY = event.ScreenX, event.ScreenY
			s.dragStartW, s.dragStartH = w, h
			return gfx.EventResult{Handled: true}
		}
	case gfx.PointerMove:
		if !s.resizing {
			return gfx.EventResult{}
		}
		nw, nh := s.dragStartW, s.dragStartH
		if s.resizeMode&1 != 0 {
			nw = s.dragStartW + int(event.ScreenX-s.dragStartX)
		}
		if s.resizeMode&2 != 0 {
			nh = s.dragStartH + int(event.ScreenY-s.dragStartY)
		}
		nw = clamp(nw, 280, 1500)
		nh = clamp(nh, 240, 1100)
		if nw != s.quickW || nh != s.quickH {
			s.quickW, s.quickH = nw, nh
			if s.quick != nil {
				resizeQuickWindow(s.quick, nw, nh)
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.PointerUp:
		if !s.resizing {
			return gfx.EventResult{}
		}
		s.resizing = false
		s.resizeMode = 0
		s.config.SetSharedSize(appconfig.QuickSize{Width: s.quickW, Height: s.quickH})
		s.Save()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// GearButton declares the settings gear button and returns its box.
func (s *Shell) GearButton(t gfx.Theme) ui.Box {
	b := GearButton("设置")
	if b.Clicked() {
		s.settingsOpen = true
		if s.opts.OnSettingsOpen != nil {
			s.opts.OnSettingsOpen()
		}
		s.Invalidate()
	}
	return b
}

// GearButton declares a ghost gear icon button with the given accessible name.
func GearButton(label string) ui.Box {
	return ui.Button(label).Icon(gearIcon).IconOnly().Small().Ghost().Tooltip(label)
}

// appSettingsName is the left-tab name of the app's own settings page.
func (s *Shell) appSettingsName() string {
	if s.opts.Suite {
		// The suite's own settings page holds the toolbox preferences.
		return "工具箱"
	}
	return s.toolTitle(s.opts.FixedTool)
}

// ShortcutSettings declares the shortcut page shared by app settings dialogs.
func (s *Shell) ShortcutSettings(t gfx.Theme) {
	ui.Column().Gap(14).Children(func() {
		ui.Column().Gap(6).Children(func() {
			ui.Text("窗口快捷键").FontSize(12).Bold()
			s.quickShortcutSettings()
		})
		ui.Divider()
		ui.Column().Gap(6).Children(func() {
			ui.Text("主窗口").FontSize(12).Bold()
			s.closeShortcutSettings()
		})
	})
}

// SettingsDialog declares the shared settings modal with left-side tabs:
// 基本, the app's own settings, and 快捷键.
func (s *Shell) SettingsDialog(t gfx.Theme) {
	if !s.settingsOpen {
		return
	}
	appTab := s.appSettingsName()
	tabs := []string{"基本", appTab}
	for _, extra := range s.opts.ExtraTabs {
		if extra.Name != "" && !containsTab(tabs, extra.Name) {
			tabs = append(tabs, extra.Name)
		}
	}
	tabs = append(tabs, "快捷键")
	ui.Modal(&s.settingsOpen, "设置", ui.ModalSpec{Width: 720}, func() {
		SettingsWithTabs(t, &s.settingsTab, tabs, func(tab string) {
			switch tab {
			case "基本":
				ui.Column().Gap(14).Children(func() {
					ui.Column().Gap(4).Children(func() {
						ui.Text("主题").FontSize(12).Muted()
						mode := s.themeMode()
						if ui.Select(&mode, []string{ThemeSystem, ThemeLight, ThemeDark}, themeLabel).Width(200).Label("主题").Changed() {
							s.setThemeMode(mode)
						}
					})
					s.SkinControl(t)
					s.SettingsSection(t)
				})
			case "快捷键":
				s.ShortcutSettings(t)
			default:
				for _, extra := range s.opts.ExtraTabs {
					if extra.Name == tab && extra.View != nil {
						extra.View(t)
						return
					}
				}
				if s.opts.ExtraSettings != nil {
					s.opts.ExtraSettings(t)
				} else {
					ui.Column().Gap(8).Children(func() {
						ui.Text(appTab + " 暂无专属设置").Muted().FontSize(12)
					})
				}
			}
		})
	}, func() {
		if ui.Button("关闭").Primary().Clicked() {
			s.settingsOpen = false
		}
	})
}

// SettingsSection declares the tray-related settings controls, for dialogs
// that host them alongside app-specific settings.
func (s *Shell) SettingsSection(t gfx.Theme) {
	ui.Column().Gap(12).Children(func() {
		ui.Column().Gap(4).Children(func() {
			ui.Text("点击托盘图标时").FontSize(12).Muted()
			action := s.config.TrayActionOrDefault()
			if ui.Select(&action, []string{appconfig.TrayActionMain, appconfig.TrayActionQuick}, trayActionLabel).Width(200).Label("点击托盘图标时").Changed() {
				s.config.SetTrayAction(action)
				s.Save()
				s.Invalidate()
			}
		})
		if s.opts.Suite {
			ids := make([]string, 0, len(s.opts.Tools))
			labels := make(map[string]string, len(s.opts.Tools))
			for _, tool := range s.opts.Tools {
				ids = append(ids, tool.ID)
				labels[tool.ID] = tool.Title
			}
			ui.Column().Gap(4).Children(func() {
				ui.Text("快速窗口显示的工具").FontSize(12).Muted()
				picked := s.activeTool()
				sel := ui.Select(&picked, ids, func(id string) string { return labels[id] }).Width(200).Label("快速窗口显示的工具")
				if sel.Changed() {
					s.config.TrayTool = picked
					s.Save()
					s.Invalidate()
				}
			})
		}
		ui.Column().Gap(4).Children(func() {
			ui.Text("关闭主窗口时").FontSize(12).Muted()
			mode := "quit"
			if s.config.CloseHidesToTray() {
				mode = "tray"
			}
			if ui.Select(&mode, []string{"tray", "quit"}, closeLabel).Width(200).Label("关闭主窗口时").Changed() {
				s.config.SetCloseHidesToTray(mode == "tray")
				s.Save()
				s.Invalidate()
			}
		})
		show := s.config.TrayIconEnabled()
		if ui.Switch(&show, "显示托盘图标").Changed() {
			s.config.SetTrayIconEnabled(show)
			s.Save()
			s.SyncStatusItem()
			s.Invalidate()
		}
	})
}

func themeLabel(v string) string {
	switch v {
	case ThemeLight:
		return "浅色"
	case ThemeDark:
		return "深色"
	default:
		return "跟随系统"
	}
}

func trayActionLabel(v string) string {
	if v == appconfig.TrayActionQuick {
		return "打开快速窗口"
	}
	return "打开软件本体"
}

func closeLabel(v string) string {
	if v == "quit" {
		return "直接退出"
	}
	return "隐藏到托盘"
}

//go:embed icons/*.png
var iconFS embed.FS

// statusIcon decodes the embedded PNG for a tool. macOS gets a monochrome
// template icon tinted by the system menu bar; other platforms get the
// colored application icon.
func statusIcon(tool string) (app.StatusIcon, error) {
	name := "icons/color-" + tool + ".png"
	template := false
	if runtime.GOOS == "darwin" {
		name = "icons/tpl-" + tool + ".png"
		template = true
	}
	raw, err := iconFS.ReadFile(name)
	if err != nil {
		return app.StatusIcon{}, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return app.StatusIcon{}, err
	}
	b := img.Bounds()
	size := b.Dx()
	if b.Dy() < size {
		size = b.Dy()
	}
	rgba := make([]byte, size*size*4)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			off := (y*size + x) * 4
			rgba[off] = byte(r >> 8)
			rgba[off+1] = byte(g >> 8)
			rgba[off+2] = byte(bl >> 8)
			rgba[off+3] = byte(a >> 8)
		}
	}
	return app.StatusIcon{Size: size, RGBA: rgba, Template: template}, nil
}

// gearIcon is a simple cog drawn as a vector glyph for the settings button.
var gearIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(12, 4), gfx.LineTo(12, 7),
	gfx.MoveTo(12, 17), gfx.LineTo(12, 20),
	gfx.MoveTo(4, 12), gfx.LineTo(7, 12),
	gfx.MoveTo(17, 12), gfx.LineTo(20, 12),
	gfx.MoveTo(6.34, 6.34), gfx.LineTo(8.46, 8.46),
	gfx.MoveTo(15.54, 15.54), gfx.LineTo(17.66, 17.66),
	gfx.MoveTo(6.34, 17.66), gfx.LineTo(8.46, 15.54),
	gfx.MoveTo(15.54, 8.46), gfx.LineTo(17.66, 6.34),
	gfx.MoveTo(12, 8.5), gfx.CubicTo(13.93, 8.5, 15.5, 10.07, 15.5, 12),
	gfx.CubicTo(15.5, 13.93, 13.93, 15.5, 12, 15.5),
	gfx.CubicTo(10.07, 15.5, 8.5, 13.93, 8.5, 12),
	gfx.CubicTo(8.5, 10.07, 10.07, 8.5, 12, 8.5),
}}
