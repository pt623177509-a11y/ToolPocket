package vivaapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"toolpocket/internal/store"
)

func slowServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
		_, _ = w.Write([]byte("late"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRequestSettingsTabOverridesAndPersists(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	clickLabel(t, driver, "请求设置")

	typeInto(t, driver, "请求超时", "1500")
	opts := item.Request.Options()
	if opts.TimeoutMs != 1500 {
		t.Fatalf("timeout = %d, want 1500", opts.TimeoutMs)
	}

	// Follow redirects: offer inherit/on/off; choose 关闭 (first Choice).
	clickLabelN(t, driver, "关闭", 0)
	if got := item.Request.Options().FollowRedirects; got != store.OptionOff {
		t.Fatalf("follow redirects = %q, want off", got)
	}
	// Verify TLS: second Choice 关闭.
	clickLabelN(t, driver, "关闭", 1)
	if got := item.Request.Options().VerifyTLS; got != store.OptionOff {
		t.Fatalf("verify TLS = %q, want off", got)
	}

	scrollUntilHitCount(t, driver, "请求代理", 1)
	typeInto(t, driver, "请求代理", "http://127.0.0.1:8888")
	scrollUntilHitCount(t, driver, "不代理的主机", 1)
	typeInto(t, driver, "不代理的主机", "localhost,.internal.test")
	scrollUntilHitCount(t, driver, "使用临时 Cookie 会话", 1)
	clickLabel(t, driver, "使用临时 Cookie 会话")

	opts = item.Request.Options()
	if opts.ProxyURL != "http://127.0.0.1:8888" || opts.NoProxy != "localhost,.internal.test" || !opts.CookieSession {
		t.Fatalf("options = %+v", opts)
	}

	m.flushSave()
	reloaded := newModel(m.path, store.NewMemorySecrets())
	rit := reloaded.ws.FindRequest(item.ID)
	if rit == nil || rit.Request.Settings == nil {
		t.Fatalf("settings not persisted: %+v", rit)
	}
	saved := rit.Request.Options()
	if saved.TimeoutMs != 1500 || saved.FollowRedirects != store.OptionOff ||
		saved.VerifyTLS != store.OptionOff || saved.ProxyURL != "http://127.0.0.1:8888" ||
		saved.NoProxy != "localhost,.internal.test" || !saved.CookieSession {
		t.Fatalf("saved options = %+v", saved)
	}
}

func TestRequestPreviewDialogShowsResolvedRequest(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	env := m.ws.ActiveEnvironment()
	env.Vars = append(env.Vars,
		store.Var{ID: "v_host", Key: "host", Value: "https://api.example.test", Enabled: true},
		store.Var{ID: "v_token", Key: "token", Value: "tok-123", Enabled: true},
	)
	item.Request.URL = "{{host}}/users/{{missingVar}}"
	item.Request.Auth = store.Auth{Type: store.AuthBearer, Token: "{{token}}"}
	item.Request.Headers = []store.KV{{ID: "h1", Key: "X-Custom", Value: "yes", Enabled: true}}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}

	clickLabel(t, driver, "发送选项")
	clickLabel(t, driver, "预览请求…")
	for _, want := range []string{
		"https://api.example.test/users/{{missingVar}}",
		"Authorization: Bearer tok-123",
		"X-Custom: yes",
		"存在未定义变量：{{missingVar}}",
	} {
		if !shows(driver, want) {
			t.Fatalf("preview missing %q; labels: %v", want, driver.Snapshot().Labels)
		}
	}
	clickLabel(t, driver, "复制 cURL")
	if got := driver.Clipboard(); !strings.Contains(got, "https://api.example.test/users/{{missingVar}}") || !strings.Contains(got, "Authorization: Bearer tok-123") {
		t.Fatalf("preview curl = %q", got)
	}
	clickLabel(t, driver, "关闭")
	if m.previewOpen {
		t.Fatal("preview did not close")
	}
}

func TestLayoutToggleAndPersistence(t *testing.T) {
	m, driver := openApp(t)
	if m.reqLayout() != "horizontal" {
		t.Fatalf("default layout = %q, want horizontal", m.reqLayout())
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "调整请求与响应的宽度" }); !ok {
		t.Fatalf("horizontal splitter missing: %s", hitLabels(driver))
	}
	clickLabel(t, driver, "设置")
	clickLabel(t, driver, "VivaAPI")
	clickLabel(t, driver, "上下排列")
	if m.reqLayout() != "vertical" {
		t.Fatalf("layout after choosing vertical = %q", m.reqLayout())
	}
	clickLabel(t, driver, "关闭")
	if _, ok := findHit(driver, func(l string) bool { return l == "调整请求与响应的高度" }); !ok {
		t.Fatalf("vertical splitter missing after switching layout: %s", hitLabels(driver))
	}
	m.flushSave()
	reloaded := newModel(m.path, store.NewMemorySecrets())
	if reloaded.reqLayout() != "vertical" {
		t.Fatalf("layout not persisted: %q", reloaded.reqLayout())
	}
	clickLabel(t, driver, "设置")
	clickLabel(t, driver, "VivaAPI")
	clickLabel(t, driver, "左右并排")
	if m.reqLayout() != "horizontal" {
		t.Fatalf("layout after choosing horizontal = %q", m.reqLayout())
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "调整请求与响应的宽度" }); !ok {
		t.Fatalf("horizontal splitter missing after switching back: %s", hitLabels(driver))
	}
}

func TestURLPrefixMenuInURLBar(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	env := m.ws.ActiveEnvironment()
	env.Vars = append(env.Vars, store.Var{ID: "v_base", Key: "baseUrl", Value: "https://base.example.test", Enabled: true})
	item.Request.URL = "/users"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "前置URL")
	clickLabel(t, driver, "{{baseUrl}} · https://base.example.test")
	mod := m.ws.ActiveModule()
	if mod.URLPrefix != "baseUrl" {
		t.Fatalf("module URLPrefix = %q, want baseUrl", mod.URLPrefix)
	}
	if item.URLPrefix != "" && item.URLPrefix != store.URLPrefixInherit {
		t.Fatalf("item URLPrefix override should be cleared to inherit: %q", item.URLPrefix)
	}
	if !shows(driver, "https://base.example.test") {
		t.Fatalf("prefix button did not refresh: %v", driver.Snapshot().Labels)
	}
}

func TestRequestSectionTabsKeepAccessibleNames(t *testing.T) {
	m, driver := openApp(t)
	for _, tab := range []string{"参数", "请求头", "请求体", "认证", "脚本", "请求设置"} {
		clickLabel(t, driver, tab)
	}
	if m.reqTab != "设置" {
		t.Fatalf("reqTab = %q, want 设置", m.reqTab)
	}
	// Old remembered tab names migrate to the new sections.
	m.ws.UI.ReqTabs = map[string]string{m.activeReqKey(): "前置操作"}
	m.restoreReqTabForActiveTab()
	if m.reqTab != "脚本" {
		t.Fatalf("migrated tab = %q, want 脚本", m.reqTab)
	}
	// With a short timeout the request fails with 请求超时.
	srv := slowServer(t)
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL
	*item.Request.EnsureOptions() = store.RequestSettings{TimeoutMs: 60}
	m.reqTab = "参数"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && !run.sending && run.resp != nil
	}, "short timeout response", 3*time.Second)
	if got := m.runs[m.activeTabKey()].resp.Error; !strings.Contains(got, "请求超时") {
		t.Fatalf("short timeout error = %q", got)
	}
}

func TestURLFieldVisibleAtEveryPaneWidth(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	env := m.ws.ActiveEnvironment()
	env.Vars = append(env.Vars, store.Var{ID: "v_base", Key: "baseUrl", Value: "https://base.example.test/very/long/path", Enabled: true})
	item.Request.URL = "{{baseUrl}}/users"
	for _, width := range []float32{300, 380, 460, 520, 560, 600, 640, 680, 719, 720, 760, 800} {
		m.respWidthSplit.Pos = width
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		b, ok := findHit(driver, func(l string) bool { return l == "URL" })
		if !ok || b.Width < 60 {
			t.Fatalf("width %v: URL field missing or too narrow: %+v ok=%v; hits: %s", width, b, ok, hitLabels(driver))
		}
	}
}

func TestParamValueFieldVisibleAtNarrowPaneWidth(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.Params = []store.KV{
		{ID: "p1", Key: "a", Value: "1", Enabled: true},
		{ID: "p2", Key: "veryLongParameterNameForTest", Value: "2", Enabled: true},
	}
	for _, width := range []float32{300, 360, 420, 520, 600, 800} {
		m.respWidthSplit.Pos = width
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		key, okKey := findHit(driver, func(l string) bool { return l == "参数名" })
		value, okVal := findHit(driver, func(l string) bool { return l == "参数值" })
		if !okKey || key.Width < 50 {
			t.Fatalf("width %v: key field missing or too narrow: %+v ok=%v", width, key, okKey)
		}
		if !okVal || value.Width < 50 {
			t.Fatalf("width %v: value field missing or too narrow: %+v ok=%v", width, value, okVal)
		}
	}
}

func TestJSONStructureFieldsVisibleAtNarrowPaneWidth(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 POST 示例")
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "结构")
	item := m.ws.ActiveRequest()
	item.Request.Body.Raw = `{"id":"1","a_very_long_field_name_for_width":"2"}`
	for _, width := range []float32{300, 360, 420, 520, 600} {
		m.respWidthSplit.Pos = width
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, label := range []string{"字段名", "字段值"} {
			b, ok := findHit(driver, func(l string) bool { return l == label })
			if !ok || b.Width < 40 {
				t.Fatalf("width %v: %s missing or too narrow: %+v ok=%v", width, label, b, ok)
			}
		}
	}
}

func TestEnvManagerShowsModulesUsingBaseURL(t *testing.T) {
	m, driver := openApp(t)
	proj := m.ws.ActiveProject()
	proj.Modules = append(proj.Modules, store.Module{ID: "mod_order", Name: "订单模块", URLPrefix: "baseUrl"})
	env := m.ws.ActiveEnvironment()
	env.Vars = []store.Var{
		{ID: "v_base", Key: "baseUrl", Value: "https://api.example.test", Enabled: true},
		{ID: "v_other", Key: "base_other", Value: "https://other.example.test", Enabled: true},
	}
	clickLabel(t, driver, "当前环境")
	clickLabel(t, driver, "管理环境…")
	if !shows(driver, "使用模块") {
		t.Fatalf("base URL usage column missing")
	}
	if !shows(driver, "订单模块") {
		t.Fatalf("module using baseUrl not shown: %v", driver.Snapshot().Labels)
	}
	if !shows(driver, "未使用") {
		t.Fatalf("unused base URL marker missing: %v", driver.Snapshot().Labels)
	}
}
