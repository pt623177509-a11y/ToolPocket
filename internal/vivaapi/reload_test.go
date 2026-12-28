package vivaapi

import (
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"toolpocket/internal/store"
)

// Typing schedules a save; once it lands, the page's 500 ms check has to see
// the file as this window's own. Reloading it replaced every item the fields
// bind to, which took the focus off the field being typed in.
func TestTypingKeepsFocusAfterOwnSave(t *testing.T) {
	m, driver := openApp(t)
	b, ok := findHit(driver, func(l string) bool { return l == "URL" })
	if !ok {
		t.Fatalf("no URL; have: %s", hitLabels(driver))
	}
	if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	focused := driver.Snapshot().Focused
	if focused == (gfx.ID{}) {
		t.Fatal("URL did not take the focus")
	}
	if err := driver.Type("x"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	m.saver.flushNow()
	ws := m.ws
	m.lastWorkspaceCheck = time.Time{} // the page checks the file every 500 ms
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.ws != ws {
		t.Fatal("own save reloaded the workspace")
	}
	if got := driver.Snapshot().Focused; got != focused {
		t.Fatalf("field lost the focus after its own save (focused %v, was %v)", got, focused)
	}
	item := m.ws.ActiveRequest()
	if item == nil || item.Request == nil || !strings.Contains(item.Request.URL, "x") {
		t.Fatalf("typed text was lost: %+v", item)
	}
	// A second save with nothing new must not reload either.
	m.persist()
	m.saver.flushNow()
	m.lastWorkspaceCheck = time.Time{}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.ws != ws {
		t.Fatal("unchanged save reloaded the workspace")
	}
	if got := driver.Snapshot().Focused; got != focused {
		t.Fatal("field lost the focus after an unchanged save")
	}
}

// A file another window saved is still picked up.
func TestAnotherWriterReloadsWorkspace(t *testing.T) {
	m, driver := openApp(t)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	m.saver.flushNow()
	other, err := store.Load(m.path, m.secrets)
	if err != nil {
		t.Fatal(err)
	}
	mod := other.ActiveModule()
	if mod == nil {
		t.Fatal("no module in the saved workspace")
	}
	mod.Name = "另一窗口"
	if err := store.Save(m.path, other, m.secrets); err != nil {
		t.Fatal(err)
	}
	m.lastWorkspaceCheck = time.Time{}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := m.ws.ActiveModule(); got == nil || got.Name != "另一窗口" {
		t.Fatalf("another window's save was not loaded: %+v", got)
	}
}
