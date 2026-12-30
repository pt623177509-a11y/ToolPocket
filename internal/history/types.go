package history

import (
	"strings"
	"time"
)

// TokenUsage is the token accounting of one assistant message or a session.
type TokenUsage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
}

func (u TokenUsage) Total() int { return u.Input + u.Output + u.CacheRead + u.CacheWrite }

func (u *TokenUsage) Add(v TokenUsage) {
	u.Input += v.Input
	u.Output += v.Output
	u.CacheRead += v.CacheRead
	u.CacheWrite += v.CacheWrite
}

// SessionMeta is the cheap summary shown in the session list.
type SessionMeta struct {
	ID             string     `json:"id"`
	Agent          string     `json:"agent,omitempty"`
	ProjectDir     string     `json:"projectDir"`
	Path           string     `json:"path"`
	Title          string     `json:"title"`
	Prompt         string     `json:"prompt"`
	CWD            string     `json:"cwd"`
	ModTime        time.Time  `json:"modTime"`
	Size           int64      `json:"size"`
	Started        time.Time  `json:"started"`
	Ended          time.Time  `json:"ended"`
	UserCount      int        `json:"userCount"`
	AssistantCount int        `json:"assistantCount"`
	Usage          TokenUsage `json:"usage"`
	Models         []string   `json:"models"`
	Subagents      int        `json:"subagents"`
	SubagentUsage  TokenUsage `json:"subagentUsage"`

	// search holds the session's searchable user/assistant text in memory; it
	// is rebuilt from the search cache on every scan and never serialized.
	search *sessionSearch
}

func (s SessionMeta) DisplayTitle() string {
	if t := strings.TrimSpace(s.Title); t != "" {
		return t
	}
	if p := strings.TrimSpace(s.Prompt); p != "" {
		if i := strings.IndexByte(p, '\n'); i >= 0 {
			p = p[:i]
		}
		r := []rune(p)
		if len(r) > 60 {
			p = string(r[:60]) + "…"
		}
		return p
	}
	if s.ID != "" {
		return s.ID
	}
	return "（未命名会话"
}

// Project is one working directory, merging sessions from every AI tool that
// ran inside it. Its sessions carry their own Agent tag.
type Project struct {
	Dir      string
	Path     string
	Name     string
	Agents   []string
	Sessions []SessionMeta
}

// DiffLine is one line of a file edit diff.
type DiffLine struct {
	Kind byte // ' ', '+', '-', '@'
	Text string
}

// SubagentRef links a Task/Agent tool call to its subagent transcript.
type SubagentRef struct {
	ToolUseID   string
	AgentType   string
	Description string
	Path        string
}

// Block is one piece of a message.
type Block struct {
	Kind        string // text, thinking, tool_use, tool_result
	Text        string
	ToolID      string
	ToolName    string
	Summary     string
	Input       string
	Result      string
	ResultError bool
	FilePath    string
	Diff        []DiffLine
	Subagent    *SubagentRef
}

// Entry is one visible message (or a group of blocks sharing one assistant
// message id).
type Entry struct {
	Index    int
	Role     string // user, assistant, system, meta
	Time     time.Time
	Model    string
	Usage    TokenUsage
	Blocks   []Block
	Meta     bool
	Error    bool
	Search   string
	PromptID string
	MsgID    string
}

// Transcript is the parsed conversation of one session file.
type Transcript struct {
	SessionID    string
	Agent        string
	Title        string
	CWD          string
	Entries      []Entry
	Usage        TokenUsage
	Models       []string
	Started      time.Time
	Ended        time.Time
	FilePath     string
	subagentRefs []SubagentRef
}

// OutlineItem is one jump target in the transcript outline.
type OutlineItem struct {
	EntryIndex int
	Role       string
	Label      string
}

// Prefs are the UI preferences persisted between launches.
type Prefs struct {
	LastSession   string      `json:"lastSession"`
	ProjectDir    string      `json:"projectDir"`
	ProjectWidth  float32     `json:"projectWidth"`
	ListWidth     float32     `json:"listWidth"`
	ProjectFilter string      `json:"projectFilter"`
	AgentFilter   string      `json:"agentFilter,omitempty"`
	ProjectSort   projectSort `json:"projectSort,omitempty"`
	HiddenTypes   []string    `json:"hiddenTypes,omitempty"`
}
