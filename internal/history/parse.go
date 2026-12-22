package history

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type rawUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
}

func (u *rawUsage) tokenUsage() TokenUsage {
	if u == nil {
		return TokenUsage{}
	}
	return TokenUsage{Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CacheReadInputTokens, CacheWrite: u.CacheCreationInputTokens}
}

type rawMessage struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"`
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
	Usage   *rawUsage       `json:"usage"`
}

type rawContentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type rawLine struct {
	Type              string          `json:"type"`
	Subtype           string          `json:"subtype"`
	UUID              string          `json:"uuid"`
	ParentUUID        string          `json:"parentUuid"`
	Timestamp         string          `json:"timestamp"`
	SessionID         string          `json:"sessionId"`
	CWD               string          `json:"cwd"`
	IsSidechain       bool            `json:"isSidechain"`
	IsMeta            bool            `json:"isMeta"`
	IsApiErrorMessage bool            `json:"isApiErrorMessage"`
	AITitle           string          `json:"aiTitle"`
	Summary           string          `json:"summary"`
	Content           json.RawMessage `json:"content"`
	Message           *rawMessage     `json:"message"`
	ToolUseResult     json.RawMessage `json:"toolUseResult"`
	Level             string          `json:"level"`
	Interrupted       bool            `json:"interrupted"`
}

func decodeTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// decodeContent parses a content field that is either a plain string or an
// array of content blocks.
func decodeContent(raw json.RawMessage) (string, []rawContentBlock) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return s, nil
		}
		return "", nil
	}
	if trimmed[0] == '[' {
		var blocks []rawContentBlock
		if err := json.Unmarshal(trimmed, &blocks); err == nil {
			return "", blocks
		}
	}
	return "", nil
}

// contentText extracts readable text from a tool result content field.
func contentText(raw json.RawMessage) string {
	s, blocks := decodeContent(raw)
	if s != "" || len(blocks) == 0 {
		if s == "" && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '"' {
			return s
		}
		if s == "" && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '[' {
			var parts []string
			for _, b := range blocks {
				switch b.Type {
				case "text":
					parts = append(parts, b.Text)
				case "image":
					parts = append(parts, "[图片]")
				default:
					if b.Text != "" {
						parts = append(parts, b.Text)
					}
				}
			}
			return strings.Join(parts, "\n")
		}
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "image":
			parts = append(parts, "[图片]")
		default:
			if b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
	}
	if len(parts) == 0 && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '"' {
		var s string
		_ = json.Unmarshal(raw, &s)
		return s
	}
	return strings.Join(parts, "\n")
}

// readLines streams a file line by line without the scanner's token limit.
func readLines(path string, fn func(line []byte) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 256*1024)
	for {
		line, err := r.ReadBytes('\n')
		line = bytes.TrimSpace(line)
		if len(line) > 0 {
			if e := fn(line); e != nil {
				return e
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// ParseSession parses one session file, choosing the parser from the file
// format (Claude Code, Codex, Gemini CLI / Qwen Code).
func ParseSession(path string) (*Transcript, error) {
	if strings.HasSuffix(strings.ToLower(path), ".json") {
		return ParseGeminiSession(AgentGemini, path)
	}
	return ParseSessionAgent(detectAgent(path), path)
}

// ParseSessionAgent parses one session file with the given tool's adapter.
func ParseSessionAgent(agent, path string) (*Transcript, error) {
	switch agent {
	case AgentCodex:
		return ParseCodexSession(path)
	case AgentGemini:
		return ParseGeminiSession(AgentGemini, path)
	case AgentQwen:
		return ParseGeminiSession(AgentQwen, path)
	default:
		return parseClaudeSession(path)
	}
}

func detectAgent(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return AgentClaude
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	for i := 0; i < 5; i++ {
		line, err := r.ReadBytes('\n')
		line = bytes.TrimSpace(line)
		if len(line) > 0 && line[0] == '{' {
			var probe map[string]json.RawMessage
			if json.Unmarshal(line, &probe) == nil {
				if _, ok := probe["payload"]; ok {
					return AgentCodex
				}
				if _, ok := probe["messages"]; ok {
					return AgentGemini
				}
				if _, ok := probe["type"]; ok {
					return AgentClaude
				}
			}
		}
		if err != nil {
			break
		}
	}
	return AgentClaude
}

// parseClaudeSession parses one Claude Code session JSONL file.
func parseClaudeSession(path string) (*Transcript, error) {
	tr := &Transcript{
		FilePath:  path,
		SessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		Agent:     AgentClaude,
	}
	byMsgID := map[string]int{}
	toolBlocks := map[string][2]int{} // tool_use_id -> entry, block index
	models := map[string]bool{}
	addModel := func(m string) {
		if m == "" || m == "<synthetic>" || models[m] {
			return
		}
		models[m] = true
		tr.Models = append(tr.Models, m)
		sort.Strings(tr.Models)
	}

	err := readLines(path, func(line []byte) error {
		var l rawLine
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
		switch l.Type {
		case "ai-title":
			if strings.TrimSpace(l.AITitle) != "" {
				tr.Title = strings.TrimSpace(l.AITitle)
			}
			return nil
		case "summary":
			if tr.Title == "" && strings.TrimSpace(l.Summary) != "" {
				tr.Title = strings.TrimSpace(l.Summary)
			}
			return nil
		case "user":
			if l.CWD != "" && tr.CWD == "" {
				tr.CWD = l.CWD
			}
			if l.IsSidechain || l.Message == nil {
				return nil
			}
			str, blocks := decodeContent(l.Message.Content)
			hasText := false
			var textParts []string
			entryBlocks := []Block{}
			if strings.TrimSpace(str) != "" {
				entryBlocks = append(entryBlocks, Block{Kind: "text", Text: str})
				hasText = true
			}
			for _, b := range blocks {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						entryBlocks = append(entryBlocks, Block{Kind: "text", Text: b.Text})
						hasText = true
						textParts = append(textParts, b.Text)
					}
				case "image":
					entryBlocks = append(entryBlocks, Block{Kind: "text", Text: "[图片]"})
					hasText = true
				case "tool_result":
					resText := contentText(b.Content)
					if pos, ok := toolBlocks[b.ToolUseID]; ok && pos[0] < len(tr.Entries) && pos[1] < len(tr.Entries[pos[0]].Blocks) {
						blk := &tr.Entries[pos[0]].Blocks[pos[1]]
						blk.Result = resText
						blk.ResultError = b.IsError
						// Bash etc. also carry structured stdout/stderr.
						if blk.ResultError && blk.Result == "" && len(l.ToolUseResult) > 0 {
							blk.Result = string(l.ToolUseResult)
						}
					} else if strings.TrimSpace(resText) != "" {
						entryBlocks = append(entryBlocks, Block{Kind: "tool_result", Result: resText, ResultError: b.IsError, ToolID: b.ToolUseID})
					}
				default:
					if b.Text != "" {
						entryBlocks = append(entryBlocks, Block{Kind: "text", Text: b.Text})
						hasText = true
					}
				}
			}
			if len(entryBlocks) == 0 {
				return nil
			}
			role := "user"
			meta := l.IsMeta
			if meta || !hasText {
				role = "meta"
			}
			if str != "" {
				textParts = append(textParts, str)
			}
			idx := len(tr.Entries)
			e := Entry{Index: idx, Role: role, Time: t, Blocks: entryBlocks, Meta: meta, PromptID: l.ParentUUID}
			if role != "meta" {
				e.PromptID = l.UUID
			}
			e.Search = buildSearch(entryBlocks)
			tr.Entries = append(tr.Entries, e)
		case "assistant":
			if l.IsSidechain || l.Message == nil {
				return nil
			}
			m := l.Message
			if l.CWD != "" && tr.CWD == "" {
				tr.CWD = l.CWD
			}
			str, blocks := decodeContent(m.Content)
			newBlocks := []Block{}
			for _, b := range blocks {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						newBlocks = append(newBlocks, Block{Kind: "text", Text: b.Text})
					}
				case "thinking":
					if strings.TrimSpace(b.Thinking) != "" {
						newBlocks = append(newBlocks, Block{Kind: "thinking", Text: b.Thinking})
					}
				case "tool_use":
					newBlocks = append(newBlocks, buildToolBlock(b.Name, b.ID, b.Input))
				default:
					if b.Text != "" {
						newBlocks = append(newBlocks, Block{Kind: "text", Text: b.Text})
					}
				}
			}
			if str != "" {
				newBlocks = append(newBlocks, Block{Kind: "text", Text: str})
			}
			if len(newBlocks) == 0 && !l.IsApiErrorMessage {
				return nil
			}
			key := m.ID
			if key == "" {
				key = l.UUID
			}
			if key != "" {
				if idx, ok := byMsgID[key]; ok {
					e := &tr.Entries[idx]
					for _, nb := range newBlocks {
						if nb.Kind == "tool_use" {
							pos := [2]int{idx, len(e.Blocks)}
							toolBlocks[nb.ToolID] = pos
						}
						e.Blocks = append(e.Blocks, nb)
					}
					if u := m.Usage.tokenUsage(); u.Total() > 0 {
						tr.Usage.Add(TokenUsage{})
						_ = u
						e.Usage = u
					}
					if m.Model != "" {
						e.Model = m.Model
					}
					e.Search = buildSearch(e.Blocks)
					if l.IsApiErrorMessage {
						e.Error = true
					}
					return nil
				}
			}
			idx := len(tr.Entries)
			e := Entry{Index: idx, Role: "assistant", Time: t, Model: m.Model, Blocks: newBlocks, Error: l.IsApiErrorMessage, MsgID: key}
			if u := m.Usage.tokenUsage(); u.Total() > 0 {
				e.Usage = u
			}
			entryBlocks := newBlocks
			for bi, nb := range entryBlocks {
				if nb.Kind == "tool_use" {
					toolBlocks[nb.ToolID] = [2]int{idx, bi}
				}
			}
			e.Search = buildSearch(e.Blocks)
			tr.Entries = append(tr.Entries, e)
			if key != "" {
				byMsgID[key] = idx
			}
			addModel(m.Model)
		case "system":
			if l.IsApiErrorMessage || (l.Subtype == "api_error" && l.Level != "") {
				text := contentText(l.Content)
				if strings.TrimSpace(text) == "" {
					text = "API 错误"
				}
				idx := len(tr.Entries)
				e := Entry{Index: idx, Role: "system", Time: t, Error: true, Blocks: []Block{{Kind: "text", Text: text}}}
				e.Search = text
				tr.Entries = append(tr.Entries, e)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Token usage is counted once per unique assistant message id.
	seen := map[string]bool{}
	for i := range tr.Entries {
		e := &tr.Entries[i]
		if e.Role != "assistant" || e.Usage.Total() == 0 {
			continue
		}
		k := e.MsgID
		if k == "" {
			k = fmt.Sprintf("#%d", i)
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		tr.Usage.Add(e.Usage)
	}
	// Link subagent transcripts stored beside the session.
	loadSubagentRefs(tr, path)
	bindSubagents(tr)
	return tr, nil
}

func buildSearch(blocks []Block) string {
	var b strings.Builder
	for _, blk := range blocks {
		switch blk.Kind {
		case "text", "thinking":
			b.WriteString(blk.Text)
		case "tool_use":
			b.WriteString(" ")
			b.WriteString(blk.ToolName)
			b.WriteString(" ")
			b.WriteString(blk.Summary)
			b.WriteString(" ")
			b.WriteString(blk.Input)
			b.WriteString(" ")
			b.WriteString(blk.Result)
		case "tool_result":
			b.WriteString(blk.Result)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

func stringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return t
				}
			}
		}
	}
	return ""
}

func commandField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			continue
		}
		switch t := v.(type) {
		case string:
			if strings.TrimSpace(t) != "" {
				return t
			}
		case []any:
			var parts []string
			for _, p := range t {
				if s, ok := p.(string); ok {
					parts = append(parts, s)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, " ")
			}
		}
	}
	return ""
}

func buildToolBlock(name, id string, rawInput json.RawMessage) Block {
	b := Block{Kind: "tool_use", ToolName: name, ToolID: id}
	var m map[string]any
	_ = json.Unmarshal(rawInput, &m)
	if m == nil {
		m = map[string]any{}
	}
	b.FilePath = stringField(m, "file_path", "path", "notebook_path")
	pretty, _ := json.MarshalIndent(rawInput, "", "  ")
	// json.MarshalIndent on RawMessage copies the input; compact it cleanly.
	var compact bytes.Buffer
	if json.Compact(&compact, rawInput) == nil {
		if out, err := jsonIndent(compact.Bytes()); err == nil {
			pretty = out
		}
	}
	b.Input = string(pretty)
	b.Summary = toolSummary(name, m, b.FilePath)
	switch name {
	case "Edit":
		oldS := stringField(m, "old_string")
		newS := stringField(m, "new_string")
		b.Diff = lineDiff(oldS, newS)
	case "MultiEdit":
		if edits, ok := m["edits"].([]any); ok {
			var all []DiffLine
			for i, e := range edits {
				em, ok := e.(map[string]any)
				if !ok {
					continue
				}
				if len(edits) > 1 {
					all = append(all, DiffLine{Kind: '@', Text: fmt.Sprintf("修改 %d", i+1)})
				}
				all = append(all, lineDiff(stringField(em, "old_string"), stringField(em, "new_string"))...)
			}
			b.Diff = all
		}
	case "Write":
		content := stringField(m, "content")
		if content != "" {
			for _, line := range strings.Split(content, "\n") {
				b.Diff = append(b.Diff, DiffLine{Kind: '+', Text: line})
			}
		}
	}
	return b
}

func jsonIndent(raw []byte) ([]byte, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func toolSummary(name string, m map[string]any, filePath string) string {
	switch name {
	case "Bash", "shell", "exec_command", "local_shell", "run_shell_command", "bash", "command":
		cmd := commandField(m, "command", "cmd", "input")
		if desc := stringField(m, "description"); desc != "" && cmd == "" {
			return desc
		}
		return firstLine(cmd, 120)
	case "Read", "read_file", "view_image":
		s := filePath
		if s == "" {
			s = stringField(m, "file", "filename", "absolute_path")
		}
		if off := m["offset"]; off != nil {
			s += fmt.Sprintf(" (offset %v)", off)
		}
		return s
	case "Edit", "Write", "MultiEdit", "NotebookEdit", "write_file", "replace", "edit", "read_many_files":
		if filePath == "" {
			filePath = stringField(m, "file_path", "path", "filename", "absolute_path", "file")
		}
		return filePath
	case "Grep", "Glob", "search_file_content", "find_files":
		p := stringField(m, "pattern")
		if path := stringField(m, "path"); path != "" {
			return p + " · " + path
		}
		return p
	case "Task", "Agent":
		desc := stringField(m, "description")
		typ := stringField(m, "subagent_type")
		prompt := firstLine(stringField(m, "prompt"), 80)
		switch {
		case desc != "" && typ != "":
			return typ + " · " + desc
		case desc != "":
			return desc
		case typ != "":
			return typ + " · " + prompt
		default:
			return prompt
		}
	case "TaskCreate", "TaskUpdate", "TaskOutput", "TaskList", "TaskGet":
		if s := stringField(m, "subject", "description", "taskId"); s != "" {
			return firstLine(s, 80)
		}
	case "Skill":
		return stringField(m, "skill")
	case "WebFetch", "web_fetch":
		return stringField(m, "url")
	case "WebSearch", "web_search", "google_web_search":
		return stringField(m, "query")
	case "update_plan":
		if plan, ok := m["plan"].([]any); ok && len(plan) > 0 {
			if pm, ok := plan[0].(map[string]any); ok {
				return firstLine(stringField(pm, "step"), 100)
			}
		}
		return "更新计划"
	case "exec", "wait", "write_stdin":
		if s := stringField(m, "input", "chars", "session_id"); s != "" {
			return firstLine(s, 120)
		}
		return name
	case "apply_patch":
		if s := stringField(m, "input"); s != "" {
			return firstLine(s, 120)
		}
	case "AskUserQuestion":
		if qs, ok := m["questions"].([]any); ok && len(qs) > 0 {
			if qm, ok := qs[0].(map[string]any); ok {
				return firstLine(stringField(qm, "question"), 100)
			}
		}
	case "ToolSearch":
		return stringField(m, "query")
	}
	if filePath != "" {
		return filePath
	}
	compact := strings.Join(strings.Fields(strings.ReplaceAll(mustCompact(m), "\n", " ")), " ")
	return firstLine(compact, 100)
}

func mustCompact(m map[string]any) string {
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(raw)
}

// lineDiff builds a compact line diff between old and new text.
func lineDiff(oldS, newS string) []DiffLine {
	if oldS == newS {
		return nil
	}
	a := splitLines(oldS)
	b := splitLines(newS)
	// Trim common prefix and suffix to keep the table small.
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	am := a[pre : len(a)-suf]
	bm := b[pre : len(b)-suf]
	var out []DiffLine
	for _, l := range a[:pre] {
		out = append(out, DiffLine{Kind: ' ', Text: l})
	}
	if len(am) == 0 && len(bm) == 0 {
		return out
	}
	if len(am)*len(bm) > 250000 || len(am) > 800 || len(bm) > 800 {
		for _, l := range am {
			out = append(out, DiffLine{Kind: '-', Text: l})
		}
		for _, l := range bm {
			out = append(out, DiffLine{Kind: '+', Text: l})
		}
	} else {
		dp := make([][]int, len(am)+1)
		for i := range dp {
			dp[i] = make([]int, len(bm)+1)
		}
		for i := len(am) - 1; i >= 0; i-- {
			for j := len(bm) - 1; j >= 0; j-- {
				if am[i] == bm[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else if dp[i+1][j] >= dp[i][j+1] {
					dp[i][j] = dp[i+1][j]
				} else {
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < len(am) && j < len(bm) {
			if am[i] == bm[j] {
				out = append(out, DiffLine{Kind: ' ', Text: am[i]})
				i++
				j++
			} else if dp[i+1][j] >= dp[i][j+1] {
				out = append(out, DiffLine{Kind: '-', Text: am[i]})
				i++
			} else {
				out = append(out, DiffLine{Kind: '+', Text: bm[j]})
				j++
			}
		}
		for ; i < len(am); i++ {
			out = append(out, DiffLine{Kind: '-', Text: am[i]})
		}
		for ; j < len(bm); j++ {
			out = append(out, DiffLine{Kind: '+', Text: bm[j]})
		}
	}
	for _, l := range a[len(a)-suf:] {
		out = append(out, DiffLine{Kind: ' ', Text: l})
	}
	// Keep diffs readable: drop long unchanged runs (> 6 lines) except near edges.
	return compressDiff(out)
}

func compressDiff(lines []DiffLine) []DiffLine {
	const keep = 3
	var out []DiffLine
	i := 0
	for i < len(lines) {
		if lines[i].Kind != ' ' {
			out = append(out, lines[i])
			i++
			continue
		}
		j := i
		for j < len(lines) && lines[j].Kind == ' ' {
			j++
		}
		run := lines[i:j]
		if len(run) > keep*2+1 {
			out = append(out, run[:keep]...)
			out = append(out, DiffLine{Kind: '@', Text: fmt.Sprintf("… 省略 %d 行", len(run)-keep*2)})
			out = append(out, run[len(run)-keep:]...)
		} else {
			out = append(out, run...)
		}
		i = j
	}
	return out
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(s, "\n")
}

// subagentsDir returns the directory that holds a session's subagent files.
func subagentsDir(sessionPath string) string {
	base := strings.TrimSuffix(sessionPath, ".jsonl")
	return filepath.Join(base, "subagents")
}

type subagentMeta struct {
	AgentType   string `json:"agentType"`
	Description string `json:"description"`
	ToolUseID   string `json:"toolUseId"`
	Model       string `json:"model"`
}

func loadSubagentRefs(tr *Transcript, sessionPath string) {
	dir := subagentsDir(sessionPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var refs []SubagentRef
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".meta.json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var meta subagentMeta
		if json.Unmarshal(raw, &meta) != nil {
			continue
		}
		jsonl := filepath.Join(dir, strings.TrimSuffix(name, ".meta.json")+".jsonl")
		if _, err := os.Stat(jsonl); err != nil {
			continue
		}
		refs = append(refs, SubagentRef{ToolUseID: meta.ToolUseID, AgentType: meta.AgentType, Description: meta.Description, Path: jsonl})
	}
	tr.subagentRefs = refs
}

func bindSubagents(tr *Transcript) {
	if len(tr.subagentRefs) == 0 {
		return
	}
	byID := map[string]*SubagentRef{}
	for i := range tr.subagentRefs {
		byID[tr.subagentRefs[i].ToolUseID] = &tr.subagentRefs[i]
	}
	for ei := range tr.Entries {
		for bi := range tr.Entries[ei].Blocks {
			blk := &tr.Entries[ei].Blocks[bi]
			if blk.Kind == "tool_use" && blk.ToolID != "" {
				if ref, ok := byID[blk.ToolID]; ok {
					blk.Subagent = ref
				}
			}
		}
	}
}

// LoadSubagent parses a subagent transcript file.
func LoadSubagent(path string) (*Transcript, error) {
	return ParseSession(path)
}
