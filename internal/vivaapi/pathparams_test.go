package vivaapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPathParamsInURLSubstitutedOnSend(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	m, driver := openApp(t)
	typeInto(t, driver, "URL", srv.URL+"/api/supInfo/info/{{supId}}")
	item := m.ws.ActiveRequest()
	if len(item.Request.PathParams) != 1 || item.Request.PathParams[0].Key != "supId" {
		t.Fatalf("path params not parsed from URL: %+v", item.Request.PathParams)
	}
	if !shows(driver, "路径参数") {
		t.Fatalf("path params section missing: %v", driver.Snapshot().Labels)
	}
	typeInto(t, driver, "路径参数值", "S-123")
	if item.Request.PathParams[0].Value != "S-123" {
		t.Fatalf("path param value = %q", item.Request.PathParams[0].Value)
	}
	// The URL keeps its placeholder; the value replaces it when sent.
	if !strings.Contains(item.Request.URL, "{{supId}}") {
		t.Fatalf("URL placeholder was rewritten: %q", item.Request.URL)
	}
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && !run.sending && run.resp != nil
	}, "response", 3*time.Second)
	if gotPath != "/api/supInfo/info/S-123" {
		t.Fatalf("request path = %q, want /api/supInfo/info/S-123", gotPath)
	}
}

func TestPathParamsAppearForExistingURL(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.URL = "https://api.example.test/api/supInfo/info/{{supId}}"
	item.Request.PathParams = nil
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(item.Request.PathParams) != 1 || item.Request.PathParams[0].Key != "supId" {
		t.Fatalf("path params not synced on paint: %+v", item.Request.PathParams)
	}
	if _, ok := findHit(driver, func(l string) bool { return l == "路径参数值" }); !ok {
		t.Fatalf("path param value field missing: %s", hitLabels(driver))
	}
}
