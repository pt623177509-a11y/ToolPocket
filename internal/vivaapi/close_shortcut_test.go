package vivaapi

import (
	"testing"

	"github.com/vivaui/viva/ui"
)

// VivaAPI's close-window shortcut closes its active right-side tab first; with
// no tab open it leaves the window to close.
func TestCloseOwnShortcutClosesActiveTab(t *testing.T) {
	m, driver := openApp(t)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	before := len(m.ws.TabList())
	if before == 0 {
		t.Fatal("expected an open tab in the default workspace")
	}
	if _, err := driver.ShortcutChord(ui.Primary, 'w'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := len(m.ws.TabList()); got != before-1 {
		t.Fatalf("close shortcut did not close the active tab: %d -> %d", before, got)
	}
	for _, tab := range m.ws.TabList() {
		m.closeTab(tab.ID)
	}
	if m.closeOwnShortcut() {
		t.Fatal("closeOwnShortcut should report false with no open tab")
	}
}
