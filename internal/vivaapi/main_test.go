package vivaapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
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

	"toolpocket/internal/httpclient"
	"toolpocket/internal/importer"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

// openApp runs the real page with no window: real painter, input and focus.
func openApp(t *testing.T) (*model, *app.Driver) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workspace.json")
	m := newModel(path, store.NewMemorySecrets())
	page := ui.NewPage(pageConfig(m))
	driver, err := app.NewDriver(desktop.Configure(page, config(m)), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		m.saver.flushNow()
		driver.Close()
	})
	return m, driver
}

func hitLabels(driver *app.Driver) string {
	var parts []string
	for _, hit := range driver.Snapshot().Hits {
		if !hit.IsLabel && strings.TrimSpace(hit.Label) != "" {
			parts = append(parts, hit.Label)
		}
	}
	return strings.Join(parts, " | ")
}

// findHit returns the topmost hit matching pred. Hits are ordered back to
// front, so later matches win over controls covered by a dialog or menu.
func findHit(driver *app.Driver, pred func(label string) bool) (gfx.Rect, bool) {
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

func clickLabel(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	b, ok := findHit(driver, func(l string) bool { return l == label })
	if !ok {
		t.Fatalf("no control labeled %q; have: %s", label, hitLabels(driver))
	}
	if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func clickLabelPrefix(t *testing.T, driver *app.Driver, prefix string) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	b, ok := findHit(driver, func(l string) bool { return strings.HasPrefix(l, prefix) })
	if !ok {
		t.Fatalf("no control with prefix %q; have: %s", prefix, hitLabels(driver))
	}
	if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		t.Fatalf("click %q: %v", prefix, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func rightClickLabel(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	b, ok := findHit(driver, func(l string) bool { return l == label })
	if !ok {
		t.Fatalf("no control labeled %q; have: %s", label, hitLabels(driver))
	}
	if err := driver.ClickButton(b.X+b.Width/2, b.Y+b.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatalf("right-click %q: %v", label, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func typeInto(t *testing.T, driver *app.Driver, label, text string) {
	t.Helper()
	clickLabel(t, driver, label)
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

// scrollUntilHitCount wheels the request area until at least n controls
// labeled label are painted, so tests can reach the second script section.
func scrollUntilHitCount(t *testing.T, driver *app.Driver, label string, n int) {
	t.Helper()
	count := func() int {
		c := 0
		for _, hit := range driver.Snapshot().Hits {
			if !hit.IsLabel && hit.Label == label {
				c++
			}
		}
		return c
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	f := driver.Frame()
	for i := 0; i < 6; i++ {
		if err := driver.Scroll(gfx.ScrollEvent{X: f.Width * 0.55, Y: f.Height * 0.35, DeltaY: -3000}); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 40 && count() < n; i++ {
		if err := driver.Scroll(gfx.ScrollEvent{X: f.Width * 0.55, Y: f.Height * 0.35, DeltaY: 120}); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if count() < n {
		t.Fatalf("could not scroll %d %q into view; have: %s", n, label, hitLabels(driver))
	}
}

func shows(driver *app.Driver, want string) bool {
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, want) {
			return true
		}
	}
	return false
}

// hitContainsText reports whether a text with exact value text was painted
// inside the control labeled hitLabel.
func hitContainsText(driver *app.Driver, hitLabel, text string) bool {
	b, ok := findHit(driver, func(l string) bool { return l == hitLabel })
	if !ok {
		return false
	}
	for _, label := range driver.Snapshot().Labels {
		if strings.TrimSpace(label.Value) != text {
			continue
		}
		cx, cy := label.Bounds.X+label.Bounds.Width/2, label.Bounds.Y+label.Bounds.Height/2
		if cx >= b.X && cx <= b.X+b.Width && cy >= b.Y && cy <= b.Y+b.Height {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, driver *app.Driver, text string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if shows(driver, text) {
			return
		}
		if time.Now().After(deadline) {
			var got []string
			for _, l := range driver.Snapshot().Labels {
				got = append(got, l.Value)
			}
			t.Fatalf("text %q did not appear within %v; screen has: %s", text, timeout, strings.Join(got, " | "))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitUntil(t *testing.T, driver *app.Driver, cond func() bool, what string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("condition %s not reached within %v", what, timeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// demoServer is a local HTTP server for the UI tests.
func demoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/slow") {
			select {
			case <-time.After(3 * time.Second):
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write([]byte(`{"slow":true}`))
			return
		}
		if r.URL.Path == "/image" {
			img := image.NewRGBA(image.Rect(0, 0, 2, 2))
			img.Set(0, 0, color.RGBA{R: 255, A: 255})
			img.Set(1, 1, color.RGBA{G: 255, A: 255})
			var buf bytes.Buffer
			_ = png.Encode(&buf, img)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(buf.Bytes())
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Test", "yes")
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/"})
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		w.WriteHeader(status)
		resp := map[string]any{
			"ok":          true,
			"method":      r.Method,
			"path":        r.URL.RequestURI(),
			"body":        string(body),
			"header":      r.Header.Get("X-Custom"),
			"ua":          r.Header.Get("User-Agent"),
			"contentType": r.Header.Get("Content-Type"),
			"auth":        r.Header.Get("Authorization"),
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSendRequestAndResponseViews(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	target := srv.URL + "/api?page=1&size=20"

	typeInto(t, driver, "URL", target)
	item := m.ws.ActiveRequest()
	if item == nil || item.Request.URL != target {
		t.Fatalf("URL not updated: %+v", item)
	}
	// Params were parsed from the URL, keeping the disabled sample row.
	var pageKV, sizeKV *store.KV
	for i := range item.Request.Params {
		switch item.Request.Params[i].Key {
		case "page":
			pageKV = &item.Request.Params[i]
		case "size":
			sizeKV = &item.Request.Params[i]
		}
	}
	if pageKV == nil || !pageKV.Enabled || pageKV.Value != "1" || sizeKV == nil || sizeKV.Value != "20" {
		t.Fatalf("params not synced from URL: %+v", item.Request.Params)
	}

	clickLabel(t, driver, "发送")
	waitFor(t, driver, "200 OK", 3*time.Second)

	run := m.runs[item.ID]
	if run == nil || run.resp == nil {
		t.Fatal("response not stored")
	}
	if run.resp.StatusCode != 200 || run.resp.Error != "" {
		t.Fatalf("response = %+v", run.resp)
	}
	if !strings.Contains(run.pretty, `"ok": true`) || run.prettyLanguage != "json" {
		t.Fatalf("pretty = %q lang=%s", run.pretty, run.prettyLanguage)
	}
	if !strings.Contains(string(run.resp.Body), `/api?page=1`) || !strings.Contains(string(run.resp.Body), `size=20`) {
		t.Fatalf("server did not receive synced query: %s", run.resp.Body)
	}
	if len(m.ws.History) != 1 || m.ws.History[0].Status != 200 || m.ws.History[0].URL != target {
		t.Fatalf("history = %+v", m.ws.History)
	}

	// Headers and cookies tabs.
	clickLabel(t, driver, "响应头")
	if !shows(driver, "X-Test") || !shows(driver, "yes") {
		t.Fatalf("headers tab does not show X-Test: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "Cookies")
	if !shows(driver, "sid") || !shows(driver, "abc") {
		t.Fatalf("cookies tab does not show cookie")
	}
	clickLabel(t, driver, "正文")
	clickLabel(t, driver, "原始")
	if !shows(driver, `"ok":true`) {
		t.Fatalf("raw mode does not show raw body")
	}
	clickLabel(t, driver, "美化")

	// Copy response.
	clickLabel(t, driver, "复制响应")
	if driver.Clipboard() != string(run.resp.Body) {
		t.Fatalf("clipboard = %q", driver.Clipboard())
	}

	// Save response to a file.
	saved := filepath.Join(t.TempDir(), "saved-response.json")
	if err := driver.QueueSaveFile(saved, nil); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "保存到文件")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(saved)
	if err != nil {
		t.Fatalf("saved file: %v", err)
	}
	if string(got) != string(run.resp.Body) {
		t.Fatalf("saved file differs from body")
	}

	// History refill: change the URL, then click the history row.
	typeInto(t, driver, "URL", "https://example.com/other")
	if m.ws.ActiveRequest().Request.URL != "https://example.com/other" {
		t.Fatalf("URL change failed")
	}
	clickLabel(t, driver, "历史")
	clickLabelPrefix(t, driver, "历史 GET "+target)
	if m.ws.ActiveRequest().Request.URL != target {
		t.Fatalf("history did not refill URL: %q", m.ws.ActiveRequest().Request.URL)
	}
}

func TestNewModuleFolderRequestAndDelete(t *testing.T) {
	m, driver := openApp(t)

	// New module.
	clickLabel(t, driver, "新建模块")
	clickLabel(t, driver, "名称")
	if err := driver.Type("订单系统"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	mod := m.ws.ActiveModule()
	if mod == nil || mod.Name != "订单系统" {
		t.Fatalf("module not created: %+v", mod)
	}

	// New folder.
	clickLabel(t, driver, "＋文件夹")
	clickLabel(t, driver, "名称")
	if err := driver.Type("用户"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	children := mod.Children("")
	if len(children) != 1 || children[0].Kind != store.KindFolder || children[0].Name != "用户" {
		t.Fatalf("folder not created: %+v", mod.Items)
	}
	folderID := children[0].ID

	// Select the folder, then add a request inside it.
	clickLabel(t, driver, "文件夹 用户")
	clickLabel(t, driver, "＋接口")
	clickLabel(t, driver, "名称")
	if err := driver.Type("查询用户"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	inner := mod.Children(folderID)
	if len(inner) != 1 || inner[0].Name != "查询用户" {
		t.Fatalf("request not added inside folder: %+v", mod.Items)
	}
	if m.ws.ActiveTabID() != inner[0].ID {
		t.Fatalf("new request should open in a tab")
	}
	if !shows(driver, "查询用户") {
		t.Fatalf("new request not shown in the sidebar")
	}

	// Rename via context menu.
	rightClickLabel(t, driver, "接口 查询用户")
	clickLabel(t, driver, "重命名")
	clickLabel(t, driver, "名称")
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("查询用户列表"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if got := mod.FindItem(inner[0].ID).Name; got != "查询用户列表" {
		t.Fatalf("rename failed: %q", got)
	}

	// Delete the folder through the confirm dialog closes the tab.
	rightClickLabel(t, driver, "文件夹 用户")
	clickLabel(t, driver, "删除")
	clickLabel(t, driver, "删除") // confirm button
	if len(mod.Children("")) != 0 {
		t.Fatalf("folder not deleted: %+v", mod.Items)
	}
	if m.ws.FindRequest(inner[0].ID) != nil {
		t.Fatalf("request still exists after delete")
	}
	for _, id := range m.ws.Tabs() {
		if id == inner[0].ID {
			t.Fatalf("request tab not closed after delete: tabs=%v", m.ws.Tabs())
		}
	}
}

func TestParamsHeadersBodyEditing(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	typeInto(t, driver, "URL", srv.URL+"/echo")

	// Headers.
	clickLabel(t, driver, "请求头")
	clickLabel(t, driver, "＋ 添加请求头")
	typeInto(t, driver, "请求头名", "X-Custom")
	typeInto(t, driver, "请求头值", "hello-world")
	foundHeader := false
	for _, h := range item.Request.Headers {
		if h.Key == "X-Custom" && h.Value == "hello-world" && h.Enabled {
			foundHeader = true
		}
	}
	if !foundHeader {
		t.Fatalf("header not stored: %+v", item.Request.Headers)
	}

	// Body: switch type to JSON through the select, then edit in the code editor.
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "请求体类型")
	clickLabel(t, driver, "JSON")
	if item.Request.Body.Type != store.BodyJSON {
		t.Fatalf("body type = %q", item.Request.Body.Type)
	}
	clickLabel(t, driver, "请求体编辑器")
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type(`{"hello":"viva"}`); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if item.Request.Body.Raw != `{"hello":"viva"}` {
		t.Fatalf("body editor text not synced: %q", item.Request.Body.Raw)
	}
	// Format JSON button pretty-prints.
	clickLabel(t, driver, "格式化 JSON")
	if !strings.Contains(item.Request.Body.Raw, "\n  \"hello\": \"viva\"\n") {
		t.Fatalf("format JSON failed: %q", item.Request.Body.Raw)
	}

	// Form urlencoded body.
	clickLabel(t, driver, "请求体类型")
	clickLabel(t, driver, "表单 (x-www-form-urlencoded)")
	clickLabel(t, driver, "＋ 添加字段")
	typeInto(t, driver, "表单名", "user")
	typeInto(t, driver, "表单值", "bob")
	if len(item.Request.Body.Form) != 1 || item.Request.Body.Form[0].Key != "user" || item.Request.Body.Form[0].Value != "bob" {
		t.Fatalf("form rows = %+v", item.Request.Body.Form)
	}

	// Switch back to JSON, send, and check the server saw header and body.
	clickLabel(t, driver, "请求体类型")
	clickLabel(t, driver, "JSON")
	if item.Request.Body.Raw == "" {
		item.Request.Body.Raw = `{"a":1}`
	}
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "200 OK", 3*time.Second)
	body := string(m.runs[item.ID].resp.Body)
	if !strings.Contains(body, `"header":"hello-world"`) {
		t.Fatalf("server did not receive header: %s", body)
	}
	if !strings.Contains(body, `"method":"GET"`) {
		t.Fatalf("unexpected echo response: %s", body)
	}

	// Auth tab: basic auth fields persist.
	clickLabel(t, driver, "认证")
	clickLabel(t, driver, "认证类型")
	clickLabel(t, driver, "Basic Auth")
	if item.Request.Auth.Type != store.AuthBasic {
		t.Fatalf("auth type = %q", item.Request.Auth.Type)
	}
	typeInto(t, driver, "用户名", "alice")
	typeInto(t, driver, "密码", "secret-pass")
	if item.Request.Auth.Username != "alice" || item.Request.Auth.Password != "secret-pass" {
		t.Fatalf("auth values = %+v", item.Request.Auth)
	}
}

func TestEnvironmentVariablesAndSecrets(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)

	// Edit the default environment's baseUrl to the local server.
	clickLabel(t, driver, "当前环境")
	clickLabel(t, driver, "管理环境…")
	clickLabel(t, driver, "环境变量")
	typeInto(t, driver, "变量值", srv.URL)
	clickLabel(t, driver, "＋ 添加变量")
	env := m.ws.ActiveEnvironment()
	if env == nil || len(env.Vars) != 2 {
		t.Fatalf("env vars = %+v", env)
	}
	// The row editor is bound to the model; fill the second row directly.
	env.Vars[1].Key = "myPath"
	env.Vars[1].Value = "/hello"
	env.Vars[1].Secret = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "关闭")

	// Reference the variables in the URL; they should be substituted on send.
	typeInto(t, driver, "URL", "{{baseUrl}}{{myPath}}?q={{$randomInt}}")
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "200 OK", 3*time.Second)
	body := string(m.runs[m.ws.ActiveRequest().ID].resp.Body)
	if !strings.Contains(body, `"path":"/hello?q=`) {
		t.Fatalf("variables not substituted: %s", body)
	}

	// Unknown variables are sent as-is and warned about.
	typeInto(t, driver, "URL", srv.URL+"/x?missing={{nope}}")
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "存在未定义变量", 3*time.Second)
	if !shows(driver, "{{nope}}") {
		t.Fatalf("missing variable warning should mention {{nope}}")
	}

	// Secret variable value stays out of the workspace file.
	m.flushSave()
	raw, err := os.ReadFile(m.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "/hello") {
		t.Fatalf("secret env value leaked into workspace file:\n%s", raw)
	}
	mem := m.secrets.(*store.MemorySecrets)
	found := false
	for _, v := range mem.Values {
		if v == "/hello" {
			found = true
		}
	}
	if !found {
		t.Fatalf("secret env value not stored in keychain: %v", mem.Values)
	}
}

func TestCurlPasteImportAndExport(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)

	// Paste a cURL command into the URL field.
	cmd := fmt.Sprintf(`curl -X POST '%s/from-curl?a=1' -H 'Content-Type: application/json' -d '{"k":"v"}'`, srv.URL)
	typeInto(t, driver, "URL", cmd)
	item := m.ws.ActiveRequest()
	req := item.Request
	if req.Method != "POST" || req.URL != srv.URL+"/from-curl?a=1" || req.Body.Type != store.BodyJSON || req.Body.Raw != `{"k":"v"}` {
		t.Fatalf("cURL paste failed: %+v", req)
	}
	if len(req.Params) != 1 || req.Params[0].Key != "a" {
		t.Fatalf("cURL params = %+v", req.Params)
	}
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "201 Created", 3*time.Second)

	// Import menu → paste cURL dialog.
	clickLabel(t, driver, "导入")
	clickLabel(t, driver, "粘贴 cURL…")
	clickLabel(t, driver, "cURL 命令")
	curlText := fmt.Sprintf(`curl -X PUT '%s/put-item' -H 'X-Custom: from-dialog'`, srv.URL)
	if err := driver.Type(curlText); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "解析并新建接口")
	mod := m.ws.ActiveModule()
	found := false
	for _, it := range mod.Items {
		if it.Kind == store.KindRequest && it.Request != nil && it.Request.Method == "PUT" && it.Request.URL == srv.URL+"/put-item" {
			found = true
			if m.ws.ActiveTabID() != it.ID {
				t.Fatal("imported cURL request should be active")
			}
		}
	}
	if !found {
		t.Fatalf("cURL dialog did not create a request: %+v", mod.Items)
	}

	// Copy the original GET request as cURL through its context menu.
	rightClickLabel(t, driver, "接口 GET 示例")
	clickLabel(t, driver, "复制为 cURL")
	clip := driver.Clipboard()
	if !strings.Contains(clip, curlPostPrefix()) || !strings.Contains(clip, "/from-curl?a=1") {
		t.Fatalf("clipboard curl = %q", clip)
	}

	// Export a request as Postman JSON via the context menu.
	exportPath := filepath.Join(t.TempDir(), "exported.json")
	if err := driver.QueueSaveFile(exportPath, nil); err != nil {
		t.Fatal(err)
	}
	rightClickLabel(t, driver, "接口 GET 示例")
	clickLabel(t, driver, "导出为 Postman JSON")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	exported, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("export file: %v", err)
	}
	modBack, err := importer.ImportPostman(exported)
	if err != nil {
		t.Fatalf("exported Postman JSON invalid: %v\n%s", err, exported)
	}
	if len(modBack.Items) == 0 || modBack.Items[0].Name != "GET 示例" {
		t.Fatalf("exported collection wrong: %+v", modBack.Items)
	}

	// Import a Postman file through the import menu.
	postmanPath := filepath.Join(t.TempDir(), "import-me.json")
	sample := `{"info":{"name":"导入的集合","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"name":"Ping","request":{"method":"GET","url":"https://example.com/ping","header":[]}}]}`
	if err := os.WriteFile(postmanPath, []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(m.ws.ActiveProject().Modules)
	if err := driver.QueueOpenFiles([]string{postmanPath}, nil); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "接口")
	clickLabel(t, driver, "导入")
	clickLabel(t, driver, "导入 Postman / VivaAPI 文件…")
	waitUntil(t, driver, func() bool { return m.importReviewOpen }, "import review dialog", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "识别格式") || !shows(driver, "Postman 2.1") {
		t.Fatalf("import review missing format: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "确认导入")
	waitUntil(t, driver, func() bool { return len(m.ws.ActiveProject().Modules) == before+1 }, "module import", 3*time.Second)
	newMod := m.ws.FindModule(m.ws.ActiveModuleID)
	if newMod == nil || newMod.Name != "导入的集合" || len(newMod.Items) != 1 {
		t.Fatalf("imported module = %+v", newMod)
	}
}

func TestCancelSlowRequestAndImagePreview(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()

	// Cancel a slow request with the cancel button.
	typeInto(t, driver, "URL", srv.URL+"/slow")
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.sending
	}, "request in flight", 2*time.Second)
	clickLabel(t, driver, "取消")
	waitUntil(t, driver, func() bool {
		return len(m.ws.History) == 1 && m.ws.History[0].Error != ""
	}, "cancel recorded", 2*time.Second)
	if m.ws.History[0].Error != "请求已取消" {
		t.Fatalf("history error = %q", m.ws.History[0].Error)
	}
	if run := m.runs[item.ID]; run.sending {
		t.Fatal("request still marked sending after cancel")
	}

	// Cancel with Escape while a text field has focus.
	typeInto(t, driver, "URL", srv.URL+"/slow2")
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.sending
	}, "second request in flight", 2*time.Second)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, driver, func() bool {
		return len(m.ws.History) == 2 && m.ws.History[0].Error == "请求已取消"
	}, "escape cancel", 2*time.Second)

	// Image response shows a preview.
	typeInto(t, driver, "URL", srv.URL+"/image")
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "200 OK", 3*time.Second)
	waitFor(t, driver, "图片响应 2 × 2 像素", 2*time.Second)
	if run := m.runs[item.ID]; run.bitmap == nil || run.image == nil {
		t.Fatal("image response was not decoded")
	}
}

func TestSettingsThemeAndPersistence(t *testing.T) {
	m, driver := openApp(t)

	clickLabel(t, driver, "设置")
	clickLabel(t, driver, "VivaAPI")
	clickLabel(t, driver, "默认超时（秒）")
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("12"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.ws.Settings.TimeoutSeconds != 12 {
		t.Fatalf("timeout = %d", m.ws.Settings.TimeoutSeconds)
	}
	clickLabel(t, driver, "忽略 TLS 证书校验")
	if !m.ws.Settings.SkipTLSVerify {
		t.Fatal("TLS switch did not change settings")
	}
	clickLabel(t, driver, "基本")
	clickLabel(t, driver, "主题")
	clickLabel(t, driver, "深色")
	if m.ws.Settings.Theme != store.ThemeDark {
		t.Fatalf("theme setting = %q", m.ws.Settings.Theme)
	}
	if m.theme.Background != appTheme(true).Background {
		t.Fatal("dark theme not applied")
	}
	clickLabel(t, driver, "主题")
	clickLabel(t, driver, "浅色")
	if m.theme.Background != appTheme(false).Background {
		t.Fatal("light theme not applied")
	}
	clickLabel(t, driver, "主题")
	clickLabel(t, driver, "跟随系统")
	driver.SetSystemAppearance(app.AppearanceDark)
	m.syncSystemAppearance()
	if m.theme.Background != appTheme(true).Background {
		t.Fatal("system dark appearance not followed")
	}
	driver.SetSystemAppearance(app.AppearanceLight)
	m.syncSystemAppearance()
	if m.theme.Background != appTheme(false).Background {
		t.Fatal("system light appearance not followed")
	}
	clickLabel(t, driver, "皮肤")
	clickLabel(t, driver, "Linear")
	if m.skinID != skin.Linear {
		t.Fatalf("skin = %q, want linear", m.skinID)
	}
	if m.theme.Background != skin.Theme(skin.Linear, false).Background {
		t.Fatalf("linear light theme not applied: %+v", m.theme.Background)
	}
	if m.theme.Primary != skin.Theme(skin.Linear, false).Primary {
		t.Fatalf("linear primary not applied: %+v", m.theme.Primary)
	}
	clickLabel(t, driver, "皮肤")
	clickLabel(t, driver, "经典")
	if m.skinID != skin.Classic || m.theme.Background != appTheme(false).Background {
		t.Fatalf("classic skin not restored: %q %+v", m.skinID, m.theme.Background)
	}
	clickLabel(t, driver, "关闭")

	// Persistence: flush, reopen from the same path and secret store.
	m.ws.AddFolder(m.ws.ActiveModuleID, "", "持久化文件夹")
	m.flushSave()
	reloaded, err := store.Load(m.path, m.secrets)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Settings.TimeoutSeconds != 12 || !reloaded.Settings.SkipTLSVerify {
		t.Fatalf("settings not persisted: %+v", reloaded.Settings)
	}
	found := false
	for _, it := range reloaded.ActiveModule().Items {
		if it.Kind == store.KindFolder && it.Name == "持久化文件夹" {
			found = true
		}
	}
	if !found {
		t.Fatalf("new folder not persisted")
	}
}

func TestEnvManagerAddAndSwitch(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "当前环境")
	clickLabel(t, driver, "管理环境…")
	clickLabel(t, driver, "新建环境")
	if len(m.ws.Environments) != 2 {
		t.Fatalf("environments = %d", len(m.ws.Environments))
	}
	clickLabel(t, driver, "环境名称")
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("测试环境"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "设为当前")
	if m.ws.ActiveEnvID != m.envEditID {
		t.Fatalf("active env not switched: %q vs %q", m.ws.ActiveEnvID, m.envEditID)
	}
	clickLabel(t, driver, "环境变量")
	clickLabel(t, driver, "＋ 添加变量")
	typeInto(t, driver, "变量名", "token")
	typeInto(t, driver, "变量值", "abc123")
	env := m.ws.ActiveEnvironment()
	if env == nil || len(env.Vars) != 1 || env.Vars[0].Key != "token" || env.Vars[0].Value != "abc123" {
		t.Fatalf("env vars = %+v", env)
	}
	// Global tab adds a global variable.
	clickLabel(t, driver, "全局变量")
	clickLabel(t, driver, "＋ 添加全局变量")
	typeInto(t, driver, "变量名", "gvar")
	typeInto(t, driver, "变量值", "gvalue")
	if len(m.ws.Globals) != 1 || m.ws.Globals[0].Key != "gvar" {
		t.Fatalf("globals = %+v", m.ws.Globals)
	}
	clickLabel(t, driver, "关闭")
	// Resolver prefers environment over global.
	r := m.resolver()
	if got := r.Resolve("{{token}}/{{gvar}}"); got != "abc123/gvalue" {
		t.Fatalf("resolve = %q", got)
	}
}

func clickLabelN(t *testing.T, driver *app.Driver, label string, n int) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, hit := range driver.Snapshot().Hits {
		if hit.IsLabel || hit.Label != label {
			continue
		}
		if seen == n {
			b := hit.Bounds
			if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatalf("click %q #%d: %v", label, n, err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			return
		}
		seen++
	}
	t.Fatalf("no control labeled %q #%d; have: %s", label, n, hitLabels(driver))
}

func TestTabsShortcutsSearchAndEnvSelect(t *testing.T) {
	m, driver := openApp(t)

	// Open a second tab, switch between tabs, close one with its × button.
	clickLabel(t, driver, "接口 POST 示例")
	postID := m.ws.FindRequest(m.ws.Tabs()[1]).ID
	clickLabel(t, driver, "标签 GET 示例")
	if m.ws.ActiveTabID() != m.ws.Tabs()[0] {
		t.Fatalf("tab chip click did not switch: %q", m.ws.ActiveTabID())
	}
	clickLabel(t, driver, "关闭 GET 示例")
	if len(m.ws.Tabs()) != 1 || m.ws.Tabs()[0] != postID || m.ws.ActiveTabID() != postID {
		t.Fatalf("close tab button failed: tabs=%v active=%q", m.ws.Tabs(), m.ws.ActiveTabID())
	}

	// Cmd+N opens the new request dialog.
	handled, err := driver.ShortcutChord(ui.Primary, 'n')
	if err != nil || !handled {
		t.Fatalf("cmd+n shortcut: handled=%v err=%v", handled, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m.inputOpen || m.inputKind != "request" {
		t.Fatalf("cmd+n did not open the request dialog: open=%v kind=%q", m.inputOpen, m.inputKind)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.inputOpen {
		t.Fatal("escape did not dismiss the dialog")
	}

	// Search filters the interface tree.
	typeInto(t, driver, "搜索接口", "POST")
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 GET 示例" }); ok {
		t.Fatal("search did not hide non-matching request")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 POST 示例" }); !ok {
		t.Fatal("search hid the matching request")
	}
	typeInto(t, driver, "搜索接口", "zzz-no-match")
	waitFor(t, driver, "没有匹配的接口", 2*time.Second)
	typeInto(t, driver, "搜索接口", "")

	// Environment select switches the active environment.
	clickLabel(t, driver, "当前环境")
	clickLabel(t, driver, "（无环境）")
	if m.ws.ActiveEnvID != "" {
		t.Fatalf("selecting no environment failed: %q", m.ws.ActiveEnvID)
	}
	if m.ws.ActiveEnvironment() != nil {
		t.Fatal("active environment should be nil")
	}
	clickLabel(t, driver, "当前环境")
	clickLabel(t, driver, "默认环境")
	if m.ws.ActiveEnvironment() == nil || m.ws.ActiveEnvironment().Name != "默认环境" {
		t.Fatalf("switching back to default environment failed")
	}
}

func TestMultipartAndBinaryFilePickers(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	typeInto(t, driver, "URL", srv.URL+"/echo")

	upload := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(upload, []byte("uploaded-file-content"), 0o600); err != nil {
		t.Fatal(err)
	}

	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "请求体类型")
	clickLabel(t, driver, "表单 (form-data)")
	clickLabel(t, driver, "＋ 添加字段")
	typeInto(t, driver, "表单名", "note")
	typeInto(t, driver, "表单值", "hello")
	clickLabel(t, driver, "＋ 添加字段")
	item.Request.Body.Form[1].Key = "file"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// Mark the second row as a file row and choose a file.
	clickLabelN(t, driver, "表单文件", 1)
	if !item.Request.Body.Form[1].IsFile {
		t.Fatalf("second form row not marked as file: %+v", item.Request.Body.Form)
	}
	if err := driver.QueueOpenFiles([]string{upload}, nil); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "选择文件")
	waitUntil(t, driver, func() bool { return item.Request.Body.Form[1].Value == upload }, "upload file chosen", 2*time.Second)

	clickLabel(t, driver, "发送")
	waitFor(t, driver, "200 OK", 3*time.Second)
	body := string(m.runs[item.ID].resp.Body)
	if !strings.Contains(body, "uploaded-file-content") || !strings.Contains(body, "hello") || !strings.Contains(body, `"contentType":"multipart/form-data`) {
		t.Fatalf("server did not receive multipart body: %s", body)
	}

	// Binary body with a chosen file.
	clickLabel(t, driver, "请求体类型")
	clickLabel(t, driver, "二进制文件")
	if err := driver.QueueOpenFiles([]string{upload}, nil); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "选择文件")
	waitUntil(t, driver, func() bool { return item.Request.Body.File == upload }, "binary file chosen", 2*time.Second)
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "200 OK", 3*time.Second)
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.resp != nil && strings.Contains(string(run.resp.Body), "uploaded-file-content") && strings.Contains(string(run.resp.Body), "octet-stream")
	}, "binary body received", 2*time.Second)
}

func TestSettingsRevealPathAndFolderExport(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "设置")
	clickLabel(t, driver, "VivaAPI")
	clickLabel(t, driver, "在 Finder 中显示")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	revealed, ok := driver.LastRevealedPath()
	if !ok || revealed != m.path {
		t.Fatalf("revealed path = %q ok=%v want %q", revealed, ok, m.path)
	}
	clickLabel(t, driver, "关闭")

	// Folder export builds a collection from the folder subtree.
	mod := m.ws.ActiveModule()
	folder := m.ws.AddFolder(mod.ID, "", "分组")
	inner := m.ws.AddRequest(mod.ID, folder.ID, "内部请求")
	inner.Request.Method = "GET"
	inner.Request.URL = "https://example.com/inner"
	sub := folderModule(mod, mod.FindItem(folder.ID))
	data, err := importer.ExportPostmanModule(sub)
	if err != nil {
		t.Fatal(err)
	}
	back, err := importer.ImportPostman(data)
	if err != nil {
		t.Fatalf("folder export invalid: %v", err)
	}
	if len(back.Items) != 1 || back.Items[0].Name != "内部请求" || back.Items[0].Request.URL != "https://example.com/inner" {
		t.Fatalf("folder export content = %+v", back.Items)
	}

	// Export the whole module through its context menu.
	exportPath := filepath.Join(t.TempDir(), "module.json")
	if err := driver.QueueSaveFile(exportPath, nil); err != nil {
		t.Fatal(err)
	}
	rightClickLabel(t, driver, "模块 示例")
	clickLabel(t, driver, "导出为 Postman JSON")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("module export file: %v", err)
	}
	modBack, err := importer.ImportPostman(raw)
	if err != nil || len(modBack.Items) < 3 {
		t.Fatalf("module export invalid: err=%v items=%d", err, len(modBack.Items))
	}
}

func TestTitleBarModuleMenu(t *testing.T) {
	m, driver := openApp(t)

	// Create through the title-bar menu.
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "新建模块…")
	clickLabel(t, driver, "名称")
	if err := driver.Type("订单系统"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if len(m.ws.ActiveProject().Modules) != 2 || m.ws.ActiveModule() == nil || m.ws.ActiveModule().Name != "订单系统" {
		t.Fatalf("module not created from title bar: %+v", m.ws.ActiveProject().Modules)
	}

	// Rename the current module.
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "重命名当前模块…")
	clickLabel(t, driver, "名称")
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("订单中心"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if m.ws.ActiveModule().Name != "订单中心" {
		t.Fatalf("rename failed: %q", m.ws.ActiveModule().Name)
	}

	// Reorder up.
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "上移当前模块")
	if m.ws.ActiveProject().Modules[0].Name != "订单中心" {
		t.Fatalf("move up failed: %+v", m.ws.ActiveProject().Modules)
	}

	// Switch back to the first sample module by name.
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "示例")
	if m.ws.ActiveModule() == nil || m.ws.ActiveModule().Name != "示例" {
		t.Fatalf("switching module failed: %q", m.ws.ActiveModuleID)
	}

	// Delete the current module with the confirm dialog.
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "删除当前模块")
	clickLabel(t, driver, "删除")
	if len(m.ws.ActiveProject().Modules) != 1 || m.ws.ActiveProject().Modules[0].Name != "订单中心" || m.ws.ActiveModule().Name != "订单中心" {
		t.Fatalf("delete module failed: %+v active=%q", m.ws.ActiveProject().Modules, m.ws.ActiveModuleID)
	}
}

func TestParamTypesUI(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	typeInto(t, driver, "URL", srv.URL+"/typed")
	clickLabel(t, driver, "参数")
	clickLabel(t, driver, "＋ 添加参数")

	// Row 0 is the disabled sample row; row 1 is the new one.
	clickLabelN(t, driver, "参数名", 1)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("age"); err != nil {
		t.Fatal(err)
	}
	clickLabelN(t, driver, "参数类型", 1)
	clickLabel(t, driver, "整数")
	clickLabelN(t, driver, "参数值", 1)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("abc"); err != nil {
		t.Fatal(err)
	}
	// Invalid integer fails before sending with a clear message.
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.resp != nil && strings.Contains(run.resp.Error, "参数 age") && strings.Contains(run.resp.Error, "整数")
	}, "integer validation error", 2*time.Second)

	// A valid integer is sent in the query string.
	clickLabelN(t, driver, "参数值", 1)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("42"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(item.Request.URL, "age=42") {
		t.Fatalf("URL not rebuilt with integer: %q", item.Request.URL)
	}
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "200 OK", 3*time.Second)
	if body := string(m.runs[item.ID].resp.Body); !strings.Contains(body, `"path":"/typed?age=42"`) {
		t.Fatalf("server did not receive integer param: %s", body)
	}

	// Object values are validated and compacted in the URL.
	clickLabelN(t, driver, "参数类型", 1)
	clickLabel(t, driver, "对象")
	clickLabelN(t, driver, "参数值", 1)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type(`{ "a": 1 }`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(item.Request.URL, "age=%7B%22a%22%3A1%7D") {
		t.Fatalf("object param not canonicalized in URL: %q", item.Request.URL)
	}
	clickLabelN(t, driver, "参数值", 1)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("{bad"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.resp != nil && strings.Contains(run.resp.Error, "参数 age") && strings.Contains(run.resp.Error, "JSON")
	}, "object validation error", 2*time.Second)
}

func TestJSONStructureEditor(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 POST 示例")
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "结构")
	waitFor(t, driver, "2 个字段", 2*time.Second)
	item := m.ws.ActiveRequest()

	// Add a field; the default name is field1 and the raw JSON updates.
	clickLabel(t, driver, "＋ 添加字段")
	if !strings.Contains(item.Request.Body.Raw, `"field1": ""`) {
		t.Fatalf("add field did not update raw JSON:\n%s", item.Request.Body.Raw)
	}
	// Row order: name, ok, field1. Rename the new field to count.
	clickLabelN(t, driver, "字段名", 2)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("count"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(item.Request.Body.Raw, `"count": ""`) {
		t.Fatalf("rename did not update raw JSON:\n%s", item.Request.Body.Raw)
	}
	// Change its type to integer (root select is 0, then name, ok, count).
	clickLabelN(t, driver, "字段类型", 3)
	clickLabel(t, driver, "整数")
	// Set its value: 字段值 index 0 is name, 1 is ok (boolean select), 2 is count.
	clickLabelN(t, driver, "字段值", 2)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("7"); err != nil {
		t.Fatal(err)
	}
	raw := item.Request.Body.Raw
	if !strings.Contains(raw, `"count": 7`) {
		t.Fatalf("integer field not encoded as number:\n%s", raw)
	}
	if strings.Index(raw, `"name"`) > strings.Index(raw, `"count"`) {
		t.Fatalf("field order not preserved:\n%s", raw)
	}
	// Boolean select changes the value.
	clickLabelN(t, driver, "字段值", 1)
	clickLabel(t, driver, "false")
	if !strings.Contains(item.Request.Body.Raw, `"ok": false`) {
		t.Fatalf("boolean change not applied:\n%s", item.Request.Body.Raw)
	}
	// Switching to source shows the generated JSON.
	clickLabel(t, driver, "源码")
	if !shows(driver, `"count": 7`) && !strings.Contains(item.Request.Body.Raw, `"count": 7`) {
		t.Fatalf("source view lost the structure edits")
	}
	// Invalid JSON in the structure view explains the error instead of panicking.
	item.Request.Body.Raw = "{bad"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "结构")
	waitFor(t, driver, "不是有效的 JSON", 2*time.Second)
}

func TestBodyEditorFocusUsesInvisibleNativeOverlay(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.Body = store.Body{Type: store.BodyJSON, Raw: "{\n  \"name\": \"value\"\n}"}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "请求体")
	b := hitBounds(t, driver, "请求体编辑器")
	if err := driver.Click(b.X+120, b.Y+35); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	if snap.Editor == nil {
		t.Fatal("body editor did not focus")
	}
	if snap.Editor.Color.Alpha != 0 {
		t.Fatalf("native overlay would draw a second copy of the JSON: %+v", snap.Editor.Color)
	}
	if _, err := driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if sel := m.bodyDoc.Selection(); sel.Start == sel.End {
		t.Fatalf("select all did not select: %+v", sel)
	}
	if snap := driver.Snapshot(); snap.Editor == nil || snap.Editor.Color.Alpha != 0 {
		t.Fatalf("overlay became visible after selecting: %+v", snap.Editor)
	}
}

func TestBodyEditorNewlineIndent(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 POST 示例")
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "请求体编辑器")
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type(`{"a":1,`); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type(`"b":2`); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	raw := m.ws.ActiveRequest().Request.Body.Raw
	if !strings.Contains(raw, "\n  \"b\":2") {
		t.Fatalf("Enter did not indent inside the object: %q", raw)
	}

	// An opener followed by Enter splits the auto-closed brace.
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("{"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type(`"x":1`); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := m.ws.ActiveRequest().Request.Body.Raw; got != "{\n  \"x\":1\n}" {
		t.Fatalf("brace split mismatch: %q", got)
	}
}

func TestJSONTreeParseEncodeRoundTrip(t *testing.T) {
	raw := `{"z":1,"a":[true,false,null,1.5],"o":{"s":"中文","x":-2}}`
	seq := 0
	root, err := parseJSONTree(raw, &seq)
	if err != nil {
		t.Fatal(err)
	}
	if root.Kind != "object" || len(root.Children) != 3 || root.Children[0].Key != "z" {
		t.Fatalf("parse order wrong: %+v", root)
	}
	if root.Children[0].Kind != "integer" || root.Children[1].Kind != "array" {
		t.Fatalf("kinds wrong: %+v %+v", root.Children[0], root.Children[1])
	}
	if root.Children[1].Children[3].Kind != "number" || root.Children[2].Children[0].Value != "中文" {
		t.Fatalf("nested values wrong")
	}
	got := encodeJSONTree(root)
	var a, b any
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(got), &b); err != nil {
		t.Fatalf("encoded JSON invalid: %v\n%s", err, got)
	}
	// Encoded output is pretty and keeps the order of keys.
	if !strings.Contains(got, "\"z\": 1,\n  \"a\": [\n    true,") {
		t.Fatalf("encoding not pretty or order changed:\n%s", got)
	}
	// Empty input edits as an empty object.
	empty, err := parseJSONTree("  ", &seq)
	if err != nil || empty.Kind != "object" || len(empty.Children) != 0 {
		t.Fatalf("empty parse: %+v err=%v", empty, err)
	}
	if _, err := parseJSONTree("{bad", &seq); err == nil {
		t.Fatal("invalid JSON should fail")
	}
	if _, err := parseJSONTree(`{"a":1} extra`, &seq); err == nil {
		t.Fatal("trailing content should fail")
	}
	// Invalid numbers fall back to 0 rather than breaking the output.
	n := &jsonTree{Kind: "integer", Value: "abc"}
	if out := encodeJSONTree(n); out != "0" {
		t.Fatalf("invalid integer encoded as %q", out)
	}
}

func TestProjectMenuSwitchesModules(t *testing.T) {
	m, driver := openApp(t)
	if m.ws.ActiveProject() == nil || m.ws.ActiveProject().Name != "默认项目" {
		t.Fatalf("initial project = %+v", m.ws.Projects)
	}

	// Create a project through the title-bar menu.
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "新建项目…")
	clickLabel(t, driver, "名称")
	if err := driver.Type("电商项目"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if len(m.ws.Projects) != 2 || m.ws.ActiveProject().Name != "电商项目" {
		t.Fatalf("project not created: %+v active=%q", m.ws.Projects, m.ws.ActiveProjectID)
	}
	if len(m.ws.ActiveProject().Modules) != 0 || m.ws.ActiveModule() != nil {
		t.Fatalf("new project should start with no modules: %+v", m.ws.ActiveProject())
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "模块 示例" }); ok {
		t.Fatal("new project should not show the default project's modules")
	}
	waitFor(t, driver, "还没有模块", 2*time.Second)

	// A module created now belongs to the new project only.
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "新建模块…")
	clickLabel(t, driver, "名称")
	if err := driver.Type("商品"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if len(m.ws.ActiveProject().Modules) != 1 || m.ws.ActiveProject().Modules[0].Name != "商品" {
		t.Fatalf("module not in active project: %+v", m.ws.ActiveProject().Modules)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "模块 商品" }); !ok {
		t.Fatal("left module bar does not show the new project's module")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "模块 示例" }); ok {
		t.Fatal("left module bar leaked the other project's module")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 GET 示例" }); ok {
		t.Fatal("interface list should come from the active project's module")
	}

	// Switch back to the default project: the module bar and list follow.
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "默认项目")
	if m.ws.ActiveProject().Name != "默认项目" {
		t.Fatalf("switch failed: %q", m.ws.ActiveProject().Name)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "模块 示例" }); !ok {
		t.Fatal("default project module not shown after switching")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "模块 商品" }); ok {
		t.Fatal("other project module still shown after switching")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 GET 示例" }); !ok {
		t.Fatal("default project interfaces not shown after switching")
	}

	// The module menu lists only the active project's modules.
	clickLabel(t, driver, "当前模块")
	if _, ok := findHit(driver, func(l string) bool { return l == "商品" }); ok {
		t.Fatal("module menu leaked another project's module")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Switch to the second project, rename it, reorder it and delete it.
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "电商项目")
	if m.ws.ActiveModule() == nil || m.ws.ActiveModule().Name != "商品" {
		t.Fatalf("active module after switching to second project: %+v", m.ws.ActiveModule())
	}
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "重命名当前项目…")
	clickLabel(t, driver, "名称")
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("电商中台"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if m.ws.ActiveProject().Name != "电商中台" {
		t.Fatalf("rename project failed: %q", m.ws.ActiveProject().Name)
	}
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "上移当前项目")
	if m.ws.Projects[0].Name != "电商中台" {
		t.Fatalf("move project failed: %+v", m.ws.Projects)
	}
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "删除当前项目")
	clickLabel(t, driver, "删除")
	if len(m.ws.Projects) != 1 || m.ws.Projects[0].Name != "默认项目" || m.ws.ActiveProject().Name != "默认项目" {
		t.Fatalf("delete project failed: %+v active=%q", m.ws.Projects, m.ws.ActiveProjectID)
	}
}

func TestProjectTabsIndependentUI(t *testing.T) {
	m, driver := openApp(t)
	if len(m.ws.Tabs()) != 1 || m.ws.ActiveTabID() != m.ws.Tabs()[0] {
		t.Fatalf("initial tabs = %v active=%q", m.ws.Tabs(), m.ws.ActiveTabID())
	}

	// New project: its own tab set starts empty and no interface is shown.
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "新建项目…")
	clickLabel(t, driver, "名称")
	if err := driver.Type("项目B"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if len(m.ws.Tabs()) != 0 || m.ws.ActiveRequest() != nil {
		t.Fatalf("new project inherited tabs: %v active=%+v", m.ws.Tabs(), m.ws.ActiveRequest())
	}
	waitFor(t, driver, "没有打开的接口", 2*time.Second)
	waitFor(t, driver, "选择一个接口开始调试", 2*time.Second)
	if _, ok := findHit(driver, func(l string) bool { return l == "标签 GET 示例" }); ok {
		t.Fatal("other project's tab chip is visible")
	}

	// Module list shows full module names, not single-character icons.
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "新建模块…")
	clickLabel(t, driver, "名称")
	if err := driver.Type("订单模块"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if _, ok := findHit(driver, func(l string) bool { return l == "模块 订单模块" }); !ok {
		t.Fatal("module list does not show the full module name")
	}
	if !shows(driver, "订单模块") {
		t.Fatal("module name text not painted in the module column")
	}

	// A request created in project B opens a tab only in B.
	clickLabel(t, driver, "＋接口")
	clickLabel(t, driver, "名称")
	if err := driver.Type("B接口"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	bTab := m.ws.ActiveTabID()
	if len(m.ws.Tabs()) != 1 || bTab == "" || m.ws.ActiveRequest().Name != "B接口" {
		t.Fatalf("B tabs = %v active=%q", m.ws.Tabs(), bTab)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "标签 GET 示例" }); ok {
		t.Fatal("default project's tab visible in project B")
	}

	// Switch to 默认项目: its tab comes back; B's tab is hidden.
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "默认项目")
	if len(m.ws.Tabs()) != 1 || m.ws.ActiveRequest() == nil || m.ws.ActiveRequest().Name != "GET 示例" {
		t.Fatalf("default project tabs after switch = %v", m.ws.Tabs())
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "标签 B接口" }); ok {
		t.Fatal("other project's tab chip visible in default project")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "标签 GET 示例" }); !ok {
		t.Fatal("default project's tab chip missing after switch")
	}
	// Open a second tab in the default project.
	clickLabel(t, driver, "接口 POST 示例")
	postID := m.ws.ActiveTabID()
	if len(m.ws.Tabs()) != 2 || m.ws.ActiveRequest().Name != "POST 示例" {
		t.Fatalf("default tabs = %v", m.ws.Tabs())
	}

	// Switch to B and back: each project keeps its own tabs and active tab.
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "项目B")
	if len(m.ws.Tabs()) != 1 || m.ws.ActiveTabID() != bTab || m.ws.ActiveRequest().Name != "B接口" {
		t.Fatalf("B tabs not preserved: %v active=%q", m.ws.Tabs(), m.ws.ActiveTabID())
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "标签 GET 示例" }); ok {
		t.Fatal("default tab visible after switching to B")
	}
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "默认项目")
	if len(m.ws.Tabs()) != 2 || m.ws.ActiveTabID() != postID || m.ws.ActiveRequest().Name != "POST 示例" {
		t.Fatalf("default tabs not preserved: %v active=%q", m.ws.Tabs(), m.ws.ActiveTabID())
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "标签 B接口" }); ok {
		t.Fatal("B tab visible after switching back to default project")
	}
}

func hitBounds(t *testing.T, driver *app.Driver, label string) gfx.Rect {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	b, ok := findHit(driver, func(l string) bool { return l == label })
	if !ok {
		t.Fatalf("no control labeled %q; have: %s", label, hitLabels(driver))
	}
	return b
}

func dragOnto(t *testing.T, driver *app.Driver, fromLabel, toLabel string, lowerHalf bool) {
	t.Helper()
	from := hitBounds(t, driver, fromLabel)
	fx, fy := from.X+from.Width/2, from.Y+from.Height/2
	if err := driver.Press(fx, fy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(fx+14, fy+10); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	to := hitBounds(t, driver, toLabel)
	tx := to.X + to.Width/2
	ty := to.Y + to.Height*0.25
	if lowerHalf {
		ty = to.Y + to.Height*0.75
	}
	if err := driver.Move(tx, ty); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(tx, ty, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func childNames(items []*store.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Name
	}
	return out
}

func TestDragRequestReorderAndIntoFolder(t *testing.T) {
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	root := mod.Children("")
	getID, postID := root[0].ID, root[1].ID
	folder := m.ws.AddFolder(mod.ID, "", "分组")
	folderID := folder.ID
	inner := m.ws.AddRequest(mod.ID, folderID, "组内接口")
	innerID := inner.ID
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}

	// 1. Drag POST above GET to reorder within the module root.
	dragOnto(t, driver, "接口 POST 示例", "接口 GET 示例", false)
	got := childNames(mod.Children(""))
	if len(got) < 2 || got[0] != "POST 示例" || got[1] != "GET 示例" {
		t.Fatalf("after reorder root = %v", got)
	}
	if mod.FindItem(postID) == nil {
		t.Fatal("POST request lost during reorder")
	}

	// 2. Drag GET onto the folder row: it becomes a child of the folder.
	dragOnto(t, driver, "接口 GET 示例", "文件夹 分组", false)
	moved := mod.FindItem(getID)
	if moved == nil || moved.ParentID != folderID {
		t.Fatalf("GET not moved into folder: %+v", moved)
	}
	if got := childNames(mod.Children(folderID)); len(got) != 2 || got[0] != "组内接口" || got[1] != "GET 示例" {
		t.Fatalf("folder children after drop = %v", got)
	}
	for _, it := range mod.Children("") {
		if it.ID == getID {
			t.Fatal("GET still listed at root after moving into folder")
		}
	}

	// 3. Reorder inside the folder: drop 组内接口 below GET 示例.
	dragOnto(t, driver, "接口 组内接口", "接口 GET 示例", true)
	if got := childNames(mod.Children(folderID)); len(got) != 2 || got[0] != "GET 示例" || got[1] != "组内接口" {
		t.Fatalf("folder children after reorder = %v", got)
	}
	if mod.FindItem(innerID) == nil {
		t.Fatal("inner request lost during drag")
	}

	// 4. Drag GET back to the module root with the root drop zone.
	dragOnto(t, driver, "接口 GET 示例", "移到模块根目录", false)
	back := mod.FindItem(getID)
	if back == nil || back.ParentID != "" {
		t.Fatalf("GET not moved back to root: %+v", back)
	}
	rootAfter := childNames(mod.Children(""))
	if len(rootAfter) == 0 || rootAfter[len(rootAfter)-1] != "GET 示例" {
		t.Fatalf("root after moving back = %v", rootAfter)
	}
	if got := childNames(mod.Children(folderID)); len(got) != 1 || got[0] != "组内接口" {
		t.Fatalf("folder children after moving out = %v", got)
	}

	// 5. Dropping a request onto itself changes nothing.
	before := append([]string{}, childNames(mod.Children(""))...)
	dragOnto(t, driver, "接口 GET 示例", "接口 GET 示例", false)
	if got := childNames(mod.Children("")); strings.Join(got, "|") != strings.Join(before, "|") {
		t.Fatalf("self drop changed order: %v -> %v", before, got)
	}
}

func TestFolderClickCollapseExpand(t *testing.T) {
	m, driver := openApp(t)

	clickLabel(t, driver, "＋文件夹")
	clickLabel(t, driver, "名称")
	if err := driver.Type("目录A"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	clickLabel(t, driver, "文件夹 目录A")
	clickLabel(t, driver, "＋接口")
	clickLabel(t, driver, "名称")
	if err := driver.Type("接口A"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 接口A" }); !ok {
		t.Fatal("child request not shown after creating it inside the folder")
	}
	mod := m.ws.ActiveModule()
	var folderID string
	for _, it := range mod.Children("") {
		if it.Kind == store.KindFolder && it.Name == "目录A" {
			folderID = it.ID
		}
	}
	if folderID == "" || len(mod.Children(folderID)) != 1 {
		t.Fatalf("folder children = %v items=%+v", mod.Children(folderID), mod.Items)
	}

	// First click collapses the folder and hides its children.
	clickLabel(t, driver, "文件夹 目录A")
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 接口A" }); ok {
		t.Fatal("clicking the folder did not collapse it: child still shown")
	}
	// Second click expands it again.
	clickLabel(t, driver, "文件夹 目录A")
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 接口A" }); !ok {
		t.Fatal("clicking the collapsed folder did not expand it")
	}
	// Clicking the chevron area at the leading edge works the same way.
	b := hitBounds(t, driver, "文件夹 目录A")
	if err := driver.Click(b.X+12, b.Y+b.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 接口A" }); ok {
		t.Fatal("clicking the folder chevron did not collapse the folder")
	}
	if err := driver.Click(b.X+12, b.Y+b.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 接口A" }); !ok {
		t.Fatal("clicking the chevron again did not expand the folder")
	}
}

func TestTabsWrapAndStayCompact(t *testing.T) {
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	var lastID string
	for i := 0; i < 8; i++ {
		it := m.ws.AddRequest(mod.ID, "", fmt.Sprintf("长接口名称%d", i))
		it.Request.URL = "https://example.com/" + it.Name
		m.ws.OpenTab(it.ID)
		lastID = it.ID
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	first := hitBounds(t, driver, "标签 GET 示例")
	last := hitBounds(t, driver, "标签 长接口名称7")
	if first.Height > 32 {
		t.Fatalf("tab height too tall: %v", first.Height)
	}
	if env := hitBounds(t, driver, "当前环境"); env.Height != first.Height {
		t.Fatalf("environment select height %v should match tab height %v", env.Height, first.Height)
	}
	if last.Y <= first.Y+first.Height/2 {
		t.Fatalf("tabs did not wrap onto a new line: first=%+v last=%+v", first, last)
	}
	if last.X+last.Width > float32(driver.Snapshot().Width) || last.Y+last.Height > float32(driver.Snapshot().Height) {
		t.Fatalf("wrapped tab is outside the window: %+v", last)
	}
	clickLabel(t, driver, "标签 长接口名称7")
	if m.ws.ActiveTabID() != lastID {
		t.Fatalf("wrapped tab not clickable: active=%q want %q", m.ws.ActiveTabID(), lastID)
	}
}

func TestTabsSizeToContent(t *testing.T) {
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	it := m.ws.AddRequest(mod.ID, "", "B接口")
	it.Request.URL = "https://example.com/" + it.Name
	m.ws.OpenTab(it.ID)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	first := hitBounds(t, driver, "标签 GET 示例")
	second := hitBounds(t, driver, "标签 B接口")
	if second.X < first.X+first.Width {
		t.Fatalf("tabs overlap: first=%+v second=%+v", first, second)
	}
	settings := hitBounds(t, driver, "设置")
	if gap := settings.X - (second.X + second.Width); gap < 100 {
		t.Fatalf("tabs should keep their content width, not stretch to fill the bar: last=%+v settings=%+v", second, settings)
	}
}

func sendAndWaitNewResponse(t *testing.T, driver *app.Driver, m *model, reqID string) *httpclient.Response {
	t.Helper()
	prevHist := len(m.ws.History)
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[reqID]
		return len(m.ws.History) > prevHist && run != nil && !run.sending && run.resp != nil
	}, "new response", 3*time.Second)
	return m.runs[reqID].resp
}

func TestAuthInheritanceAndVariablePicker(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	// Add an environment variable used by module/folder auth.
	env := m.ws.ActiveEnvironment()
	env.Vars = append(env.Vars, store.Var{ID: "v_api_token", Key: "apiToken", Value: "tok-123", Enabled: true})
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}

	// 1. Configure module auth: Bearer token chosen from environment variables.
	clickLabel(t, driver, "当前模块")
	clickLabel(t, driver, "模块认证设置…")
	clickLabel(t, driver, "认证类型")
	clickLabel(t, driver, "Bearer Token")
	clickLabel(t, driver, "变量")
	clickLabel(t, driver, "{{apiToken}}")
	if m.authDraft.Token != "{{apiToken}}" {
		t.Fatalf("variable picker did not fill the field: %q", m.authDraft.Token)
	}
	clickLabel(t, driver, "保存")
	mod := m.ws.ActiveModule()
	if mod.Auth.Type != store.AuthBearer || mod.Auth.Token != "{{apiToken}}" {
		t.Fatalf("module auth not saved: %+v", mod.Auth)
	}

	// 2. The request selects inherit and uses the module's auth with the
	// environment variable resolved.
	clickLabel(t, driver, "接口 GET 示例")
	typeInto(t, driver, "URL", srv.URL+"/auth")
	clickLabel(t, driver, "认证")
	clickLabel(t, driver, "认证类型")
	clickLabel(t, driver, "继承上级")
	item := m.ws.ActiveRequest()
	if item.Request.Auth.Type != store.AuthInherit {
		t.Fatalf("request auth type = %q", item.Request.Auth.Type)
	}
	if !shows(driver, "继承自模块「示例」") || !shows(driver, "Bearer Token") || !shows(driver, "{{apiToken}}") {
		t.Fatalf("inherit summary missing; labels: %v", driver.Snapshot().Labels)
	}
	resp := sendAndWaitNewResponse(t, driver, m, item.ID)
	if !strings.Contains(string(resp.Body), `"auth":"Bearer tok-123"`) {
		t.Fatalf("server did not receive module inherited auth: %s", resp.Body)
	}

	// 3. Folder auth overrides the module auth.
	clickLabel(t, driver, "＋文件夹")
	clickLabel(t, driver, "名称")
	if err := driver.Type("用户"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	rightClickLabel(t, driver, "文件夹 用户")
	clickLabel(t, driver, "认证设置…")
	clickLabel(t, driver, "认证类型")
	clickLabel(t, driver, "Basic Auth")
	typeInto(t, driver, "用户名", "alice")
	clickLabelN(t, driver, "变量", 1)
	clickLabel(t, driver, "{{apiToken}}")
	if m.authDraft.Password != "{{apiToken}}" || m.authDraft.Username != "alice" {
		t.Fatalf("folder auth draft = %+v", m.authDraft)
	}
	clickLabel(t, driver, "保存")
	mod = m.ws.ActiveModule()
	var folderID string
	for _, it := range mod.Children("") {
		if it.Kind == store.KindFolder && it.Name == "用户" {
			folderID = it.ID
		}
	}
	folder := mod.FindItem(folderID)
	if folder == nil || folder.Auth == nil || folder.Auth.Type != store.AuthBasic {
		t.Fatalf("folder auth not saved: %+v", folder)
	}

	// Move the request into the folder by drag: its inherited auth becomes Basic.
	dragOnto(t, driver, "接口 GET 示例", "文件夹 用户", false)
	moved := m.ws.ActiveRequest()
	if moved == nil || moved.ParentID != folderID {
		t.Fatalf("request not moved into folder")
	}
	if m.ws.ActiveTabID() != item.ID {
		t.Fatalf("active tab changed unexpectedly: %q", m.ws.ActiveTabID())
	}
	resp = sendAndWaitNewResponse(t, driver, m, item.ID)
	basic := base64.StdEncoding.EncodeToString([]byte("alice:tok-123"))
	if !strings.Contains(string(resp.Body), `"auth":"Basic `+basic+`"`) {
		t.Fatalf("server did not receive folder inherited auth: %s", resp.Body)
	}

	// 4. An explicit request auth overrides the folder again.
	clickLabel(t, driver, "认证")
	clickLabel(t, driver, "认证类型")
	clickLabel(t, driver, "无认证")
	if got := m.ws.FindRequest(item.ID).Request.Auth.Type; got != store.AuthNone {
		t.Fatalf("request auth override = %q", got)
	}
	resp = sendAndWaitNewResponse(t, driver, m, item.ID)
	if !strings.Contains(string(resp.Body), `"auth":""`) {
		t.Fatalf("explicit none request still sent auth: %s", resp.Body)
	}
}

func typeIntoN(t *testing.T, driver *app.Driver, label, text string, n int) {
	t.Helper()
	clickLabelN(t, driver, label, n)
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatalf("select all in %q #%d: %v", label, n, err)
	}
	if err := driver.Type(text); err != nil {
		t.Fatalf("type into %q #%d: %v", label, n, err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestPrePostOperationsUI(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	// Give the operations editor more vertical room so all cards are visible.
	m.respSplit.Pos = 640
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	item := m.ws.ActiveRequest()
	typeInto(t, driver, "URL", srv.URL+"/pre?t={{who}}")

	// Pre operations: a variable step and a script.
	clickLabel(t, driver, "脚本")
	clickLabel(t, driver, "＋ 变量设置")
	typeInto(t, driver, "变量名", "who")
	typeInto(t, driver, "变量值", "{{preToken}}-x")
	clickLabelN(t, driver, "＋ 脚本", 0)
	preScript := `pm.variables.set("preToken", "tok-pre"); pm.request.headers.upsert("X-Custom", "from-pre"); console.log("pre ok");`
	typeInto(t, driver, "前置脚本", preScript)
	if len(item.Request.PreOps) != 2 || item.Request.PreOps[1].Script != preScript {
		t.Fatalf("pre ops = %+v", item.Request.PreOps)
	}

	// Post operations: two structured assertions, one extract, one script.
	scrollUntilHitCount(t, driver, "＋ 断言", 1)
	clickLabel(t, driver, "＋ 断言") // status equals 200 (defaults)
	scrollUntilHitCount(t, driver, "＋ 断言", 1)
	clickLabel(t, driver, "＋ 断言")
	scrollUntilHitCount(t, driver, "断言对象", 2)
	clickLabelN(t, driver, "断言对象", 1)
	clickLabel(t, driver, "响应 JSON")
	typeInto(t, driver, "JSON 路径", "ok")
	scrollUntilHitCount(t, driver, "期望值", 2)
	typeIntoN(t, driver, "期望值", "true", 1)

	scrollUntilHitCount(t, driver, "＋ 提取变量", 1)
	clickLabel(t, driver, "＋ 提取变量")
	scrollUntilHitCount(t, driver, "提取表达式", 1)
	typeInto(t, driver, "提取表达式", "method")
	typeInto(t, driver, "变量名", "lastMethod")

	scrollUntilHitCount(t, driver, "＋ 脚本", 2)
	clickLabelN(t, driver, "＋ 脚本", 1)
	scrollUntilHitCount(t, driver, "后置脚本", 1)
	postScript := `pm.test("脚本断言成功", function () { pm.expect(pm.response.json().ua).to.equal("VivaAPI/1.0"); }); pm.environment.set("respMethod", pm.response.json().method); console.log("post ok"); pm.test("脚本断言失败", function () { pm.expect(pm.response.code).to.equal(201); });`
	typeInto(t, driver, "后置脚本", postScript)
	if len(item.Request.PostOps) != 4 {
		t.Fatalf("post ops = %+v", item.Request.PostOps)
	}

	// Send: pre operations resolve the URL/header and post operations run.
	resp := sendAndWaitNewResponse(t, driver, m, item.ID)
	if resp.Error != "" {
		t.Fatalf("send error: %s", resp.Error)
	}
	body := string(resp.Body)
	if !strings.Contains(body, `"path":"/pre?t=tok-pre-x"`) {
		t.Fatalf("pre variables not applied to URL: %s", body)
	}
	if !strings.Contains(body, `"header":"from-pre"`) {
		t.Fatalf("pre script header not applied: %s", body)
	}
	run := m.runs[item.ID]
	if len(run.assertions) != 4 {
		t.Fatalf("assertions = %+v", run.assertions)
	}
	passed := 0
	for _, a := range run.assertions {
		if a.Passed {
			passed++
		}
	}
	if passed != 3 {
		t.Fatalf("passed = %d, assertions=%+v", passed, run.assertions)
	}
	if len(run.extracts) != 1 || !run.extracts[0].OK || run.extracts[0].VarName != "lastMethod" || run.extracts[0].Value != "GET" {
		t.Fatalf("extracts = %+v", run.extracts)
	}
	if envVarValue(m, "lastMethod") != "GET" || envVarValue(m, "respMethod") != "GET" {
		t.Fatalf("env vars not updated: lastMethod=%q respMethod=%q", envVarValue(m, "lastMethod"), envVarValue(m, "respMethod"))
	}
	waitFor(t, driver, "断言 3/4", 2*time.Second)
	waitFor(t, driver, "提取 1", 2*time.Second)
	waitFor(t, driver, "200 OK", 2*time.Second)

	// Test results tab shows assertions, extracted variables and logs.
	m.respSplit.Pos = 280
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "测试")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"断言 3 / 4 通过",
		"状态码 等于 200",
		"JSON ok 等于 true",
		"脚本断言成功",
		"脚本断言失败",
		"expected 200 to equal 201",
		"lastMethod = GET",
		"pre ok",
		"post ok",
	} {
		if !shows(driver, want) {
			t.Fatalf("test results missing %q; labels: %v", want, driver.Snapshot().Labels)
		}
	}
	// Operations persist in the workspace.
	m.flushSave()
	reloaded, err := store.Load(m.path, m.secrets)
	if err != nil {
		t.Fatal(err)
	}
	rq := reloaded.FindRequest(item.ID)
	if rq == nil || len(rq.Request.PreOps) != 2 || len(rq.Request.PostOps) != 4 {
		t.Fatalf("operations not persisted: %+v", rq)
	}
}

func TestPreScriptErrorAbortsRequest(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	clickLabel(t, driver, "脚本")
	clickLabelN(t, driver, "＋ 脚本", 0)
	typeInto(t, driver, "前置脚本", `throw new Error("pre boom")`)
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && !run.sending && run.resp != nil && strings.Contains(run.resp.Error, "pre boom")
	}, "pre script error recorded", 2*time.Second)
	if len(m.ws.History) == 0 || !strings.Contains(m.ws.History[0].Error, "前置操作失败") {
		t.Fatalf("history = %+v", m.ws.History)
	}
	if !strings.Contains(m.ws.History[0].Error, "pre boom") {
		t.Fatalf("history error = %q", m.ws.History[0].Error)
	}
	waitFor(t, driver, "前置操作失败", 2*time.Second)
}

func TestCaseTabsMultiOpenSendAndManage(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 GET 示例")
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL + "/interface"
	item.Cases = []store.Case{
		{ID: "case_ok", Name: "成功", Request: store.Request{
			Method: "GET", URL: srv.URL + "/case?x=1",
			Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthInherit},
		}},
		{ID: "case_two", Name: "第二组", Request: store.Request{
			Method: "GET", URL: srv.URL + "/case?y=2",
			Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthInherit},
		}},
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}

	// Cases live under the request row and start collapsed.
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 成功" }); ok {
		t.Fatal("cases should be collapsed by default")
	}
	// Searching for a case name reveals the matching case even while collapsed.
	m.ifaceSearch = "成功"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 成功" }); !ok {
		t.Fatalf("search did not reveal matching case: %s", hitLabels(driver))
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 第二组" }); ok {
		t.Fatal("search revealed a non-matching case")
	}
	m.ifaceSearch = ""
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 成功" }); ok {
		t.Fatal("cases should collapse again after clearing search")
	}
	clickLabel(t, driver, "展开用例 GET 示例")
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 成功" }); !ok {
		t.Fatalf("cases did not expand: %s", hitLabels(driver))
	}

	// Clicking a case opens its own tab without sending and without changing
	// the interface's stored request.
	beforeTabs := len(m.ws.TabList())
	clickLabel(t, driver, "用例 成功")
	tab := m.ws.CurrentTab()
	if tab == nil || tab.CaseID != "case_ok" || tab.ItemID != item.ID || len(m.ws.TabList()) != beforeTabs+1 {
		t.Fatalf("case tab not opened: tab=%+v tabs=%+v", tab, m.ws.TabList())
	}
	if m.runs[tab.ID] != nil {
		t.Fatalf("opening a case tab sent it automatically: %+v", m.runs[tab.ID])
	}
	if item.Request.URL != srv.URL+"/interface" {
		t.Fatalf("opening a case tab overwrote the interface: %q", item.Request.URL)
	}
	if !shows(driver, "当前用例") {
		t.Fatalf("case banner missing: %v", driver.Snapshot().Labels)
	}

	// Editing in a case tab changes the case, not the interface.
	typeInto(t, driver, "URL", srv.URL+"/case-edited?x=1")
	if item.Request.URL != srv.URL+"/interface" {
		t.Fatalf("editing a case changed the interface: %q", item.Request.URL)
	}
	if item.Cases[0].Request.URL != srv.URL+"/case-edited?x=1" {
		t.Fatalf("case edit not saved to case: %+v", item.Cases[0].Request)
	}

	// Only pressing 发送 invokes the case; the response belongs to this tab.
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[tab.ID]
		return run != nil && !run.sending && run.resp != nil
	}, "case tab response", 3*time.Second)
	run := m.runs[tab.ID]
	if run.caseName != "成功" || !strings.Contains(string(run.resp.Body), "/case-edited?x=1") {
		t.Fatalf("case tab was not sent: caseName=%q body=%s", run.caseName, run.resp.Body)
	}
	if item.Request.URL != srv.URL+"/interface" {
		t.Fatalf("sending a case tab overwrote the interface: %q", item.Request.URL)
	}
	if !shows(driver, "用例：成功") {
		t.Fatalf("response does not show the invoked case: %v", driver.Snapshot().Labels)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "标签 GET 示例 / 成功" }); !ok {
		t.Fatalf("case tab chip missing: %s", hitLabels(driver))
	}

	// Switching back to the interface keeps the case tab open.
	clickLabel(t, driver, "打开接口标签")
	if m.ws.CurrentTab() == nil || m.ws.CurrentTab().CaseID != "" {
		t.Fatalf("interface tab not active: %+v", m.ws.CurrentTab())
	}
	if len(m.ws.TabList()) != beforeTabs+1 {
		t.Fatalf("case tab was closed when switching back: %+v", m.ws.TabList())
	}

	// Opening a second case gives it its own tab too.
	clickLabel(t, driver, "用例 第二组")
	tab2 := m.ws.CurrentTab()
	if tab2 == nil || tab2.CaseID != "case_two" || tab2.ItemID != item.ID || len(m.ws.TabList()) != beforeTabs+2 {
		t.Fatalf("second case tab not opened: tab=%+v", tab2)
	}
	if m.runs[tab2.ID] != nil {
		t.Fatal("second case tab was sent automatically")
	}

	// Clicking the request row returns to the interface tab; case tabs stay.
	clickLabel(t, driver, "接口 GET 示例")
	if m.ws.CurrentTab().CaseID != "" || len(m.ws.TabList()) != beforeTabs+2 {
		t.Fatalf("request row did not switch to interface tab: %+v", m.ws.TabList())
	}

	// Save the interface's current request as a new case.
	typeInto(t, driver, "URL", srv.URL+"/saved")
	rightClickLabel(t, driver, "接口 GET 示例")
	clickLabel(t, driver, "保存当前请求为用例…")
	if !shows(driver, "保存为用例") {
		t.Fatalf("save case dialog did not open")
	}
	clickLabel(t, driver, "确定")
	if len(item.Cases) != 3 || item.Cases[2].Name != "用例 3" || item.Cases[2].Request.URL != srv.URL+"/saved" {
		t.Fatalf("new case not saved: %+v", item.Cases)
	}
	if !shows(driver, "用例 3") {
		t.Fatalf("saved case not shown under request: %v", driver.Snapshot().Labels)
	}

	// Overwrite a case with the interface request, then rename it.
	rightClickLabel(t, driver, "用例 成功")
	clickLabel(t, driver, "用接口请求覆盖此用例")
	if item.Cases[0].Request.URL != srv.URL+"/saved" || item.Request.URL != srv.URL+"/saved" {
		t.Fatalf("overwrite failed: case=%q interface=%q", item.Cases[0].Request.URL, item.Request.URL)
	}
	rightClickLabel(t, driver, "用例 成功")
	clickLabel(t, driver, "重命名")
	typeInto(t, driver, "名称", "改过的用例")
	clickLabel(t, driver, "确定")
	if item.Cases[0].Name != "改过的用例" || !shows(driver, "改过的用例") {
		t.Fatalf("rename failed: %+v", item.Cases)
	}

	// Multi-open: a second tab for the same case and an extra interface tab.
	tabsBefore := len(m.ws.TabList())
	rightClickLabel(t, driver, "用例 改过的用例")
	clickLabel(t, driver, "在新标签页中打开")
	if len(m.ws.TabList()) != tabsBefore+1 || m.ws.CurrentTab().CaseID != "case_ok" {
		t.Fatalf("multi-open case failed: %+v", m.ws.TabList())
	}
	rightClickLabel(t, driver, "接口 GET 示例")
	clickLabel(t, driver, "在新标签页中打开")
	if len(m.ws.TabList()) != tabsBefore+2 || m.ws.CurrentTab().CaseID != "" {
		t.Fatalf("multi-open interface failed: %+v", m.ws.TabList())
	}
	// Make the interface snapshot keep /unchanged, then call the renamed case.
	typeInto(t, driver, "URL", srv.URL+"/unchanged")
	clickLabel(t, driver, "用例 改过的用例")
	caseTab := m.ws.CurrentTab()
	if caseTab == nil || caseTab.CaseID != "case_ok" {
		t.Fatalf("renamed case tab not focused: %+v", caseTab)
	}
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[caseTab.ID]
		return run != nil && !run.sending && run.resp != nil && run.caseName == "改过的用例"
	}, "renamed case response", 3*time.Second)
	run = m.runs[caseTab.ID]
	if !strings.Contains(string(run.resp.Body), "/saved") || item.Request.URL != srv.URL+"/unchanged" {
		t.Fatalf("renamed case call wrong: body=%s interface=%q", run.resp.Body, item.Request.URL)
	}

	// Deleting a case closes its tabs; the remaining tab data stays valid.
	rightClickLabel(t, driver, "用例 第二组")
	clickLabel(t, driver, "删除")
	if !shows(driver, "删除用例「第二组」？") {
		t.Fatalf("delete confirm missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "删除")
	if len(item.Cases) != 2 || item.Cases[0].Name != "改过的用例" || item.Cases[1].Name != "用例 3" {
		t.Fatalf("delete failed: %+v", item.Cases)
	}
	for _, tb := range m.ws.TabList() {
		if tb.CaseID == "case_two" {
			t.Fatalf("deleted case tab still open: %+v", m.ws.TabList())
		}
	}

	// Cases and tabs persist with the workspace.
	m.saver.flushNow()
	loaded, err := store.Load(m.path, store.NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	litem := loaded.FindRequest(item.ID)
	if litem == nil || len(litem.Cases) != 2 || litem.Request.URL != srv.URL+"/unchanged" || litem.Cases[0].Request.URL != srv.URL+"/saved" {
		t.Fatalf("cases not persisted: %+v", litem)
	}
	if len(loaded.TabList()) < 3 {
		t.Fatalf("tabs not persisted: %+v", loaded.TabList())
	}
}

func TestEnvManagerSearchAndDuplicate(t *testing.T) {
	m, driver := openApp(t)
	orig := m.ws.ActiveEnvironment()
	orig.Vars = []store.Var{
		{ID: "v1", Key: "alpha", Value: "one", Enabled: true},
		{ID: "v2", Key: "beta", Value: "two", Enabled: true},
	}
	clickLabel(t, driver, "当前环境")
	clickLabel(t, driver, "管理环境…")
	clickLabel(t, driver, "环境变量")
	if !shows(driver, "共 2 个 · 启用 2 个") {
		t.Fatalf("variable summary missing: %v", driver.Snapshot().Labels)
	}
	typeInto(t, driver, "搜索变量", "beta")
	if _, ok := findHit(driver, func(l string) bool { return l == "搜索变量" }); !ok {
		t.Fatalf("search field missing")
	}
	clickLabel(t, driver, "复制环境")
	if len(m.ws.Environments) != 2 {
		t.Fatalf("environments = %d", len(m.ws.Environments))
	}
	if m.ws.ActiveEnvID != orig.ID {
		t.Fatalf("duplicate changed active environment: %q", m.ws.ActiveEnvID)
	}
	copyEnv := m.ws.FindEnvironment(m.envEditID)
	if copyEnv == nil || copyEnv.ID == orig.ID || copyEnv.Name != orig.Name+" 副本" || len(copyEnv.Vars) != 2 {
		t.Fatalf("copied environment = %+v", copyEnv)
	}
	if copyEnv.Vars[0].ID == "v1" || copyEnv.Vars[0].Key != "alpha" || copyEnv.Vars[1].Value != "two" {
		t.Fatalf("copied variables = %+v", copyEnv.Vars)
	}
	clickLabel(t, driver, "关闭")
}

func TestDeleteRequiresConfirmation(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.Params = []store.KV{{ID: "row1", Key: "q", Value: "1", Type: store.ParamString, Enabled: true}}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// Parameter row deletion arms on the first press, without a dialog, and
	// removes the row on the second.
	clickLabel(t, driver, "删除")
	if shows(driver, "删除参数「q」？") {
		t.Fatal("row delete must not open a dialog")
	}
	if len(item.Request.Params) != 1 {
		t.Fatal("param row deleted on the first press")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "确认" }); !ok {
		t.Fatalf("armed delete button missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "确认")
	if len(item.Request.Params) != 0 {
		t.Fatalf("param row not deleted on the second press: %+v", item.Request.Params)
	}

	// Environment deletion asks first too.
	before := len(m.ws.Environments)
	clickLabel(t, driver, "当前环境")
	clickLabel(t, driver, "管理环境…")
	clickLabel(t, driver, "删除环境")
	if !shows(driver, "删除环境「") {
		t.Fatalf("environment delete confirm missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "取消")
	if len(m.ws.Environments) != before {
		t.Fatal("cancel still deleted the environment")
	}
	clickLabel(t, driver, "删除环境")
	clickLabel(t, driver, "删除")
	if len(m.ws.Environments) != before-1 {
		t.Fatalf("environment not deleted after confirm: %d", len(m.ws.Environments))
	}
	clickLabel(t, driver, "关闭")
}

func TestTabPinAndTabContextMenu(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 POST 示例")
	mod := m.ws.ActiveModule()
	c := m.ws.AddRequest(mod.ID, "", "第三接口")
	m.openRequest(c.ID)
	d := m.ws.AddRequest(mod.ID, "", "第四接口")
	m.openRequest(d.ID)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if len(m.ws.TabList()) != 4 {
		t.Fatalf("tabs = %+v", m.ws.TabList())
	}

	// Pin the GET tab: its close button disappears and it cannot be closed.
	rightClickLabel(t, driver, "标签 GET 示例")
	clickLabel(t, driver, "固定标签")
	getID := m.ws.ActiveModule().Items[0].ID
	getTab := m.ws.ActiveProject().FindTab(getID)
	if getTab == nil || !getTab.Pinned {
		t.Fatalf("tab not pinned: %+v", getTab)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "关闭 GET 示例" }); ok {
		t.Fatal("pinned tab should not show a close button")
	}
	if m.closeTab(getID) || m.ws.ActiveProject().FindTab(getID) == nil {
		t.Fatal("pinned tab was closed")
	}

	// Close right of 第三接口 removes 第四接口.
	rightClickLabel(t, driver, "标签 第三接口")
	clickLabel(t, driver, "关闭右侧")
	if len(m.ws.TabList()) != 3 {
		t.Fatalf("close right failed: %+v", m.ws.TabList())
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "标签 第四接口" }); ok {
		t.Fatal("right tab still open")
	}

	// Close left of 第三接口 closes POST but keeps the pinned GET.
	rightClickLabel(t, driver, "标签 第三接口")
	clickLabel(t, driver, "关闭左侧")
	if len(m.ws.TabList()) != 2 || m.ws.ActiveProject().Tabs[0].ID != getID {
		t.Fatalf("close left failed: %+v", m.ws.TabList())
	}

	// Close others from the pinned tab closes 第三接口.
	rightClickLabel(t, driver, "标签 GET 示例")
	clickLabel(t, driver, "关闭其他")
	if len(m.ws.TabList()) != 1 || m.ws.ActiveProject().Tabs[0].ID != getID {
		t.Fatalf("close others failed: %+v", m.ws.TabList())
	}

	// Unpin and close through the close button.
	rightClickLabel(t, driver, "标签 GET 示例")
	clickLabel(t, driver, "取消固定标签")
	if m.ws.ActiveProject().FindTab(getID).Pinned {
		t.Fatal("tab still pinned")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "关闭 GET 示例" }); !ok {
		t.Fatal("close button missing after unpin")
	}
	clickLabel(t, driver, "关闭 GET 示例")
	if len(m.ws.TabList()) != 0 {
		t.Fatalf("close failed: %+v", m.ws.TabList())
	}
}

func TestProjectExportImportApply(t *testing.T) {
	m, driver := openApp(t)
	src := m.ws.ActiveProject()
	src.Modules[0].Items = append(src.Modules[0].Items, store.Item{
		Kind: store.KindRequest, ID: store.NewID("req"), Name: "导出接口",
		Request: &store.Request{Method: "GET", URL: "https://example.com/export", Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthInherit}},
	})
	data, err := importer.ExportProject(*src, m.ws.Environments, m.ws.Globals)
	if err != nil {
		t.Fatal(err)
	}
	before := len(m.ws.Projects)
	m.applyProjectImport(data, "demo.vivaapi-project.json")
	if len(m.ws.Projects) != before+1 {
		t.Fatalf("project not imported: %d", len(m.ws.Projects))
	}
	got := m.ws.ActiveProject()
	if got.ID == src.ID || got.Name != src.Name+" (2)" || len(got.Modules) != len(src.Modules) {
		t.Fatalf("imported project = %+v", got)
	}
	if len(got.Tabs) != 0 || m.ws.ActiveTabKey() != "" || m.ws.ActiveModule() == nil {
		t.Fatalf("imported project tabs/module wrong: %+v module=%+v", got.Tabs, m.ws.ActiveModule())
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// Project menu exposes export and import project actions.
	clickLabel(t, driver, "当前项目")
	if _, ok := findHit(driver, func(l string) bool { return l == "导出当前项目…" }); !ok {
		t.Fatalf("export project menu item missing: %s", hitLabels(driver))
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "导入项目…" }); !ok {
		t.Fatalf("import project menu item missing: %s", hitLabels(driver))
	}
	// Importing an invalid file reports failure and leaves projects intact.
	n := len(m.ws.Projects)
	m.applyProjectImport([]byte(`{"hello":"world"}`), "bad.json")
	if len(m.ws.Projects) != n {
		t.Fatal("invalid project file changed projects")
	}
}

func TestJSONHighlighterUsesDifferentColors(t *testing.T) {
	theme := gfx.LightTheme()
	hl := makeJSONHighlighter(theme)
	line := `  "name": "VivaAPI", "count": 12, "ok": true, "none": null`
	runs := hl("json", line, nil)
	colorOf := func(sub string) (gfx.Color, bool) {
		idx := strings.Index(line, sub)
		for _, r := range runs {
			if r.Start <= idx && idx < r.End {
				return r.Color, true
			}
		}
		return gfx.Color{}, false
	}
	keyColor, _ := colorOf(`"name"`)
	valColor, _ := colorOf(`"VivaAPI"`)
	numColor, _ := colorOf(`12`)
	boolColor, _ := colorOf(`true`)
	if keyColor == valColor {
		t.Fatalf("JSON key and string value share the same color: %+v", keyColor)
	}
	if keyColor != theme.Info || valColor != theme.Success || numColor != theme.Warning || boolColor != theme.Primary {
		t.Fatalf("unexpected JSON colors: key=%+v val=%+v num=%+v bool=%+v", keyColor, valColor, numColor, boolColor)
	}
	// A colon inside a string value must not turn it into a key.
	runs2 := hl("json", `"url": "https://a:b"`, nil)
	idx := strings.Index(`"url": "https://a:b"`, `"https://a:b"`)
	for _, r := range runs2 {
		if r.Start <= idx && idx < r.End && r.Color != theme.Success {
			t.Fatalf("string value with colon miscolored: %+v", r)
		}
	}
}

func TestResponseContentSelectableAndCopyable(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	typeInto(t, driver, "URL", srv.URL+"/select?x=1")
	clickLabel(t, driver, "发送")
	item := m.ws.ActiveRequest()
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && !run.sending && run.resp != nil
	}, "response", 3*time.Second)
	if item == nil {
		t.Fatal("no active request")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	b, ok := findHit(driver, func(l string) bool { return l == "响应美化内容" })
	if !ok {
		t.Fatalf("response text view hit missing: %s", hitLabels(driver))
	}
	// Drag-select across the response text.
	x1, y1 := b.X+22, b.Y+18
	x2, y2 := b.X+b.Width-40, b.Y+44
	if err := driver.Press(x1, y1, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x1+4, y1+2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x2, y2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(x2, y2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m.respView.Has() {
		t.Fatal("drag did not select response text")
	}
	selected := m.respView.Text()
	if selected == "" || !strings.Contains(selected, `"`) {
		t.Fatalf("selected text = %q", selected)
	}
	// Primary+C copies the selection.
	if _, err := driver.ShortcutChord(ui.Primary, 'c'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != selected {
		t.Fatalf("clipboard = %q, want %q", got, selected)
	}
	// Select all covers the whole response.
	m.respView.SelectAll()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	all := m.respView.Text()
	if !strings.Contains(all, `"ok"`) || !strings.Contains(all, `"/select?x=1"`) {
		t.Fatalf("select-all text wrong: %q", all)
	}
}

func TestResponseTestTabKeepsSidebarWidth(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	typeInto(t, driver, "URL", srv.URL+"/logs")
	item.Request.PostOps = append(item.Request.PostOps, store.PostOperation{
		ID: "op-long-log", Kind: store.PostOpScript, Enabled: true,
		Script: `console.log("` + strings.Repeat("长日志", 200) + `"); console.log("短日志");`,
	})
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	before := hitBounds(t, driver, "搜索接口")
	sendAndWaitNewResponse(t, driver, m, item.ID)
	clickLabel(t, driver, "测试")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	after := hitBounds(t, driver, "搜索接口")
	if after.Width != before.Width || after.Width < 150 {
		t.Fatalf("sidebar squeezed by test tab: before=%v after=%v", before, after)
	}
	if !shows(driver, "短日志") {
		t.Fatalf("test tab content missing")
	}
}

func TestResponseActualRequestTabAndCurl(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	env := m.ws.ActiveEnvironment()
	env.Vars = append(env.Vars, store.Var{ID: "v_actual_tok", Key: "apiToken", Value: "tok-321", Enabled: true})
	item := m.ws.ActiveRequest()
	item.Request.Method = "POST"
	item.Request.URL = srv.URL + "/actual?x={{apiToken}}"
	item.Request.Headers = append(item.Request.Headers, store.KV{ID: "h_actual", Key: "X-Test", Value: "{{apiToken}}", Enabled: true})
	item.Request.Auth = store.Auth{Type: store.AuthBearer, Token: "{{apiToken}}"}
	item.Request.Body = store.Body{Type: store.BodyJSON, Raw: `{"user":"{{apiToken}}"}`}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	resp := sendAndWaitNewResponse(t, driver, m, item.ID)
	if resp.Error != "" || resp.Actual == nil {
		t.Fatalf("send failed or actual missing: err=%q actual=%+v", resp.Error, resp.Actual)
	}
	clickLabel(t, driver, "实际请求")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(m.respLines, "\n")
	for _, want := range []string{
		"POST " + srv.URL + "/actual?x=tok-321",
		"Authorization: Bearer tok-321",
		"X-Test: tok-321",
		"Content-Type: application/json",
		`{"user":"tok-321"}`,
		curlPostPrefix(),
		"-H 'Authorization: Bearer tok-321'",
		`--data-raw '{"user":"tok-321"}'`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("actual request view missing %q:\n%s", want, text)
		}
	}
	clickLabel(t, driver, "复制 cURL")
	if got := driver.Clipboard(); got != resp.Actual.Curl || !strings.Contains(got, curlPostPrefix()) {
		t.Fatalf("clipboard cURL = %q", got)
	}
	clickLabel(t, driver, "复制 URL")
	if got := driver.Clipboard(); got != srv.URL+"/actual?x=tok-321" {
		t.Fatalf("clipboard URL = %q", got)
	}
}

func TestBodyEditorMouseSelectionAcrossLines(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.Body = store.Body{Type: store.BodyJSON, Raw: "{\n  \"name\": \"value\",\n  \"ok\": true,\n  \"items\": [1, 2, 3]\n}"}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "请求体")
	b := hitBounds(t, driver, "请求体编辑器")
	// Click the second line: the caret moves there instead of staying at the end.
	if err := driver.Click(b.X+120, b.Y+40); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	caret := m.bodyDoc.Caret()
	if caret <= 2 || caret >= 40 {
		t.Fatalf("click did not move caret to line 2: %d", caret)
	}
	// Drag from line 2 down to the last field: the selection spans lines.
	if err := driver.Press(b.X+120, b.Y+40, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(b.X+200, b.Y+80); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(b.X+200, b.Y+80, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	sel := m.bodyDoc.Selection()
	if sel.End-sel.Start < 12 {
		t.Fatalf("drag selection stayed on one line: %+v", sel)
	}
	runes := []rune(m.bodyDoc.String())
	if sel.End > len(runes) {
		t.Fatalf("selection out of range: %+v", sel)
	}
	if !strings.Contains(string(runes[sel.Start:sel.End]), "\n") {
		t.Fatalf("drag selection did not cross a line break: %q", string(runes[sel.Start:sel.End]))
	}
}

func TestRestoresLastInterfaceAndRequestTab(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 POST 示例")
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "结构")
	if m.reqTab != "请求体" || m.ws.UI.ReqTab != "请求体" || m.jsonView != "结构" || m.ws.UI.JSONView != "结构" {
		t.Fatalf("view tabs not remembered after click: req=%q(saved %q) json=%q(saved %q)", m.reqTab, m.ws.UI.ReqTab, m.jsonView, m.ws.UI.JSONView)
	}
	// Simulate closing the window: the close hook flushes the state immediately.
	config(m).OnClosed()
	reloaded, err := store.Load(m.path, store.NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.UI.ReqTab != "请求体" || reloaded.UI.JSONView != "结构" {
		t.Fatalf("saved view state = %+v", reloaded.UI)
	}
	if got := reloaded.ActiveRequest(); got == nil || got.Name != "POST 示例" {
		t.Fatalf("saved active interface = %+v", got)
	}
	m2 := newModel(m.path, store.NewMemorySecrets())
	if m2.reqTab != "请求体" || m2.jsonView != "结构" {
		t.Fatalf("restored view state = req %q json %q", m2.reqTab, m2.jsonView)
	}
	if got := m2.ws.ActiveRequest(); got == nil || got.Name != "POST 示例" {
		t.Fatalf("restored active interface = %+v", got)
	}
	// Unknown saved values fall back to the defaults.
	m2.ws.UI.ReqTab = "不存在"
	raw := marshalWorkspace(m2.ws)
	if err := os.WriteFile(m.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	m3 := newModel(m.path, store.NewMemorySecrets())
	if m3.reqTab != "请求体" {
		t.Fatalf("invalid reqTab fallback for POST = %q, want 请求体", m3.reqTab)
	}
}

func TestJSONStructureLongTextWraps(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 POST 示例")
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "结构")
	item := m.ws.ActiveRequest()
	item.Request.Body.Raw = `{"note":"` + strings.Repeat("这是一段需要完整显示的长文本内容，", 6) + `","multi":"first line\nsecond line"}` + "\n"
	m.respSplit.Pos = 560
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var fields []gfx.Rect
	for _, h := range driver.Snapshot().Hits {
		if h.Label == "字段值" {
			fields = append(fields, h.Bounds)
		}
	}
	if len(fields) < 2 {
		t.Fatalf("value fields = %d", len(fields))
	}
	if fields[0].Height < 60 {
		t.Fatalf("long text field stayed on one line: height=%v", fields[0].Height)
	}
	if fields[1].Height < 50 || fields[1].Height >= fields[0].Height {
		t.Fatalf("multiline text field height = %v (long=%v)", fields[1], fields[0])
	}
	if !shows(driver, "first line") || !shows(driver, "second line") {
		t.Fatalf("multiline field text not visible: %v", driver.Snapshot().Labels)
	}
}

func TestLocateActiveTabInSidebar(t *testing.T) {
	m, driver := openApp(t)
	proj := m.ws.ActiveProject()
	firstMod := proj.Modules[0].ID
	smsMod := store.Module{ID: "mod_sms", Name: "短信模块", Auth: store.Auth{Type: store.AuthNone}}
	var items []store.Item
	for i := 0; i < 30; i++ {
		items = append(items, store.Item{
			Kind: store.KindRequest, ID: fmt.Sprintf("req_pad_%d", i), Name: fmt.Sprintf("占位接口 %d", i),
			Request: &store.Request{Method: "GET", URL: "https://example.com", Auth: store.Auth{Type: store.AuthInherit}},
		})
	}
	items = append(items,
		store.Item{Kind: store.KindFolder, ID: "fld_sms", Name: "短信文件夹"},
		store.Item{
			Kind: store.KindRequest, ID: "req_sms", Name: "短信接口", ParentID: "fld_sms",
			Request: &store.Request{Method: "POST", URL: "https://example.com/sms", Auth: store.Auth{Type: store.AuthInherit}},
		},
	)
	smsMod.Items = items
	proj.Modules = append(proj.Modules, smsMod)
	m.openRequest("req_sms")
	m.ws.ActiveModuleID = firstMod
	m.collapsed["fld_sms"] = true
	m.ifaceSearch = "不匹配的搜索"
	m.sideTab = "历史"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "定位接口")
	waitUntil(t, driver, func() bool {
		return m.locateItemID == "" && m.locatePhase == 0
	}, "locate active request", 2*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.ws.ActiveModuleID != "mod_sms" {
		t.Fatalf("active module = %q, want mod_sms", m.ws.ActiveModuleID)
	}
	if m.sideTab != "接口" || m.ifaceSearch != "" {
		t.Fatalf("sidebar state after locate: tab=%q search=%q", m.sideTab, m.ifaceSearch)
	}
	if m.collapsed["fld_sms"] {
		t.Fatal("folder ancestor was not expanded")
	}
	b, ok := findHit(driver, func(l string) bool { return l == "接口 短信接口" })
	if !ok {
		t.Fatalf("target interface row missing: %s", hitLabels(driver))
	}
	if b.Y < 136 || b.Y+b.Height > 840 {
		t.Fatalf("target row not scrolled into view: %v", b)
	}
	// The target row is highlighted as the active interface.
	selected := false
	for _, h := range driver.Snapshot().Hits {
		if h.Label == "接口 短信接口" && h.Bounds == b {
			selected = true
		}
	}
	if !selected {
		t.Fatal("target row not found in final snapshot")
	}
}

func TestSidebarLongNameEllipsisAndHoverReveal(t *testing.T) {
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	longName := strings.Repeat("超长接口名称", 7) + "长名称接口测试"
	mod.Items = append(mod.Items, store.Item{
		Kind: store.KindRequest, ID: "req_long_name", Name: longName,
		Request: &store.Request{Method: "GET", URL: "https://example.com", Auth: store.Auth{Type: store.AuthInherit}},
	})
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	row, ok := findHit(driver, func(l string) bool { return l == "接口 "+longName })
	if !ok {
		t.Fatalf("long interface row missing: %s", hitLabels(driver))
	}
	if row.Height > 40 {
		t.Fatalf("long name wrapped onto several lines: row height=%v", row.Height)
	}
	revealText := func() (gfx.Text, bool) {
		for _, tx := range driver.Snapshot().Texts {
			if tx.Value == longName && tx.Layer == uint16(ui.LayerPaneChrome) && tx.ClipOf.Width > 0 {
				return tx, true
			}
		}
		return gfx.Text{}, false
	}
	if _, shown := revealText(); shown {
		t.Fatal("hover preview visible before hovering")
	}
	if err := driver.Move(row.X+row.Width*0.6, row.Y+row.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(70 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	mid, midOK := revealText()
	if !midOK {
		t.Fatal("hover preview did not appear")
	}
	if err := driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	end, endOK := revealText()
	if !endOK {
		t.Fatal("hover preview disappeared")
	}
	if end.Bounds.X != mid.Bounds.X || end.Bounds.Y != mid.Bounds.Y {
		t.Fatalf("preview text moved while revealing: mid=%v end=%v", mid.Bounds, end.Bounds)
	}
	if mid.ClipOf.Right() >= end.ClipOf.Right()-1 || mid.ClipOf.Right() <= end.Bounds.X+row.Width*0.2 {
		t.Fatalf("reveal did not animate smoothly: mid clip=%v end clip=%v", mid.ClipOf, end.ClipOf)
	}
	// The full preview extends beyond the sidebar.
	if end.ClipOf.Right() <= row.X+row.Width {
		t.Fatalf("preview did not extend past the sidebar: clip=%v row=%v", end.ClipOf, row)
	}
	if err := driver.Move(1000, 10); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if _, shown := revealText(); shown {
		t.Fatal("hover preview stayed after pointer left")
	}
}

func TestWindowResizeKeepsSidebarWidth(t *testing.T) {
	m, driver := openApp(t)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	m.sideSplit.Pos = 360
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{1120, 1500, 1320} {
		if err := driver.Resize(width, 840); err != nil {
			t.Fatal(err)
		}
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if m.sideSplit.Pos != 360 {
			t.Fatalf("window width %d changed sidebar width to %v", width, m.sideSplit.Pos)
		}
	}
}

func TestSidebarWidthDefaultAndPersistAfterDrag(t *testing.T) {
	m, driver := openApp(t)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.sideSplit.Pos != 280 {
		t.Fatalf("default sidebar width = %v, want 280", m.sideSplit.Pos)
	}
	b := hitBounds(t, driver, "调整侧栏宽度")
	x, y := b.X+b.Width/2, float32(320)
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x+90, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(x+90, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	width := m.sideSplit.Pos
	if width <= 300 || !m.sideManual {
		t.Fatalf("drag did not set manual width: pos=%v manual=%v", width, m.sideManual)
	}
	if m.ws.UI.SidebarWidth != width {
		t.Fatalf("saved sidebar width = %v, model %v", m.ws.UI.SidebarWidth, width)
	}
	config(m).OnClosed()
	m2 := newModel(m.path, store.NewMemorySecrets())
	if !m2.sideManual || m2.sideSplit.Pos != width {
		t.Fatalf("restored sidebar width = %v manual=%v, want %v", m2.sideSplit.Pos, m2.sideManual, width)
	}
	// Automatic fitting no longer overrides the user's width.
	m2.autoFitSidebar()
	if m2.sideSplit.Pos != width {
		t.Fatalf("autoFit overrode manual width: %v != %v", m2.sideSplit.Pos, width)
	}
}

func TestWindowSizePersistsAcrossRestart(t *testing.T) {
	m, driver := openApp(t)
	if cfg := config(m); cfg.Width != 1320 || cfg.Height != 840 {
		t.Fatalf("default window size = %dx%d", cfg.Width, cfg.Height)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(1440, 900); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.ws.UI.WindowWidth != 1440 || m.ws.UI.WindowHeight != 900 {
		t.Fatalf("saved window size = %dx%d", m.ws.UI.WindowWidth, m.ws.UI.WindowHeight)
	}
	config(m).OnClosed()
	m2 := newModel(m.path, store.NewMemorySecrets())
	cfg := config(m2)
	if cfg.Width != 1440 || cfg.Height != 900 {
		t.Fatalf("restored window size = %dx%d", cfg.Width, cfg.Height)
	}
}

func curlPostPrefix() string {
	if runtime.GOOS == "windows" {
		return "curl.exe -X POST"
	}
	return "curl -X POST"
}

func TestInterfaceSubTabDefaultsAndPerTabMemory(t *testing.T) {
	m, driver := openApp(t)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// The active GET interface opens on 参数 by default.
	if m.reqTab != "参数" {
		t.Fatalf("GET default tab = %q, want 参数", m.reqTab)
	}
	// POST interface with a JSON body opens on 请求体 with JSON still selected.
	clickLabel(t, driver, "接口 POST 示例")
	if m.reqTab != "请求体" {
		t.Fatalf("POST default tab = %q, want 请求体", m.reqTab)
	}
	post := m.ws.ActiveRequest()
	if post.Request.Body.Type != store.BodyJSON {
		t.Fatalf("POST body type = %q, want json", post.Request.Body.Type)
	}
	bodyTypeValue := ""
	for _, h := range driver.Snapshot().Hits {
		if h.Label == "请求体类型" {
			bodyTypeValue = h.Value
		}
	}
	if bodyTypeValue != "JSON" {
		t.Fatalf("body type select shows %q, want JSON", bodyTypeValue)
	}
	// Remember a different sub-tab for this interface only.
	clickLabel(t, driver, "请求头")
	if m.reqTab != "请求头" {
		t.Fatalf("after picking headers = %q", m.reqTab)
	}
	clickLabel(t, driver, "接口 GET 示例")
	if m.reqTab != "参数" {
		t.Fatalf("GET tab after switching back = %q, want 参数", m.reqTab)
	}
	clickLabel(t, driver, "接口 POST 示例")
	if m.reqTab != "请求头" {
		t.Fatalf("POST tab remembered = %q, want 请求头", m.reqTab)
	}
	// An interface carrying a body type (e.g. JSON on a GET) opens on 请求体,
	// showing that body type, even without a remembered sub-tab.
	get := m.ws.ActiveRequest()
	_ = get
	clickLabel(t, driver, "接口 GET 示例")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	getItem := m.ws.ActiveRequest()
	getItem.Request.Body.Type = store.BodyJSON
	delete(m.ws.UI.ReqTabs, getItem.ID)
	m.persist()
	clickLabel(t, driver, "接口 POST 示例")
	clickLabel(t, driver, "接口 GET 示例")
	if m.reqTab != "请求体" {
		t.Fatalf("JSON-bodied GET tab = %q, want 请求体", m.reqTab)
	}
	if getItem.Request.Body.Type != store.BodyJSON {
		t.Fatalf("GET body type = %q, want json", getItem.Request.Body.Type)
	}
	// Per-interface memory survives a reload.
	config(m).OnClosed()
	m2 := newModel(m.path, store.NewMemorySecrets())
	if got := m2.ws.UI.ReqTabs[post.ID]; got != "请求头" {
		t.Fatalf("saved POST tab = %q, want 请求头", got)
	}
}

func TestCaseExpandCollapseWhileSearching(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 GET 示例")
	item := m.ws.ActiveRequest()
	item.Cases = []store.Case{
		{ID: "case_ok", Name: "成功", Request: store.Request{
			Method: "GET", URL: "https://example.test/ok",
			Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthInherit},
		}},
	}
	m.ifaceSearch = "成功"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 成功" }); !ok {
		t.Fatalf("search did not reveal the matching case: %s", hitLabels(driver))
	}
	// The arrow reads 收起用例 while the search auto-expanded the cases; clicking
	// it must actually hide them instead of marking them expanded.
	clickLabel(t, driver, "收起用例 GET 示例")
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 成功" }); ok {
		t.Fatalf("case stayed expanded after clicking collapse during search: %s", hitLabels(driver))
	}
	// Clicking again brings the matching case back.
	clickLabel(t, driver, "展开用例 GET 示例")
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 成功" }); !ok {
		t.Fatalf("case did not expand again: %s", hitLabels(driver))
	}
	// Clearing the search clears the temporary suppression.
	m.ifaceSearch = ""
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "收起用例 GET 示例")
	if _, ok := findHit(driver, func(l string) bool { return l == "用例 成功" }); ok {
		t.Fatalf("case did not collapse: %s", hitLabels(driver))
	}
}

func TestJSONStringValueUsesOneRowForShortText(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 POST 示例")
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "结构")
	item := m.ws.ActiveRequest()
	item.Request.Body.Raw = "{\"name\":\"VivaAPI\"}"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var h float32
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "字段值" {
			h = hit.Bounds.Height
		}
	}
	if h == 0 {
		t.Fatalf("value field missing: %s", hitLabels(driver))
	}
	if h > 36 {
		t.Fatalf("short string value field height = %v, want a single row (about 32)", h)
	}
}

func TestBaseURLTagShowsResolvedBaseURL(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 GET 示例")
	item := m.ws.ActiveRequest()
	env := m.ws.ActiveEnvironment()
	env.Vars = []store.Var{{ID: "v1", Key: "baseUrl", Value: "https://api.example.test", Enabled: true}}
	item.Request.URL = "{{baseUrl}}/users?page=1"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hitContainsText(driver, "前置URL", "默认环境") {
		t.Fatalf("prefix button should show the environment name tag: %v", hitLabels(driver))
	}
	if hitContainsText(driver, "前置URL", "https://api.example.test") {
		t.Fatalf("prefix button should show the environment name, not the resolved URL")
	}
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, "{{baseUrl}}") && strings.Contains(label.Value, "/users") {
			t.Fatalf("URL field still shows the base URL placeholder: %q", label.Value)
		}
	}
	if !shows(driver, "/users?page=1") {
		t.Fatalf("URL field should show the path only: %v", driver.Snapshot().Labels)
	}
	typeInto(t, driver, "URL", "/orders?page=2")
	if item.Request.URL != "{{baseUrl}}/orders?page=2" {
		t.Fatalf("editing path changed URL to %q", item.Request.URL)
	}
	// Typing a full URL replaces the base URL prefix and hides the tag.
	typeInto(t, driver, "URL", "https://other.test/x")
	if item.Request.URL != "https://other.test/x" {
		t.Fatalf("full URL edit = %q", item.Request.URL)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if hitContainsText(driver, "前置URL", "默认环境") {
		t.Fatalf("environment name tag should disappear after typing a full URL")
	}
}

func TestHeaderKeyCommonChoices(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 GET 示例")
	clickLabel(t, driver, "请求头")
	item := m.ws.ActiveRequest()
	item.Request.Headers = []store.KV{{ID: "h1", Key: "", Value: "", Enabled: true}}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if strings.Contains(hit.Label, "选择常用请求头") {
			found = true
			if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if !found {
		t.Fatalf("header name dropdown action missing: %s", hitLabels(driver))
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "Authorization")
	if len(item.Request.Headers) != 1 || item.Request.Headers[0].Key != "Authorization" {
		t.Fatalf("picking a common header did not set the key: %+v", item.Request.Headers)
	}
	// The key field still accepts free manual input.
	typeInto(t, driver, "请求头名", "X-Custom-Header")
	if item.Request.Headers[0].Key != "X-Custom-Header" {
		t.Fatalf("manual header key edit failed: %+v", item.Request.Headers)
	}
}

func TestModuleBarSearchesAllModulesAndJumps(t *testing.T) {
	m, driver := openApp(t)
	proj := m.ws.ActiveProject()
	second := m.ws.AddModule("用户模块")
	folder := m.ws.AddFolder(second.ID, "", "后台")
	item := m.ws.AddRequest(second.ID, folder.ID, "查询用户列表")
	item.Request.URL = "https://example.test/users"
	m.collapsed[folder.ID] = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	typeInto(t, driver, "搜索全部接口", "查询用户")
	if _, ok := findHit(driver, func(l string) bool { return l == "搜索结果 查询用户列表" }); !ok {
		t.Fatalf("module search did not find interface across modules: %s", hitLabels(driver))
	}
	if !shows(driver, "用户模块") {
		t.Fatalf("search result should show its module: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "搜索结果 查询用户列表")
	if m.ws.ActiveModuleID != second.ID {
		t.Fatalf("jump did not switch module: %q want %q", m.ws.ActiveModuleID, second.ID)
	}
	if m.ws.ActiveTabID() != item.ID || m.ws.ActiveRequest() == nil || m.ws.ActiveRequest().ID != item.ID {
		t.Fatalf("jump did not open the interface tab: %+v", m.ws.CurrentTab())
	}
	if m.collapsed[folder.ID] {
		t.Fatal("jump did not expand the folder holding the interface")
	}
	if m.moduleSearch != "" || m.ifaceSearch != "" {
		t.Fatalf("search boxes not cleared after jump: module=%q iface=%q", m.moduleSearch, m.ifaceSearch)
	}
	if project := m.ws.ActiveProject(); project == nil || project.ID != proj.ID {
		t.Fatal("jump changed project unexpectedly")
	}
}

func TestJSONStructureRowsCompactAndKeyWidthAdapts(t *testing.T) {
	m, driver := openApp(t)
	m.ws.UI.ReqLayout = "vertical"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "接口 POST 示例")
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "结构")
	item := m.ws.ActiveRequest()
	item.Request.Body.Raw = `{"id":"1","a_very_long_field_name_for_width":"2"}`
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var keys []gfx.Rect
	var values []gfx.Rect
	for _, h := range driver.Snapshot().Hits {
		switch h.Label {
		case "字段名":
			keys = append(keys, h.Bounds)
		case "字段值":
			values = append(values, h.Bounds)
		}
	}
	if len(keys) != 2 {
		t.Fatalf("key fields = %d: %s", len(keys), hitLabels(driver))
	}
	if keys[0].Width != keys[1].Width {
		t.Fatalf("sibling key fields misaligned: %v vs %v", keys[0].Width, keys[1].Width)
	}
	longWidth := keys[0].Width
	if longWidth <= 170 {
		t.Fatalf("长字段名未获得额外的空间：%v", longWidth)
	}
	if len(values) != 2 || values[0].Height > 36 {
		t.Fatalf("compact value field heights = %+v", values)
	}
	if values[0].Y-values[0].Height > 0 && len(values) == 2 && values[1].Y-values[0].Y > 48 {
		t.Fatalf("rows are not compact: first Y=%v second Y=%v", values[0].Y, values[1].Y)
	}
	// A short key alone gets a narrower column.
	item.Request.Body.Raw = `{"id":"1"}`
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	shortKey := hitBounds(t, driver, "字段名")
	if shortKey.Width >= longWidth {
		t.Fatalf("短字段名列未缩窄：%v >= %v", shortKey.Width, longWidth)
	}
}

func TestResponsePaneHeightIsRemembered(t *testing.T) {
	m, driver := openApp(t)
	m.ws.UI.ReqLayout = "vertical"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	b := hitBounds(t, driver, "调整请求与响应的高度")
	x, y := b.X+b.Width/2, b.Y+b.Height/2
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x, y+170); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(x, y+170, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	pos := m.respSplit.Pos
	if pos <= 500 {
		t.Fatalf("拖动未移动分隔条：%v", pos)
	}
	if err := driver.Resize(1320, 640); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.respSplit.Pos >= pos {
		t.Fatalf("缩小窗口未触发分隔条限位：%v >= %v", m.respSplit.Pos, pos)
	}
	config(m).OnClosed()
	reloaded := newModel(m.path, store.NewMemorySecrets())
	if reloaded.respSplit.Pos != pos {
		t.Fatalf("重启恢复的位置为 %v，应为拖动后的 %v", reloaded.respSplit.Pos, pos)
	}
}

func TestPinnedSMSRequestShowsLongJSONFieldName(t *testing.T) {
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	item := m.ws.AddRequest(mod.ID, "", "短信接口")
	key := "recipientPhoneNumberWithCountryCode"
	item.Request.Method = "POST"
	item.Request.Body = store.Body{Type: store.BodyJSON, Raw: fmt.Sprintf(`{"%s":"123"}`, key)}
	m.openRequest(item.ID)
	m.pinTab(item.ID, true)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "接口 GET 示例")
	clickLabel(t, driver, "标签 短信接口")
	clickLabel(t, driver, "结构")
	for _, label := range driver.Snapshot().Labels {
		if label.Value == key {
			if label.Clipped && float32(len(key))*label.CellWidth > label.Clip.Width {
				t.Fatalf("字段名被截断：文本宽度 %.1f，输入框内容宽度 %.1f", float32(len(key))*label.CellWidth, label.Clip.Width)
			}
			return
		}
	}
	t.Fatal("未找到短信接口的字段名")
}

func TestURLBarEditsAddressAndParams(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "接口 GET 示例")
	item := m.ws.ActiveRequest()
	typeInto(t, driver, "URL", "https://example.test/orders?page=2&size=10")
	if item.Request.URL != "https://example.test/orders?page=2&size=10" {
		t.Fatalf("address edit = %q", item.Request.URL)
	}
	var enabled []store.KV
	for _, kv := range item.Request.Params {
		if kv.Enabled {
			enabled = append(enabled, kv)
		}
	}
	if len(enabled) != 2 || enabled[0].Key != "page" || enabled[0].Value != "2" || enabled[1].Key != "size" || enabled[1].Value != "10" {
		t.Fatalf("params not synced from edited address: %+v", item.Request.Params)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "https://example.test/orders?page=2&size=10") {
		t.Fatalf("URL bar did not refresh: %v", driver.Snapshot().Labels)
	}
	m.flushSave()
	reloaded := newModel(m.path, store.NewMemorySecrets())
	rit := reloaded.ws.ActiveRequest()
	if rit == nil || rit.Request.URL != "https://example.test/orders?page=2&size=10" {
		t.Fatalf("edits not persisted: %+v", rit)
	}
}

func TestURLPrefixInheritanceAndEditTabTag(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	env := m.ws.ActiveEnvironment()
	env.Vars = []store.Var{{ID: "v1", Key: "baseUrl", Value: srv.URL, Enabled: true}}
	mod.URLPrefix = "baseUrl"
	folder := m.ws.AddFolder(mod.ID, "", "用户目录")
	item := m.ws.AddRequest(mod.ID, folder.ID, "查询用户")
	item.Request.URL = "/users?page=1"
	m.openRequest(item.ID)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}

	if !hitContainsText(driver, "前置URL", "默认环境") {
		t.Fatalf("edit tab missing inherited URL prefix environment tag: %v", hitLabels(driver))
	}
	// The resolved address lives in the button's tooltip, not its label.
	if hitContainsText(driver, "前置URL", srv.URL) {
		t.Fatalf("URL prefix button should show the environment name label, not the URL: %v", hitLabels(driver))
	}
	if !shows(driver, "/users?page=1") {
		t.Fatalf("edit tab URL field should show the relative path only: %v", driver.Snapshot().Labels)
	}
	// Editing the path keeps the address relative and therefore inherits the prefix.
	typeInto(t, driver, "URL", "/users?page=2")
	if item.Request.URL != "/users?page=2" {
		t.Fatalf("relative path edit stored %q", item.Request.URL)
	}
	// Sending resolves the inherited prefix.
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && !run.sending && run.resp != nil
	}, "prefix send response", 3*time.Second)
	run := m.runs[m.activeTabKey()]
	if run.resp.Error != "" || !strings.Contains(string(run.resp.Body), `"/users?page=2"`) {
		t.Fatalf("relative URL was not sent with inherited prefix: err=%q body=%s", run.resp.Error, run.resp.Body)
	}

	// Clicking the folder opens its edit page; choosing 不使用 hides the prefix.
	clickLabel(t, driver, "文件夹 用户目录")
	if !shows(driver, "文件夹名称") {
		t.Fatalf("clicking folder did not open folder editor: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "前置URL")
	clickLabel(t, driver, "不使用")
	if folder.URLPrefix != store.URLPrefixNone {
		t.Fatalf("folder prefix = %q, want none", folder.URLPrefix)
	}
	if !shows(driver, "当前未使用前置URL") {
		t.Fatalf("folder prefix summary missing: %v", driver.Snapshot().Labels)
	}
	// Back to the interface: now no prefix tag is shown.
	clickLabel(t, driver, "标签 查询用户")
	if hitContainsText(driver, "前置URL", "默认环境") {
		t.Fatalf("environment prefix tag still shown after folder disabled it")
	}
	// Choosing an explicit prefix on the folder overrides the module.
	folder.URLPrefix = "baseUrl"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hitContainsText(driver, "前置URL", "默认环境") {
		t.Fatalf("folder override prefix environment tag missing: %v", hitLabels(driver))
	}
}

func TestFolderEditorEditsAuthAndModulePrefixDialog(t *testing.T) {
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	mod.Auth = store.Auth{Type: store.AuthBearer, Token: "module-token"}
	folder := m.ws.AddFolder(mod.ID, "", "订单")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "文件夹 订单")
	if !shows(driver, "继承自模块「示例」") {
		t.Fatalf("folder auth inherit summary missing: %v", driver.Snapshot().Labels)
	}
	if !shows(driver, "module-token") {
		t.Fatalf("inherited auth value missing: %v", driver.Snapshot().Labels)
	}
	typeInto(t, driver, "文件夹名称", "订单管理")
	if folder.Name != "订单管理" {
		t.Fatalf("folder rename = %q", folder.Name)
	}
	clickLabel(t, driver, "文件夹认证类型")
	clickLabel(t, driver, "Bearer Token")
	if folder.Auth == nil || folder.Auth.Type != store.AuthBearer {
		t.Fatalf("folder auth override = %+v", folder.Auth)
	}
	typeInto(t, driver, "Token", "folder-token")
	if folder.Auth.Token != "folder-token" {
		t.Fatalf("folder token = %q", folder.Auth.Token)
	}

	// Module bar right-click exposes URL 前缀设置.
	rightClickLabel(t, driver, "模块 示例")
	clickLabel(t, driver, "前置URL设置…")
	clickLabel(t, driver, "模块前置URL")
	clickLabel(t, driver, "{{baseUrl}} · https://httpbin.org")
	clickLabel(t, driver, "保存")
	if mod.URLPrefix != "baseUrl" {
		t.Fatalf("module URL prefix = %q, want baseUrl", mod.URLPrefix)
	}
}

func TestModulePrefixAutoFromMostUsedAndDifferentItemsOverride(t *testing.T) {
	m, _ := openApp(t)
	mod := m.ws.ActiveModule()
	env := m.ws.ActiveEnvironment()
	env.Vars = append(env.Vars, store.Var{ID: "v2", Key: "base_other", Value: "https://other.test", Enabled: true})
	r1 := m.ws.AddRequest(mod.ID, "", "接口A")
	r1.Request.URL = "{{baseUrl}}/a"
	r2 := m.ws.AddRequest(mod.ID, "", "接口B")
	r2.Request.URL = "{{baseUrl}}/b"
	r3 := m.ws.AddRequest(mod.ID, "", "接口C")
	r3.Request.URL = "{{base_other}}/c"
	r4 := m.ws.AddRequest(mod.ID, "", "接口D")
	r4.Request.URL = "https://direct.test/d"
	m.flushSave()

	reloaded := newModel(m.path, store.NewMemorySecrets())
	rmod := reloaded.ws.ActiveModule()
	if rmod.URLPrefix != "baseUrl" {
		t.Fatalf("module prefix = %q, want most used baseUrl", rmod.URLPrefix)
	}
	byName := map[string]*store.Item{}
	for i := range rmod.Items {
		byName[rmod.Items[i].Name] = &rmod.Items[i]
	}
	if p := byName["接口A"].URLPrefix; p != "" && p != store.URLPrefixInherit {
		t.Fatalf("same-prefix interface should inherit, got %q", p)
	}
	if p := byName["接口C"].URLPrefix; p != "base_other" {
		t.Fatalf("different-prefix interface should keep its own prefix, got %q", p)
	}
	if p := byName["接口D"].URLPrefix; p != "" && p != store.URLPrefixInherit {
		t.Fatalf("absolute URL interface should inherit, got %q", p)
	}
	reloaded.openModuleURLPrefixDialog(rmod.ID)
	if reloaded.urlPrefixDraft != "baseUrl" {
		t.Fatalf("module dialog should preselect most used prefix, got %q", reloaded.urlPrefixDraft)
	}
}

func TestVivaAPITextFieldsAvoidMonoSelectionMismatch(t *testing.T) {
	// Viva 0.7.1 measures pointer selection in proportional metrics for plain
	// fields; a .Mono() field paints monospace text, making the mouse selection
	// and caret disagree with the glyphs. No editable field may be Mono.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if (strings.Contains(line, "ui.TextField(") || strings.Contains(line, "ui.TextArea(")) && strings.Contains(line, ".Mono()") {
				t.Errorf("%s:%d 可编辑文本框不应使用 Mono：%s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

func TestParamsKeyColumnAdaptsWidth(t *testing.T) {
	m, driver := openApp(t)
	m.ws.UI.ReqLayout = "vertical"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	item := m.ws.ActiveRequest()
	item.Request.Params = []store.KV{
		{ID: "p1", Key: "a", Value: "1", Enabled: true},
		{ID: "p2", Key: "veryLongParameterNameForTest", Value: "2", Enabled: true},
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var widths []float32
	for _, h := range driver.Snapshot().Hits {
		if h.Label == "参数名" && !h.IsLabel {
			widths = append(widths, h.Bounds.Width)
		}
	}
	if len(widths) != 2 {
		t.Fatalf("参数名输入框数量 = %d: %s", len(widths), hitLabels(driver))
	}
	if widths[0] != widths[1] {
		t.Fatalf("参数名列宽应保持一致：%v vs %v", widths[0], widths[1])
	}
	longWidth := widths[0]
	if longWidth < 180 {
		t.Fatalf("长参数名未获得足够宽度：%v", longWidth)
	}
	item.Request.Params[1].Key = "b"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	short := hitBounds(t, driver, "参数名")
	if short.Width >= longWidth {
		t.Fatalf("短参数名列未缩窄：%v >= %v", short.Width, longWidth)
	}
}

func TestFolderAuthNoneOverridesModuleAuthImmediately(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	mod.Auth = store.Auth{Type: store.AuthBearer, Token: "module-token"}
	folder := m.ws.AddFolder(mod.ID, "", "无认证目录")
	item := m.ws.AddRequest(mod.ID, folder.ID, "继承认证接口")
	item.Request.URL = srv.URL + "/auth-check"
	item.Request.Auth = store.Auth{Type: store.AuthInherit}
	m.openRequest(item.ID)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// Change the folder auth to 无认证 through the folder editor.
	clickLabel(t, driver, "文件夹 无认证目录")
	clickLabel(t, driver, "文件夹认证类型")
	clickLabel(t, driver, "无认证")
	if folder.Auth == nil || folder.Auth.Type != store.AuthNone {
		t.Fatalf("folder auth = %+v", folder.Auth)
	}
	// Send immediately without restarting: the Authorization header must be gone.
	clickLabel(t, driver, "标签 继承认证接口")
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && !run.sending && run.resp != nil
	}, "auth none response", 3*time.Second)
	run := m.runs[m.activeTabKey()]
	if run.resp.Error != "" {
		t.Fatalf("send error: %s", run.resp.Error)
	}
	if strings.Contains(string(run.resp.Body), "Bearer module-token") {
		t.Fatalf("folder auth 无认证 was ignored: %s", run.resp.Body)
	}
}

func TestExternalWorkspaceChangeReloadsBeforeSend(t *testing.T) {
	srv := demoServer(t)
	m, driver := openApp(t)
	mod := m.ws.ActiveModule()
	mod.Auth = store.Auth{Type: store.AuthBearer, Token: "module-token"}
	folder := m.ws.AddFolder(mod.ID, "", "外部同步目录")
	item := m.ws.AddRequest(mod.ID, folder.ID, "外部同步接口")
	item.Request.URL = srv.URL + "/auth-reload"
	item.Request.Auth = store.Auth{Type: store.AuthInherit}
	m.openRequest(item.ID)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	m.flushSave()

	// Another running instance changes the folder auth to 无认证 and saves.
	ext := newModel(m.path, m.secrets)
	emod := ext.ws.ActiveModule()
	efolder := emod.FindItem(folder.ID)
	if efolder == nil {
		t.Fatal("folder missing in external instance")
	}
	efolder.Auth = &store.Auth{Type: store.AuthNone}
	ext.persist()
	ext.flushSave()
	time.Sleep(20 * time.Millisecond)

	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && !run.sending && run.resp != nil
	}, "reloaded auth response", 3*time.Second)
	run := m.runs[m.activeTabKey()]
	if run.resp.Error != "" || strings.Contains(string(run.resp.Body), "Bearer module-token") {
		t.Fatalf("external folder auth change not applied before send: err=%q body=%s", run.resp.Error, run.resp.Body)
	}
}

func TestDragReordersModulesAndEllipsizesLongNames(t *testing.T) {
	m, driver := openApp(t)
	first := m.ws.ActiveModule().ID
	second := m.ws.AddModule("用户模块").ID
	longName := "一个非常非常长的模块名称用于验证单行省略不折行显示"
	third := m.ws.AddModule(longName).ID
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	ellipsized := false
	for _, label := range driver.Snapshot().Labels {
		if strings.HasPrefix(label.Value, "一个非常") && strings.HasSuffix(label.Value, "…") {
			ellipsized = true
		}
	}
	if !ellipsized {
		t.Fatal("long module name should stay on one line and end with an ellipsis")
	}
	row, ok := findHit(driver, func(l string) bool { return l == "模块 "+longName })
	if !ok {
		t.Fatal("long module should keep its full accessible name")
	}
	if row.Height > 40 {
		t.Fatalf("long module name wrapped onto several lines: row height=%v", row.Height)
	}

	dragOnto(t, driver, "模块 示例", "模块 用户模块", true)
	mods := m.ws.ActiveProject().Modules
	if len(mods) != 3 || mods[0].ID != second || mods[1].ID != first || mods[2].ID != third {
		t.Fatalf("order after dragging downward: %+v", mods)
	}
	dragOnto(t, driver, "模块 "+longName, "模块 用户模块", false)
	mods = m.ws.ActiveProject().Modules
	if len(mods) != 3 || mods[0].ID != third || mods[1].ID != second || mods[2].ID != first {
		t.Fatalf("order after dragging upward: %+v", mods)
	}
}

func TestQuickBenchAddAndPromoteRequest(t *testing.T) {
	m, driver := openApp(t)

	// The 快捷调用 entry sits above the module list and opens the bench.
	entry, ok := findHit(driver, func(l string) bool { return l == "快捷调用" })
	if !ok {
		t.Fatalf("no 快捷调用 entry: %s", hitLabels(driver))
	}
	modRow, ok := findHit(driver, func(l string) bool { return l == "模块 示例" })
	if !ok {
		t.Fatalf("no module row: %s", hitLabels(driver))
	}
	if entry.Y >= modRow.Y {
		t.Fatalf("快捷调用 should sit above the module list: entry.Y=%v module.Y=%v", entry.Y, modRow.Y)
	}
	clickLabel(t, driver, "快捷调用")
	proj := m.ws.ActiveProject()
	if proj.Quick == nil {
		t.Fatal("quick bench not created")
	}
	if m.ws.ActiveModuleID != proj.Quick.ID {
		t.Fatalf("quick bench not selected: %q", m.ws.ActiveModuleID)
	}
	if shows(driver, "还没有模块") {
		t.Fatal("quick bench must not read as a missing module")
	}
	if len(proj.Modules) != 1 {
		t.Fatalf("quick bench must not be listed as a module: %+v", proj.Modules)
	}
	// Clicking the entry opens a blank request page as an unsaved draft: it
	// is not listed in the tree until it is edited.
	draft := m.ws.ActiveRequest()
	if draft == nil || draft.Name != "未命名接口" {
		t.Fatalf("blank quick draft not opened: %+v", draft)
	}
	if len(proj.Quick.Items) != 1 || proj.Quick.Items[0].ID != draft.ID {
		t.Fatalf("draft not on the bench: %+v", proj.Quick.Items)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 未命名接口" }); ok {
		t.Fatal("unsaved draft must not be listed in the tree")
	}

	// A request created on the bench stays out of the formal modules; the
	// untouched draft is dropped when the user moves on without saving it.
	clickLabel(t, driver, "＋接口")
	clickLabel(t, driver, "名称")
	if err := driver.Type("临时查询"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	if len(proj.Quick.Items) != 1 || proj.Quick.Items[0].Name != "临时查询" {
		t.Fatalf("request not added to the bench: %+v", proj.Quick.Items)
	}
	if len(proj.Modules[0].Items) != 2 {
		t.Fatalf("bench request leaked into a module: %+v", proj.Modules[0].Items)
	}
	quickID := proj.Quick.ID
	reqID := proj.Quick.Items[0].ID

	// Its context menu offers 移到模块, and choosing a module moves it there.
	rightClickLabel(t, driver, "接口 临时查询")
	clickLabel(t, driver, "移到模块")
	clickLabel(t, driver, "示例")
	if len(proj.Quick.Items) != 0 {
		t.Fatalf("request still on the bench: %+v", proj.Quick.Items)
	}
	moved := proj.Modules[0].FindItem(reqID)
	if moved == nil || moved.Name != "临时查询" || moved.ParentID != "" {
		t.Fatalf("request not promoted to the module: %+v", proj.Modules[0].Items)
	}
	if m.ws.FindRequest(reqID) == nil {
		t.Fatal("promoted request is not findable")
	}
	// The bench stays open and its entry still works.
	if m.ws.IsQuickModule(quickID) == false {
		t.Fatalf("bench id lost: %q", quickID)
	}
}

func TestQuickBenchIsPerProjectAndSurvivesReload(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "快捷调用")
	clickLabel(t, driver, "＋接口")
	clickLabel(t, driver, "名称")
	if err := driver.Type("草稿接口"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	proj := m.ws.ActiveProject()
	quickID := proj.Quick.ID
	if len(proj.Quick.Items) != 1 || proj.Quick.Items[0].Name != "草稿接口" {
		t.Fatalf("bench requests: %+v", proj.Quick.Items)
	}
	reqID := proj.Quick.Items[0].ID

	// A new project has no bench of its own until it is opened.
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "新建项目…")
	clickLabel(t, driver, "名称")
	if err := driver.Type("另一个项目"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	other := m.ws.ActiveProject()
	if other.ID == proj.ID {
		t.Fatal("project not created")
	}
	if other.Quick != nil {
		t.Fatalf("new project inherited the other bench: %+v", other.Quick)
	}

	// Back in the first project the bench and its request are still there.
	clickLabel(t, driver, "当前项目")
	clickLabel(t, driver, "默认项目")
	back := m.ws.ActiveProject()
	if back.Quick == nil || back.Quick.ID != quickID {
		t.Fatalf("bench lost on project switch: %+v", back.Quick)
	}
	if back.Quick.FindItem(reqID) == nil {
		t.Fatalf("bench request lost: %+v", back.Quick.Items)
	}

	// It goes through the workspace file unchanged.
	m.flushSave()
	loaded, err := store.Load(m.path, store.NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	reloaded := loaded.FindProject(proj.ID)
	if reloaded == nil || reloaded.Quick == nil {
		t.Fatal("bench not persisted")
	}
	if reloaded.Quick.FindItem(reqID) == nil {
		t.Fatal("bench request not persisted")
	}
}

func TestQuickBenchEntryGuardsAndMenu(t *testing.T) {
	m, driver := openApp(t)

	// The bench is not a module: no module row, no folder button, no
	// module-management menu entries for it.
	clickLabel(t, driver, "快捷调用")
	quickID := m.ws.ActiveModuleID
	if !m.ws.IsQuickModule(quickID) {
		t.Fatalf("quick bench not active: %q", quickID)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "模块 "+store.QuickModuleName }); ok {
		t.Fatal("the bench must not be listed among the modules")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "＋文件夹" }); ok {
		t.Fatal("the bench has no folders, so the folder button should be hidden")
	}
	clickLabel(t, driver, "当前模块")
	if _, ok := findHit(driver, func(l string) bool { return l == "删除当前模块" }); ok {
		t.Fatal("the bench must not be deletable through the module menu")
	}
	clickLabel(t, driver, "快捷调用")
	if m.ws.ActiveModuleID != quickID {
		t.Fatalf("bench not reselected from the module menu: %q", m.ws.ActiveModuleID)
	}
	// The module menu only switches to the bench; clicking the sidebar entry
	// again replaces the untouched draft instead of piling requests up.
	clickLabel(t, driver, "快捷调用")
	quick := m.ws.ActiveProject().Quick
	if len(quick.Items) != 1 || quick.Items[0].Name != "未命名接口" {
		t.Fatalf("untouched drafts must not pile up: %+v", quick.Items)
	}
	if active := m.ws.ActiveRequest(); active == nil || active.ID != quick.Items[0].ID {
		t.Fatalf("draft not opened: %+v", active)
	}

	// Promoting into a folder of a module lands the request inside it.
	modID := m.ws.ActiveProject().Modules[0].ID
	folder := m.ws.AddFolder(modID, "", "用户")
	if folder == nil {
		t.Fatal("folder not created")
	}
	folderID := folder.ID
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "＋接口")
	clickLabel(t, driver, "名称")
	if err := driver.Type("待归档"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "确定")
	reqID := ""
	for i := range m.ws.ActiveProject().Quick.Items {
		if m.ws.ActiveProject().Quick.Items[i].Name == "待归档" {
			reqID = m.ws.ActiveProject().Quick.Items[i].ID
		}
	}
	if reqID == "" {
		t.Fatal("named bench request not found")
	}
	rightClickLabel(t, driver, "接口 待归档")
	clickLabel(t, driver, "移到模块")
	clickLabel(t, driver, "　用户")
	mod := m.ws.FindModule(modID)
	moved := mod.FindItem(reqID)
	if moved == nil || moved.ParentID != folderID {
		t.Fatalf("request not moved into the module folder: %+v", mod.Items)
	}
	if len(m.ws.ActiveProject().Quick.Items) != 0 {
		t.Fatal("request still on the bench after moving into a folder")
	}
}

func TestQuickBenchDraftSavedOnlyWhenEdited(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "快捷调用")
	draft := m.ws.ActiveRequest()
	if draft == nil || draft.Name != "未命名接口" {
		t.Fatalf("blank quick draft not opened: %+v", draft)
	}
	draftID := draft.ID

	// The untouched draft never reaches the workspace file.
	m.flushSave()
	loaded, err := store.Load(m.path, store.NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	reloaded := loaded.FindProject(m.ws.ActiveProjectID)
	if reloaded == nil {
		t.Fatal("project missing after reload")
	}
	if reloaded.Quick != nil && len(reloaded.Quick.Items) != 0 {
		t.Fatalf("unsaved draft reached the workspace file: %+v", reloaded.Quick.Items)
	}

	// Editing it saves it as a real bench request.
	typeInto(t, driver, "URL", "https://example.com/quick")
	if m.quickDraftID != "" {
		t.Fatalf("editing the draft should save it: %q", m.quickDraftID)
	}
	quick := m.ws.ActiveProject().Quick
	if len(quick.Items) != 1 || quick.Items[0].ID != draftID || quick.Items[0].Request.URL != "https://example.com/quick" {
		t.Fatalf("edited draft not saved to the bench: %+v", quick.Items)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "接口 未命名接口" }); !ok {
		t.Fatalf("saved draft must appear in the tree: %s", hitLabels(driver))
	}
	m.flushSave()
	loaded, err = store.Load(m.path, store.NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	reloaded = loaded.FindProject(m.ws.ActiveProjectID)
	if reloaded == nil || reloaded.Quick == nil || reloaded.Quick.FindItem(draftID) == nil {
		t.Fatalf("saved draft not persisted: %+v", reloaded)
	}
}

func TestQuickBenchDraftDroppedWhenLeftUntouched(t *testing.T) {
	m, driver := openApp(t)
	clickLabel(t, driver, "快捷调用")
	draft := m.ws.ActiveRequest()
	if draft == nil {
		t.Fatal("blank quick draft not opened")
	}
	draftID := draft.ID

	// Leaving the bench without editing drops the draft and its tab.
	clickLabel(t, driver, "模块 示例")
	if m.quickDraftID != "" {
		t.Fatalf("draft still pending after leaving: %q", m.quickDraftID)
	}
	if m.ws.FindRequest(draftID) != nil {
		t.Fatal("untouched draft must be dropped when left")
	}
	if p := m.ws.ActiveProject(); p.Quick != nil && len(p.Quick.Items) != 0 {
		t.Fatalf("untouched draft stayed on the bench: %+v", p.Quick.Items)
	}
	if m.ws.ActiveTabID() == draftID {
		t.Fatal("draft tab still open after leaving")
	}
}
