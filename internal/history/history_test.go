package history

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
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
	// The search cache is built lazily when a search runs, not during scanning.
	if s2 := projects[0].Sessions[0]; s2.search != nil {
		t.Fatal("scan should not extract search messages")
	}
	if _, err := os.Stat(searchCachePath(cache)); !os.IsNotExist(err) {
		t.Fatalf("search cache written during scan: %v", err)
	}
	hits := SearchAll(projects, "登录", 20)
	if len(hits) == 0 {
		t.Fatal("no search hits for 登录")
	}
	found := false
	for _, h := range hits {
		if h.EntryIndex == 0 && h.Field == "用户" {
			found = true
		}
	}
	if !found {
		t.Fatalf("hits = %+v", hits)
	}
	// Assistant message text is searched too, and comes from the cache on the
	// second scan.
	assistantHits := SearchAll(projects2, "修好了", 20)
	if len(assistantHits) != 1 || assistantHits[0].EntryIndex != 3 || assistantHits[0].Field != "助手" {
		t.Fatalf("assistant hits = %+v", assistantHits)
	}
	// Whitespace-separated words are fuzzy AND terms, not an exact phrase.
	multi := SearchAll(projects2, "修复 登录", 20)
	found = false
	for _, h := range multi {
		if h.EntryIndex == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("multi-keyword hits = %+v", multi)
	}
	if none := SearchAll(projects2, "修复 不存在", 20); len(none) != 0 {
		t.Fatalf("unexpected hits for unmatched second word = %+v", none)
	}
	// Tool inputs and results are outside the global search scope.
	if toolHits := SearchAll(projects2, "login.go", 20); len(toolHits) != 0 {
		t.Fatalf("tool input hits = %+v", toolHits)
	}
	tr, _ := ParseSession(filepath.Join(root, "-tmp-demo", "s1.jsonl"))
	matches := FindInTranscript(tr, "修好")
	if len(matches) != 1 || matches[0].EntryIndex != 3 {
		t.Fatalf("find matches = %+v", matches)
	}
}

func TestSearchCacheUpdatesOnChange(t *testing.T) {
	root, sessionPath := writeFixture(t)
	cache := filepath.Join(t.TempDir(), "index.json")
	projects, _, err := Scan(root, cache)
	if err != nil {
		t.Fatal(err)
	}
	search, _ := loadSearchCache(cache)
	if !attachSearchCache(projects, search) {
		t.Fatal("first search should populate the cache")
	}
	saveSearchCache(cache, search)
	if hits := SearchAll(projects, "香蕉", 20); len(hits) != 0 {
		t.Fatalf("unexpected hits before edit = %+v", hits)
	}
	// Append a new assistant message; the next search must refresh that file's
	// cached search text while keeping the other sessions cached.
	raw, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	extra := `{"type":"assistant","message":{"id":"msg9","role":"assistant","content":[{"type":"text","text":"新消息里有香蕉"}],"usage":{"input_tokens":1,"output_tokens":1}},"uuid":"a9","timestamp":"2026-12-20T10:00:06.000Z"}` + "\n"
	if err := os.WriteFile(sessionPath, append(raw, []byte(extra)...), 0o644); err != nil {
		t.Fatal(err)
	}
	projects, _, err = Scan(root, cache)
	if err != nil {
		t.Fatal(err)
	}
	search, loaded := loadSearchCache(cache)
	if !loaded {
		t.Fatal("search cache not written")
	}
	if !attachSearchCache(projects, search) {
		t.Fatal("changed session should refresh its cached search text")
	}
	saveSearchCache(cache, search)
	hits := SearchAll(projects, "香蕉", 20)
	if len(hits) != 1 || hits[0].Role != "assistant" || hits[0].Snippet == "" {
		t.Fatalf("hits after edit = %+v", hits)
	}
	// Messages cached from the earlier scan are still searchable.
	if old := SearchAll(projects, "修好了", 20); len(old) != 1 {
		t.Fatalf("old message hits = %+v", old)
	}
}

func TestScanCachedShowsSavedListWithoutParsing(t *testing.T) {
	root, sessionPath := writeFixture(t)
	cache := filepath.Join(t.TempDir(), "index.json")
	sources := []Source{{Agent: AgentClaude, Root: root}}
	if got := ScanCached(sources, cache); len(got) != 0 {
		t.Fatalf("empty cache should return nothing: %+v", got)
	}
	if _, _, err := ScanSources(sources, cache); err != nil {
		t.Fatal(err)
	}
	cached := ScanCached(sources, cache)
	if len(cached) != 1 || len(cached[0].Sessions) != 1 {
		t.Fatalf("cached projects = %+v", cached)
	}
	s := cached[0].Sessions[0]
	if s.Title != "修复登录 bug" || s.Path != sessionPath || s.search != nil {
		t.Fatalf("cached meta = %+v", s)
	}
	// A file changed since the cache was written is left to the full scan.
	raw, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ScanCached(sources, cache); len(got) != 0 {
		t.Fatalf("changed file should be skipped by cached scan: %+v", got)
	}
}

func TestTranscriptCacheReusesParsedSession(t *testing.T) {
	root, sessionPath := writeFixture(t)
	cache := filepath.Join(t.TempDir(), "index.json")
	m := New(root, cache, filepath.Join(t.TempDir(), "history.json"), nil, nil)
	if err := m.ReloadSync(); err != nil {
		t.Fatal(err)
	}
	meta := m.Projects()[0].Sessions[0]
	if err := m.SelectSync(meta); err != nil {
		t.Fatal(err)
	}
	if tr := m.cachedTranscript(meta.Path); tr == nil || tr != m.Transcript() {
		t.Fatal("parsed transcript was not cached")
	}
	raw, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	extra := `{"type":"assistant","message":{"id":"msg9","role":"assistant","content":[{"type":"text","text":"新消息里有香蕉"}],"usage":{"input_tokens":1,"output_tokens":1}},"uuid":"a9","timestamp":"2026-12-20T10:00:06.000Z"}` + "\n"
	if err := os.WriteFile(sessionPath, append(raw, []byte(extra)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if m.cachedTranscript(meta.Path) != nil {
		t.Fatal("changed file must invalidate the cached transcript")
	}
	if err := m.ReloadSync(); err != nil {
		t.Fatal(err)
	}
	if err := m.SelectSync(m.Projects()[0].Sessions[0]); err != nil {
		t.Fatal(err)
	}
	if len(m.Transcript().Entries) != 5 || m.cachedTranscript(meta.Path) == nil {
		t.Fatalf("reloaded transcript entries = %d", len(m.Transcript().Entries))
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

const codexFixtureID = "11111111-2222-3333-4444-555555555555"

func writeCodexFixture(t *testing.T) (root string) {
	t.Helper()
	home := t.TempDir()
	root = filepath.Join(home, "sessions")
	day := filepath.Join(root, "2026", "12", "21")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"timestamp":"2026-12-21T08:00:00.000Z","type":"session_meta","payload":{"session_id":"` + codexFixtureID + `","id":"` + codexFixtureID + `","timestamp":"2026-12-21T08:00:00.000Z","cwd":"/tmp/codexdemo"}}`,
		`{"timestamp":"2026-12-21T08:00:01.000Z","type":"turn_context","payload":{"cwd":"/tmp/codexdemo","model":"gpt-6-codex"}}`,
		`{"timestamp":"2026-12-21T08:00:02.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>\n  <cwd>/tmp/codexdemo</cwd>\n</environment_context>"}]}}`,
		`{"timestamp":"2026-12-21T08:00:03.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"请检查 codex 工具"}]}}`,
		`{"timestamp":"2026-12-21T08:00:04.000Z","type":"response_item","payload":{"type":"message","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"Codex 已处理"}]}}`,
		`{"timestamp":"2026-12-21T08:00:05.000Z","type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"先查看参数"}]}}`,
		`{"timestamp":"2026-12-21T08:00:06.000Z","type":"response_item","payload":{"type":"function_call","name":"shell","arguments":"{\"command\":[\"go\",\"test\",\"./...\"]}","call_id":"call_1"}}`,
		`{"timestamp":"2026-12-21T08:00:07.000Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_1","output":[{"type":"input_text","text":"ok\n"}]}}`,
		`{"timestamp":"2026-12-21T08:00:08.000Z","type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","call_id":"call_2","input":"*** Begin Patch\n*** Update File: /tmp/codexdemo/a.go\n@@\n-old\n+new\n*** End Patch\n"}}`,
		`{"timestamp":"2026-12-21T08:00:09.000Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_2","output":[{"type":"input_text","text":"Success."}]}}`,
		`{"timestamp":"2026-12-21T08:00:10.000Z","type":"token_usage_record","payload":{"response_id":"resp1","model":"gpt-6-codex","usage":{"input_tokens":1000,"cached_input_tokens":200,"output_tokens":30}}}`,
	}
	path := filepath.Join(day, "rollout-2026-12-21T08-00-00-"+codexFixtureID+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	index := `{"id":"` + codexFixtureID + `","thread_name":"Codex 会话标题","updated_at":"2026-12-21T08:00:10Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(home, "session_index.jsonl"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestCodexScanShowsOneRowPerSession(t *testing.T) {
	root := writeCodexFixture(t)
	day := filepath.Join(root, "2026", "12", "21")
	mainPath := filepath.Join(day, "rollout-2026-12-21T08-00-00-"+codexFixtureID+".jsonl")
	write := func(path, id, sessionID, extra, timestamp, prompt string) {
		t.Helper()
		data := `{"timestamp":"` + timestamp + `","type":"session_meta","payload":{"id":"` + id + `","session_id":"` + sessionID + `","cwd":"/tmp/codexdemo"` + extra + `}}` + "\n" +
			`{"timestamp":"` + timestamp + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"` + prompt + `"}]}}` + "\n"
		if err := os.WriteFile(filepath.Join(day, path), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("older-copy.jsonl", codexFixtureID, codexFixtureID, `,"thread_source":"user"`, "2026-12-21T08:00:00Z", "旧副本")
	write("review.jsonl", "review-id", codexFixtureID, `,"thread_source":"guardian_review"`, "2026-12-21T09:00:00Z", "内部审查")
	write("subagent.jsonl", "child-id", codexFixtureID, `,"source":{"subagent":{"thread_spawn":{}}}`, "2026-12-21T09:00:00Z", "内部子代理")
	write("another.jsonl", "another-id", "another-id", "", "2026-12-21T07:00:00Z", "独立会话")
	cache := filepath.Join(t.TempDir(), "index.json")
	for range 2 {
		projects, _, err := ScanSources([]Source{{Agent: AgentCodex, Root: root}}, cache)
		if err != nil {
			t.Fatal(err)
		}
		if len(projects) != 1 || len(projects[0].Sessions) != 2 {
			t.Fatalf("期望一个项目下只有主会话和独立会话，实际有 %d 个项目、%d 条会话", len(projects), countSessions(projects))
		}
		if sessions := projects[0].Sessions; sessions[0].Path != mainPath || sessions[1].ID != "another-id" {
			t.Fatal("去重不应保留旧副本或影响独立会话")
		}
	}
}

func countSessions(projects []Project) int {
	total := 0
	for _, p := range projects {
		total += len(p.Sessions)
	}
	return total
}

func writeGeminiFixture(t *testing.T) (root string) {
	t.Helper()
	root = t.TempDir()
	proj := filepath.Join(root, "abc123")
	chats := filepath.Join(proj, "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".project_root"), []byte("/tmp/gemdemo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	session := `{
  "sessionId": "gem-1",
  "startTime": "2026-12-21T09:00:00Z",
  "lastUpdated": "2026-12-21T09:00:05Z",
  "messages": [
    {"id":"u1","timestamp":"2026-12-21T09:00:00Z","type":"user","content":"帮我看看 gemini 项目"},
    {"id":"g1","timestamp":"2026-12-21T09:00:02Z","type":"gemini","model":"gemini-2.5-pro","content":"我来看看",
     "thoughts":[{"subject":"思路","description":"先读文件"}],
     "tokens":{"input":100,"cached":20,"output":10,"thoughts":5},
     "toolCalls":[{"id":"tc1","name":"read_file","args":{"absolute_path":"/tmp/gem/readme.md"},"result":[{"functionResponse":{"name":"read_file","response":{"output":"file content"}}}],"status":"success"}]}
  ]
}`
	if err := os.WriteFile(filepath.Join(chats, "session-1.json"), []byte(session), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestScanSourcesCodexAndGemini(t *testing.T) {
	claudeRoot := filepath.Join(t.TempDir(), "none")
	codexRoot := writeCodexFixture(t)
	geminiRoot := writeGeminiFixture(t)
	cache := filepath.Join(t.TempDir(), "idx.json")
	projects, _, err := ScanSources([]Source{
		{Agent: AgentClaude, Root: claudeRoot},
		{Agent: AgentCodex, Root: codexRoot, IndexPath: filepath.Join(filepath.Dir(codexRoot), "session_index.jsonl")},
		{Agent: AgentGemini, Root: geminiRoot},
	}, cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 2 {
		t.Fatalf("projects = %+v", projects)
	}
	var codex, gemini *Project
	for i := range projects {
		if len(projects[i].Agents) != 1 {
			continue
		}
		switch projects[i].Agents[0] {
		case AgentCodex:
			codex = &projects[i]
		case AgentGemini:
			gemini = &projects[i]
		}
	}
	if codex == nil || gemini == nil {
		t.Fatalf("missing agents: %+v", projects)
	}
	if codex.Name != "codexdemo" || len(codex.Sessions) != 1 {
		t.Fatalf("codex project = %+v", codex)
	}
	cs := codex.Sessions[0]
	if cs.Agent != AgentCodex || cs.Title != "Codex 会话标题" || cs.UserCount != 1 || cs.AssistantCount != 1 {
		t.Fatalf("codex meta = %+v", cs)
	}
	if cs.Usage.Input != 800 || cs.Usage.Output != 30 || cs.Usage.CacheRead != 200 {
		t.Fatalf("codex usage = %+v", cs.Usage)
	}
	if len(cs.Models) != 1 || cs.Models[0] != "gpt-6-codex" {
		t.Fatalf("codex models = %v", cs.Models)
	}
	tr, err := ParseCodexSession(cs.Path)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Agent != AgentCodex || len(tr.Entries) != 5 {
		t.Fatalf("codex transcript entries = %d (%+v)", len(tr.Entries), tr.Entries)
	}
	var shell, patch *Block
	thinking := false
	for i := range tr.Entries {
		for bi := range tr.Entries[i].Blocks {
			b := &tr.Entries[i].Blocks[bi]
			switch b.Kind {
			case "thinking":
				if b.Text == "先查看参数" {
					thinking = true
				}
			case "tool_use":
				if b.ToolName == "shell" {
					shell = b
				}
				if b.ToolName == "apply_patch" {
					patch = b
				}
			}
		}
	}
	if !thinking || shell == nil || shell.Result != "ok\n" || shell.Summary != "go test ./..." {
		t.Fatalf("codex tool parsing failed: thinking=%v shell=%+v", thinking, shell)
	}
	if patch == nil || patch.FilePath != "/tmp/codexdemo/a.go" || len(patch.Diff) == 0 {
		t.Fatalf("codex patch = %+v", patch)
	}
	if tr.Title != "Codex 会话标题" || tr.CWD != "/tmp/codexdemo" {
		t.Fatalf("codex transcript meta: title=%q cwd=%q", tr.Title, tr.CWD)
	}

	if gemini.Name != "gemdemo" || len(gemini.Sessions) != 1 {
		t.Fatalf("gemini project = %+v", gemini)
	}
	gs := gemini.Sessions[0]
	if gs.Agent != AgentGemini || gs.UserCount != 1 || gs.AssistantCount != 1 || gs.Prompt != "帮我看看 gemini 项目" {
		t.Fatalf("gemini meta = %+v", gs)
	}
	if gs.Usage.Input != 80 || gs.Usage.Output != 15 || gs.Usage.CacheRead != 20 {
		t.Fatalf("gemini usage = %+v", gs.Usage)
	}
	gtr, err := ParseGeminiSession(AgentGemini, gs.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(gtr.Entries) != 2 || len(gtr.Entries[1].Blocks) != 3 {
		t.Fatalf("gemini transcript = %+v", gtr.Entries)
	}
	tool := gtr.Entries[1].Blocks[2]
	if tool.Kind != "tool_use" || tool.ToolName != "read_file" || tool.Result != "file content" {
		t.Fatalf("gemini tool = %+v", tool)
	}
}

func TestAgentFilterAndResumeCommands(t *testing.T) {
	claudeRoot, _ := writeFixture(t)
	codexRoot := writeCodexFixture(t)
	geminiRoot := writeGeminiFixture(t)
	cache := filepath.Join(t.TempDir(), "idx.json")
	prefs := filepath.Join(t.TempDir(), "history.json")
	m := NewWithRoots(Roots{Claude: claudeRoot, Codex: codexRoot, Gemini: geminiRoot}, cache, prefs, nil, nil)
	if err := m.ReloadSync(); err != nil {
		t.Fatal(err)
	}
	if len(m.Projects()) != 3 {
		t.Fatalf("projects = %d, want 3", len(m.Projects()))
	}
	choices, labels := m.AgentChoices()
	if len(choices) != 4 || labels(AgentCodex) != "Codex (1)" {
		t.Fatalf("agent choices = %v", choices)
	}
	metaOf := func(agent string) SessionMeta {
		t.Helper()
		for _, p := range m.Projects() {
			for _, s := range p.Sessions {
				if s.Agent == agent {
					return s
				}
			}
		}
		t.Fatalf("no session for %s", agent)
		return SessionMeta{}
	}
	m.SetAgentFilter(AgentCodex)
	// The project list is not filtered by tool; only the session rows are.
	if len(m.Projects()) != 3 {
		t.Fatalf("projects after tool filter = %d, want 3", len(m.Projects()))
	}
	if len(m.rows) != 2 || !m.rows[0].header || m.rows[1].header || m.rows[1].meta.Agent != AgentCodex {
		t.Fatalf("rows after codex filter = %+v", m.rows)
	}
	if got := resumeCommand(metaOf(AgentCodex), "darwin"); got != "cd '/tmp/codexdemo' && codex resume "+codexFixtureID {
		t.Fatalf("codex resume = %q", got)
	}
	m.SetAgentFilter(AgentGemini)
	if len(m.rows) != 2 || !m.rows[0].header || m.rows[1].meta.Agent != AgentGemini {
		t.Fatalf("rows after gemini filter = %+v", m.rows)
	}
	if got := resumeCommand(metaOf(AgentGemini), "darwin"); got != "cd '/tmp/gemdemo' && gemini --resume gem-1" {
		t.Fatalf("gemini resume = %q", got)
	}
	// The filter is persisted.
	m2 := NewWithRoots(Roots{Claude: claudeRoot, Codex: codexRoot, Gemini: geminiRoot}, cache, prefs, nil, nil)
	if m2.AgentFilter() != AgentGemini {
		t.Fatalf("agent filter after reload = %q", m2.AgentFilter())
	}
}

func TestProjectsMergeAcrossAgents(t *testing.T) {
	claudeRoot, _ := writeFixture(t) // cwd /tmp/demo
	home := t.TempDir()
	codexRoot := filepath.Join(home, "sessions")
	day := filepath.Join(codexRoot, "2026", "12", "22")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"timestamp":"2026-12-22T08:00:00.000Z","type":"session_meta","payload":{"session_id":"22222222-2222-3333-4444-555555555555","cwd":"/tmp/demo"}}`,
		`{"timestamp":"2026-12-22T08:00:01.000Z","type":"turn_context","payload":{"cwd":"/tmp/demo","model":"gpt-6-codex"}}`,
		`{"timestamp":"2026-12-22T08:00:03.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"同一个项目里的 Codex 会话"}]}}`,
		`{"timestamp":"2026-12-22T08:00:04.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Codex 回答"}]}}`,
	}
	sessionPath := filepath.Join(day, "rollout-2026-12-22T08-00-00.jsonl")
	if err := os.WriteFile(sessionPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "idx.json")
	m := NewWithRoots(Roots{Claude: claudeRoot, Codex: codexRoot}, cache, filepath.Join(t.TempDir(), "h.json"), nil, nil)
	if err := m.ReloadSync(); err != nil {
		t.Fatal(err)
	}
	projects := m.Projects()
	if len(projects) != 1 {
		t.Fatalf("projects = %d, want 1 merged project: %+v", len(projects), projects)
	}
	p := projects[0]
	if p.Name != "demo" || len(p.Sessions) != 2 {
		t.Fatalf("merged project = %+v", p)
	}
	if len(p.Agents) != 2 || p.Agents[0] != AgentClaude || p.Agents[1] != AgentCodex {
		t.Fatalf("project agents = %v", p.Agents)
	}
	for _, s := range p.Sessions {
		if s.ProjectDir != p.Dir {
			t.Fatalf("session ProjectDir = %q, want %q", s.ProjectDir, p.Dir)
		}
	}
	// Filtering to Codex keeps the project in the project list, and narrows
	// only the session rows to its Codex session.
	m.SetAgentFilter(AgentCodex)
	if len(m.Projects()) != 1 || len(m.Projects()[0].Sessions) != 2 {
		t.Fatalf("project list should stay unfiltered: %+v", m.Projects())
	}
	if len(m.rows) != 2 || !m.rows[0].header || m.rows[1].header || m.rows[1].meta.Agent != AgentCodex {
		t.Fatalf("session rows after filter = %+v", m.rows)
	}
	filtered := m.filteredProjects()
	if len(filtered) != 1 || len(filtered[0].Sessions) != 1 || filtered[0].Sessions[0].Agent != AgentCodex {
		t.Fatalf("filtered search projects = %+v", filtered)
	}
}

func TestWindowsResumeCommand(t *testing.T) {
	meta := SessionMeta{Agent: AgentCodex, ID: "demo-id", CWD: `C:\Users\Test User\Team's Project`}
	want := `Set-Location -LiteralPath 'C:\Users\Test User\Team''s Project' -ErrorAction Stop; codex resume 'demo-id'`
	if got := resumeCommand(meta, "windows"); got != want {
		t.Fatalf("恢复命令 = %q, 期望 %q", got, want)
	}
}

// The project list shows one line, the project name; the full path is in the
// hover tip instead of a second line under the name.
func TestProjectRowShowsNameOnlyWithPathTip(t *testing.T) {
	root, _ := writeFixture(t)
	m := New(root, filepath.Join(t.TempDir(), "index.json"), filepath.Join(t.TempDir(), "history.json"), nil, nil)
	if err := m.ReloadSync(); err != nil {
		t.Fatal(err)
	}
	if len(m.projects) != 1 {
		t.Fatalf("projects = %+v", m.projects)
	}
	p := m.projects[0]
	full := p.Path
	if full == "" {
		full = p.Dir
	}
	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Title: "AI 历史", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	found := false
	for _, h := range snap.Hits {
		if h.Label == "项目 "+p.Name {
			found = true
			if h.Hint != full {
				t.Fatalf("project row tooltip = %q, want the full path %q", h.Hint, full)
			}
		}
	}
	if !found {
		t.Fatalf("project row %q not found", "项目 "+p.Name)
	}
	// Nothing in the project column paints the path.
	for _, l := range snap.Labels {
		if l.Bounds.X < m.projectSplit.Pos && (strings.Contains(l.Value, full) || strings.Contains(l.Value, "/tmp")) {
			t.Fatalf("project path still painted in the project list: %q", l.Value)
		}
	}
}

func TestProjectSortDropdown(t *testing.T) {
	root := t.TempDir()
	older := time.Unix(100, 0)
	newer := time.Unix(200, 0)
	projects := []Project{
		{Dir: "/zebra", Name: "zebra", Sessions: []SessionMeta{{ID: "z", Ended: newer}}},
		{Dir: "/Alpha", Name: "Alpha", Sessions: []SessionMeta{{ID: "a", Ended: older}}},
		{Dir: "/beta", Name: "beta", Sessions: []SessionMeta{{ID: "b", ModTime: older}}},
	}
	prefs := filepath.Join(t.TempDir(), "history.json")
	m := New(root, "", prefs, nil, nil)
	m.applyProjects(projects, "")
	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		for _, h := range driver.Snapshot().Hits {
			if h.Label == label {
				b := h.Bounds
				if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("未找到控件 %q", label)
	}
	assertOrder := func(want ...string) {
		t.Helper()
		var rows []int
		labels := make([]string, 0, len(want))
		hits := driver.Snapshot().Hits
		for i, h := range hits {
			if strings.HasPrefix(h.Label, "项目 ") {
				rows = append(rows, i)
			}
		}
		slices.SortFunc(rows, func(i, j int) int {
			return cmp.Compare(hits[i].Bounds.Y, hits[j].Bounds.Y)
		})
		for _, i := range rows {
			labels = append(labels, strings.TrimPrefix(hits[i].Label, "项目 "))
		}
		if !slices.Equal(labels, want) {
			t.Fatalf("项目顺序 = %v，期望 %v", labels, want)
		}
	}
	assertOrder("全部项目", "zebra", "Alpha", "beta")
	click("项目 beta")
	click("项目排序")
	click("名称正序")
	assertOrder("全部项目", "Alpha", "beta", "zebra")
	click("项目排序")
	click("名称倒序")
	assertOrder("全部项目", "zebra", "beta", "Alpha")
	if got := m.ProjectFilter(); got != "/beta" {
		t.Fatalf("排序后选中的项目 = %q，期望 /beta", got)
	}
	if m.projects[1].Name != "Alpha" {
		t.Fatal("排序不应改变原有会话分组顺序")
	}
	m2 := New(root, "", prefs, nil, nil)
	m2.applyProjects(projects, "")
	if m2.sidebarProjects[1].Name != "beta" {
		t.Fatalf("未恢复名称倒序，第二个项目是 %q", m2.sidebarProjects[1].Name)
	}
	click("项目排序")
	click("最近更新优先")
	assertOrder("全部项目", "zebra", "Alpha", "beta")
}
