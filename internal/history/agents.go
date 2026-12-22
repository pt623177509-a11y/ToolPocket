package history

import (
	"path/filepath"

	"github.com/vivaui/viva/gfx"
)

// Supported AI coding tools. Each source is parsed by its own adapter into the
// same SessionMeta / Transcript model.
const (
	AgentClaude = "claude"
	AgentCodex  = "codex"
	AgentGemini = "gemini"
	AgentQwen   = "qwen"
)

// agentOrder is the order tools appear in filters and tags.
var agentOrder = []string{AgentClaude, AgentCodex, AgentGemini, AgentQwen}

func isKnownAgent(agent string) bool {
	for _, a := range agentOrder {
		if a == agent {
			return true
		}
	}
	return false
}

// Source is one tool's history root on disk.
type Source struct {
	Agent     string
	Root      string
	IndexPath string // optional metadata index (e.g. Codex session_index.jsonl)
}

// Roots holds the local history folders of every supported tool.
type Roots struct {
	Claude string
	Codex  string
	Gemini string
	Qwen   string
}

func (r Roots) sources() []Source {
	var out []Source
	if r.Claude != "" {
		out = append(out, Source{Agent: AgentClaude, Root: r.Claude})
	}
	if r.Codex != "" {
		out = append(out, Source{
			Agent:     AgentCodex,
			Root:      r.Codex,
			IndexPath: filepath.Join(filepath.Dir(filepath.Clean(r.Codex)), "session_index.jsonl"),
		})
	}
	if r.Gemini != "" {
		out = append(out, Source{Agent: AgentGemini, Root: r.Gemini})
	}
	if r.Qwen != "" {
		out = append(out, Source{Agent: AgentQwen, Root: r.Qwen})
	}
	return out
}

func agentLabel(agent string) string {
	switch agent {
	case AgentClaude:
		return "Claude Code"
	case AgentCodex:
		return "Codex"
	case AgentGemini:
		return "Gemini CLI"
	case AgentQwen:
		return "Qwen Code"
	}
	if agent == "" {
		return "其他"
	}
	return agent
}

func agentShortLabel(agent string) string {
	switch agent {
	case AgentClaude:
		return "Claude"
	case AgentCodex:
		return "Codex"
	case AgentGemini:
		return "Gemini"
	case AgentQwen:
		return "Qwen"
	}
	if agent == "" {
		return "其他"
	}
	return agent
}

func agentColor(agent string) gfx.Color {
	switch agent {
	case AgentClaude:
		return gfx.RGB(217, 119, 87)
	case AgentCodex:
		return gfx.RGB(16, 163, 127)
	case AgentGemini:
		return gfx.RGB(66, 133, 244)
	case AgentQwen:
		return gfx.RGB(97, 92, 237)
	}
	return gfx.RGB(120, 120, 130)
}

var (
	claudeIcon = gfx.Icon{ViewBox: 24, Stroke: 2.2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(12, 3), gfx.LineTo(12, 21),
		gfx.MoveTo(3, 12), gfx.LineTo(21, 12),
		gfx.MoveTo(5.6, 5.6), gfx.LineTo(18.4, 18.4),
		gfx.MoveTo(18.4, 5.6), gfx.LineTo(5.6, 18.4),
	}}
	codexIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(7, 11), gfx.LineTo(9.5, 8.5), gfx.LineTo(7, 6),
		gfx.MoveTo(11.5, 13), gfx.LineTo(15.5, 13),
		gfx.MoveTo(8, 3), gfx.LineTo(16, 3),
		gfx.CubicTo(19.3, 3, 21, 4.7, 21, 8),
		gfx.LineTo(21, 16),
		gfx.CubicTo(21, 19.3, 19.3, 21, 16, 21),
		gfx.LineTo(8, 21),
		gfx.CubicTo(4.7, 21, 3, 19.3, 3, 16),
		gfx.LineTo(3, 8),
		gfx.CubicTo(3, 4.7, 4.7, 3, 8, 3),
	}}
	geminiIcon = gfx.Icon{ViewBox: 24, Stroke: 0, Commands: []gfx.PathCommand{
		gfx.MoveTo(12, 2),
		gfx.CubicTo(12, 7, 17, 12, 22, 12),
		gfx.CubicTo(17, 12, 12, 17, 12, 22),
		gfx.CubicTo(12, 17, 7, 12, 2, 12),
		gfx.CubicTo(7, 12, 12, 7, 12, 2),
		gfx.ClosePath(),
	}}
	qwenIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
		gfx.MoveTo(12, 2.5), gfx.LineTo(20.5, 7.2), gfx.LineTo(20.5, 16.8),
		gfx.LineTo(12, 21.5), gfx.LineTo(3.5, 16.8), gfx.LineTo(3.5, 7.2),
		gfx.ClosePath(),
		gfx.MoveTo(9, 9), gfx.LineTo(15, 15),
		gfx.MoveTo(15, 9), gfx.LineTo(9, 15),
	}}
)

func agentIcon(agent string) gfx.Icon {
	switch agent {
	case AgentClaude:
		return claudeIcon
	case AgentCodex:
		return codexIcon
	case AgentGemini:
		return geminiIcon
	case AgentQwen:
		return qwenIcon
	}
	return claudeIcon
}
