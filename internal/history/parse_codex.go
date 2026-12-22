package history

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type codexContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type codexUsage struct {
	InputTokens           int `json:"input_tokens"`
	CachedInputTokens     int `json:"cached_input_tokens"`
	CacheWriteInputTokens int `json:"cache_write_input_tokens"`
	OutputTokens          int `json:"output_tokens"`
	ReasoningOutputTokens int `json:"reasoning_output_tokens"`
	TotalTokens           int `json:"total_tokens"`
}

func (u *codexUsage) tokenUsage() TokenUsage {
	if u == nil {
		return TokenUsage{}
	}
	in := u.InputTokens
	// Codex reports cached input inside input_tokens; split it out so the
	// four buckets match Claude's meaning and Total does not double count.
	if u.CachedInputTokens > 0 && u.CachedInputTokens <= in {
		in -= u.CachedInputTokens
	}
	return TokenUsage{
		Input:      in,
		Output:     u.OutputTokens,
		CacheRead:  u.CachedInputTokens,
		CacheWrite: u.CacheWriteInputTokens,
	}
}

type codexTokenInfo struct {
	TotalTokenUsage *codexUsage `json:"total_token_usage"`
}

type codexPayload struct {
	Type string `json:"type"`
	// session_meta
	ID            string          `json:"id"`
	SessionID     string          `json:"session_id"`
	Timestamp     string          `json:"timestamp"`
	CWD           string          `json:"cwd"`
	Originator    string          `json:"originator"`
	ModelProvider string          `json:"model_provider"`
	Model         string          `json:"model"`
	ThreadSource  string          `json:"thread_source"`
	Source        json.RawMessage `json:"source"`
	// response_item message / reasoning
	Role    string             `json:"role"`
	Phase   string             `json:"phase"`
	Content json.RawMessage    `json:"content"`
	Summary []codexContentItem `json:"summary"`
	// function_call / custom_tool_call
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Input     string `json:"input"`
	CallID    string `json:"call_id"`
	Status    string `json:"status"`
	// function_call_output / custom_tool_call_output
	Output json.RawMessage `json:"output"`
	// token_usage_record
	ResponseID string      `json:"response_id"`
	Usage      *codexUsage `json:"usage"`
	// event_msg token_count
	Info *codexTokenInfo `json:"info"`
}

type codexLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

// codexThreadNames reads ~/.codex/session_index.jsonl and returns id →
// thread_name, which is the user-visible session title.
func loadCodexThreadNames(indexPath string) map[string]string {
	names := map[string]string{}
	if indexPath == "" {
		return names
	}
	_ = readLines(indexPath, func(line []byte) error {
		var row struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
		}
		if json.Unmarshal(line, &row) == nil && row.ID != "" && strings.TrimSpace(row.ThreadName) != "" {
			names[row.ID] = strings.TrimSpace(row.ThreadName)
		}
		return nil
	})
	return names
}

// findCodexThreadNames looks for session_index.jsonl above a session file
// (sessions/YYYY/MM/DD/rollout-*.jsonl → ~/.codex/session_index.jsonl).
func findCodexThreadNames(sessionPath string) map[string]string {
	dir := filepath.Dir(sessionPath)
	for i := 0; i < 6; i++ {
		cand := filepath.Join(dir, "session_index.jsonl")
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return loadCodexThreadNames(cand)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return nil
}

func isUUID36(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func codexSessionIDFromPath(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if len(base) >= 36 && isUUID36(base[len(base)-36:]) {
		return base[len(base)-36:]
	}
	return strings.TrimPrefix(base, "rollout-")
}

// codexContentTexts extracts text pieces from Codex content (input_text,
// output_text, plain string, ...).
func codexContentTexts(raw json.RawMessage) []string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return nil
	}
	if t[0] == '"' {
		var s string
		if json.Unmarshal(t, &s) == nil && strings.TrimSpace(s) != "" {
			return []string{s}
		}
		return nil
	}
	var items []codexContentItem
	if json.Unmarshal(t, &items) != nil {
		return nil
	}
	var out []string
	for _, it := range items {
		if strings.TrimSpace(it.Text) != "" {
			out = append(out, it.Text)
		}
	}
	return out
}

// isCodexContextMessage reports whether a user message is machine injected
// context (environment, instructions, AGENTS.md) rather than a real prompt.
func isCodexContextMessage(text string) bool {
	s := strings.TrimSpace(text)
	for _, prefix := range []string{
		"<environment_context>",
		"<permissions instructions>",
		"<user_instructions>",
		"<INSTRUCTIONS>",
		"# AGENTS.md",
	} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func unwrapCodexChunk(s string) (text string, exitCode int, ok bool) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "{") {
		return "", 0, false
	}
	var chunk struct {
		Output   *string `json:"output"`
		ExitCode *int    `json:"exit_code"`
	}
	if json.Unmarshal([]byte(trimmed), &chunk) != nil || chunk.Output == nil {
		return "", 0, false
	}
	if chunk.ExitCode != nil {
		exitCode = *chunk.ExitCode
	}
	return *chunk.Output, exitCode, true
}

// codexOutput decodes a tool output field (string or input_text array).
func codexOutput(raw json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return "", false
	}
	if t[0] == '"' {
		var s string
		if json.Unmarshal(t, &s) == nil {
			return s, false
		}
		return "", false
	}
	var items []codexContentItem
	if json.Unmarshal(t, &items) == nil {
		var parts []string
		isErr := false
		for _, it := range items {
			text := it.Text
			if strings.HasPrefix(strings.TrimSpace(text), "Script failed") {
				isErr = true
			}
			if inner, code, ok := unwrapCodexChunk(text); ok {
				if code != 0 {
					isErr = true
				}
				text = inner
			}
			if strings.TrimSpace(text) != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n"), isErr
	}
	// Some versions wrap the output in {"content": ...}.
	var obj struct {
		Content string `json:"content"`
	}
	if json.Unmarshal(t, &obj) == nil && obj.Content != "" {
		return obj.Content, false
	}
	return string(t), false
}

func parseCodexIndex(path string, st os.FileInfo, threadNames map[string]string) SessionMeta {
	meta := SessionMeta{
		ID:      codexSessionIDFromPath(path),
		Agent:   AgentCodex,
		Path:    path,
		ModTime: st.ModTime(),
		Size:    st.Size(),
	}
	cwd := ""
	firstPrompt := ""
	title := ""
	models := map[string]bool{}
	seenResp := map[string]bool{}
	var usage TokenUsage
	var lastTotal *codexUsage
	found := false
	err := readLines(path, func(line []byte) error {
		var l codexLine
		if json.Unmarshal(line, &l) != nil {
			return nil
		}
		if t := decodeTime(l.Timestamp); !t.IsZero() {
			if meta.Started.IsZero() || t.Before(meta.Started) {
				meta.Started = t
			}
			if t.After(meta.Ended) {
				meta.Ended = t
			}
		}
		var p codexPayload
		if len(l.Payload) > 0 {
			_ = json.Unmarshal(l.Payload, &p)
		}
		switch l.Type {
		case "session_meta":
			var source struct {
				Subagent json.RawMessage `json:"subagent"`
			}
			_ = json.Unmarshal(p.Source, &source)
			if p.ThreadSource == "guardian_review" || p.ThreadSource == "subagent" || len(source.Subagent) != 0 {
				return io.EOF
			}
			found = true
			if p.SessionID != "" {
				meta.ID = p.SessionID
			} else if p.ID != "" {
				meta.ID = p.ID
			}
			if p.CWD != "" {
				cwd = p.CWD
			}
			if t := decodeTime(p.Timestamp); !t.IsZero() && (meta.Started.IsZero() || t.Before(meta.Started)) {
				meta.Started = t
			}
		case "turn_context":
			found = true
			if cwd == "" && p.CWD != "" {
				cwd = p.CWD
			}
			if p.Model != "" && !models[p.Model] {
				models[p.Model] = true
				meta.Models = append(meta.Models, p.Model)
			}
		case "token_usage_record":
			found = true
			if p.Model != "" && !models[p.Model] {
				models[p.Model] = true
				meta.Models = append(meta.Models, p.Model)
			}
			if p.Usage != nil {
				key := p.ResponseID
				if key == "" || !seenResp[key] {
					if key != "" {
						seenResp[key] = true
					}
					u := p.Usage.tokenUsage()
					usage.Add(u)
					meta.Usage.Add(u)
				}
			}
		case "response_item":
			found = true
			switch p.Type {
			case "message":
				texts := codexContentTexts(p.Content)
				switch p.Role {
				case "user":
					var real []string
					for _, t := range texts {
						if !isCodexContextMessage(t) {
							real = append(real, t)
						}
					}
					if len(real) > 0 {
						meta.UserCount++
						if firstPrompt == "" {
							firstPrompt = strings.Join(real, "\n")
						}
					}
				case "assistant":
					if len(texts) > 0 {
						meta.AssistantCount++
					}
				}
			}
		case "event_msg":
			if p.Type == "token_count" && p.Info != nil && p.Info.TotalTokenUsage != nil {
				lastTotal = p.Info.TotalTokenUsage
			}
		}
		return nil
	})
	if err == io.EOF || !found || (meta.UserCount == 0 && meta.AssistantCount == 0) {
		return SessionMeta{}
	}
	// Files without token_usage_record carry the cumulative total in
	// event_msg token_count instead.
	if meta.Usage.Total() == 0 && lastTotal != nil {
		meta.Usage = lastTotal.tokenUsage()
	}
	_ = usage
	sort.Strings(meta.Models)
	cwd = strings.TrimSpace(cwd)
	meta.CWD = cwd
	if cwd != "" {
		meta.ProjectDir = AgentCodex + ":" + cwd
	} else {
		meta.ProjectDir = AgentCodex + ":unknown"
	}
	if threadNames != nil && threadNames[meta.ID] != "" {
		title = threadNames[meta.ID]
	}
	meta.Title = strings.TrimSpace(title)
	if firstPrompt != "" {
		meta.Prompt = firstLine(firstPrompt, 200)
	}
	if meta.Title == "" {
		meta.Title = meta.DisplayTitle()
	}
	return meta
}

// parseCodexSession parses a Codex CLI rollout JSONL file into a transcript.
func ParseCodexSession(path string) (*Transcript, error) {
	tr := &Transcript{
		FilePath:  path,
		SessionID: codexSessionIDFromPath(path),
		Agent:     AgentCodex,
	}
	threadNames := findCodexThreadNames(path)
	models := map[string]bool{}
	addModel := func(m string) {
		if m == "" || m == "<synthetic>" || models[m] {
			return
		}
		models[m] = true
		tr.Models = append(tr.Models, m)
	}
	toolBlocks := map[string][2]int{}
	seenResp := map[string]bool{}
	lastAssistant := -1
	currentModel := ""
	firstPrompt := ""
	found := false

	err := readLines(path, func(line []byte) error {
		var l codexLine
		if json.Unmarshal(line, &l) != nil {
			return nil
		}
		t := decodeTime(l.Timestamp)
		if !t.IsZero() {
			if tr.Started.IsZero() || t.Before(tr.Started) {
				tr.Started = t
			}
			if t.After(tr.Ended) {
				tr.Ended = t
			}
		}
		var p codexPayload
		if len(l.Payload) > 0 {
			if json.Unmarshal(l.Payload, &p) != nil {
				return nil
			}
		}
		switch l.Type {
		case "session_meta":
			found = true
			if p.SessionID != "" {
				tr.SessionID = p.SessionID
			} else if p.ID != "" {
				tr.SessionID = p.ID
			}
			if p.CWD != "" && tr.CWD == "" {
				tr.CWD = p.CWD
			}
		case "turn_context":
			found = true
			if p.CWD != "" && tr.CWD == "" {
				tr.CWD = p.CWD
			}
			if p.Model != "" {
				currentModel = p.Model
				addModel(p.Model)
			}
		case "token_usage_record":
			found = true
			if p.Model != "" {
				currentModel = p.Model
				addModel(p.Model)
			}
			if p.Usage != nil {
				key := p.ResponseID
				if key != "" && seenResp[key] {
					return nil
				}
				if key != "" {
					seenResp[key] = true
				}
				u := p.Usage.tokenUsage()
				if u.Total() > 0 {
					tr.Usage.Add(u)
					if lastAssistant >= 0 && lastAssistant < len(tr.Entries) {
						tr.Entries[lastAssistant].Usage.Add(u)
					}
				}
			}
		case "response_item":
			switch p.Type {
			case "message":
				texts := codexContentTexts(p.Content)
				if len(texts) == 0 {
					return nil
				}
				switch p.Role {
				case "user":
					var real []string
					for _, text := range texts {
						if !isCodexContextMessage(text) {
							real = append(real, text)
						}
					}
					if len(real) == 0 {
						return nil
					}
					blocks := make([]Block, 0, len(real))
					for _, text := range real {
						blocks = append(blocks, Block{Kind: "text", Text: text})
					}
					if firstPrompt == "" {
						firstPrompt = strings.Join(real, "\n")
					}
					idx := len(tr.Entries)
					e := Entry{Index: idx, Role: "user", Time: t, Blocks: blocks, PromptID: p.ID}
					e.Search = buildSearch(blocks)
					tr.Entries = append(tr.Entries, e)
				case "assistant":
					blocks := make([]Block, 0, len(texts))
					for _, text := range texts {
						blocks = append(blocks, Block{Kind: "text", Text: text})
					}
					idx := len(tr.Entries)
					e := Entry{Index: idx, Role: "assistant", Time: t, Model: currentModel, Blocks: blocks, MsgID: p.ID}
					e.Search = buildSearch(blocks)
					tr.Entries = append(tr.Entries, e)
					lastAssistant = idx
				}
			case "reasoning":
				var parts []string
				for _, s := range p.Summary {
					if strings.TrimSpace(s.Text) != "" {
						parts = append(parts, s.Text)
					}
				}
				for _, s := range codexContentTexts(p.Content) {
					parts = append(parts, s)
				}
				text := strings.TrimSpace(strings.Join(parts, "\n"))
				if text == "" {
					return nil
				}
				blocks := []Block{{Kind: "thinking", Text: text}}
				idx := len(tr.Entries)
				e := Entry{Index: idx, Role: "assistant", Time: t, Model: currentModel, Blocks: blocks, MsgID: p.ID}
				e.Search = buildSearch(blocks)
				tr.Entries = append(tr.Entries, e)
				lastAssistant = idx
			case "function_call", "custom_tool_call":
				var blk Block
				if p.Type == "custom_tool_call" {
					blk = buildCodexCustomToolBlock(p.Name, p.CallID, p.Input)
				} else {
					raw := json.RawMessage(strings.TrimSpace(p.Arguments))
					if len(raw) == 0 || !json.Valid(raw) {
						raw, _ = json.Marshal(map[string]string{"input": p.Arguments})
					}
					blk = buildToolBlock(p.Name, p.CallID, raw)
				}
				idx := len(tr.Entries)
				e := Entry{Index: idx, Role: "assistant", Time: t, Model: currentModel, Blocks: []Block{blk}, MsgID: p.ID}
				e.Search = buildSearch(e.Blocks)
				tr.Entries = append(tr.Entries, e)
				if p.CallID != "" {
					toolBlocks[p.CallID] = [2]int{idx, 0}
				}
				lastAssistant = idx
			case "function_call_output", "custom_tool_call_output":
				text, isErr := codexOutput(p.Output)
				if pos, ok := toolBlocks[p.CallID]; ok && pos[0] < len(tr.Entries) && pos[1] < len(tr.Entries[pos[0]].Blocks) {
					blk := &tr.Entries[pos[0]].Blocks[pos[1]]
					blk.Result = text
					blk.ResultError = isErr
					tr.Entries[pos[0]].Search = buildSearch(tr.Entries[pos[0]].Blocks)
				} else if strings.TrimSpace(text) != "" {
					blocks := []Block{{Kind: "tool_result", Result: text, ResultError: isErr, ToolID: p.CallID}}
					idx := len(tr.Entries)
					e := Entry{Index: idx, Role: "meta", Time: t, Blocks: blocks}
					e.Search = buildSearch(blocks)
					tr.Entries = append(tr.Entries, e)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !found && len(tr.Entries) == 0 {
		return nil, fmt.Errorf("不是有效的 Codex 会话文件: %s", filepath.Base(path))
	}
	if name := threadNames[tr.SessionID]; name != "" {
		tr.Title = name
	}
	if tr.Title == "" && firstPrompt != "" {
		tr.Title = firstLine(firstPrompt, 200)
	}
	sort.Strings(tr.Models)
	return tr, nil
}

// buildCodexCustomToolBlock turns a custom_tool_call input into a tool block.
// apply_patch inputs are parsed into a file diff; other tools keep the raw
// input as their detail.
func buildCodexCustomToolBlock(name, callID, input string) Block {
	b := Block{Kind: "tool_use", ToolName: name, ToolID: callID, Input: input}
	if name == "apply_patch" || strings.Contains(input, "*** Begin Patch") {
		path, diff := parseApplyPatch(input)
		b.FilePath = path
		b.Diff = diff
		b.ToolName = "apply_patch"
		if path != "" {
			b.Summary = path
		} else {
			b.Summary = firstLine(input, 120)
		}
		return b
	}
	b.Summary = stringField(map[string]any{"input": input}, "input")
	b.Summary = firstLine(b.Summary, 120)
	return b
}

// parseApplyPatch extracts the first patched file and a diff from Codex's
// apply_patch grammar.
func parseApplyPatch(input string) (string, []DiffLine) {
	var first string
	var diff []DiffLine
	for _, raw := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
		line := raw
		switch {
		case strings.HasPrefix(line, "*** Update File: "),
			strings.HasPrefix(line, "*** Add File: "),
			strings.HasPrefix(line, "*** Delete File: "):
			p := strings.TrimSpace(line[strings.Index(line, ":")+1:])
			if first == "" {
				first = p
			}
			if len(diff) > 0 {
				diff = append(diff, DiffLine{Kind: '@', Text: "文件 " + p})
			}
			continue
		case strings.HasPrefix(line, "*** Begin Patch"),
			strings.HasPrefix(line, "*** End Patch"),
			strings.HasPrefix(line, "*** End of File"):
			continue
		case strings.HasPrefix(line, "@@"):
			diff = append(diff, DiffLine{Kind: '@', Text: strings.TrimSpace(line)})
			continue
		case strings.HasPrefix(line, "+"):
			diff = append(diff, DiffLine{Kind: '+', Text: line[1:]})
		case strings.HasPrefix(line, "-"):
			diff = append(diff, DiffLine{Kind: '-', Text: line[1:]})
		case strings.HasPrefix(line, " "):
			diff = append(diff, DiffLine{Kind: ' ', Text: line[1:]})
		}
	}
	return first, diff
}
