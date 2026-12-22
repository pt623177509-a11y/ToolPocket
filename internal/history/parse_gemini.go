package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type geminiTokens struct {
	Input    int `json:"input"`
	Output   int `json:"output"`
	Cached   int `json:"cached"`
	Thoughts int `json:"thoughts"`
	Tool     int `json:"tool"`
	Total    int `json:"total"`
}

func (t *geminiTokens) tokenUsage() TokenUsage {
	if t == nil {
		return TokenUsage{}
	}
	in := t.Input
	if t.Cached > 0 && t.Cached <= in {
		in -= t.Cached
	}
	return TokenUsage{Input: in, Output: t.Output + t.Thoughts, CacheRead: t.Cached}
}

type geminiThought struct {
	Subject     string `json:"subject"`
	Description string `json:"description"`
	Text        string `json:"text"`
}

type geminiToolCall struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Args   map[string]any    `json:"args"`
	Result []json.RawMessage `json:"result"`
	Status string            `json:"status"`
}

type geminiMessage struct {
	ID        string           `json:"id"`
	Timestamp string           `json:"timestamp"`
	Type      string           `json:"type"`
	Content   json.RawMessage  `json:"content"`
	Thoughts  []geminiThought  `json:"thoughts"`
	ToolCalls []geminiToolCall `json:"toolCalls"`
	Tokens    *geminiTokens    `json:"tokens"`
	Model     string           `json:"model"`
}

type geminiSession struct {
	SessionID   string          `json:"sessionId"`
	ProjectHash string          `json:"projectHash"`
	StartTime   string          `json:"startTime"`
	LastUpdated string          `json:"lastUpdated"`
	Messages    []geminiMessage `json:"messages"`
}

func geminiContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var out []string
		for _, p := range parts {
			if strings.TrimSpace(p.Text) != "" {
				out = append(out, p.Text)
			}
		}
		return strings.Join(out, "\n")
	}
	return ""
}

func loadGeminiSession(path string) (*geminiSession, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s geminiSession
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func readProjectRoot(path string) string {
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func geminiCWD(chatsFile string) string {
	// <root>/<projectDir>/chats/session-*.json → <root>/<projectDir>/.project_root
	return readProjectRoot(filepath.Join(filepath.Dir(filepath.Dir(chatsFile)), ".project_root"))
}

func geminiSessionID(s *geminiSession, path string) string {
	if strings.TrimSpace(s.SessionID) != "" {
		return s.SessionID
	}
	base := strings.TrimSuffix(filepath.Base(path), ".json")
	return base
}

func geminiTimes(s *geminiSession) (time.Time, time.Time) {
	started := decodeTime(s.StartTime)
	ended := decodeTime(s.LastUpdated)
	for _, m := range s.Messages {
		t := decodeTime(m.Timestamp)
		if t.IsZero() {
			continue
		}
		if started.IsZero() || t.Before(started) {
			started = t
		}
		if t.After(ended) {
			ended = t
		}
	}
	return started, ended
}

func parseGeminiIndex(agent, path string, st os.FileInfo, projectDirName, projectPath string) SessionMeta {
	meta := SessionMeta{
		ID:         strings.TrimSuffix(filepath.Base(path), ".json"),
		Agent:      agent,
		ProjectDir: agent + ":" + projectDirName,
		Path:       path,
		ModTime:    st.ModTime(),
		Size:       st.Size(),
		CWD:        projectPath,
	}
	s, err := loadGeminiSession(path)
	if err != nil {
		return SessionMeta{}
	}
	meta.ID = geminiSessionID(s, path)
	meta.Started, meta.Ended = geminiTimes(s)
	if meta.Started.IsZero() {
		meta.Started = st.ModTime()
	}
	if meta.Ended.IsZero() {
		meta.Ended = st.ModTime()
	}
	models := map[string]bool{}
	firstPrompt := ""
	for i := range s.Messages {
		m := &s.Messages[i]
		switch m.Type {
		case "user":
			text := strings.TrimSpace(geminiContentText(m.Content))
			if text == "" {
				continue
			}
			meta.UserCount++
			if firstPrompt == "" {
				firstPrompt = text
			}
		case "gemini":
			if strings.TrimSpace(geminiContentText(m.Content)) != "" {
				meta.AssistantCount++
			} else if len(m.ToolCalls) > 0 {
				meta.AssistantCount++
			}
			if m.Tokens != nil {
				meta.Usage.Add(m.Tokens.tokenUsage())
			}
			if m.Model != "" && !models[m.Model] {
				models[m.Model] = true
				meta.Models = append(meta.Models, m.Model)
			}
		}
	}
	if meta.Agent == "" {
		meta.Agent = AgentGemini
	}
	sort.Strings(meta.Models)
	if firstPrompt != "" {
		meta.Prompt = firstLine(firstPrompt, 200)
	}
	meta.Title = meta.DisplayTitle()
	return meta
}

func geminiToolResult(raw []json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var parts []string
	isErr := false
	for _, r := range raw {
		var obj struct {
			FunctionResponse *struct {
				Name     string          `json:"name"`
				Response json.RawMessage `json:"response"`
			} `json:"functionResponse"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Output string `json:"output"`
		}
		if json.Unmarshal(r, &obj) != nil {
			parts = append(parts, strings.TrimSpace(string(r)))
			continue
		}
		switch {
		case obj.FunctionResponse != nil:
			var resp struct {
				Output   string          `json:"output"`
				Error    string          `json:"error"`
				Response json.RawMessage `json:"response"`
			}
			if json.Unmarshal(obj.FunctionResponse.Response, &resp) == nil {
				switch {
				case resp.Error != "":
					isErr = true
					parts = append(parts, resp.Error)
				case resp.Output != "":
					parts = append(parts, resp.Output)
				case len(resp.Response) > 0:
					var inner string
					if json.Unmarshal(resp.Response, &inner) == nil {
						parts = append(parts, inner)
					} else {
						parts = append(parts, string(resp.Response))
					}
				}
			} else {
				parts = append(parts, string(obj.FunctionResponse.Response))
			}
		case obj.Error != nil:
			isErr = true
			parts = append(parts, obj.Error.Message)
		case obj.Output != "":
			parts = append(parts, obj.Output)
		}
	}
	return strings.Join(parts, "\n"), isErr
}

// ParseGeminiSession parses a Gemini CLI (or Qwen Code, which shares the
// format) session JSON file into the common transcript model.
func ParseGeminiSession(agent, path string) (*Transcript, error) {
	s, err := loadGeminiSession(path)
	if err != nil {
		return nil, err
	}
	if agent == "" {
		agent = AgentGemini
	}
	tr := &Transcript{
		FilePath:  path,
		SessionID: geminiSessionID(s, path),
		Agent:     agent,
		CWD:       geminiCWD(path),
	}
	tr.Started, tr.Ended = geminiTimes(s)
	models := map[string]bool{}
	firstPrompt := ""
	for i := range s.Messages {
		m := &s.Messages[i]
		t := decodeTime(m.Timestamp)
		if t.IsZero() {
			continue
		}
		if tr.Started.IsZero() || t.Before(tr.Started) {
			tr.Started = t
		}
		if t.After(tr.Ended) {
			tr.Ended = t
		}
	}
	for i := range s.Messages {
		m := &s.Messages[i]
		t := decodeTime(m.Timestamp)
		var blocks []Block
		switch m.Type {
		case "user":
			text := geminiContentText(m.Content)
			if strings.TrimSpace(text) == "" {
				continue
			}
			if firstPrompt == "" {
				firstPrompt = text
			}
			blocks = append(blocks, Block{Kind: "text", Text: text})
			idx := len(tr.Entries)
			e := Entry{Index: idx, Role: "user", Time: t, Blocks: blocks, PromptID: m.ID}
			e.Search = buildSearch(blocks)
			tr.Entries = append(tr.Entries, e)
		case "gemini":
			if text := geminiContentText(m.Content); strings.TrimSpace(text) != "" {
				blocks = append(blocks, Block{Kind: "text", Text: text})
			}
			for _, th := range m.Thoughts {
				text := strings.TrimSpace(th.Description)
				if text == "" {
					text = strings.TrimSpace(th.Text)
				}
				if text == "" {
					text = strings.TrimSpace(th.Subject)
				}
				if text != "" {
					blocks = append(blocks, Block{Kind: "thinking", Text: text})
				}
			}
			for _, tc := range m.ToolCalls {
				args := tc.Args
				if args == nil {
					args = map[string]any{}
				}
				rawArgs, _ := json.Marshal(args)
				blk := buildToolBlock(tc.Name, tc.ID, rawArgs)
				if res, isErr := geminiToolResult(tc.Result); strings.TrimSpace(res) != "" || isErr {
					blk.Result = res
					blk.ResultError = isErr || tc.Status == "error"
				}
				blocks = append(blocks, blk)
			}
			if len(blocks) == 0 {
				continue
			}
			idx := len(tr.Entries)
			e := Entry{Index: idx, Role: "assistant", Time: t, Model: m.Model, Blocks: blocks, MsgID: m.ID}
			if m.Tokens != nil {
				u := m.Tokens.tokenUsage()
				e.Usage = u
				tr.Usage.Add(u)
			}
			if m.Model != "" && !models[m.Model] {
				models[m.Model] = true
				tr.Models = append(tr.Models, m.Model)
			}
			e.Search = buildSearch(blocks)
			tr.Entries = append(tr.Entries, e)
		case "error":
			text := geminiContentText(m.Content)
			if strings.TrimSpace(text) == "" {
				text = "出错了"
			}
			blocks = []Block{{Kind: "text", Text: text}}
			idx := len(tr.Entries)
			e := Entry{Index: idx, Role: "system", Time: t, Error: true, Blocks: blocks}
			e.Search = buildSearch(blocks)
			tr.Entries = append(tr.Entries, e)
		}
	}
	sort.Strings(tr.Models)
	if firstPrompt != "" {
		tr.Title = firstLine(firstPrompt, 200)
	}
	tr.Usage = TokenUsage{}
	for _, e := range tr.Entries {
		tr.Usage.Add(e.Usage)
	}
	return tr, nil
}
