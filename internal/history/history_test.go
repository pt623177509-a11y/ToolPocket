package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureUser = `{"parentUuid":null,"isSidechain":false,"type":"user","message":{"role":"user","content":"请帮我修复登录 bug"},"uuid":"u1","timestamp":"2026-12-20T10:00:00.000Z","cwd":"/tmp/demo"}`

const fixtureAssistant1 = `{"type":"ai-title","aiTitle":"修复登录 bug","sessionId":"s1"}`
const fixtureThinking = `{"type":"assistant","message":{"id":"msg1","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"thinking","thinking":"先看看代码"}],"usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":50,"cache_creation_input_tokens":10}},"uuid":"a1","timestamp":"2026-12-20T10:00:01.000Z"}`
const fixtureTool = `{"type":"assistant","message":{"id":"msg1","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"tool_use","id":"toolu_1","name":"Edit","input":{"file_path":"/tmp/demo/login.go","old_string":"a := 1\nb := 2","new_string":"a := 2\nb := 2"}}],"usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":50,"cache_creation_input_tokens":10}},"uuid":"a2","timestamp":"2026-12-20T10:00:02.000Z"}`
const fixtureResult = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"edited ok","is_error":false}]},"uuid":"u2","timestamp":"2026-12-20T10:00:03.000Z"}`
const fixtureAgent = `{"type":"assistant","message":{"id":"msg2","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"tool_use","id":"toolu_task","name":"Task","input":{"description":"检查测试","subagent_type":"Explore","prompt":"find tests"}}],"usage":{"input_tokens":10,"output_tokens":5}},"uuid":"a3","timestamp":"2026-12-20T10:00:04.000Z"}`
const fixtureFinal = `{"type":"assistant","message":{"id":"msg3","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"已经修好了"}],"usage":{"input_tokens":30,"output_tokens":40}},"uuid":"a4","timestamp":"2026-12-20T10:00:05.000Z"}`

func writeFixture(t *testing.T) (root, sessionPath string) {
	t.Helper()
	root = t.TempDir()
	pdir := filepath.Join(root, "-tmp-demo")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessionPath = filepath.Join(pdir, "s1.jsonl")
	lines := []string{fixtureUser, fixtureAssistant1, fixtureThinking, fixtureTool, fixtureResult, fixtureAgent, fixtureFinal}
	if err := os.WriteFile(sessionPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(pdir, "s1", "subagents")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"agentType":"Explore","description":"检查测试","toolUseId":"toolu_task"}`
	if err := os.WriteFile(filepath.Join(sub, "agent-abc.meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	subLines := []string{
		fixtureUser,
		`{"type":"assistant","message":{"id":"submsg","role":"assistant","model":"claude-haiku-5-5","content":[{"type":"text","text":"子代理结论"}],"usage":{"input_tokens":7,"output_tokens":3}},"uuid":"s-a1","timestamp":"2026-12-20T10:00:04.500Z"}`,
	}
	if err := os.WriteFile(filepath.Join(sub, "agent-abc.jsonl"), []byte(strings.Join(subLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, sessionPath
}

func TestParseSession(t *testing.T) {
	_, path := writeFixture(t)
	tr, err := ParseSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Title != "修复登录 bug" {
		t.Fatalf("title = %q", tr.Title)
	}
	if tr.CWD != "/tmp/demo" {
		t.Fatalf("cwd = %q", tr.CWD)
	}
	if len(tr.Entries) != 4 {
		t.Fatalf("entries = %d, want 4: %+v", len(tr.Entries), tr.Entries)
	}
	// msg1 is split across two lines and must merge into one entry and count
	// its usage once.
	if got := tr.Entries[1].Usage; got.Input != 100 || got.Output != 20 || got.CacheRead != 50 || got.CacheWrite != 10 {
		t.Fatalf("assistant usage = %+v", got)
	}
	if len(tr.Entries[1].Blocks) != 2 || tr.Entries[1].Blocks[1].Kind != "tool_use" {
		t.Fatalf("assistant blocks = %+v", tr.Entries[1].Blocks)
	}
	tool := tr.Entries[1].Blocks[1]
	if tool.Result != "edited ok" {
		t.Fatalf("tool result = %q", tool.Result)
	}
	if len(tool.Diff) == 0 {
		t.Fatal("edit diff is empty")
	}
	var added, removed bool
	for _, d := range tool.Diff {
		if d.Kind == '+' && d.Text == "a := 2" {
			added = true
		}
		if d.Kind == '-' && d.Text == "a := 1" {
			removed = true
		}
	}
	if !added || !removed {
		t.Fatalf("diff = %+v", tool.Diff)
	}
	if tr.Usage.Input != 140 || tr.Usage.Output != 65 || tr.Usage.CacheRead != 50 || tr.Usage.CacheWrite != 10 {
		t.Fatalf("total usage = %+v", tr.Usage)
	}
	// Task tool call is linked to its subagent file.
	agent := tr.Entries[2].Blocks[0]
	if agent.Subagent == nil || agent.Subagent.AgentType != "Explore" {
		t.Fatalf("subagent ref = %+v", agent.Subagent)
	}
	sub, err := LoadSubagent(agent.Subagent.Path)
	if err != nil || len(sub.Entries) == 0 || sub.Usage.Input != 7 {
		t.Fatalf("subagent = %+v, err = %v", sub, err)
	}
}

func TestScanAndSearch(t *testing.T) {
	root, _ := writeFixture(t)
	cache := filepath.Join(t.TempDir(), "index.json")
	projects, _, err := Scan(root, cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || len(projects[0].Sessions) != 1 {
		t.Fatalf("projects = %+v", projects)
	}
	s := projects[0].Sessions[0]
	if s.Title != "修复登录 bug" || s.CWD != "/tmp/demo" {
		t.Fatalf("meta = %+v", s)
	}
	if s.UserCount != 1 || s.AssistantCount != 3 {
		t.Fatalf("counts = user %d assistant %d", s.UserCount, s.AssistantCount)
	}
	if s.Subagents != 1 || s.SubagentUsage.Input != 7 {
		t.Fatalf("subagents = %d usage %+v", s.Subagents, s.SubagentUsage)
	}
	if s.Usage.Input != 140 {
		t.Fatalf("usage = %+v", s.Usage)
	}
	// Second scan uses the cache and still returns the same data.
	projects2, _, err := Scan(root, cache)
	if err != nil || len(projects2[0].Sessions) != 1 || projects2[0].Sessions[0].Title != "修复登录 bug" {
		t.Fatalf("cached scan = %+v err=%v", projects2, err)
	}
	hits := SearchAll(projects, "登录", 20)
	if len(hits) == 0 {
		t.Fatal("no search hits for 登录")
	}
	found := false
	for _, h := range hits {
		if h.EntryIndex == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("hits = %+v", hits)
	}
	toolHits := SearchAll(projects, "login.go", 20)
	if len(toolHits) == 0 {
		t.Fatal("no tool input search hits")
	}
	tr, _ := ParseSession(filepath.Join(root, "-tmp-demo", "s1.jsonl"))
	matches := FindInTranscript(tr, "修好")
	if len(matches) != 1 || matches[0].EntryIndex != 3 {
		t.Fatalf("find matches = %+v", matches)
	}
}

func TestTypeFiltersAndPersistence(t *testing.T) {
	root, _ := writeFixture(t)
	cache := filepath.Join(t.TempDir(), "idx.json")
	prefs := filepath.Join(t.TempDir(), "history.json")
	m := New(root, cache, prefs, nil, nil)
	if err := m.ReloadSync(); err != nil {
		t.Fatal(err)
	}
	projects := m.Projects()
	if err := m.SelectSync(projects[0].Sessions[0]); err != nil {
		t.Fatal(err)
	}
	if got := m.VisibleEntries(); len(got) != 4 {
		t.Fatalf("visible = %v, want all 4", got)
	}
	if len(m.Outline()) != 2 {
		t.Fatalf("outline = %d, want 2", len(m.Outline()))
	}

	// Hide tools: the Task entry (only a tool call) disappears; the first
	// assistant entry stays because its thinking block is still visible.
	m.toggleType(typeTools)
	if got := m.VisibleEntries(); len(got) != 3 || got[0] != 0 || got[1] != 1 || got[2] != 3 {
		t.Fatalf("visible with tools hidden = %v", got)
	}
	// Hide user: prompt entry and its outline item go away.
	m.toggleType(typeUser)
	if got := m.VisibleEntries(); len(got) != 2 {
		t.Fatalf("visible with user hidden = %v", got)
	}
	if len(m.Outline()) != 1 || m.Outline()[0].Role != "assistant" {
		t.Fatalf("outline = %+v", m.Outline())
	}
	// Find matches in hidden types are filtered out.
	m.findQuery = "请帮我修复"
	m.recomputeFindQuiet()
	if len(m.findMatches) != 0 {
		t.Fatalf("find matches while user hidden = %+v", m.findMatches)
	}
	// Hiding thinking and assistant empties the transcript.
	m.toggleType(typeThinking)
	m.toggleType(typeAssistant)
	if got := m.VisibleEntries(); len(got) != 0 {
		t.Fatalf("visible with everything hidden = %v", got)
	}

	// Preferences survive a reload.
	m2 := New(root, cache, prefs, nil, nil)
	for _, kind := range []string{typeTools, typeUser, typeThinking, typeAssistant} {
		if m2.isVisible(kind) {
			t.Fatalf("type %s should stay hidden after reload", kind)
		}
	}
	if !m2.isVisible(typeMeta) || !m2.isVisible(typeSystem) {
		t.Fatal("unhidden types should stay visible after reload")
	}
}
