package history

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appdir"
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
	m := NewWithRoots(roots, p.HistoryCache, p.HistoryPrefs, post, inv.Invalidate)
	cfg := app.Config{
		Title:       "AI 历史",
		Width:       1360,
		Height:      900,
		MinWidth:    1080,
		MinHeight:   660,
		Invalidator: inv,
		Delivery:    del,
		OnClosed: func() {
			m.SavePrefs()
		},
	}
	activated := false
	view := func() {
		if !activated {
			activated = true
			m.Activate()
		}
		m.View()
	}
	return desktop.Run(cfg, ui.PageConfig{View: view, FollowSystemTheme: true})
}
