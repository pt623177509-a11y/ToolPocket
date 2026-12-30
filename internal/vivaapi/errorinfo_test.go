package vivaapi

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"toolpocket/internal/httpclient"
)

func errorInfoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":        "52471df8-fea4-11f1-8e6f-055756c06835",
			"message":   []string{"云租同步接口出现异常"},
			"date":      "2026-12-23 15:41:53",
			"exception": "com.crcc.bootbase.api.exception.ThirdApiException",
			"bizError":  true,
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestErrorInfoLink(t *testing.T) {
	srv := errorInfoServer(t)
	m, driver := openApp(t)
	if m.ws.Settings.ErrorInfoEnabled {
		t.Fatal("error info link should default to off")
	}
	if m.ws.Settings.ErrorInfoPath != "/error-info/query?id=" {
		t.Fatalf("default path = %q", m.ws.Settings.ErrorInfoPath)
	}
	typeInto(t, driver, "URL", srv.URL+"/api")
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "500", 3*time.Second)

	// Off by default: no link row.
	if _, ok := findHit(driver, func(l string) bool { return l == "错误信息地址" }); ok {
		t.Fatal("error info link shown while setting is off")
	}

	// Turn it on in the settings dialog.
	clickLabel(t, driver, "设置")
	clickLabel(t, driver, "VivaAPI")
	clickLabel(t, driver, "错误返回拼接（错误响应含 id 时显示查询地址）")
	clickLabel(t, driver, "关闭")

	item := m.ws.ActiveRequest()
	link := m.errorInfoURL(m.runs[item.ID])
	want := srv.URL + "/error-info/query?id=52471df8-fea4-11f1-8e6f-055756c06835"
	if link != want {
		t.Fatalf("link = %q, want %q", link, want)
	}
	var painted strings.Builder
	for _, label := range driver.Snapshot().Labels {
		painted.WriteString(label.Value)
	}
	if !strings.Contains(painted.String(), "error-info/query?id=52471df8-fea4-11f1-8e6f-055756c06835") {
		t.Fatalf("link not shown: %v", driver.Snapshot().Labels)
	}

	// Custom prefix between origin and id.
	m.ws.Settings.ErrorInfoPath = "/custom/err?id="
	if got := m.errorInfoURL(m.runs[item.ID]); got != srv.URL+"/custom/err?id=52471df8-fea4-11f1-8e6f-055756c06835" {
		t.Fatalf("custom link = %q", got)
	}

	// Non-500 or missing id yields nothing.
	r := &requestRun{resp: &httpclient.Response{
		StatusCode: 500,
		Body:       []byte(`{"message":["no id"]}`),
		Actual:     &httpclient.ActualRequest{URL: srv.URL + "/api"},
	}}
	if got := m.errorInfoURL(r); got != "" {
		t.Fatalf("missing id produced %q", got)
	}
	// 200 with an error marker (bizError / exception) still counts.
	r.resp.StatusCode = 200
	r.resp.Body = []byte(`{"id":"abc","bizError":true}`)
	if got := m.errorInfoURL(r); got != srv.URL+"/custom/err?id=abc" {
		t.Fatalf("200 bizError link = %q", got)
	}
	// Plain 200 with an id is a normal object, not an error.
	r.resp.Body = []byte(`{"id":"abc"}`)
	if got := m.errorInfoURL(r); got != "" {
		t.Fatalf("normal 200 produced %q", got)
	}
}

func TestDetailMessageBase64Decoded(t *testing.T) {
	trace := "org.springframework.http.converter.HttpMessageNotReadableException: Could not read JSON\n\tat com.demo.Foo.bar(Foo.java:164)"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":          500,
			"message":       "服务器端出现异常，请联系维护人员进行处理",
			"detailMessage": base64.StdEncoding.EncodeToString([]byte(trace)),
		})
	}))
	t.Cleanup(srv.Close)

	m, driver := openApp(t)
	typeInto(t, driver, "URL", srv.URL+"/api")
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "500", 3*time.Second)
	if !shows(driver, "Foo.java:164") {
		var got []string
		for _, l := range driver.Snapshot().Labels {
			got = append(got, l.Value)
		}
		t.Fatalf("decoded detailMessage not shown; screen has: %s", strings.Join(got, " | "))
	}
	item := m.ws.ActiveRequest()
	if got := m.runs[item.ID].detailDecoded; got != trace {
		t.Fatalf("detailDecoded = %q", got)
	}

	// Variants decode; a plain message is left alone.
	if got := decodeBase64Text(base64.RawURLEncoding.EncodeToString([]byte(trace))); got != trace {
		t.Fatalf("url-safe unpadded = %q", got)
	}
	// A value in the rotated variant the toolbox decodes with 变体解码: the
	// first two characters moved to the end. The same holds when the text's
	// length leaves padding "=" inside the rotated string.
	for _, text := range []string{trace, trace + "!", trace + "!!"} {
		plain := strings.TrimRight(base64.StdEncoding.EncodeToString([]byte(text)), "=")
		rotated := plain[2:] + plain[:2]
		if got := decodeBase64Text(rotated); got != text {
			t.Fatalf("variant decode of %d bytes = %q, want %q", len(text), got, text)
		}
		body, _ := json.Marshal(map[string]any{"detailMessage": rotated})
		if got := detailMessageDecoded(body); got != text {
			t.Fatalf("detailMessageDecoded on a variant value = %q", got)
		}
	}
	// Line-wrapped base64 decodes too.
	wrapped := base64.StdEncoding.EncodeToString([]byte(trace))
	if got := decodeBase64Text(wrapped[:20] + "\n" + wrapped[20:]); got != trace {
		t.Fatalf("wrapped value = %q", got)
	}
	for _, plain := range []string{"", "服务器端出现异常", "参数错误：id 不能为空", "IllegalArgumentException"} {
		if got := decodeBase64Text(plain); got != "" {
			t.Fatalf("plain %q decoded to %q", plain, got)
		}
	}
}

// A long decoded detailMessage wraps inside the response pane; it must not
// widen the right column and squeeze the module and interface columns away.
func TestLongDecodedDetailKeepsColumns(t *testing.T) {
	trace := strings.Repeat("\tat com.crcc.project.material.api.server.matcode.service.MatCodeApiService.getOverseasMaterialPage(MatCodeApiService.java:311)\n", 30)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":          500,
			"detailMessage": base64.StdEncoding.EncodeToString([]byte(trace)),
		})
	}))
	t.Cleanup(srv.Close)

	_, driver := openApp(t)
	typeInto(t, driver, "URL", srv.URL+"/api")
	before, ok := findHit(driver, func(l string) bool { return l == "搜索接口" })
	if !ok {
		t.Fatal("sidebar search box missing before sending")
	}
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "500", 3*time.Second)
	if !shows(driver, "detailMessage 解码（Base64）") {
		t.Fatal("decoded block missing")
	}
	after, ok := findHit(driver, func(l string) bool { return l == "搜索接口" })
	if !ok {
		t.Fatal("sidebar search box missing after sending")
	}
	if after.Width < before.Width*0.9 || after.X < before.X-4 {
		t.Fatalf("sidebar squeezed after sending: before=%+v after=%+v", before, after)
	}
}

// The decoded detailMessage pane can be resized with its splitter, closed,
// and opened again.
func TestDetailDecodeCloseAndResize(t *testing.T) {
	trace := "com.demo.BizException: 物料分类不存在\n\tat com.demo.Foo.bar(Foo.java:164)"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":          500,
			"detailMessage": base64.StdEncoding.EncodeToString([]byte(trace)),
		})
	}))
	t.Cleanup(srv.Close)

	m, driver := openApp(t)
	typeInto(t, driver, "URL", srv.URL+"/api")
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "500", 3*time.Second)
	titleY := func() float32 {
		t.Helper()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, l := range driver.Snapshot().Labels {
			if l.Value == "detailMessage 解码（Base64）" {
				return l.Bounds.Y
			}
		}
		t.Fatalf("decoded pane title missing: %v", driver.Snapshot().Labels)
		return 0
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "调整解码内容高度" }); !ok {
		t.Fatal("resize splitter of the decoded pane missing")
	}
	before := titleY()
	if before < 0 {
		t.Fatal("decoded pane title has no position")
	}
	// Moving the splitter up (as a drag does) makes the decoded pane taller.
	m.detailSplit.Pos -= 60
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	after := titleY()
	if after > before-20 {
		t.Fatalf("decoded pane did not grow: title y %v -> %v", before, after)
	}
	// Closing hides the pane and its splitter.
	clickLabel(t, driver, "关闭")
	if shows(driver, "detailMessage 解码（Base64）") {
		t.Fatal("decoded pane still shown after close")
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "调整解码内容高度" }); ok {
		t.Fatal("splitter still shown after close")
	}
	// It opens again from the row at the bottom.
	clickLabel(t, driver, "显示 detailMessage 解码")
	if !shows(driver, "detailMessage 解码（Base64）") {
		t.Fatal("decoded pane did not reopen")
	}
}

// The decoded detailMessage text can be dragged to select and copied.
func TestDecodedDetailMessageSelectable(t *testing.T) {
	trace := "com.demo.BizException: 物料分类不存在\n\tat com.demo.Foo.bar(Foo.java:164)"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":          500,
			"detailMessage": base64.StdEncoding.EncodeToString([]byte(trace)),
		})
	}))
	t.Cleanup(srv.Close)

	m, driver := openApp(t)
	typeInto(t, driver, "URL", srv.URL+"/api")
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "500", 3*time.Second)
	b, ok := findHit(driver, func(l string) bool { return l == "detailMessage 解码内容" })
	if !ok {
		t.Fatalf("decoded detailMessage text view missing: %s", hitLabels(driver))
	}
	if err := driver.Press(b.X+12, b.Y+12, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(b.X+16, b.Y+14); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(b.X+140, b.Y+34); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(b.X+140, b.Y+34, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m.detailView.Has() {
		t.Fatal("drag did not select decoded detailMessage")
	}
	selected := m.detailView.Text()
	if !strings.Contains(selected, "BizException") && !strings.Contains(selected, "Foo.java") {
		t.Fatalf("selected text = %q", selected)
	}
}
