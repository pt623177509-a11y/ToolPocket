package vivaapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"toolpocket/internal/store"
)

func TestJSONFoldsAndFoldBody(t *testing.T) {
	pretty, ok := prettyJSON(`{"a":1,"b":{"c":2,"d":[3,4]},"e":[]}`)
	if !ok {
		t.Fatal("pretty failed")
	}
	folds := computeJSONFolds(pretty)
	lines := strings.Split(pretty, "\n")
	visible, trails, headers := foldBody(lines, folds, nil)
	if len(visible) != len(lines) {
		t.Fatalf("expanded visible lines = %d, want %d", len(visible), len(lines))
	}
	if len(trails) == 0 {
		t.Fatal("no fold trails")
	}
	outer := folds[0]
	collapsed := map[int]bool{outer.Header: true}
	visible, _, headers = foldBody(lines, folds, collapsed)
	if len(visible) >= len(lines) {
		t.Fatalf("collapsed fold did not hide lines: %d vs %d", len(visible), len(lines))
	}
	if _, ok := headers[0]; !ok {
		t.Fatalf("fold header missing at visible index 0: %+v", headers)
	}
}

func prettyJSON(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	var v any
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return "", false
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", false
	}
	return string(out), true
}

func TestFilterJSONPathSyntaxAndLimits(t *testing.T) {
	body := []byte(`{"data":{"items":[{"id":1,"name":"a"},{"id":2,"name":"b"}],"total":2}}`)
	cases := []struct {
		query string
		count int
		want  string
	}{
		{"$.data.items[*].id", 2, "1"},
		{"$.data.items[1].name", 1, `"b"`},
		{"$.data.total", 1, "2"},
		{"$..id", 2, "2"},
		{"$['data']['total']", 1, "2"},
	}
	for _, tc := range cases {
		out, count, err := filterJSONPath(body, tc.query)
		if err != nil {
			t.Fatalf("%s: %v", tc.query, err)
		}
		if count != tc.count || !strings.Contains(out, tc.want) {
			t.Fatalf("%s: count=%d out=%s", tc.query, count, out)
		}
	}
	if _, _, err := filterJSONPath(body, "data.items"); err == nil {
		t.Fatal("query without $ should fail")
	}
	if _, _, err := filterJSONPath([]byte("not json"), "$.a"); err == nil {
		t.Fatal("non-JSON body should fail")
	}
	big := `{"items":[` + strings.Repeat(`1,`, 300) + `0]}`
	if _, _, err := filterJSONPath([]byte(big), "$.items[*]"); err == nil || !strings.Contains(err.Error(), "256") {
		t.Fatalf("limit error = %v", err)
	}
}

func TestHTMLTextAndClassifyError(t *testing.T) {
	text := htmlToText(`<html><head><style>p{color:red}</style></head><body><h1>Hello</h1><p>World &amp; Friends</p><script>alert(1)</script></body></html>`)
	if !strings.Contains(text, "Hello") || !strings.Contains(text, "World & Friends") {
		t.Fatalf("htmlToText = %q", text)
	}
	if strings.Contains(text, "alert") || strings.Contains(text, "color") {
		t.Fatalf("htmlToText kept script/style: %q", text)
	}
	if title, _ := classifyResponseError("x509: certificate signed by unknown authority"); title != "TLS 证书校验失败" {
		t.Fatalf("tls title = %q", title)
	}
	if title, _ := classifyResponseError("请求超时"); title != "请求超时" {
		t.Fatalf("timeout title = %q", title)
	}
}

func TestResponseTimelineTraceAndStatusTabs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/end", http.StatusFound)
		case "/end":
			w.Header().Set("Content-Type", "application/json")
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/", HttpOnly: true})
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()
	m, driver := openApp(t)
	m.ws.UI.ReqLayout = "vertical"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL + "/start"
	resp := sendAndWaitNewResponse(t, driver, m, item.ID)
	if resp.Error != "" {
		t.Fatalf("send error: %s", resp.Error)
	}
	if len(resp.Hops) != 2 {
		t.Fatalf("hops = %+v, want 2", resp.Hops)
	}
	if resp.Hops[0].StatusCode != http.StatusFound || !strings.HasSuffix(resp.Hops[1].URL, "/end") {
		t.Fatalf("hops content = %+v", resp.Hops)
	}
	if len(resp.Timeline) == 0 {
		t.Fatal("timeline is empty")
	}
	hasWait := false
	for _, p := range resp.Timeline {
		if strings.Contains(p.Name, "等待响应") || strings.Contains(p.Name, "读取响应") {
			hasWait = true
		}
	}
	if !hasWait {
		t.Fatalf("timeline phases = %+v", resp.Timeline)
	}
	if resp.Proxy != "直连" {
		t.Fatalf("proxy description = %q", resp.Proxy)
	}

	clickLabel(t, driver, "Timeline")
	if !shows(driver, "请求阶段") || !shows(driver, "重定向 1 次") {
		t.Fatalf("timeline tab missing content: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "Trace")
	for _, want := range []string{"连接", "重定向", "跟随重定向 · 共 2 跳", "/end"} {
		if !shows(driver, want) {
			t.Fatalf("trace tab missing %q: %v", want, driver.Snapshot().Labels)
		}
	}
	clickLabel(t, driver, "响应头")
	if !shows(driver, "名称") || !shows(driver, "值") || !shows(driver, "Content-Type") {
		t.Fatalf("headers table missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "Cookies")
	if !shows(driver, "Domain") || !shows(driver, "HttpOnly") {
		t.Fatalf("cookies table header missing: %v", driver.Snapshot().Labels)
	}
}

func TestResponseFindFilterFoldPreviewCompare(t *testing.T) {
	version := 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><h1>Hello Preview</h1><p>Second line</p></body></html>`))
		default:
			w.Header().Set("Content-Type", "application/json")
			if version == 1 {
				_, _ = w.Write([]byte(`{"name":"alpha","items":[{"id":1,"name":"one"},{"id":2,"name":"two"}],"nested":{"deep":{"value":"beta"}}}`))
			} else {
				_, _ = w.Write([]byte(`{"name":"alpha2","items":[{"id":1,"name":"one"},{"id":2,"name":"changed"}],"extra":true,"nested":{"deep":{"value":"beta"}}}`))
			}
		}
	}))
	defer srv.Close()
	m, driver := openApp(t)
	m.ws.UI.ReqLayout = "vertical"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL + "/json"
	sendAndWaitNewResponse(t, driver, m, item.ID)

	// Find in body.
	clickLabel(t, driver, "查找")
	typeInto(t, driver, "查找响应", "alpha")
	if len(m.respMatches) == 0 {
		t.Fatal("find found no matches")
	}
	if !shows(driver, "1/1") {
		t.Fatalf("find count missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "关闭查找")

	// Folding.
	fullLines := len(m.respLines)
	clickLabel(t, driver, "收起全部")
	if len(m.respLines) >= fullLines {
		t.Fatalf("fold all did not hide lines: %d vs %d", len(m.respLines), fullLines)
	}
	clickLabel(t, driver, "展开全部")
	if len(m.respLines) != fullLines {
		t.Fatalf("expand all restored %d lines, want %d", len(m.respLines), fullLines)
	}

	// JSONPath filter modal.
	clickLabel(t, driver, "筛选")
	clickLabel(t, driver, "JSONPath 查询")
	if err := driver.Type("$.items[*].id"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "运行筛选")
	if m.respFilterCount != 2 || !strings.Contains(m.respFilterOut, "1") || !strings.Contains(m.respFilterOut, "2") {
		t.Fatalf("filter out = %q count=%d err=%q", m.respFilterOut, m.respFilterCount, m.respFilterErr)
	}
	if !shows(driver, "匹配 2 条") {
		t.Fatalf("filter count label missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "关闭")

	// Compare: pin, change the response, compare.
	clickLabel(t, driver, "固定基准")
	version = 2
	sendAndWaitNewResponse(t, driver, m, item.ID)
	clickLabel(t, driver, "对比基准")
	if !shows(driver, "JSON 结构差异") || !shows(driver, "$/name") || !shows(driver, "$/extra") {
		var vals []string
		for _, l := range driver.Snapshot().Labels {
			vals = append(vals, l.Value)
		}
		t.Fatalf("compare open=%v key=%q diff=%+v labels=%v", m.respCompareOpen, m.respCompareKey, m.respCompareDiff, vals)
	}
	clickLabel(t, driver, "关闭")
	clickLabel(t, driver, "取消基准")

	// HTML preview.
	item.Request.URL = srv.URL + "/html"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	sendAndWaitNewResponse(t, driver, m, item.ID)
	clickLabel(t, driver, "预览")
	if !shows(driver, "Hello Preview") || !shows(driver, "Second line") {
		t.Fatalf("html preview text missing: %v", driver.Snapshot().Labels)
	}
	if shows(driver, "<h1>") {
		t.Fatalf("html preview kept raw tags: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "美化")

	// The body mode persists.
	m.flushSave()
	reloaded := newModel(m.path, store.NewMemorySecrets())
	if reloaded.respBodyMode != "美化" || reloaded.respTab != "正文" {
		t.Fatalf("persisted resp view = tab %q mode %q", reloaded.respTab, reloaded.respBodyMode)
	}
}

func TestResponseErrorDiagnosticsBanner(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.URL = "http://127.0.0.1:1/unreachable"
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && !run.sending && run.resp != nil && run.resp.Error != ""
	}, "error response", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "无法连接到服务器") || !shows(driver, "打开请求设置") {
		t.Fatalf("diagnostics banner missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "打开请求设置")
	if m.reqTab != "设置" {
		t.Fatalf("reqTab = %q, want 设置", m.reqTab)
	}

	// Timeout hint.
	srv := slowServer(t)
	item.Request.URL = srv.URL
	*item.Request.EnsureOptions() = store.RequestSettings{TimeoutMs: 40}
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && !run.sending && run.resp != nil && strings.Contains(run.resp.Error, "请求超时")
	}, "timeout response", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "请求超时") {
		t.Fatalf("timeout banner missing: %v", driver.Snapshot().Labels)
	}
}

func TestResponseTraceKeepsLeftColumnWidths(t *testing.T) {
	longHeader := strings.Repeat("long-header-value-", 30)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			w.Header().Set("X-Long", longHeader)
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		w.Header().Set("X-Long", longHeader)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL + "/start"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	projBefore := hitBounds(t, driver, "当前项目")
	searchBefore := hitBounds(t, driver, "搜索接口")
	urlBefore := hitBounds(t, driver, "URL")
	sendAndWaitNewResponse(t, driver, m, item.ID)
	for _, tab := range []string{"响应头", "Timeline", "Trace"} {
		clickLabel(t, driver, tab)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		projAfter := hitBounds(t, driver, "当前项目")
		searchAfter := hitBounds(t, driver, "搜索接口")
		urlAfter := hitBounds(t, driver, "URL")
		if projAfter != projBefore {
			t.Fatalf("%s: module column changed: before=%v after=%v", tab, projBefore, projAfter)
		}
		if searchAfter != searchBefore {
			t.Fatalf("%s: interface column changed: before=%v after=%v", tab, searchBefore, searchAfter)
		}
		if urlAfter != urlBefore {
			t.Fatalf("%s: request URL field changed width: before=%v after=%v", tab, urlBefore, urlAfter)
		}
	}
}

func TestPrettyJSONDoesNotWrapAndScrollsSideways(t *testing.T) {
	long := strings.Repeat("a", 200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"long":"` + long + `"}`))
	}))
	defer srv.Close()
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL
	sendAndWaitNewResponse(t, driver, m, item.ID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// The long JSON line stays on one painted row instead of wrapping.
	rows := 0
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, "aaaaaaaaaa") {
			rows++
		}
	}
	if rows != 1 {
		t.Fatalf("pretty JSON wrapped into %d rows, want 1", rows)
	}
}
