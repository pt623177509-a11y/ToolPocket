package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/elk"
	"toolpocket/internal/skin"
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
		elkConfig:    filepath.Join(data, "elk.json"),
		elkCache:     filepath.Join(data, "elk-cache.json"),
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
	path := filepath.Join(t.TempDir(), "demo.pdma.json")
	if err := os.WriteFile(path, []byte(pdmaFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := json.Marshal(map[string]any{"files": []string{path}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.dataRoot, "pdma-files.json"), files, 0o600); err != nil {
		t.Fatal(err)
	}
	m, driver := openAppForTest(t, p)
	rootClick(t, driver, "Pdma")
	if m.tab != tabPDMA {
		t.Fatalf("tab = %q, want pdma", m.tab)
	}
	rootWaitFor(t, driver, "从左侧文件列表选择文件", 2*time.Second)

	rootClick(t, driver, "打开文件 demo")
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

	// Global search matches user/assistant message text and title.
	rootTypeInto(t, driver, "搜索全部会话", "修好了")
	rootWaitFor(t, driver, "共", 5*time.Second)
	rootWaitFor(t, driver, "已经修好了", 2*time.Second)
	// Whitespace-separated words are matched as fuzzy AND terms.
	rootTypeInto(t, driver, "搜索全部会话", "修复 登录")
	rootWaitFor(t, driver, "请帮我修复登录 bug", 5*time.Second)
	// Keep typing to filter: no match message.
	rootTypeInto(t, driver, "搜索全部会话", "不存在的关键字xyz")
	rootWaitFor(t, driver, "没有匹配的内容", 5*time.Second)

	// Clear the search and open the session through the model-safe path.
	rootClick(t, driver, "清除搜索")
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

func TestSkinIsSharedAndPersisted(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	if m.api.Skin() != skin.Classic {
		t.Fatalf("initial skin = %q, want classic", m.api.Skin())
	}
	defer m.tray.SetSkin(skin.Classic)
	m.tray.SetSkin(skin.GitHub)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.api.Skin() != skin.GitHub || m.tray.Skin() != skin.GitHub {
		t.Fatalf("skin not shared: api=%q tray=%q", m.api.Skin(), m.tray.Skin())
	}
	gotBg := m.api.Theme().Background
	if gotBg != skin.Theme(skin.GitHub, false).Background && gotBg != skin.Theme(skin.GitHub, true).Background {
		t.Fatalf("GitHub theme not applied: %+v", gotBg)
	}
	// The choice lives in the shared settings file, not the VivaAPI workspace.
	if got := loadSettings(p.settingsPath).Skin; got != skin.GitHub {
		t.Fatalf("saved skin = %q, want github", got)
	}
	// The shape tokens reach pages that read the global helpers.
	if skin.IslandRadius() != skin.Get(skin.GitHub).Shape.IslandRadius {
		t.Fatalf("island radius not activated: %g", skin.IslandRadius())
	}
	m.api.OnClosed()
	m2 := newModelWith(p, store.NewMemorySecrets())
	if m2.api.Skin() != skin.GitHub {
		t.Fatalf("reloaded skin = %q, want github", m2.api.Skin())
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	m2.tray.SetSkin(skin.Classic)
	m2.api.OnClosed()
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

	// Search for an assistant message, then click the result.
	m.hist.SearchSync("修好了")
	m.api.Invalidator().Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootWaitFor(t, driver, "共 1 条结果", 2*time.Second)
	rootClickPrefixFirst(t, driver, "结果 ")
	rootWaitFor(t, driver, "请帮我修复登录 bug", 5*time.Second)
	rootWaitFor(t, driver, "已经修好了", 3*time.Second)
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
	assertOrderEqual(t, "default order", m.tabOrder, []string{tabIgnite, tabAPI, tabPDMA, tabHistory, tabELK, tabToolbox})
	assertTopTabVisualOrder(t, driver, []string{"Ignite", "VivaAPI", "Pdma", "AI 历史", "Elk", "工具箱"})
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
	assertOrderEqual(t, "repaired order", m2.tabOrder, []string{tabToolbox, tabIgnite, tabAPI, tabPDMA, tabHistory, tabELK})

	// A saved layout from before ELK existed keeps its order, and ELK lands to
	// the right of AI 历史 rather than at the far right after 工具箱.
	legacy := []string{tabIgnite, tabAPI, tabPDMA, tabHistory, tabToolbox}
	assertOrderEqual(t, "legacy order gains ELK after history", normalizeTabOrder(legacy),
		[]string{tabIgnite, tabAPI, tabPDMA, tabHistory, tabELK, tabToolbox})
	if err := os.WriteFile(p.settingsPath,
		[]byte(`{"lastTab":"pdma","tabOrder":["pdma","ignite","vivaapi","history","toolbox"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m3 := newModelWith(p, store.NewMemorySecrets())
	assertOrderEqual(t, "custom order gains ELK after history", m3.tabOrder,
		[]string{tabPDMA, tabIgnite, tabAPI, tabHistory, tabELK, tabToolbox})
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
	want := []string{tabToolbox, tabIgnite, tabAPI, tabPDMA, tabHistory, tabELK}
	assertOrderEqual(t, "order after drag", m.tabOrder, want)
	if m.tab != tabAPI {
		t.Fatalf("drag changed active tab to %q, want %q", m.tab, tabAPI)
	}
	assertTopTabVisualOrder(t, driver, []string{"工具箱", "Ignite", "VivaAPI", "Pdma", "AI 历史", "Elk"})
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
	assertTopTabVisualOrder(t, driver2, []string{"工具箱", "Ignite", "VivaAPI", "Pdma", "AI 历史", "Elk"})

	// Dragging a tab past the last tab moves it to the end (the old drop logic
	// could never place a tab after the last one).
	igniteHit := topTabHit(t, driver2, "Ignite")
	lastHit := topTabHit(t, driver2, "Elk")
	sx, sy := igniteHit.Bounds.X+igniteHit.Bounds.Width/2, igniteHit.Bounds.Y+igniteHit.Bounds.Height/2
	tx, ty := lastHit.Bounds.X+lastHit.Bounds.Width+2, lastHit.Bounds.Y+lastHit.Bounds.Height/2
	if err := driver2.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("press Ignite: %v", err)
	}
	if err := driver2.Move(tx, ty); err != nil {
		t.Fatalf("drag Ignite past end: %v", err)
	}
	if err := driver2.Release(tx, ty, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("release Ignite at end: %v", err)
	}
	if err := driver2.Pump(); err != nil {
		t.Fatal(err)
	}
	wantEnd := []string{tabToolbox, tabAPI, tabPDMA, tabHistory, tabELK, tabIgnite}
	assertOrderEqual(t, "order after drag to end", m2.tabOrder, wantEnd)
	assertTopTabVisualOrder(t, driver2, []string{"工具箱", "VivaAPI", "Pdma", "AI 历史", "Elk", "Ignite"})

	// Cmd/Ctrl+1..6 follow the current tab order after reordering.
	shortcuts := []struct {
		key  rune
		want string
	}{
		{'1', tabToolbox},
		{'2', tabAPI},
		{'3', tabPDMA},
		{'4', tabHistory},
		{'5', tabELK},
		{'6', tabIgnite},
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

func TestSettingsGearDialogTrayOptions(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)

	// Defaults: tray icon shown, close hides to tray, tray opens the toolbox.
	if !m.tray.Settings().TrayIconEnabled() {
		t.Fatal("tray icon should be enabled by default")
	}
	if !m.tray.Settings().CloseHidesToTray() {
		t.Fatal("close should hide to tray by default")
	}
	if got := m.tray.Settings().TrayTool; got != "" {
		t.Fatalf("default tray tool = %q, want empty (toolbox)", got)
	}
	if !m.tray.Settings().TrayOpensMain() {
		t.Fatal("tray click should open the main window by default")
	}

	// The old theme dropdown is now a gear button that opens the settings modal.
	rootClick(t, driver, "设置")
	rootWaitFor(t, driver, "点击托盘图标时", 2*time.Second)
	rootWaitFor(t, driver, "快速窗口显示的工具", 2*time.Second)
	rootWaitFor(t, driver, "关闭主窗口时", 2*time.Second)
	rootWaitFor(t, driver, "显示托盘图标", 2*time.Second)
	rootWaitFor(t, driver, "主题", 2*time.Second)
	rootClick(t, driver, "快捷键")
	rootWaitHit(t, driver, "启用关闭窗口快捷键", 2*time.Second)
	if m.tray.Settings().CloseShortcutEnabled {
		t.Fatal("关闭窗口快捷键默认应关闭")
	}
	rootClick(t, driver, "启用关闭窗口快捷键")
	rootWaitHit(t, driver, "关闭窗口快捷键", 2*time.Second)
	if !loadSettings(p.settingsPath).CloseShortcutEnabled {
		t.Fatal("未保存关闭窗口快捷键开关")
	}
	rootClick(t, driver, "启用关闭窗口快捷键")
	rootClick(t, driver, "工具箱")
	if m.toolbox.AutoCopyAfterConvert() {
		t.Fatal("toolbox auto-copy should be off by default")
	}
	rootWaitFor(t, driver, "通用信息转换后自动复制结果", 2*time.Second)
	rootClick(t, driver, "通用信息转换后自动复制结果")
	if !m.toolbox.AutoCopyAfterConvert() {
		t.Fatal("toolbox auto-copy switch did not turn on")
	}
	raw, err := os.ReadFile(p.toolboxPrefs)
	if err != nil || !strings.Contains(string(raw), `"autoCopyAfterConvert": true`) {
		t.Fatalf("toolbox auto-copy not saved: %v %s", err, raw)
	}

	// Switch the tray click to the quick window.
	rootClick(t, driver, "基本")
	rootClick(t, driver, "点击托盘图标时")
	rootClick(t, driver, "打开快速窗口")
	if m.tray.Settings().TrayOpensMain() {
		t.Fatal("tray click should open the quick window after choosing 打开快速窗口")
	}
	if loadSettings(p.settingsPath).TrayOpensMain() {
		t.Fatal("saved tray click action did not persist")
	}

	// Change the tool the quick window shows.
	rootClick(t, driver, "快速窗口显示的工具")
	rootClick(t, driver, "Pdma")
	if got := m.tray.Settings().TrayTool; got != tabPDMA {
		t.Fatalf("tray tool = %q, want %q", got, tabPDMA)
	}
	saved := loadSettings(p.settingsPath)
	if saved.TrayTool != tabPDMA {
		t.Fatalf("saved tray tool = %q, want %q", saved.TrayTool, tabPDMA)
	}

	// Change the close behaviour.
	rootClick(t, driver, "关闭主窗口时")
	rootClick(t, driver, "直接退出")
	if m.tray.Settings().CloseHidesToTray() {
		t.Fatal("close should quit after choosing 直接退出")
	}
	if loadSettings(p.settingsPath).CloseHidesToTray() {
		t.Fatal("saved close behaviour did not persist")
	}

	// Hide the tray icon.
	rootClick(t, driver, "显示托盘图标")
	if m.tray.Settings().TrayIconEnabled() {
		t.Fatal("tray icon should be disabled after toggling the switch")
	}
	if loadSettings(p.settingsPath).TrayIconEnabled() {
		t.Fatal("saved tray icon flag did not persist")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootClick(t, driver, "关闭")
	rootWaitGone(t, driver, "快速窗口显示的工具", 2*time.Second)
}

func TestTabShortcutBadgesShowWhileModifierHeldWithoutShift(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	labels := []string{"Ignite", "VivaAPI", "Pdma", "AI 历史", "Elk", "工具箱"}
	before := make([]gfx.Rect, len(labels))
	for i, label := range labels {
		before[i] = topTabHit(t, driver, label).Bounds
	}
	badgeTexts := func() map[string]gfx.Text {
		found := map[string]gfx.Text{}
		for _, text := range driver.Snapshot().Texts {
			if text.Bounds.Y < 62 && text.Style.Size < 10 && text.Value >= "1" && text.Value <= "6" && len(text.Value) == 1 {
				found[text.Value] = text
			}
		}
		return found
	}
	if got := badgeTexts(); len(got) != 0 {
		t.Fatalf("badges visible before modifier held: %v", got)
	}

	m.setModHeld(true)
	if err := driver.Advance(220 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	got := badgeTexts()
	if len(got) != 6 {
		t.Fatalf("badge digits = %d, want 6: %v", len(got), got)
	}
	drawn := map[string]bool{}
	for _, label := range driver.Snapshot().Labels {
		if label.Bounds.Y < 62 && label.FontSize < 10 && label.Value >= "1" && label.Value <= "6" && len(label.Value) == 1 {
			drawn[label.Value] = true
		}
	}
	if len(drawn) != 6 {
		t.Fatalf("badge digits actually drawn = %d, want 6: %v", len(drawn), drawn)
	}
	// The badge overlays the tab without changing its size or the tab's font.
	for i, label := range labels {
		after := topTabHit(t, driver, label).Bounds
		if after != before[i] {
			t.Fatalf("tab %q bounds changed %v -> %v when the badge appeared", label, before[i], after)
		}
	}
	for _, tabText := range driver.Snapshot().Texts {
		for _, label := range labels {
			if tabText.Value == label && tabText.Bounds.Y < 62 && tabText.Style.Size != 12 {
				t.Fatalf("tab label %q size changed to %.1f", label, tabText.Style.Size)
			}
		}
	}
	// Each digit sits inside the top-right of its tab.
	for i, label := range labels {
		digit := got[strconv.Itoa(i+1)]
		tab := before[i]
		if digit.Bounds.X < tab.X+tab.Width/2 || digit.Bounds.Y > tab.Y+tab.Height/2 {
			t.Fatalf("badge %d %v is not in the top-right of tab %q %v", i+1, digit.Bounds, label, tab)
		}
		cx := digit.Bounds.X + digit.Bounds.Width/2
		if cx < tab.X || cx > tab.X+tab.Width || digit.Bounds.Y < 8 {
			t.Fatalf("badge %d %v is not on the top-right of tab %q %v", i+1, digit.Bounds, label, tab)
		}
	}

	m.setModHeld(false)
	if err := driver.Advance(220 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if got := badgeTexts(); len(got) != 0 {
		t.Fatalf("badges still visible after modifier released: %v", got)
	}
}

func TestCustomTitlebarKeepsTabsAndWindowControlsOnOneRow(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	cfg := m.config()
	if cfg.WindowMode != app.WindowCustomTitlebar || cfg.TitlebarHeight < 40 {
		t.Fatalf("ToolPocket should use a custom titlebar, mode=%v height=%v", cfg.WindowMode, cfg.TitlebarHeight)
	}
	tab := topTabHit(t, driver, "Ignite")
	var settings gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "设置" {
			settings = hit.Bounds
			break
		}
	}
	if settings.Width == 0 {
		t.Fatal("settings button not found in titlebar")
	}
	tabY := tab.Bounds.Y + tab.Bounds.Height/2
	settingsY := settings.Y + settings.Height/2
	if diff := tabY - settingsY; diff < -2 || diff > 2 {
		t.Fatalf("tabs and titlebar controls are not on one row: tab center=%v settings center=%v", tabY, settingsY)
	}
	if tab.Bounds.Y+tab.Bounds.Height > cfg.TitlebarHeight+2 {
		t.Fatalf("tabs fall below the titlebar row: tab=%+v height=%v", tab.Bounds, cfg.TitlebarHeight)
	}
}

func TestELKTabLoadsDiscoverAndSearchesMessageField(t *testing.T) {
	var mu sync.Mutex
	var searches []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "reader" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"statusCode":401,"error":"Unauthorized","message":"unable to authenticate"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/status":
			_, _ = io.WriteString(w, `{"version":{"number":"8.16.6"}}`)
		case r.URL.Path == "/api/data_views":
			_, _ = io.WriteString(w, `{"data_view":[{"id":"v-log","title":"*log","name":"*log"},{"id":"v-order","title":"epur-fat_order-api","name":""}]}`)
		case r.URL.Path == "/api/data_views/data_view/v-log":
			_, _ = io.WriteString(w, `{"data_view":{"id":"v-log","title":"*log","timeFieldName":"@timestamp","fields":{
				"@timestamp":{"name":"@timestamp","type":"date","esTypes":["date"]},
				"message":{"name":"message","type":"string","esTypes":["text"]},
				"level":{"name":"level","type":"string","esTypes":["keyword"]}}}}`)
		case r.URL.Path == "/internal/search/es":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			searches = append(searches, body)
			mu.Unlock()
			if body["params"].(map[string]any)["body"].(map[string]any)["search_after"] != nil {
				_, _ = io.WriteString(w, `{"rawResponse":{"took":3,"hits":{"hits":[]}}}`)
				return
			}
			_, _ = io.WriteString(w, `{"rawResponse":{"took":9,"hits":{"total":{"value":1,"relation":"eq"},"hits":[
				{"_index":"*log-2026.12.28","_id":"doc-1","sort":[1798506004682,"*log-2026.12.28",42],"_source":{"@timestamp":"2026-12-29T01:00:04.682Z","message":"订单创建失败 ERROR","level":"ERROR","traceId":"trace-9"}}]}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := fixturePaths(t)
	cfg := `{"passwordKey":"0123456789abcdef","url":"` + srv.URL + `","username":"reader","password":"secret","defaultField":"message","defaultDataView":"*log","defaultFilters":[{"field":"level","op":"=","value":"ERROR"}]}`
	if err := os.WriteFile(p.elkConfig, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	m, driver := openAppForTest(t, p)
	rootClick(t, driver, "Elk")
	rootWaitFor(t, driver, "Kibana 8.16.6", 3*time.Second)
	// The default data view, configured filter and result are on screen.
	// Groups start collapsed, and all views here are unmatched → 未定义.
	rootWaitFor(t, driver, "未定义", 3*time.Second)
	if !m.elk.GroupCollapsed("") {
		t.Fatal("sidebar groups should start collapsed")
	}
	rootWaitFor(t, driver, "level 等于 ERROR", 3*time.Second)
	rootWaitFor(t, driver, "订单创建失败 ERROR", 3*time.Second)
	// The result table's message cell is selectable text.
	if text := m.elk.SelectRowTextAll(0); !strings.Contains(text, "订单创建失败 ERROR") {
		t.Fatalf("selectable message cell = %q", text)
	}
	if m.elk.CurrentField() != "message" {
		t.Fatalf("default query field = %q, want message", m.elk.CurrentField())
	}
	waitSearch := func() map[string]any {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			if len(searches) > 0 {
				last := searches[0]["params"].(map[string]any)["body"].(map[string]any)
				searches = searches[1:]
				mu.Unlock()
				return last
			}
			mu.Unlock()
			if time.Now().After(deadline) {
				t.Fatal("等待 ELK 查询超时")
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
	searchBool := func(body map[string]any) map[string]any {
		return body["query"].(map[string]any)["bool"].(map[string]any)
	}
	boolq := searchBool(waitSearch())
	filters := boolq["filter"].([]any)
	foundLevel := false
	for _, f := range filters {
		if term, ok := f.(map[string]any)["term"].(map[string]any); ok && term["level"] == "ERROR" {
			foundLevel = true
		}
	}
	if !foundLevel {
		t.Fatalf("configured default filter level=ERROR not sent: %v", filters)
	}
	if len(filters) < 2 {
		t.Fatalf("default time range filter missing: %v", filters)
	}
	rng := filters[0].(map[string]any)["range"].(map[string]any)["@timestamp"].(map[string]any)
	if rng["gte"] != "now-15m" {
		t.Fatalf("default time range = %v, want now-15m", rng["gte"])
	}
	if _, has := boolq["must"]; has {
		t.Fatalf("empty search box must not send a query: %v", boolq)
	}

	rootClick(t, driver, "时间范围")
	rootClick(t, driver, "当日")
	filters = searchBool(waitSearch())["filter"].([]any)
	rng = filters[0].(map[string]any)["range"].(map[string]any)["@timestamp"].(map[string]any)
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if rng["gte"] != midnight.Format(time.RFC3339) || rng["lte"] != "now" {
		t.Fatalf("当日查询范围错误：%v", rng)
	}

	rootClick(t, driver, "level 等于 ERROR")
	if filters := searchBool(waitSearch())["filter"].([]any); len(filters) != 1 {
		t.Fatalf("取消勾选后应只剩时间过滤：%v", filters)
	}
	rootClick(t, driver, "保存为默认")
	saved, err := elk.LoadConfig(p.elkConfig)
	if err != nil {
		t.Fatal(err)
	}
	if saved.DefaultTimeRange != "today" || len(saved.DefaultFilters) != 1 || !saved.DefaultFilters[0].Disabled {
		t.Fatalf("默认时间或过滤开关未保存：%s %+v", saved.DefaultTimeRange, saved.DefaultFilters)
	}
	rootClick(t, driver, "level 等于 ERROR")
	if filters := searchBool(waitSearch())["filter"].([]any); len(filters) != 2 {
		t.Fatalf("重新勾选后应恢复字段过滤：%v", filters)
	}

	// 输入关键字后仍按默认字段 message 搜索。
	rootTypeInto(t, driver, "搜索内容", "订单")
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	must := searchBool(waitSearch())["must"].([]any)
	qs := must[0].(map[string]any)["query_string"].(map[string]any)
	if qs["query"] != "订单" || qs["default_field"] != "message" {
		t.Fatalf("默认关键字查询不正确：%v", qs)
	}
	rootWaitFor(t, driver, "字段 message", 2*time.Second)

	// Opening a hit shows its fields; closing hides the detail pane.
	// Right-click the first result row to open its detail pane.
	rowBounds, ok := rootFindHit(driver, func(l string) bool { return l == "日志 doc-1" })
	if !ok {
		t.Fatalf("result row not found; have: %s", rootLabels(driver))
	}
	if err := driver.ClickButton(rowBounds.X+rowBounds.Width/2, rowBounds.Y+rowBounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatalf("right-click result row: %v", err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootClick(t, driver, "查看日志详情")
	rootWaitFor(t, driver, "日志详情", 2*time.Second)
	// The detail pane is selectable text: select all and read it back.
	selected := m.elk.SelectDetailAll()
	for _, want := range []string{"订单创建失败 ERROR", "traceId: trace-9", "*log-2026.12.28"} {
		if !strings.Contains(selected, want) {
			t.Fatalf("detail text %q missing %q", selected, want)
		}
	}
	rootClick(t, driver, "关闭详情")
	rootWaitGone(t, driver, "日志详情", 2*time.Second)

	// 查看周围文档不使用已提交或尚未提交的关键字。
	rootTypeInto(t, driver, "搜索内容", "未提交的修改")

	// Around documents: default 5 before and 5 after, count can be changed.
	if err := driver.ClickButton(rowBounds.X+rowBounds.Width/2, rowBounds.Y+rowBounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatalf("right-click result row for around: %v", err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rootClick(t, driver, "查看周围文档")
	rootWaitHit(t, driver, "前后条数", 2*time.Second)
	rootWaitFor(t, driver, "取消周围文档", 2*time.Second)
	if m.elk.AroundCount() != 5 {
		t.Fatalf("default around count = %d, want 5", m.elk.AroundCount())
	}
	checkAroundSearches := func(size int) {
		t.Helper()
		for _, order := range []string{"desc", "asc"} {
			body := waitSearch()
			q := searchBool(body)
			cursor, _ := body["search_after"].([]any)
			if len(q) != 1 || len(q["filter"].([]any)) != 0 || len(cursor) != 3 || cursor[2] != float64(42) || body["size"] != float64(size) {
				t.Fatalf("周围文档应围绕锚点且不应用任何搜索过滤：%v", body)
			}
			if got := body["sort"].([]any)[2].(map[string]any)["_doc"]; got != order {
				t.Fatalf("周围文档排序方向 = %v，预期 %s", got, order)
			}
		}
	}
	checkAroundSearches(5)
	rootWaitFor(t, driver, "周围文档不应用搜索过滤条件", 2*time.Second)
	rootWaitGone(t, driver, "level 等于 ERROR", 2*time.Second)
	rootTypeInto(t, driver, "前后条数", "3")
	rootClick(t, driver, "刷新周围")
	checkAroundSearches(3)
	if m.elk.AroundCount() != 3 || len(m.elk.AroundHits()) != 1 {
		t.Fatalf("周围文档条数错误：前后各 %d 条，结果 %d 条", m.elk.AroundCount(), len(m.elk.AroundHits()))
	}
	if !m.elk.AroundMode() {
		t.Fatal("results should be replaced by the around view without a dialog")
	}
	// Cancelling the around item restores the original list.
	rootClick(t, driver, "取消周围文档")
	if m.elk.AroundMode() {
		t.Fatal("around mode should end after cancelling")
	}
	if text := m.elk.SelectRowTextAll(0); !strings.Contains(text, "订单创建失败 ERROR") {
		t.Fatalf("restored list row = %q", text)
	}
	rootWaitGone(t, driver, "取消周围文档", 2*time.Second)
	rootWaitHit(t, driver, "level 等于 ERROR", 2*time.Second)
	rootClick(t, driver, "搜索")
	if filters := searchBool(waitSearch())["filter"].([]any); len(filters) != 2 {
		t.Fatalf("退出周围文档后应恢复时间与字段过滤：%v", filters)
	}
}

func TestELKTabWithoutConfigShowsSetup(t *testing.T) {
	p := fixturePaths(t)
	m, driver := openAppForTest(t, p)
	rootClick(t, driver, "Elk")
	rootWaitFor(t, driver, "尚未配置 ELK 连接", 2*time.Second)
	if m.elk.CurrentField() != "message" {
		t.Fatalf("default field = %q, want message", m.elk.CurrentField())
	}
	rootClick(t, driver, "ELK 设置")
	rootWaitFor(t, driver, "默认搜索字段", 2*time.Second)
}

func TestELKConnectionsNotesGroupsAndFilterBuilder(t *testing.T) {
	newServer := func(version, message string, hits *int) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.Path == "/api/status":
				_, _ = io.WriteString(w, `{"version":{"number":"`+version+`"}}`)
			case r.URL.Path == "/api/data_views":
				_, _ = io.WriteString(w, `{"data_view":[{"id":"v-log","title":"*log","name":"*log"},{"id":"v-order","title":"epur-fat_order-api","name":""},{"id":"v-pur","title":"epur-fat_crcc-purchase-registry-manage","name":""}]}`)
			case strings.HasPrefix(r.URL.Path, "/api/data_views/data_view/"):
				_, _ = io.WriteString(w, `{"data_view":{"id":"v-log","title":"*log","timeFieldName":"@timestamp","fields":{
					"@timestamp":{"name":"@timestamp","type":"date","esTypes":["date"]},
					"message":{"name":"message","type":"string","esTypes":["text"]}}}}`)
			case r.URL.Path == "/internal/search/es":
				*hits++
				_, _ = io.WriteString(w, `{"rawResponse":{"took":5,"hits":{"total":{"value":1,"relation":"eq"},"hits":[
					{"_index":"*log-2026.12.28","_id":"doc-1","_source":{"@timestamp":"2026-12-29T01:00:04.682Z","message":"`+message+`"}}]}}}`)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	hits1, hits2 := 0, 0
	srv1 := newServer("8.16.6", "FAT 日志", &hits1)
	srv2 := newServer("8.15.0", "UAT 日志", &hits2)

	// A tiny epur repo: the grandchild folder epur-supplier-registry declares
	// spring.application.name crcc-purchase-registry-manage.
	repo := t.TempDir()
	boot := filepath.Join(repo, "EPUR-GYS", "epur-supplier-registry", "svc", "src", "main", "resources", "bootstrap.yml")
	if err := os.MkdirAll(filepath.Dir(boot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boot, []byte("spring:\n  application:\n    name: crcc-purchase-registry-manage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := fixturePaths(t)
	cfg := `{
		"passwordKey":"0123456789abcdef",
		"repoDir":"` + repo + `",
		"activeConnection":"fat",
		"connections":[
			{"name":"fat","url":"` + srv1.URL + `","username":"reader","password":"secret"},
			{"name":"uat","url":"` + srv2.URL + `","username":"reader","password":"secret"}
		],
		"defaultField":"message",
		"defaultDataView":"*log",
		"defaultTimeRange":"15m",
		"viewNotes":{"*log":"全部日志"},
		"viewGroups":{"*log":"公共"}
	}`
	if err := os.WriteFile(p.elkConfig, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	m, driver := openAppForTest(t, p)
	rootClick(t, driver, "Elk")
	rootWaitFor(t, driver, "Kibana 8.16.6", 3*time.Second)
	rootWaitFor(t, driver, "FAT 日志", 3*time.Second)

	// Groups start collapsed; their data views are hidden until expanded.
	rootWaitHit(t, driver, "分组 公共", 2*time.Second)
	rootWaitHit(t, driver, "分组 epur-supplier-registry", 3*time.Second)
	rootWaitHit(t, driver, "分组 未定义", 2*time.Second)
	if !m.elk.GroupCollapsed("公共") || !m.elk.GroupCollapsed("epur-supplier-registry") {
		t.Fatal("sidebar groups should start collapsed")
	}
	if _, ok := rootFindHit(driver, func(l string) bool { return l == "数据视图 *log" }); ok {
		t.Fatal("data view rows must stay hidden while their group is collapsed")
	}
	// Data views grouped automatically by spring.application.name: the
	// matching one under its project folder, unmatched ones under 未定义.
	if g := m.elk.GroupOf("epur-fat_crcc-purchase-registry-manage"); g != "epur-supplier-registry" {
		t.Fatalf("auto group = %q, want epur-supplier-registry", g)
	}
	if g := m.elk.GroupOf("epur-fat_order-api"); g != "" {
		t.Fatalf("unmatched group = %q, want empty (未定义)", g)
	}
	// Expand 公共: a data view with a note shows the note instead of the
	// index name.
	rootClick(t, driver, "分组 公共")
	rootWaitFor(t, driver, "全部日志", 2*time.Second)
	rootWaitHit(t, driver, "数据视图 *log", 2*time.Second)
	// Expand the automatic project group for its data view.
	rootClick(t, driver, "分组 epur-supplier-registry")
	rootWaitHit(t, driver, "数据视图 epur-fat_crcc-purchase-registry-manage", 2*time.Second)

	// Edit the note through the row's right-click menu (there is no edit
	// button): the editor shows the group currently in effect, and the
	// sidebar shows the new note right away.
	rightClick := func(label string) {
		t.Helper()
		hit, ok := rootFindHit(driver, func(l string) bool { return l == label })
		if !ok {
			t.Fatalf("no control labeled %q for right-click; have: %s", label, rootLabels(driver))
		}
		if err := driver.ClickButton(hit.X+hit.Width/2, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatalf("right-click %q: %v", label, err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	rightClick("数据视图 *log")
	rootClick(t, driver, "编辑备注与分组…")
	rootWaitFor(t, driver, "索引备注与分组", 2*time.Second)
	if m.elk.NoteGroupValue() != "公共" {
		t.Fatalf("editor shows group %q, want configured 公共", m.elk.NoteGroupValue())
	}
	rootTypeInto(t, driver, "备注名称", "公共日志")
	rootClick(t, driver, "保存")
	rootWaitGone(t, driver, "索引备注与分组", 2*time.Second)
	rootWaitFor(t, driver, "公共日志", 2*time.Second)
	saved, err := elk.LoadConfig(p.elkConfig)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ViewNote("*log") != "公共日志" || saved.ViewGroup("*log") != "公共" {
		t.Fatalf("saved note/group = %q %q", saved.ViewNote("*log"), saved.ViewGroup("*log"))
	}
	// Editing an automatically grouped view also shows its current group.
	rightClick("数据视图 epur-fat_crcc-purchase-registry-manage")
	rootClick(t, driver, "编辑备注与分组…")
	rootWaitFor(t, driver, "索引备注与分组", 2*time.Second)
	if m.elk.NoteGroupValue() != "epur-supplier-registry" {
		t.Fatalf("auto-grouped editor shows %q, want epur-supplier-registry", m.elk.NoteGroupValue())
	}
	rootClick(t, driver, "取消")
	rootWaitGone(t, driver, "索引备注与分组", 2*time.Second)

	// Rename a manual group from its right-click menu; the new name reaches
	// panel and elk.json.
	rightClick("分组 公共")
	rootClick(t, driver, "重命名分组…")
	rootWaitFor(t, driver, "重命名分组", 2*time.Second)
	rootTypeInto(t, driver, "分组名称", "核心分组")
	rootClick(t, driver, "保存")
	rootWaitHit(t, driver, "分组 核心分组", 2*time.Second)
	saved, err = elk.LoadConfig(p.elkConfig)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ViewGroup("*log") != "核心分组" {
		t.Fatalf("renamed manual group = %q, want 核心分组", saved.ViewGroup("*log"))
	}

	// Rename an automatic project group: it becomes an alias for the project
	// folder, so every view of that project follows.
	rightClick("分组 epur-supplier-registry")
	rootClick(t, driver, "重命名分组…")
	rootWaitFor(t, driver, "重命名分组", 2*time.Second)
	rootTypeInto(t, driver, "分组名称", "供应商管理")
	rootClick(t, driver, "保存")
	rootWaitHit(t, driver, "分组 供应商管理", 2*time.Second)
	saved, err = elk.LoadConfig(p.elkConfig)
	if err != nil {
		t.Fatal(err)
	}
	if saved.GroupAliases["epur-supplier-registry"] != "供应商管理" {
		t.Fatalf("group alias = %q, want 供应商管理", saved.GroupAliases["epur-supplier-registry"])
	}

	// Drag the 未定义 group header onto 供应商管理: it moves to the top and
	// the order is saved for the next start.
	srcHit, ok := rootFindHit(driver, func(l string) bool { return l == "分组 未定义" })
	if !ok {
		t.Fatalf("未定义 group header not found; have: %s", rootLabels(driver))
	}
	dstHit, ok := rootFindHit(driver, func(l string) bool { return l == "分组 供应商管理" })
	if !ok {
		t.Fatalf("供应商管理 group header not found; have: %s", rootLabels(driver))
	}
	sx, sy := srcHit.X+srcHit.Width/2, srcHit.Y+srcHit.Height/2
	dx, dy := dstHit.X+dstHit.Width/2, dstHit.Y+dstHit.Height/2
	if err := driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, pt := range [][2]float32{{sx, sy - 6}, {sx, sy - 18}, {(sx + dx) / 2, (sy + dy) / 2}, {dx, dy}} {
		if err := driver.Move(pt[0], pt[1]); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Release(dx, dy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	saved, err = elk.LoadConfig(p.elkConfig)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.GroupOrder) == 0 || saved.GroupOrder[0] != "" {
		t.Fatalf("groupOrder after drag = %v, want 未定义 first", saved.GroupOrder)
	}

	// Collapse and expand a group.
	rootClick(t, driver, "分组 核心分组")
	if !m.elk.GroupCollapsed("核心分组") {
		t.Fatal("group should collapse after a click on its header")
	}
	rootClick(t, driver, "分组 核心分组")
	if m.elk.GroupCollapsed("核心分组") {
		t.Fatal("group should expand after a second click")
	}

	// The filter builder is open from the start and stays open after adding;
	// its field picker filters as you type and a new filter defaults to 包含.
	rootWaitHit(t, driver, "过滤字段", 2*time.Second)
	rootTypeInto(t, driver, "过滤字段", "mess")
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.elk.DraftField() != "message" {
		t.Fatalf("fuzzy field picker chose %q, want message", m.elk.DraftField())
	}
	rootTypeInto(t, driver, "过滤值", "超时")
	rootClick(t, driver, "添加")
	rootWaitHit(t, driver, "message 包含 超时", 2*time.Second)
	rootWaitHit(t, driver, "添加", 2*time.Second)
	rootWaitHit(t, driver, "过滤字段", 2*time.Second)

	// Editing a chip loads it into the builder; saving replaces it in place
	// and returns the builder to adding.
	rootClick(t, driver, "编辑过滤 message 包含 超时")
	rootWaitHit(t, driver, "保存修改", 2*time.Second)
	rootTypeInto(t, driver, "过滤值", "异常")
	rootClick(t, driver, "保存修改")
	rootWaitHit(t, driver, "message 包含 异常", 2*time.Second)
	rootWaitHit(t, driver, "添加", 2*time.Second)
	if _, ok := rootFindHit(driver, func(l string) bool { return l == "message 包含 超时" }); ok {
		t.Fatal("修改前的过滤条件仍在列表中")
	}
	// Cancelling an edit leaves the filter as it was.
	rootClick(t, driver, "编辑过滤 message 包含 异常")
	rootWaitHit(t, driver, "保存修改", 2*time.Second)
	rootTypeInto(t, driver, "过滤值", "放弃")
	rootClick(t, driver, "取消")
	rootWaitHit(t, driver, "添加", 2*time.Second)
	rootWaitHit(t, driver, "message 包含 异常", 2*time.Second)

	// Switching the ELK connection from the header dropdown loads the other
	// server and remembers the choice.
	rootClick(t, driver, "ELK 连接")
	rootWaitHit(t, driver, "uat", 2*time.Second)
	rootClick(t, driver, "uat")
	rootWaitFor(t, driver, "Kibana 8.15.0", 4*time.Second)
	rootWaitFor(t, driver, "UAT 日志", 3*time.Second)
	saved, err = elk.LoadConfig(p.elkConfig)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ActiveConnection != "uat" {
		t.Fatalf("active connection = %q, want uat", saved.ActiveConnection)
	}
	if hits2 == 0 {
		t.Fatal("the uat connection was not searched")
	}

	// Choosing "管理连接…" in the same dropdown opens the settings instead of
	// switching; the dropdown keeps showing the connected one.
	rootClick(t, driver, "ELK 连接")
	rootClick(t, driver, "管理连接…")
	rootWaitHit(t, driver, "连接名称", 2*time.Second)
	if !m.elk.SettingsOpen() || m.elk.ActiveConnection() != "uat" {
		t.Fatalf("manage entry: showSettings=%v activeConn=%q, want true/uat", m.elk.SettingsOpen(), m.elk.ActiveConnection())
	}
	rootClick(t, driver, "取消")
	rootWaitGone(t, driver, "连接与默认查询保存在", 2*time.Second)
}
