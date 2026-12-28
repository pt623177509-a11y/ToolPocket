package vivaapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/importer"
	"toolpocket/internal/store"
)

const openAPISample = `{
  "openapi": "3.0.0",
  "info": {"title": "Petstore", "version": "1.0.0"},
  "servers": [{"url": "https://api.example.com/v1"}],
  "paths": {
    "/pets": {
      "get": {
        "tags": ["pets"],
        "operationId": "listPets",
        "parameters": [{"name": "limit", "in": "query", "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "ok"}}
      }
    }
  }
}`

func TestImportReviewOpenAPIPasteOptionsAndTargets(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "导入")
	clickLabel(t, driver, "粘贴或 URL 导入…")
	typeInto(t, driver, "导入内容", openAPISample)
	clickLabel(t, driver, "审查导入")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.importErr != "" {
		t.Fatalf("review error: %s", m.importErr)
	}
	for _, want := range []string{"OpenAPI 3.0.0", "兼容性提示", "OpenAPI 导入选项"} {
		if !shows(driver, want) {
			t.Fatalf("review missing %q: %v", want, driver.Snapshot().Labels)
		}
	}
	reqURL := func() string {
		if len(m.importResult.Modules) == 0 {
			return ""
		}
		for _, it := range m.importResult.Modules[0].Items {
			if it.Request != nil {
				return it.Request.URL
			}
		}
		return ""
	}
	if got := reqURL(); !strings.Contains(got, "https://api.example.com") {
		t.Fatalf("URL with host option on = %q", got)
	}
	// Turning host off and reparsing keeps the path only.
	clickLabel(t, driver, "添加 host")
	if got := reqURL(); strings.Contains(got, "api.example.com") {
		t.Fatalf("URL with host option off still has host: %q", got)
	}
	clickLabel(t, driver, "添加 host")

	// Warnings need explicit acknowledgement before confirming.
	before := len(m.ws.ActiveModule().Items)
	clickLabel(t, driver, "确认导入")
	if !m.importReviewOpen || len(m.ws.ActiveModule().Items) != before {
		t.Fatal("import applied without acknowledging compatibility warnings")
	}
	clickLabel(t, driver, "追加到现有模块")
	clickLabel(t, driver, "我已了解以上兼容性提示")
	clickLabel(t, driver, "确认导入")
	if m.importReviewOpen {
		t.Fatal("review dialog did not close after append")
	}
	mod := m.ws.ActiveModule()
	if len(mod.Items) <= before {
		t.Fatalf("append added no items: %+v", mod.Items)
	}
	foundFolder := false
	var appendedFolderID string
	for _, it := range mod.Items {
		if it.Kind == store.KindFolder && it.Name == "Petstore" {
			foundFolder = true
			appendedFolderID = it.ID
		}
	}
	if !foundFolder {
		t.Fatalf("appended folder missing: %+v", mod.Items)
	}
	// Descend to any request below the appended folder.
	parents := map[string]bool{appendedFolderID: true}
	changed := true
	for changed {
		changed = false
		for _, it := range mod.Items {
			if it.Kind == store.KindFolder && parents[it.ID] {
				continue
			}
			if it.Kind == store.KindFolder && parents[it.ParentID] && !parents[it.ID] {
				parents[it.ID] = true
				changed = true
			}
		}
	}
	foundReq := false
	for _, it := range mod.Items {
		if it.Kind == store.KindRequest && parents[it.ParentID] {
			foundReq = true
			if !strings.Contains(it.Request.URL, "https://api.example.com") {
				t.Fatalf("appended request URL = %q", it.Request.URL)
			}
		}
	}
	if !foundReq {
		t.Fatalf("appended request missing: %+v", mod.Items)
	}

	// New module target with a custom name.
	clickLabel(t, driver, "导入")
	clickLabel(t, driver, "粘贴或 URL 导入…")
	typeInto(t, driver, "导入内容", openAPISample)
	clickLabel(t, driver, "审查导入")
	typeInto(t, driver, "新模块名称", "我的 OpenAPI")
	clickLabel(t, driver, "我已了解以上兼容性提示")
	clickLabel(t, driver, "确认导入")
	active := m.ws.ActiveModule()
	if active == nil || active.Name != "我的 OpenAPI" {
		t.Fatalf("new module = %+v", active)
	}
}

func TestImportReviewHARAndSwaggerURL(t *testing.T) {
	har := `{"log":{"version":"1.2","entries":[{"request":{"method":"POST","url":"https://har.example.test/submit?x=1","httpVersion":"HTTP/1.1","headers":[{"name":"Content-Type","value":"application/json"}],"queryString":[{"name":"x","value":"1"}],"postData":{"mimeType":"application/json","text":"{\"a\":1}"}},"response":{"status":200,"content":{"size":2}}}}]}}`
	m, driver := openApp(t)
	clickLabel(t, driver, "导入")
	clickLabel(t, driver, "粘贴或 URL 导入…")
	typeInto(t, driver, "导入内容", har)
	clickLabel(t, driver, "审查导入")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "HAR 1.2") {
		t.Fatalf("HAR format not shown: %v", driver.Snapshot().Labels)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "我已了解以上兼容性提示" }); ok {
		clickLabel(t, driver, "我已了解以上兼容性提示")
	}
	clickLabel(t, driver, "确认导入")

	// Swagger URL fetch: only fetched when 审查导入 is pressed.
	fetches := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"swagger":"2.0","info":{"title":"Legacy","version":"1"},"host":"legacy.example.test","basePath":"/api","schemes":["https"],"paths":{"/ping":{"get":{"responses":{"200":{"description":"ok"}}}}}}`)
	}))
	defer srv.Close()

	for attempt := 0; attempt < 2 && !m.importMenuOpen; attempt++ {
		clickLabel(t, driver, "导入")
	}
	clickLabel(t, driver, "粘贴或 URL 导入…")
	typeInto(t, driver, "Swagger URL", srv.URL+"/swagger.json")
	if fetches != 0 {
		t.Fatalf("URL fetched before review: %d", fetches)
	}
	clickLabel(t, driver, "审查导入")
	waitUntil(t, driver, func() bool { return m.importResult.Format == importer.FormatSwagger && !m.importLoading }, "swagger url review", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if fetches != 1 || !shows(driver, "Swagger 2.0") {
		t.Fatalf("url review fetches=%d labels=%v", fetches, driver.Snapshot().Labels)
	}
	if len(m.importResult.Modules) == 0 {
		t.Fatal("swagger produced no module")
	}
	foundSwaggerURL := false
	for _, it := range m.importResult.Modules[0].Items {
		if it.Request != nil && strings.Contains(it.Request.URL, "https://legacy.example.test/api/ping") {
			foundSwaggerURL = true
		}
	}
	if !foundSwaggerURL {
		t.Fatalf("swagger request URL missing: %+v", m.importResult.Modules[0].Items)
	}
	clickLabel(t, driver, "取消")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}

	// Invalid URL reports an inline error.
	for attempt := 0; attempt < 2 && !m.importMenuOpen; attempt++ {
		clickLabel(t, driver, "导入")
	}
	clickLabel(t, driver, "粘贴或 URL 导入…")
	typeInto(t, driver, "Swagger URL", "ftp://bad")
	clickLabel(t, driver, "审查导入")
	if !strings.Contains(m.importErr, "Swagger URL 无效") {
		t.Fatalf("invalid URL error = %q", m.importErr)
	}
}

func TestRedactedShareExport(t *testing.T) {
	mod := store.Module{
		ID: "mod_redact", Name: "含密模块",
		Auth: store.Auth{Type: store.AuthBearer, Token: "mod-secret"},
		Items: []store.Item{{
			Kind: store.KindRequest, ID: "req_redact", Name: "查询用户",
			Request: &store.Request{
				Method: "POST", URL: "https://api.secret.test/v1/users?token=abc&page=2",
				Params: []store.KV{{ID: "p1", Key: "token", Value: "abc", Enabled: true}, {ID: "p2", Key: "page", Value: "2", Enabled: true}},
				Headers: []store.KV{
					{ID: "h1", Key: "Authorization", Value: "Bearer super-secret", Enabled: true},
					{ID: "h2", Key: "X-Token", Value: "tok-1", Enabled: true},
					{ID: "h3", Key: "X-Normal", Value: "yes", Enabled: true},
				},
				Body: store.Body{Type: store.BodyMultipart, Form: []store.KV{
					{ID: "f1", Key: "file", Value: "/Users/me/private.pem", Enabled: true, IsFile: true},
					{ID: "f2", Key: "password", Value: "pw", Enabled: true, Secret: true},
				}},
				Auth:   store.Auth{Type: store.AuthBearer, Token: "req-secret-token"},
				PreOps: []store.PreOperation{{ID: "pre1", Kind: store.PreOpScript, Enabled: true, Script: `pm.variables.set("x","secret-local")`}},
				PostOps: []store.PostOperation{
					{ID: "po1", Kind: store.PostOpScript, Enabled: true, Script: `console.log("secret-post")`},
					{ID: "po2", Kind: store.PostOpAssert, Enabled: true, Subject: "status", Operator: "equals", Expected: "200"},
				},
			},
			Cases: []store.Case{{ID: "c1", Name: "用例", Request: store.Request{
				Method: "GET", URL: "https://api.secret.test/case?key=z",
				Headers: []store.KV{{ID: "hc", Key: "Cookie", Value: "sid=topsecret", Enabled: true}},
				Auth:    store.Auth{Type: store.AuthBasic, Username: "u", Password: "p"},
			}}},
		}},
	}
	red := redactModuleForShare(mod)
	data, err := importer.ExportNativeModule(red)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, leak := range []string{"api.secret.test", "super-secret", "tok-1", "private.pem", "req-secret-token", "secret-local", "secret-post", "topsecret", "mod-secret", `"u"`, `"p"`} {
		if strings.Contains(text, leak) {
			t.Fatalf("redacted export leaked %q:\n%s", leak, text)
		}
	}
	for _, want := range []string{"{{baseUrl}}", "{{token}}", "{{page}}", "{{password}}", "X-Normal", "yes", "status"} {
		if !strings.Contains(text, want) {
			t.Fatalf("redacted export missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, `"type": "none"`) && !strings.Contains(text, `"type":"none"`) {
		t.Fatalf("auth not cleared: %s", text)
	}

	// The UI export action writes the same redacted copy.
	m, driver := openApp(t)
	active := m.ws.ActiveModule()
	active.Name = "分享模块"
	active.Auth = store.Auth{Type: store.AuthBearer, Token: "ui-secret"}
	if len(active.Items) > 0 && active.Items[0].Request != nil {
		active.Items[0].Request.URL = "https://ui.secret.test/x"
		active.Items[0].Request.Auth = store.Auth{Type: store.AuthBearer, Token: "ui-token"}
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "share.json")
	if err := driver.QueueSaveFile(out, nil); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "导出当前模块为脱敏分享副本…")
	var saved []byte
	deadline := 0
	for deadline < 100 {
		if b, err := os.ReadFile(out); err == nil {
			saved = b
			break
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		deadline++
	}
	if len(saved) == 0 {
		t.Fatal("redacted export file was not written")
	}
	var parsed map[string]any
	if err := json.Unmarshal(saved, &parsed); err != nil {
		t.Fatalf("saved share file is not JSON: %v", err)
	}
	if strings.Contains(string(saved), "ui.secret.test") || strings.Contains(string(saved), "ui-token") {
		t.Fatalf("UI share export leaked secrets: %s", saved)
	}
}

func TestQuickOpenShortcutsClosedTabAndContextualFind(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)

	// ⌘K quick open switches module and opens the chosen item.
	if err := driver.Chord(ui.Primary, "k"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m.quickOpen || !shows(driver, "快速打开") {
		t.Fatalf("quick open did not open: %v", driver.Snapshot().Labels)
	}
	typeInto(t, driver, "快速打开", "POST")
	clickLabel(t, driver, "示例 / POST 示例")
	if m.quickOpen || m.ws.ActiveRequest() == nil || m.ws.ActiveRequest().Name != "POST 示例" {
		t.Fatalf("quick open result not opened: %+v", m.ws.ActiveRequest())
	}

	// ⌘T opens the new-request dialog.
	if err := driver.Chord(ui.Primary, "t"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m.inputOpen {
		t.Fatal("⌘T did not open new request dialog")
	}
	clickLabel(t, driver, "取消")

	// Close and reopen the active tab with ⌘W / ⌘⇧T.
	item := m.ws.ActiveRequest()
	beforeTabs := len(m.ws.ActiveProject().Tabs)
	m.openNewTab(item.ID, "")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if len(m.ws.ActiveProject().Tabs) != beforeTabs+1 {
		t.Fatalf("new tab not opened")
	}
	if err := driver.Chord(ui.Primary, "w"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(m.ws.ActiveProject().Tabs) != beforeTabs {
		t.Fatalf("⌘W did not close tab: %d vs %d", len(m.ws.ActiveProject().Tabs), beforeTabs)
	}
	if err := driver.Chord(ui.Primary|ui.Shift, "t"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(m.ws.ActiveProject().Tabs) != beforeTabs+1 {
		t.Fatalf("⌘⇧T did not reopen closed tab: %d vs %d", len(m.ws.ActiveProject().Tabs), beforeTabs)
	}

	// Ctrl+Tab cycles between the open tabs.
	activeBefore := m.ws.ActiveTabKey()
	if err := driver.Key(gfx.KeyTab, ui.Ctrl); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.ws.ActiveTabKey() == activeBefore {
		t.Fatal("Ctrl+Tab did not switch tab")
	}

	// ⌘, opens VivaAPI's own settings dialog.
	if err := driver.Chord(ui.Primary, ","); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m.settingsOpen {
		t.Fatal("⌘, did not open settings")
	}
	clickLabel(t, driver, "关闭")

	// ⌘F in the response body opens the in-body find bar; elsewhere focuses search.
	item = m.ws.ActiveRequest()
	item.Request.URL = srv.URL + "/api"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	sendAndWaitNewResponse(t, driver, m, item.ID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "响应美化内容")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Chord(ui.Primary, "f"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m.respFindOpen {
		t.Fatal("⌘F in response body did not open response find")
	}
	clickLabel(t, driver, "关闭查找")
	clickLabel(t, driver, "参数")
	reqBefore := m.ifaceFocusReq
	if err := driver.Chord(ui.Primary, "f"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.ifaceFocusReq == reqBefore {
		t.Fatal("⌘F outside response did not focus interface search")
	}
}
