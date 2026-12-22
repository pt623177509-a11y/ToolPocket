package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/appdir"
	"toolpocket/internal/history"
	"toolpocket/internal/ignite"
	"toolpocket/internal/pdmaner"
	"toolpocket/internal/store"
	"toolpocket/internal/toolbox"
	"toolpocket/internal/vivaapi"
)

const (
	tabIgnite  = "ignite"
	tabAPI     = "vivaapi"
	tabPDMA    = "pdma"
	tabHistory = "history"
	tabToolbox = "toolbox"
)

type settings struct {
	LastTab string `json:"lastTab"`
}

type paths struct {
	dataRoot     string
	apiWorkspace string
	igniteDir    string
	historyCache string
	historyPrefs string
	toolboxPrefs string
	settingsPath string
	claudeRoot   string
	codexRoot    string
	geminiRoot   string
	qwenRoot     string
}

type model struct {
	tab     string
	ignite  *ignite.App
	api     *vivaapi.App
	hist    *history.Model
	pdma    *pdmaner.Model
	toolbox *toolbox.Model
	paths   paths

	themeInit        bool
	histNeedActivate bool
	wasHistoryTab    bool
}

func loadSettings(path string) settings {
	var s settings
	raw, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	_ = json.Unmarshal(raw, &s)
	return s
}

func saveSettings(path string, s settings) {
	if path == "" {
		return
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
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
	hist := history.NewWithRoots(history.Roots{
		Claude: p.claudeRoot,
		Codex:  p.codexRoot,
		Gemini: p.geminiRoot,
		Qwen:   p.qwenRoot,
	}, p.historyCache, p.historyPrefs, post, inv.Invalidate)
	pd := pdmaner.NewWithPrefs(filepath.Join(p.dataRoot, "pdma-files.json"))
	box := toolbox.NewWithPrefs(p.toolboxPrefs)
	s := loadSettings(p.settingsPath)
	tab := s.LastTab
	if tab != tabIgnite && tab != tabAPI && tab != tabPDMA && tab != tabHistory && tab != tabToolbox {
		tab = tabAPI
	}
	m := &model{tab: tab, ignite: ign, api: api, hist: hist, pdma: pd, toolbox: box, paths: p}
	if tab == tabHistory {
		m.histNeedActivate = true
	}
	return m
}

func (m *model) saveSettings() {
	saveSettings(m.paths.settingsPath, settings{LastTab: m.tab})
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
		Title:       "ToolPocket",
		Width:       1360,
		Height:      900,
		MinWidth:    1080,
		MinHeight:   660,
		Invalidator: m.api.Invalidator(),
		Delivery:    m.api.Delivery(),
		OnClosed: func() {
			m.hist.SavePrefs()
			m.ignite.OnClosed()
			m.api.OnClosed()
			m.pdma.OnClosed()
		},
		OnFrameChange: func(frame gfx.Rect) {
			m.ignite.OnFrameChange(frame)
		},
		OnKey: func(event gfx.KeyEvent) gfx.EventResult {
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

func themeLabel(v string) string {
	switch v {
	case "light":
		return "浅色"
	case "dark":
		return "深色"
	default:
		return "跟随系统"
	}
}

func (m *model) page() {
	if !m.themeInit {
		m.themeInit = true
		m.api.InitTheme()
	}
	if ui.Shortcut(ui.Primary, "1") {
		m.setTab(tabIgnite)
	}
	if ui.Shortcut(ui.Primary, "2") {
		m.setTab(tabAPI)
	}
	if ui.Shortcut(ui.Primary, "3") {
		m.setTab(tabPDMA)
	}
	if ui.Shortcut(ui.Primary, "4") {
		m.setTab(tabHistory)
	}
	if ui.Shortcut(ui.Primary, "5") {
		m.setTab(tabToolbox)
	}
	if m.histNeedActivate && m.tab == tabHistory {
		m.histNeedActivate = false
		m.hist.Activate()
	}
	m.wasHistoryTab = m.tab == tabHistory
	t := *ui.PageTheme()
	ui.Column().Fill().Background(t.Background).Children(func() {
		m.topTabs(t)
		ui.Column().Grow(1).FillWidth().Children(func() {
			switch m.tab {
			case tabIgnite:
				m.ignite.View()
			case tabPDMA:
				m.pdma.View()
			case tabHistory:
				m.hist.View()
			case tabToolbox:
				m.toolbox.View()
			default:
				m.api.View()
			}
		})
	})
}

func (m *model) topTabs(t gfx.Theme) {
	ui.Row().FillWidth().MarginX(8).MarginTop(8).Height(42).Radius(12).Border(1, t.Border).
		Background(t.Card).Shadow(gfx.ShadowSM).PadSides(0, 12, 0, 12).Gap(10).Items(ui.Center).Children(func() {
		ui.Text("ToolPocket").FontSize(13).Bold().Color(t.Foreground)
		ui.Divider().Height(20)
		before := m.tab
		ui.Tabs(&m.tab, []string{tabIgnite, tabAPI, tabPDMA, tabHistory, tabToolbox}, func(v string) string {
			switch v {
			case tabIgnite:
				return "Ignite"
			case tabAPI:
				return "VivaAPI"
			case tabPDMA:
				return "Pdma"
			case tabHistory:
				return "AI 历史"
			default:
				return "工具箱"
			}
		}).Line().FontSize(12).PadY(0).Gap(2)
		if m.tab != before {
			m.onTabWidgetChanged(before)
		}
		ui.Spacer()
		mode := m.api.ThemeMode()
		sel := ui.Select(&mode, []string{store.ThemeSystem, store.ThemeLight, store.ThemeDark}, themeLabel).Width(120).Label("主题")
		if sel.Changed() {
			m.api.SetThemeMode(mode)
		}
	})
}

func (m *model) onTabWidgetChanged(prev string) {
	if m.tab == tabHistory {
		m.histNeedActivate = true
	} else if prev == tabHistory {
		m.hist.SavePrefs()
	}
	m.saveSettings()
}
