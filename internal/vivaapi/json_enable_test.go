package vivaapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/ui"

	"toolpocket/internal/store"
)

func TestJSONStructureEnableCheckbox(t *testing.T) {
	var mu sync.Mutex
	lastBody := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastBody = string(b)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	m, driver := openApp(t)
	m.ws.UI.ReqLayout = "vertical"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "接口 POST 示例")
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL + "/api"
	item.Request.Body = store.Body{Type: store.BodyJSON, Raw: `{"a":1,"b":{"c":"x","d":true}}`}
	syncUndo(m)
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "结构")
	hasHeader := false
	for _, l := range driver.Snapshot().Labels {
		if l.Value == "启用" {
			hasHeader = true
		}
	}
	if !hasHeader {
		t.Fatalf("structure view has no 启用 column: %s", hitLabels(driver))
	}
	// Rows in order: a, b, b.c, b.d — uncheck the last one.
	clickLabelN(t, driver, "字段启用", 3)
	if got := m.ws.ActiveRequest().Request.Body.DisabledJSON; len(got) != 1 || got[0] != "/b/d" {
		t.Fatalf("disabled fields = %v, want [/b/d]", got)
	}
	clickLabel(t, driver, "发送")
	waitFor(t, driver, "200 OK", 3*time.Second)
	mu.Lock()
	body := lastBody
	mu.Unlock()
	if strings.Contains(body, `"d"`) || !strings.Contains(body, `"c"`) || !strings.Contains(body, `"a"`) {
		t.Fatalf("sent body kept the disabled field or dropped others: %s", body)
	}

	// Undo puts the check back.
	if err := driver.Chord(ui.Primary, "z"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := m.ws.ActiveRequest().Request.Body.DisabledJSON; len(got) != 0 {
		t.Fatalf("undo did not re-enable the field: %v", got)
	}
}
