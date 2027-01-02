package main

import (
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/appconfig"
	"toolpocket/internal/appdir"
	"toolpocket/internal/elk"
	"toolpocket/internal/history"
	"toolpocket/internal/ignite"
	"toolpocket/internal/pdmaner"
	"toolpocket/internal/store"
	"toolpocket/internal/toolbox"
	"toolpocket/internal/tray"
	"toolpocket/internal/uistyle"
	"toolpocket/internal/vivaapi"
)

const (
	tabIgnite  = "ignite"
	tabAPI     = "vivaapi"
	tabPDMA    = "pdma"
	tabHistory = "history"
	tabELK     = "elk"
	tabToolbox = "toolbox"
)

type settings = appconfig.Settings

var defaultTabOrder = []string{tabIgnite, tabAPI, tabPDMA, tabHistory, tabELK, tabToolbox}

func validTab(tab string) bool {
	switch tab {
	case tabIgnite, tabAPI, tabPDMA, tabHistory, tabELK, tabToolbox:
		return true
	default:
		return false
	}
}

func normalizeTabOrder(saved []string) []string {
	order := make([]string, 0, len(defaultTabOrder))
	seen := make(map[string]bool, len(defaultTabOrder))
	for _, tab := range saved {
		if !validTab(tab) || seen[tab] {
			continue
		}
		order = append(order, tab)
		seen[tab] = true
	}
	// Insert a tab missing from saved settings at its default position: right
	// after the nearest earlier default tab that is already in the order, so
	// a new tab (Elk) lands to the right of AI 历史 instead of at the
	// far right of an existing user's saved layout.
	for i, tab := range defaultTabOrder {
		if seen[tab] {
			continue
		}
		pos := 0
		for j := i - 1; j >= 0; j-- {
			if idx := indexTab(order, defaultTabOrder[j]); idx >= 0 {
				pos = idx + 1
				break
			}
		}
		order = append(order, "")
		copy(order[pos+1:], order[pos:])
		order[pos] = tab
		seen[tab] = true
	}
	return order
}

func indexTab(order []string, tab string) int {
	for i, t := range order {
		if t == tab {
			return i
		}
	}
	return -1
}

type paths struct {
	dataRoot     string
	apiWorkspace string
	igniteDir    string
	historyCache string
	historyPrefs string
	toolboxPrefs string
	settingsPath string
	elkConfig    string
	elkCache     string
	claudeRoot   string
	codexRoot    string
	geminiRoot   string
	qwenRoot     string
}

type model struct {
	tab        string
	tabOrder   []string
	tabHits    []gfx.ID
	tabTargets map[gfx.ID]string
	tabRects   map[string]gfx.Rect

	tabDragSource       string
	tabDragActive       bool
	tabDragStartX       float32
	tabDragStartY       float32
	tabDragStartScreenX float32
	tabDragStartScreenY float32
	tabDragStartOrder   []string
	tabDragRects        []gfx.Rect

	modHeld atomic.Bool

	ignite  *ignite.App
	api     *vivaapi.App
	hist    *history.Model
	elk     *elk.Model
	pdma    *pdmaner.Model
	toolbox *toolbox.Model
	tray    *tray.Shell
	paths   paths

	themeInit        bool
	histNeedActivate bool
	wasHistoryTab    bool
}

func loadSettings(path string) settings {
	return appconfig.Load(path)
}

func saveSettings(path string, s settings) {
	appconfig.Save(path, s)
}

// defaultPaths takes the shared data locations resolved by internal/appdir.
func defaultPaths() paths {
	p := appdir.Default()
	return paths{
		dataRoot:     p.Root,
		apiWorkspace: p.VivaAPIWorkspace,
		igniteDir:    p.IgniteDir,
		historyCache: p.HistoryCache,
		historyPrefs: p.HistoryPrefs,
		toolboxPrefs: p.ToolboxPrefs,
		settingsPath: p.SettingsPath,
		elkConfig:    p.ElkConfig,
		elkCache:     p.ElkCache,
		claudeRoot:   p.ClaudeRoot,
		codexRoot:    p.CodexRoot,
		geminiRoot:   p.GeminiRoot,
		qwenRoot:     p.QwenRoot,
	}
}

func newModelWith(p paths, sec store.SecretStore) *model {
	api := vivaapi.New(p.apiWorkspace, sec)
	inv := api.Invalidator()
	del := api.Delivery()
	ign := ignite.New(p.igniteDir, inv)
	post := func(fn func()) {
		if !del.Post(fn) {
			fn()
		}
	}
	var m *model
	sh := tray.New(tray.Options{
		SettingsPath: p.settingsPath,
		Suite:        true,
		RenderQuick:  func(tool string) { m.quickView(tool) },
		QuickTheme:   func() *gfx.Theme { return api.Theme() },
		ThemeMode:    api.ThemeMode,
		SetThemeMode: api.SetThemeMode,
		Skin:         api.Skin,
		SetSkin:      api.SetSkin,
		OnQuickOpen: func(q *app.Invalidator) {
			api.AddInvalidator(q)
			ign.AddInvalidator(q)
		},
		OnQuickClose: func(q *app.Invalidator) {
			api.RemoveInvalidator(q)
			ign.RemoveInvalidator(q)
		},
		ExtraSettings: func(t gfx.Theme) {
			ui.Column().Gap(8).Children(func() {
				ui.Text("工具箱").FontSize(12).Muted()
				on := m.toolbox.AutoCopyAfterConvert()
				if ui.Switch(&on, "通用信息转换后自动复制结果").Changed() {
					m.toolbox.SetAutoCopyAfterConvert(on)
				}
			})
		},
		ExtraTabs: []tray.SettingsTab{
			{Name: "VivaAPI", View: api.SettingsView},
			{Name: "Ignite", View: ign.SettingsView},
		},
		OnSettingsOpen: api.SyncSettings,
	})
	api.SetTray(sh)
	api.SetSkin(sh.Settings().Skin)
	hist := history.NewWithRoots(history.Roots{
		Claude: p.claudeRoot,
		Codex:  p.codexRoot,
		Gemini: p.geminiRoot,
		Qwen:   p.qwenRoot,
	}, p.historyCache, p.historyPrefs, post, api.Repaint)
	pd := pdmaner.NewWithPrefs(filepath.Join(p.dataRoot, "pdma-files.json"))
	box := toolbox.NewWithPrefs(p.toolboxPrefs)
	elkM := elk.NewWithCache(p.elkConfig, p.elkCache, post)
	s := *sh.Settings()
	tab := s.LastTab
	if !validTab(tab) {
		tab = tabAPI
	}
	m = &model{
		tab:        tab,
		tabOrder:   normalizeTabOrder(s.TabOrder),
		tabTargets: map[gfx.ID]string{},
		tabRects:   map[string]gfx.Rect{},
		ignite:     ign,
		api:        api,
		hist:       hist,
		elk:        elkM,
		pdma:       pd,
		toolbox:    box,
		tray:       sh,
		paths:      p,
	}
	if tab == tabHistory {
		m.histNeedActivate = true
	}
	return m
}

func (m *model) saveSettings() {
	st := m.tray.Settings()
	st.LastTab = m.tab
	st.TabOrder = normalizeTabOrder(m.tabOrder)
	m.tray.Save()
}

func (m *model) setTab(tab string) {
	if tab == m.tab {
		return
	}
	m.tab = tab
	if tab == tabHistory {
		m.histNeedActivate = true
	} else if m.wasHistoryTab {
		m.hist.SavePrefs()
	}
	m.saveSettings()
}

func (m *model) config() app.Config {
	cfg := app.Config{
		Title:          "ToolPocket",
		Class:          "io.toolpocket.toolpocket",
		Icon:           appWindowIcon(),
		Width:          1360,
		Height:         900,
		MinWidth:       1080,
		MinHeight:      660,
		WindowMode:     app.WindowCustomTitlebar,
		TitlebarHeight: 46,
		Invalidator:    m.api.Invalidator(),
		Delivery:       m.api.Delivery(),
		OnCloseRequest: m.tray.CloseRequested,
		OnActivate:     m.tray.MainActivated,
		OnDeactivate: func() gfx.EventResult {
			m.tray.MainDeactivated()
			return gfx.EventResult{}
		},
		OnClosed: func() {
			m.hist.SavePrefs()
			m.ignite.OnClosed()
			m.api.OnClosed()
			m.pdma.OnClosed()
		},
		OnFrameChange: func(frame gfx.Rect) {
			m.ignite.OnFrameChange(frame)
		},
		WindowBorderColor: func() app.Color { return app.Color{} },
		OnPointer: func(event gfx.PointerEvent) gfx.EventResult {
			return m.handlePointer(event)
		},
		OnKey: func(event gfx.KeyEvent) gfx.EventResult {
			if result, handled := m.handleTabKey(event); handled {
				return result
			}
			if m.tab == tabAPI {
				return m.api.HandleKey(event)
			}
			return gfx.EventResult{}
		},
	}
	if r, ok := m.ignite.SavedFrame(); ok {
		cfg.Width = int(r.Width)
		cfg.Height = int(r.Height)
		if r.X != 0 || r.Y != 0 {
			cfg.Origin = &gfx.Point{X: r.X, Y: r.Y}
		}
	}
	return cfg
}

func (m *model) ensureTheme() {
	if !m.themeInit {
		m.themeInit = true
		m.api.InitTheme()
	}
}

func (m *model) quickView(tool string) {
	m.ensureTheme()
	if tool == tabHistory {
		m.histNeedActivate = false
		m.hist.Activate()
	}
	m.wasHistoryTab = tool == tabHistory
	switch tool {
	case tabIgnite:
		m.ignite.View()
	case tabPDMA:
		m.pdma.View()
	case tabHistory:
		m.hist.View()
	case tabELK:
		m.elk.View()
	case tabToolbox:
		m.toolbox.View()
	default:
		m.api.View()
	}
}

func (m *model) page() {
	m.ensureTheme()
	for i, tab := range m.tabOrder {
		if i < 9 && ui.Shortcut(ui.Primary, strconv.Itoa(i+1)) {
			m.setTab(tab)
		}
	}
	if m.histNeedActivate && m.tab == tabHistory {
		m.histNeedActivate = false
		m.hist.Activate()
	}
	m.wasHistoryTab = m.tab == tabHistory
	t := *ui.PageTheme()
	ui.Column().Fill().Background(t.Background).Children(func() {
		m.topTabs(t)
		if m.tab == tabAPI {
			m.tray.MainWindowShortcutWith(m.api.CloseOwnShortcut)
		} else {
			m.tray.MainWindowShortcut()
		}
		ui.Column().Grow(1).FillWidth().Children(func() {
			switch m.tab {
			case tabIgnite:
				m.ignite.View()
			case tabPDMA:
				m.pdma.View()
			case tabHistory:
				m.hist.View()
			case tabELK:
				m.elk.View()
			case tabToolbox:
				m.toolbox.View()
			default:
				m.api.View()
			}
		})
	})
	m.tray.SettingsDialog(t)
}

func tabLabel(tab string) string {
	switch tab {
	case tabIgnite:
		return "Ignite"
	case tabAPI:
		return "VivaAPI"
	case tabPDMA:
		return "Pdma"
	case tabHistory:
		return "AI 历史"
	case tabELK:
		return "Elk"
	default:
		return "工具箱"
	}
}

func (m *model) topTabs(t gfx.Theme) {
	left, right := uistyle.TitlebarPadding(false)
	ui.Column().FillWidth().Children(func() {
		ui.Row().FillWidth().Height(46).PadLeft(left).PadRight(right).
			Gap(10).Items(ui.Center).MovesWindow().Children(func() {
			ui.Row().Gap(6).Items(ui.Center).Children(func() {
				if bm := appLogoBitmap(); bm.Width > 0 {
					ui.Row().Size(22, 22).Draw(func(d *ui.DrawContext) {
						d.Canvas.DrawBitmap(bm, d.Rect)
					})
				}
				ui.Text("ToolPocket").FontSize(13).Bold().Color(t.Foreground)
			})
			ui.Divider().Height(18)
			before := m.tab
			m.tabTargets = map[gfx.ID]string{}
			m.tabHits = m.tabHits[:0]
			ui.Row().Gap(2).Pad(3).Radius(10).Background(t.Muted.WithAlpha(0.55)).Children(func() {
				for i, tab := range m.tabOrder {
					m.topTab(t, tab, i+1)
				}
			})
			if m.tab != before {
				m.onTabWidgetChanged(before)
			}
			ui.Spacer()
			m.tray.GearButton(t)
		})
		ui.Divider()
	})
}

const tabHintSlot uint8 = 64

var tabHintMotion = gfx.Motion{Duration: 150 * time.Millisecond, Easing: gfx.EaseOut}

// setModHeld records whether the primary shortcut modifier is held down.
func (m *model) setModHeld(held bool) {
	if m.modHeld.Swap(held) != held {
		m.api.Invalidator().Invalidate()
	}
}

func (m *model) topTab(t gfx.Theme, tab string, shortcut int) {
	selected := m.tab == tab
	label := tabLabel(tab)
	ui.Key("tab:" + tab)
	hitID := ui.ID()
	m.tabHits = append(m.tabHits, hitID)
	m.tabTargets[hitID] = tab
	ink := t.Foreground
	if !selected {
		ink.Alpha *= 0.60
	}
	hintTarget := float32(0)
	if m.modHeld.Load() && ui.Canvas().WindowActive() {
		hintTarget = 1
	}
	hint := ui.Canvas().Animate(hitID, tabHintSlot, hintTarget, tabHintMotion)
	row := ui.Row().Height(28).PadX(10).Center().Radius(7).Transition()
	if selected {
		row = row.Background(t.Card).Shadow(gfx.ShadowXS)
	} else {
		row = row.Hover(ui.Look{}.Background(t.Hover))
	}
	row = row.Focus(ui.Look{}.Ring(2, t.Ring.WithAlpha(0.5))).
		HitWith(hitID, label, gfx.HitOptions{
			Role: gfx.RoleTab, Value: label, Selected: selected, SkipTab: !selected,
		}).Children(func() {
		ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(ink)
	})
	row = row.Draw(func(d *ui.DrawContext) {
		r := d.Rect
		m.tabRects[tab] = r
		if hint > 0.001 {
			bg := t.Primary
			bg.Alpha *= hint
			fg := t.PrimaryForeground
			fg.Alpha *= hint
			badge := gfx.Rect{
				X:      r.X + r.Width - 12,
				Y:      r.Y + 1 + (1-hint)*2,
				Width:  11,
				Height: 11,
			}
			d.Canvas.Rounded(badge, 3.5, bg)
			d.Canvas.LabelCenter(strconv.Itoa(shortcut), badge, gfx.TextStyle{Size: 7.5, Weight: gfx.WeightMedium, Color: fg})
		}
	})
	if m.tabDragActive && m.tabDragSource == tab {
		row = row.Opacity(uistyle.DragSourceOpacity).DrawOver(func(d *ui.DrawContext) {
			uistyle.DrawInsertionLine(d, true)
		})
	}
	if row.Clicked() {
		m.tab = tab
	}
}

func (m *model) clearTabDrag() {
	m.tabDragSource = ""
	m.tabDragActive = false
	m.tabDragStartOrder = m.tabDragStartOrder[:0]
	m.tabDragRects = m.tabDragRects[:0]
}

func (m *model) hasTab(tab string) bool {
	for _, t := range m.tabOrder {
		if t == tab {
			return true
		}
	}
	return false
}

// previewTabDrag moves the dragged tab to the slot under pointerX, using the
// tab rectangles captured when the press began so the order stays stable as
// the tabs slide under the pointer.
func (m *model) previewTabDrag(pointerX float32) {
	src := m.tabDragSource
	rest := make([]string, 0, len(m.tabDragStartOrder))
	slot := 0
	for i, tab := range m.tabDragStartOrder {
		if tab == src {
			continue
		}
		rest = append(rest, tab)
		if i < len(m.tabDragRects) {
			r := m.tabDragRects[i]
			if pointerX > r.X+r.Width/2 {
				slot++
			}
		}
	}
	if slot < 0 {
		slot = 0
	}
	if slot > len(rest) {
		slot = len(rest)
	}
	order := make([]string, 0, len(m.tabDragStartOrder))
	order = append(order, rest[:slot]...)
	order = append(order, src)
	order = append(order, rest[slot:]...)
	same := len(order) == len(m.tabOrder)
	if same {
		for i := range order {
			if order[i] != m.tabOrder[i] {
				same = false
				break
			}
		}
	}
	if !same {
		m.tabOrder = normalizeTabOrder(order)
	}
}

// handlePointer implements tab drag reordering with a live preview and a
// wider, more forgiving hit area than the old drop targets.
func (m *model) handlePointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		tab, ok := m.tabTargets[event.Target]
		if !ok {
			return gfx.EventResult{}
		}
		m.tabDragSource = tab
		m.tabDragActive = false
		m.tabDragStartX, m.tabDragStartY = event.X, event.Y
		m.tabDragStartScreenX, m.tabDragStartScreenY = event.ScreenX, event.ScreenY
		m.tabDragStartOrder = append(m.tabDragStartOrder[:0], m.tabOrder...)
		m.tabDragRects = m.tabDragRects[:0]
		for _, tabID := range m.tabDragStartOrder {
			m.tabDragRects = append(m.tabDragRects, m.tabRects[tabID])
		}
		return gfx.EventResult{}
	case gfx.PointerMove:
		if m.tabDragSource == "" {
			return gfx.EventResult{}
		}
		if !m.tabDragActive {
			dx := event.X - m.tabDragStartX
			dy := event.Y - m.tabDragStartY
			if dx*dx+dy*dy < 25 {
				return gfx.EventResult{}
			}
			if !m.hasTab(m.tabDragSource) {
				m.clearTabDrag()
				return gfx.EventResult{}
			}
			m.tabDragActive = true
		}
		x := m.tabDragStartX + (event.ScreenX - m.tabDragStartScreenX)
		m.previewTabDrag(x)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.PointerUp:
		if m.tabDragSource == "" {
			return gfx.EventResult{}
		}
		wasDrag := m.tabDragActive
		m.clearTabDrag()
		if wasDrag {
			m.saveSettings()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{}
	}
	return gfx.EventResult{}
}

// handleTabKey keeps the top tabs' roving keyboard behavior: Left/Right move
// between tabs in their current order, Home/End jump to the ends, and moving
// activates the tab reached. Global shortcuts stay mapped to tab identities.
func (m *model) handleTabKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Release || event.Modifiers != 0 {
		return gfx.EventResult{}, false
	}
	current := -1
	for i, id := range m.tabHits {
		if id == event.Target {
			current = i
			break
		}
	}
	if current < 0 || len(m.tabHits) == 0 {
		return gfx.EventResult{}, false
	}
	next := -1
	switch event.Key {
	case gfx.KeyLeft:
		next = (current - 1 + len(m.tabHits)) % len(m.tabHits)
	case gfx.KeyRight:
		next = (current + 1) % len(m.tabHits)
	case gfx.KeyHome:
		next = 0
	case gfx.KeyEnd:
		next = len(m.tabHits) - 1
	default:
		return gfx.EventResult{}, false
	}
	target := m.tabHits[next]
	return gfx.EventResult{Handled: true, Repaint: true, Focus: target, FocusVisible: true, Activate: target}, true
}

func (m *model) onTabWidgetChanged(prev string) {
	if m.tab == tabHistory {
		m.histNeedActivate = true
	} else if prev == tabHistory {
		m.hist.SavePrefs()
	}
	m.saveSettings()
}
