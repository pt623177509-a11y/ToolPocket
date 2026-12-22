package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/store"
)

const fxUser = `{"type":"user","message":{"role":"user","content":"请帮我修复登录 bug"},"uuid":"u1","timestamp":"2026-12-20T10:00:00.000Z","cwd":"/tmp/demo"}`
const fxTitle = `{"type":"ai-title","aiTitle":"修复登录 bug","sessionId":"s1"}`
const fxThink = `{"type":"assistant","message":{"id":"msg1","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"thinking","thinking":"先看看代码"}],"usage":{"input_tokens":100,"output_tokens":20}},"uuid":"a1","timestamp":"2026-12-20T10:00:01.000Z"}`
const fxEdit = `{"type":"assistant","message":{"id":"msg1","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"tool_use","id":"toolu_1","name":"Edit","input":{"file_path":"/tmp/demo/login.go","old_string":"a := 1","new_string":"a := 2"}}],"usage":{"input_tokens":100,"output_tokens":20}},"uuid":"a2","timestamp":"2026-12-20T10:00:02.000Z"}`
const fxResult = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"edited ok","is_error":false}]},"uuid":"u2","timestamp":"2026-12-20T10:00:03.000Z"}`
const fxTask = `{"type":"assistant","message":{"id":"msg2","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"tool_use","id":"toolu_task","name":"Task","input":{"description":"检查测试","subagent_type":"Explore","prompt":"find tests"}}],"usage":{"input_tokens":10,"output_tokens":5}},"uuid":"a3","timestamp":"2026-12-20T10:00:04.000Z"}`
const fxFinal = `{"type":"assistant","message":{"id":"msg3","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"已经修好了"}],"usage":{"input_tokens":30,"output_tokens":40}},"uuid":"a4","timestamp":"2026-12-20T10:00:05.000Z"}`

func fixturePaths(t *testing.T) paths {
	t.Helper()
	root := t.TempDir()
	claude := filepath.Join(root, "claude-projects")
	pdir := filepath.Join(claude, "-tmp-demo")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	session := filepath.Join(pdir, "s1.jsonl")
	lines := []string{fxUser, fxTitle, fxThink, fxEdit, fxResult, fxTask, fxFinal}
	if err := os.WriteFile(session, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(pdir, "s1", "subagents")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "agent-abc.meta.json"),
		[]byte(`{"agentType":"Explore","description":"检查测试","toolUseId":"toolu_task"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	subLines := []string{
		fxUser,
		`{"type":"assistant","message":{"id":"submsg","role":"assistant","model":"claude-haiku-5-5","content":[{"type":"text","text":"子代理结论"}],"usage":{"input_tokens":7,"output_tokens":3}},"uuid":"s-a1","timestamp":"2026-12-20T10:00:04.500Z"}`,
	}
	if err := os.WriteFile(filepath.Join(sub, "agent-abc.jsonl"), []byte(strings.Join(subLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "data")
	_ = os.MkdirAll(filepath.Join(data, "vivaapi"), 0o700)
	_ = os.MkdirAll(filepath.Join(data, "ignite"), 0o700)
	return paths{
		dataRoot:     data,
		apiWorkspace: filepath.Join(data, "vivaapi", "workspace.json"),
		igniteDir:    filepath.Join(data, "ignite"),
		historyCache: filepath.Join(data, "history-index.json"),
		historyPrefs: filepath.Join(data, "history.json"),
		toolboxPrefs: filepath.Join(data, "toolbox.json"),
		settingsPath: filepath.Join(data, "settings.json"),
		claudeRoot:   claude,
		codexRoot:    filepath.Join(root, "codex", "sessions"),
		geminiRoot:   filepath.Join(root, "gemini", "tmp"),
		qwenRoot:     filepath.Join(root, "qwen", "tmp"),
	}
}

func openAppForTest(t *testing.T, p paths) (*model, *app.Driver) {
	t.Helper()
	m := newModelWith(p, store.NewMemorySecrets())
	page := ui.NewPage(ui.PageConfig{View: m.page, Theme: m.api.Theme()})
	driver, err := app.NewDriver(desktop.Configure(page, m.config()), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		m.hist.SavePrefs()
		driver.Close()
	})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	return m, driver
}

func rootFindHit(driver *app.Driver, pred func(string) bool) (gfx.Rect, bool) {
	var bounds gfx.Rect
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if !hit.IsLabel && pred(hit.Label) {
			bounds = hit.Bounds
			found = true
		}
	}
	return bounds, found
}

func rootLabels(driver *app.Driver) string {
	var parts []string
	for _, hit := range driver.Snapshot().Hits {
		if !hit.IsLabel && strings.TrimSpace(hit.Label) != "" {
			parts = append(parts, hit.Label)
		}
	}
	return strings.Join(parts, " | ")
}

func rootClick(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	b, ok := rootFindHit(driver, func(l string) bool { return l == label })
	if !ok {
		t.Fatalf("no control labeled %q; have: %s", label, rootLabels(driver))
	}
	if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func rootClickPrefixFirst(t *testing.T, driver *app.Driver, prefix string) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if !hit.IsLabel && strings.HasPrefix(hit.Label, prefix) {
			b := hit.Bounds
			if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatalf("click %q: %v", prefix, err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no control with prefix %q; have: %s", prefix, rootLabels(driver))
}

func rootClickPrefix(t *testing.T, driver *app.Driver, prefix string) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	b, ok := rootFindHit(driver, func(l string) bool { return strings.HasPrefix(l, prefix) })
	if !ok {
		t.Fatalf("no control with prefix %q; have: %s", prefix, rootLabels(driver))
	}
	if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		t.Fatalf("click %q: %v", prefix, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func rootClickTextLeft(t *testing.T, driver *app.Driver, text string) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, l := range driver.Snapshot().Labels {
		if strings.Contains(l.Value, text) && l.Bounds.X < 320 {
			if err := driver.Click(l.Bounds.X+l.Bounds.Width/2, l.Bounds.Y+l.Bounds.Height/2); err != nil {
				t.Fatalf("click text %q: %v", text, err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no left-pane text %q; have: %s", text, rootLabels(driver))
}

func rootWaitHit(t *testing.T, driver *app.Driver, label string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if _, ok := rootFindHit(driver, func(l string) bool { return l == label }); ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("control %q did not appear within %v; have: %s", label, timeout, rootLabels(driver))
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func rootShows(driver *app.Driver, want string) bool {
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, want) {
			return true
		}
	}
	return false
}

func rootWaitFor(t *testing.T, driver *app.Driver, text string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if rootShows(driver, text) {
			return
		}
		if time.Now().After(deadline) {
			var got []string
			for _, l := range driver.Snapshot().Labels {
				got = append(got, l.Value)
			}
			t.Fatalf("text %q did not appear within %v; screen has: %s", text, timeout, strings.Join(got, " | "))
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func rootTypeInto(t *testing.T, driver *app.Driver, label, text string) {
	t.Helper()
	rootClick(t, driver, label)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatalf("select all in %q: %v", label, err)
	}
	if err := driver.Type(text); err != nil {
		t.Fatalf("type into %q: %v", label, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestTopTabsSwitchBetweenApps(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	if m.tab != tabAPI {
		t.Fatalf("default tab = %q, want %q", m.tab, tabAPI)
	}
	// VivaAPI page is embedded and painted.
	rootWaitFor(t, driver, "发送", 2*time.Second)

	rootClick(t, driver, "Ignite")
	if m.tab != tabIgnite {
		t.Fatalf("tab after click = %q", m.tab)
	}
	rootWaitFor(t, driver, "Ignite", 2*time.Second)
	rootWaitFor(t, driver, "+ npm", 2*time.Second)

	rootClick(t, driver, "AI 历史")
	if m.tab != tabHistory {
		t.Fatalf("tab after click = %q", m.tab)
	}
	rootWaitFor(t, driver, "刷新", 2*time.Second)
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)

	// The last tab is remembered in settings.json.
	raw, err := os.ReadFile(p.settingsPath)
	if err != nil || !strings.Contains(string(raw), tabHistory) {
		t.Fatalf("settings not saved: %v %q", err, raw)
	}

	// 工具箱 sits to the right of AI 历史.
	rootClick(t, driver, "工具箱")
	if m.tab != tabToolbox {
		t.Fatalf("tab after click = %q", m.tab)
	}
	rootWaitFor(t, driver, "Base64 编解码", 2*time.Second)
	rootWaitFor(t, driver, "变体解码", 2*time.Second)
}

const pdmaFixture = `{
  "name": "示例模型", "describe": "测试", "avatar": "", "version": "4.7.0",
  "createdTime": "2024-1-19 16:23:16", "updatedTime": "2024-1-24 14:43:36",
  "dbConns": [],
  "profile": {"default": {"db": "DB-MYSQL", "entityInitFields": [{"defKey": "ID", "defName": "主键", "type": "", "len": 32, "baseType": "BT-STRING", "id": "INIT-ID"}]}, "dataTypeSupports": [{"defKey": "MYSQL", "id": "DB-MYSQL"}]},
  "entities": [{"defKey": "T_USER", "defName": "用户", "comment": "", "properties": {"partitionBy": ""}, "headers": [], "fields": [{"defKey": "USER_ID", "defName": "用户ID", "comment": "", "type": "VARCHAR2", "len": 32, "scale": "", "primaryKey": true, "notNull": true, "autoIncrement": false, "defaultValue": "", "hideInGraph": false, "refDict": "", "domain": "", "uiHint": "", "id": "F1", "baseType": "BT-STRING"}], "correlations": [], "indexes": [], "id": "E1", "type": "P", "env": {"keep": true}}],
  "views": [], "dicts": [], "viewGroups": [], "diagrams": [], "standardFields": [],
  "dataTypeMapping": {"referURL": "", "mappings": [{"defKey": "string", "defName": "字串", "id": "BT-STRING", "DB-MYSQL": "VARCHAR"}, {"defKey": "int", "defName": "整数", "id": "BT-INT", "DB-MYSQL": "INT"}]},
  "domains": [], "customTop": {"keep": 1}
}`

func TestPDMATabOpensAndMaintainsFile(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	rootClick(t, driver, "Pdma")
	if m.tab != tabPDMA {
		t.Fatalf("tab = %q, want pdma", m.tab)
	}
	rootWaitFor(t, driver, "从左侧文件列表选择文件", 2*time.Second)

	path := filepath.Join(t.TempDir(), "demo.pdma.json")
	if err := os.WriteFile(path, []byte(pdmaFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	rootTypeInto(t, driver, "文件路径", path)
	rootClick(t, driver, "打开")
	rootWaitFor(t, driver, "示例模型", 2*time.Second)
	rootWaitFor(t, driver, "数据表", 2*time.Second)

	rootClick(t, driver, "选择 T_USER[用户]")
	rootWaitFor(t, driver, "USER_ID", 2*time.Second)
	rootClick(t, driver, "新增字段")
	rootWaitFor(t, driver, "NEW_FIELD", 2*time.Second)
	rootClick(t, driver, "保存")
	rootWaitFor(t, driver, "已保存", 2*time.Second)

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "NEW_FIELD") || !strings.Contains(string(raw), "customTop") {
		t.Fatalf("saved file missing edits or extra fields")
	}

}

func TestToolboxBase64AndIDCard(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	rootClick(t, driver, "工具箱")
	if m.tab != tabToolbox {
		t.Fatalf("tab = %q, want toolbox", m.tab)
	}
	rootWaitFor(t, driver, "变体解码", 2*time.Second)

	rootTypeInto(t, driver, "Base64 内容", "你好")
	rootClick(t, driver, "编码")
	rootWaitFor(t, driver, "5L2g5aW9", 2*time.Second)
	rootClick(t, driver, "解码")
	rootWaitFor(t, driver, "你好", 2*time.Second)

	rootClick(t, driver, "中国身份证生成")
	rootWaitFor(t, driver, "海淀区", 2*time.Second)
	rootWaitFor(t, driver, "生成结果", 2*time.Second)
	rootWaitFor(t, driver, "已生成 10 个", 2*time.Second)
	rootClick(t, driver, "生成")
	rootWaitFor(t, driver, "已生成 10 个", 2*time.Second)
	// Copying one row marks that row as copied.
	rootClick(t, driver, "复制")
	rootWaitFor(t, driver, "已复制", 2*time.Second)

	// 通用信息: ID/IN conversion and backup-table SQL.
	rootClick(t, driver, "通用信息")
	rootWaitFor(t, driver, "id转换in条件", 2*time.Second)
	rootTypeInto(t, driver, "输入内容", "1001\n1002")
	rootClick(t, driver, "id转换in条件")
	rootWaitFor(t, driver, "'1001','1002'", 2*time.Second)
	rootTypeInto(t, driver, "表名称", "t_user")
	rootClick(t, driver, "生成备份表SQL")
	rootWaitFor(t, driver, "_t_user as select * from t_user;", 2*time.Second)
}

func TestHistoryPageBrowsesSession(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)
	if !rootShows(driver, "从中间列表选择会话查看对话") {
		t.Fatal("empty center state missing")
	}
	// Click the session row in the left list.
	rootClickTextLeft(t, driver, "修复登录 bug")
	rootWaitFor(t, driver, "请帮我修复登录 bug", 5*time.Second)
	rootWaitFor(t, driver, "已经修好了", 5*time.Second)
	rootWaitFor(t, driver, "Edit", 2*time.Second)

	// Expand thinking.
	rootClick(t, driver, "思考")
	rootWaitFor(t, driver, "先看看代码", 2*time.Second)

	// Expand tool details to see the diff and result.
	rootClickPrefixFirst(t, driver, "详情")
	rootWaitFor(t, driver, "文件修改", 2*time.Second)
	rootWaitFor(t, driver, "a := 2", 2*time.Second)
	rootWaitFor(t, driver, "edited ok", 2*time.Second)

	// Expand the subagent under the Task call.
	rootClickPrefix(t, driver, "展开子代理")
	rootWaitFor(t, driver, "子代理结论", 2*time.Second)

	// Usage panel and outline open in the detail drawer.
	rootClick(t, driver, "大纲与用量")
	rootWaitFor(t, driver, "Token 用量", 2*time.Second)
	rootWaitFor(t, driver, "消息大纲", 2*time.Second)

	// Outline lists the user prompt and final assistant text.
	rootWaitFor(t, driver, "已经修好了", 2*time.Second)
}

func TestHistorySearchAndFind(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)

	// Global search matches tool input content ("login.go") and title.
	rootTypeInto(t, driver, "搜索全部会话", "login.go")
	rootWaitFor(t, driver, "共", 5*time.Second)
	rootWaitFor(t, driver, "login.go", 2*time.Second)
	// Keep typing to filter: no match message.
	rootTypeInto(t, driver, "搜索全部会话", "不存在的关键字xyz")
	rootWaitFor(t, driver, "没有匹配的内容", 5*time.Second)

	// Clear the search and open the session through the model-safe path.
	rootClick(t, driver, "清除")
	rootWaitFor(t, driver, "修复登录 bug", 2*time.Second)

	// Select synchronously so the find test does not depend on async load.
	projects := m.hist.Projects()
	if len(projects) == 0 || len(projects[0].Sessions) == 0 {
		t.Fatal("history did not scan fixture")
	}
	if err := m.hist.SelectSync(projects[0].Sessions[0]); err != nil {
		t.Fatal(err)
	}
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "已经修好了", 2*time.Second)
	rootTypeInto(t, driver, "会话内查找", "修好")
	rootWaitFor(t, driver, "1/1", 2*time.Second)
}

func TestThemeIsSharedAcrossTabs(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	if m.api.ThemeMode() != store.ThemeSystem {
		t.Fatalf("initial theme mode = %q", m.api.ThemeMode())
	}
	m.api.SetThemeMode(store.ThemeDark)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.api.Theme().Background.Red > 0.5 {
		t.Fatalf("dark theme not applied: %+v", m.api.Theme().Background)
	}
	// The page is configured with the shared theme pointer, and the dark
	// choice reaches the other two pages through ui.PageTheme().
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)
	// Persist and reload: theme choice is stored in the VivaAPI workspace.
	m.api.OnClosed()
	m2 := newModelWith(p, store.NewMemorySecrets())
	if m2.api.ThemeMode() != store.ThemeDark {
		t.Fatalf("reloaded theme mode = %q, want dark", m2.api.ThemeMode())
	}
}

func TestSearchHitOpensSessionAndJumps(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)

	// Search for tool input content, then click the result.
	m.hist.SearchSync("login.go")
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "共 1 条结果", 2*time.Second)
	rootClickPrefixFirst(t, driver, "结果 ")
	rootWaitFor(t, driver, "请帮我修复登录 bug", 5*time.Second)
	// The hit was in the Edit tool call, which is expanded on arrival.
	rootWaitFor(t, driver, "a := 2", 3*time.Second)
}

func rootWaitGone(t *testing.T, driver *app.Driver, text string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !rootShows(driver, text) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("text %q still on screen after %v", text, timeout)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestHistoryTypeFilters(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)
	rootClickTextLeft(t, driver, "修复登录 bug")
	rootWaitFor(t, driver, "已经修好了", 5*time.Second)

	// Expand thinking so its text is on screen, then hide the 思考 type.
	rootClick(t, driver, "思考")
	rootWaitFor(t, driver, "先看看代码", 2*time.Second)
	rootWaitFor(t, driver, "可见 4/4 条", 2*time.Second)

	rootClick(t, driver, "显示 思考")
	rootWaitGone(t, driver, "先看看代码", 2*time.Second)
	rootWaitGone(t, driver, "收起思考", 2*time.Second)
	// The assistant message also holds the Edit tool call, so the entry stays.
	rootWaitFor(t, driver, "可见 4/4 条", 2*time.Second)

	// Show thinking again.
	rootClick(t, driver, "显示 思考")
	rootWaitFor(t, driver, "先看看代码", 2*time.Second)

	// Hide tool calls: Edit and Task disappear, their owner still shows its
	// thinking block.
	rootClick(t, driver, "显示 工具")
	rootWaitGone(t, driver, "Edit /tmp/demo/login.go", 2*time.Second)
	rootWaitGone(t, driver, "展开子代理", 2*time.Second)
	rootWaitFor(t, driver, "可见 3/4 条", 2*time.Second)

	// Hide user messages: the prompt disappears from transcript and outline.
	rootClick(t, driver, "显示 用户")
	rootWaitGone(t, driver, "请帮我修复登录 bug", 2*time.Second)
	rootWaitFor(t, driver, "可见 2/4 条", 2*time.Second)

	// Hide assistant text and thinking: everything is hidden now.
	rootClick(t, driver, "显示 助手")
	rootClick(t, driver, "显示 思考")
	rootWaitFor(t, driver, "当前类型筛选隐藏了全部内容", 2*time.Second)

	// The choice is persisted in history.json.
	raw, err := os.ReadFile(p.historyPrefs)
	if err != nil || !strings.Contains(string(raw), "hiddenTypes") {
		t.Fatalf("prefs did not persist filters: %v %q", err, raw)
	}
	if !strings.Contains(string(raw), "\"user\"") || !strings.Contains(string(raw), "\"tools\"") {
		t.Fatalf("hidden types missing from prefs: %s", raw)
	}
}

func TestProjectColumnFiltersSessions(t *testing.T) {
	p := fixturePaths(t)
	// Add a second project with its own session.
	otherDir := filepath.Join(p.claudeRoot, "-tmp-other")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	otherLines := []string{
		`{"type":"user","message":{"role":"user","content":"第二个项目的问题"},"uuid":"o1","timestamp":"2026-12-20T11:00:00.000Z","cwd":"/tmp/other"}`,
		`{"type":"ai-title","aiTitle":"另一个项目会话","sessionId":"s2"}`,
		`{"type":"assistant","message":{"id":"om1","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"text","text":"第二个项目的回答"}],"usage":{"input_tokens":5,"output_tokens":5}},"uuid":"o2","timestamp":"2026-12-20T11:00:01.000Z"}`,
	}
	if err := os.WriteFile(filepath.Join(otherDir, "s2.jsonl"), []byte(strings.Join(otherLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, driver := openAppForTest(t, p)
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)
	rootWaitFor(t, driver, "另一个项目会话", 5*time.Second)
	rootWaitHit(t, driver, "项目 全部项目", 1*time.Second)

	// Click the second project in the leftmost column: only its session stays.
	rootClick(t, driver, "项目 other")
	rootWaitGone(t, driver, "修复登录 bug", 2*time.Second)
	rootWaitFor(t, driver, "另一个项目会话", 2*time.Second)

	// Back to all projects.
	rootClick(t, driver, "项目 全部项目")
	rootWaitFor(t, driver, "修复登录 bug", 2*time.Second)
	rootWaitFor(t, driver, "另一个项目会话", 2*time.Second)
}

func TestColumnWidthsStayFixedAndDrawerStartsClosed(t *testing.T) {
	p := fixturePaths(t)
	// Simulate old preferences that stored outlineOpen=true and a previous
	// session: the drawer must still start closed and the two left columns
	// must keep their widths while the long detail header is shown.
	prefs := `{"lastSession":"s1","projectDir":"-tmp-demo","projectWidth":220,"listWidth":300,"outlineOpen":true}`
	if err := os.WriteFile(p.historyPrefs, []byte(prefs), 0o600); err != nil {
		t.Fatal(err)
	}
	m, driver := openAppForTest(t, p)
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "已经修好了", 5*time.Second)
	if rootShows(driver, "Token 用量") {
		t.Fatal("outline drawer opened at startup from stale prefs")
	}
	if _, ok := rootFindHit(driver, func(l string) bool { return l == "大纲与用量" }); !ok {
		t.Fatalf("detail toolbar missing; have: %s", rootLabels(driver))
	}
	pSplit, ok := rootFindHit(driver, func(l string) bool { return l == "调整项目栏宽度" })
	if !ok {
		t.Fatal("project splitter missing")
	}
	if pSplit.X < 200 || pSplit.X > 260 {
		t.Fatalf("project splitter moved to x=%g (columns squeezed)", pSplit.X)
	}
	lSplit, ok := rootFindHit(driver, func(l string) bool { return l == "调整会话列表宽度" })
	if !ok {
		t.Fatal("session splitter missing")
	}
	if lSplit.X < 500 || lSplit.X > 580 {
		t.Fatalf("session splitter moved to x=%g (columns squeezed)", lSplit.X)
	}
}

func TestSessionContextMenuCopiesIDAndResumeCommand(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)

	rightClickSession := func() {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		var target gfx.Rect
		found := false
		for _, l := range driver.Snapshot().Labels {
			if l.Value == "修复登录 bug" && l.Bounds.X > 220 && l.Bounds.X < 620 {
				target = l.Bounds
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("session row label not found; have: %s", rootLabels(driver))
		}
		if err := driver.ClickButton(target.X+target.Width/2, target.Y+target.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatalf("right click: %v", err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}

	rightClickSession()
	rootClick(t, driver, "复制会话 ID")
	if got := driver.Clipboard(); got != "s1" {
		t.Fatalf("clipboard after copy ID = %q, want s1", got)
	}
	rootWaitFor(t, driver, "已复制会话 ID", 2*time.Second)

	rightClickSession()
	rootClick(t, driver, "复制恢复命令")
	want := "cd '/tmp/demo' && claude --resume s1"
	if runtime.GOOS == "windows" {
		want = "Set-Location -LiteralPath '/tmp/demo' -ErrorAction Stop; claude --resume 's1'"
	}
	if got := driver.Clipboard(); got != want {
		t.Fatalf("clipboard after copy resume = %q, want %q", got, want)
	}
	rootWaitFor(t, driver, "已复制恢复命令", 2*time.Second)
}

func TestHistoryMultiAgentFilterAndTags(t *testing.T) {
	p := fixturePaths(t)
	// Add a Codex session next to the Claude fixture.
	const codexID = "11111111-2222-3333-4444-555555555555"
	day := filepath.Join(p.codexRoot, "2026", "12", "21")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	codexLines := []string{
		`{"timestamp":"2026-12-21T08:00:00.000Z","type":"session_meta","payload":{"session_id":"` + codexID + `","id":"` + codexID + `","cwd":"/tmp/demo"}}`,
		`{"timestamp":"2026-12-21T08:00:01.000Z","type":"turn_context","payload":{"cwd":"/tmp/demo","model":"gpt-6-codex"}}`,
		`{"timestamp":"2026-12-21T08:00:03.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"请检查 codex 工具"}]}}`,
		`{"timestamp":"2026-12-21T08:00:04.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Codex 已处理"}]}}`,
		`{"timestamp":"2026-12-21T08:00:08.000Z","type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","call_id":"call_2","input":"*** Begin Patch\n*** Update File: /tmp/demo/a.go\n@@\n-old\n+new\n*** End Patch\n"}}`,
		`{"timestamp":"2026-12-21T08:00:09.000Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_2","output":[{"type":"input_text","text":"Success."}]}}`,
	}
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-12-21T08-00-00-"+codexID+".jsonl"), []byte(strings.Join(codexLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := `{"id":"` + codexID + `","thread_name":"Codex 会话标题"}` + "\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(p.codexRoot), "session_index.jsonl"), []byte(idx), 0o644); err != nil {
		t.Fatal(err)
	}

	m, driver := openAppForTest(t, p)
	m.setTab(tabHistory)
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "修复登录 bug", 5*time.Second)
	rootWaitFor(t, driver, "Codex 会话标题", 5*time.Second)
	rootWaitHit(t, driver, "按AI工具过滤", 2*time.Second)
	rootWaitFor(t, driver, "Codex", 2*time.Second)

	// Filter to Codex only through the tool filter select.
	rootClick(t, driver, "按AI工具过滤")
	rootClick(t, driver, "Codex (1)")
	rootWaitFor(t, driver, "Codex 会话标题", 2*time.Second)
	rootWaitGone(t, driver, "修复登录 bug", 2*time.Second)

	// Open the Codex session and check its content and type filters.
	rootClickTextLeft(t, driver, "Codex 会话标题")
	rootWaitFor(t, driver, "Codex 已处理", 5*time.Second)
	rootWaitFor(t, driver, "apply_patch", 2*time.Second)
	rootWaitFor(t, driver, "Codex · ", 2*time.Second)
	rootClick(t, driver, "显示 工具")
	rootWaitGone(t, driver, "apply_patch", 2*time.Second)
	rootClick(t, driver, "显示 工具")
	rootWaitFor(t, driver, "apply_patch", 2*time.Second)

	// Back to all tools: the Claude session returns.
	rootClick(t, driver, "按AI工具过滤")
	rootClick(t, driver, "全部工具")
	rootWaitFor(t, driver, "修复登录 bug", 2*time.Second)
	rootWaitFor(t, driver, "Codex 会话标题", 2*time.Second)
}

func topTabHit(t *testing.T, driver *app.Driver, label string) gfx.Hit {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.Role == gfx.RoleTab && hit.Label == label && hit.Bounds.Y < 70 {
			return hit
		}
	}
	t.Fatalf("top tab %q not found; hits: %s", label, rootLabels(driver))
	return gfx.Hit{}
}

func assertOrderEqual(t *testing.T, what string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", what, got, want)
		}
	}
}

func assertTopTabVisualOrder(t *testing.T, driver *app.Driver, labels []string) {
	t.Helper()
	var prev gfx.Hit
	for i, label := range labels {
		hit := topTabHit(t, driver, label)
		if hit.Bounds.Width <= 0 || hit.Bounds.Height <= 0 {
			t.Fatalf("top tab %q has empty bounds: %+v", label, hit.Bounds)
		}
		if i > 0 {
			if hit.Bounds.Y != prev.Bounds.Y {
				t.Fatalf("top tabs %q and %q are not on one row: y=%g vs y=%g", labels[i-1], label, prev.Bounds.Y, hit.Bounds.Y)
			}
			if hit.Bounds.X < prev.Bounds.X+prev.Bounds.Width {
				t.Fatalf("top tabs %q and %q overlap or are out of order: %q=%+v, %q=%+v; order = %v",
					labels[i-1], label, labels[i-1], prev.Bounds, label, hit.Bounds, labels)
			}
		}
		prev = hit
	}
}

func dragTopTab(t *testing.T, driver *app.Driver, fromLabel, toLabel string) {
	t.Helper()
	from := topTabHit(t, driver, fromLabel)
	to := topTabHit(t, driver, toLabel)
	sx, sy := from.Bounds.X+from.Bounds.Width/2, from.Bounds.Y+from.Bounds.Height/2
	tx, ty := to.Bounds.X+to.Bounds.Width/2, to.Bounds.Y+to.Bounds.Height/2
	if err := driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("press %q: %v", fromLabel, err)
	}
	if err := driver.Move(tx, ty); err != nil {
		t.Fatalf("drag %q toward %q: %v", fromLabel, toLabel, err)
	}
	if err := driver.Release(tx, ty, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("drop %q on %q: %v", fromLabel, toLabel, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestTopTabsDefaultOrderAndLegacySettings(t *testing.T) {
	p := fixturePaths(t)
	// An old settings.json has only lastTab; the default order must be kept.
	if err := os.WriteFile(p.settingsPath, []byte(`{"lastTab":"pdma"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, driver := openAppForTest(t, p)
	if m.tab != tabPDMA {
		t.Fatalf("legacy lastTab opened %q, want %q", m.tab, tabPDMA)
	}
	assertOrderEqual(t, "default order", m.tabOrder, []string{tabIgnite, tabAPI, tabPDMA, tabHistory, tabToolbox})
	assertTopTabVisualOrder(t, driver, []string{"Ignite", "VivaAPI", "Pdma", "AI 历史", "工具箱"})
	rootWaitFor(t, driver, "从左侧文件列表选择文件", 2*time.Second)

	// Unknown, duplicate, and partial saved orders are repaired safely.
	if err := os.WriteFile(p.settingsPath,
		[]byte(`{"lastTab":"ghost","tabOrder":["toolbox","ghost","toolbox","ignite"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m2 := newModelWith(p, store.NewMemorySecrets())
	if m2.tab != tabAPI {
		t.Fatalf("invalid lastTab = %q, want %q", m2.tab, tabAPI)
	}
	assertOrderEqual(t, "repaired order", m2.tabOrder, []string{tabToolbox, tabIgnite, tabAPI, tabPDMA, tabHistory})
}

func TestTopTabsDragReorderPersistsAndKeepsShortcuts(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	if m.tab != tabAPI {
		t.Fatalf("default tab = %q, want %q", m.tab, tabAPI)
	}
	rootWaitFor(t, driver, "发送", 2*time.Second)

	// Drag the last tab onto the first one. The active tab stays VivaAPI.
	dragTopTab(t, driver, "工具箱", "Ignite")
	want := []string{tabToolbox, tabIgnite, tabAPI, tabPDMA, tabHistory}
	assertOrderEqual(t, "order after drag", m.tabOrder, want)
	if m.tab != tabAPI {
		t.Fatalf("drag changed active tab to %q, want %q", m.tab, tabAPI)
	}
	assertTopTabVisualOrder(t, driver, []string{"工具箱", "Ignite", "VivaAPI", "Pdma", "AI 历史"})
	saved := loadSettings(p.settingsPath)
	assertOrderEqual(t, "saved tabOrder", saved.TabOrder, want)
	if saved.LastTab != tabAPI {
		t.Fatalf("saved lastTab = %q, want %q", saved.LastTab, tabAPI)
	}

	// Clicking a reordered tab still switches to that app.
	rootClick(t, driver, "Ignite")
	if m.tab != tabIgnite {
		t.Fatalf("tab after click = %q, want %q", m.tab, tabIgnite)
	}
	rootWaitFor(t, driver, "+ npm", 2*time.Second)

	// Restart: reload from disk and check the order reaches the painted tabs.
	driver.Close()
	m2 := newModelWith(p, store.NewMemorySecrets())
	assertOrderEqual(t, "reloaded order", m2.tabOrder, want)
	page := ui.NewPage(ui.PageConfig{View: m2.page, Theme: m2.api.Theme()})
	driver2, err := app.NewDriver(desktop.Configure(page, m2.config()), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		m2.hist.SavePrefs()
		driver2.Close()
	})
	if err := driver2.Pump(); err != nil {
		t.Fatal(err)
	}
	assertTopTabVisualOrder(t, driver2, []string{"工具箱", "Ignite", "VivaAPI", "Pdma", "AI 历史"})

	// Cmd/Ctrl+1..5 keep their original tab identities after reordering.
	shortcuts := []struct {
		key  rune
		want string
	}{
		{'1', tabIgnite},
		{'2', tabAPI},
		{'3', tabPDMA},
		{'4', tabHistory},
		{'5', tabToolbox},
	}
	for _, tc := range shortcuts {
		if _, err := driver2.ShortcutChord(ui.Primary, tc.key); err != nil {
			t.Fatalf("shortcut %c: %v", tc.key, err)
		}
		if err := driver2.Pump(); err != nil {
			t.Fatal(err)
		}
		if m2.tab != tc.want {
			t.Fatalf("shortcut %c selected %q, want %q", tc.key, m2.tab, tc.want)
		}
	}

	// Arrow-key roving follows the visual order after reordering.
	rootClick(t, driver2, "Pdma")
	if m2.tab != tabPDMA {
		t.Fatalf("tab after click = %q, want %q", m2.tab, tabPDMA)
	}
	if err := driver2.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver2.Pump(); err != nil {
		t.Fatal(err)
	}
	if m2.tab != tabHistory {
		t.Fatalf("Right from Pdma selected %q, want %q", m2.tab, tabHistory)
	}
	if err := driver2.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver2.Pump(); err != nil {
		t.Fatal(err)
	}
	if m2.tab != tabPDMA {
		t.Fatalf("Left from AI 历史 selected %q, want %q", m2.tab, tabPDMA)
	}
}
