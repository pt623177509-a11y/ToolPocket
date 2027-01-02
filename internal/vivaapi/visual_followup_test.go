package vivaapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"toolpocket/internal/httpclient"
)

func TestEnvSelectSitsRightOfInterfaceTabs(t *testing.T) {
	_, driver := openApp(t)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	tabs := hitBounds(t, driver, "历史")
	env := hitBounds(t, driver, "当前环境")
	if env.X < tabs.X+tabs.Width-1 {
		t.Fatalf("environment select should sit right of the interface tabs: tabs=%v env=%v", tabs, env)
	}
	if env.Y+env.Height <= tabs.Y+1 || env.Y >= tabs.Y+tabs.Height-1 {
		t.Fatalf("environment select should share the tab row: tabs=%v env=%v", tabs, env)
	}
	found := false
	for _, label := range driver.Snapshot().Labels {
		if label.Value != "环境" {
			continue
		}
		found = true
		cx, cy := label.Bounds.X+label.Bounds.Width/2, label.Bounds.Y+label.Bounds.Height/2
		if cx < env.X || cx > env.X+env.Width || cy < env.Y || cy > env.Y+env.Height {
			t.Fatalf("环境 label should sit inside the environment pill: label=%v env=%v", label.Bounds, env)
		}
		if label.Bounds.X >= env.X+env.Width/2 {
			t.Fatalf("环境 label should sit left of the environment name: label=%v env=%v", label.Bounds, env)
		}
	}
	if !found {
		t.Fatal("side bar should show a 环境 label beside the environment select")
	}
}

func TestSendDropdownDownloadsResponseFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, `{"download":true,"path":"/file"}`)
	}))
	defer srv.Close()

	// Suggested name/extension mapping.
	name, ext := downloadSuggestedName(&httpclient.Response{ContentType: "application/json", Actual: &httpclient.ActualRequest{URL: srv.URL + "/api/report"}})
	if name != "report.json" || ext != "json" {
		t.Fatalf("suggested name = %q ext=%q", name, ext)
	}

	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL + "/api/file"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "downloaded.json")
	if err := driver.QueueSaveFile(out, nil); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "发送选项")
	clickLabel(t, driver, "发送并下载…")
	deadline := time.Now().Add(3 * time.Second)
	var saved []byte
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(out); err == nil && len(b) > 0 {
			saved = b
			break
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if string(saved) != `{"download":true,"path":"/file"}` {
		t.Fatalf("downloaded file = %q", saved)
	}
	waitUntil(t, driver, func() bool {
		run := m.runs[m.activeTabKey()]
		return run != nil && run.resp != nil && run.resp.StatusCode == 200
	}, "download response", 3*time.Second)
	if len(m.pendingDownload) != 0 {
		t.Fatalf("pending download not cleared: %+v", m.pendingDownload)
	}
}
