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

func TestEnvSelectSitsBelowProjectSwitcher(t *testing.T) {
	_, driver := openApp(t)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	project := hitBounds(t, driver, "当前项目")
	env := hitBounds(t, driver, "当前环境")
	if env.Y < project.Y+project.Height-1 {
		t.Fatalf("environment select should sit below the project switcher: project=%v env=%v", project, env)
	}
	if env.X < project.X-1 || env.X+env.Width > project.X+project.Width+1 {
		t.Fatalf("environment select should align inside the module column: project=%v env=%v", project, env)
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
