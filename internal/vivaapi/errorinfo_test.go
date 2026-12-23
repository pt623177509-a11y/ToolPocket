package vivaapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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
	if !shows(driver, want) {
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
