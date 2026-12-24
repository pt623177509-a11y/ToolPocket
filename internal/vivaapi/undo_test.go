package vivaapi

import (
	"testing"
	"time"

	"github.com/vivaui/viva/ui"

	"toolpocket/internal/store"
)

// syncUndo settles the undo history after the test changed the workspace
// directly: the change becomes part of the starting state, not an undo step.
func syncUndo(m *model) {
	m.persist()
	m.undoStack = nil
	m.undoEditPaths = nil
}

func TestRowDeleteTwoPressesAndUndo(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.Params = []store.KV{{ID: "row1", Key: "q", Value: "1", Type: store.ParamString, Enabled: true}}
	syncUndo(m)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	isArmed := func() bool {
		_, ok := findHit(driver, func(l string) bool { return l == "确认" })
		return ok
	}

	// The first press arms the button; the row stays until the second press.
	clickLabel(t, driver, "删除")
	if shows(driver, "删除参数「q」？") {
		t.Fatal("row delete must not open a dialog")
	}
	if !isArmed() || len(m.ws.ActiveRequest().Request.Params) != 1 {
		t.Fatalf("first press should arm only: armed=%v params=%+v", isArmed(), m.ws.ActiveRequest().Request.Params)
	}
	// An armed button that is left alone turns back into "删除".
	m.deleteArmedAt = time.Now().Add(-deleteArmWindow - time.Second)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if isArmed() || len(m.ws.ActiveRequest().Request.Params) != 1 {
		t.Fatal("armed delete did not expire back to 删除")
	}

	clickLabel(t, driver, "删除")
	clickLabel(t, driver, "确认")
	if len(m.ws.ActiveRequest().Request.Params) != 0 {
		t.Fatalf("second press did not delete the row: %+v", m.ws.ActiveRequest().Request.Params)
	}

	// Primary+Z (⌘Z / Ctrl+Z) brings the row back and says so.
	if err := driver.Chord(ui.Primary, "z"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	got := m.ws.ActiveRequest()
	if got == nil || len(got.Request.Params) != 1 || got.Request.Params[0].Key != "q" || got.Request.Params[0].Value != "1" {
		t.Fatalf("undo did not restore the row: %+v", got)
	}
	if !shows(driver, "已撤销") {
		t.Fatalf("undo toast missing: %v", driver.Snapshot().Labels)
	}
}

func TestUndoTypingBurstAndStepLimit(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.Params = []store.KV{{ID: "row1", Key: "q", Value: "1", Type: store.ParamString, Enabled: true}}
	syncUndo(m)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// Typing into a field is one undo step, not one per keystroke.
	clickLabel(t, driver, "参数值")
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	for _, ch := range "hello" {
		if err := driver.Type(string(ch)); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if got := m.ws.ActiveRequest().Request.Params[0].Value; got != "hello" {
		t.Fatalf("typed value = %q", got)
	}
	undo := func() {
		t.Helper()
		if err := driver.Chord(ui.Primary, "z"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	undo()
	if got := m.ws.ActiveRequest().Request.Params[0].Value; got != "1" {
		t.Fatalf("one undo should revert the whole typed value, got %q", got)
	}

	// The setting keeps at most that many steps.
	clickLabel(t, driver, "设置")
	clickLabel(t, driver, "VivaAPI")
	if m.ws.Settings.UndoSteps != 20 {
		t.Fatalf("default undo steps = %d, want 20", m.ws.Settings.UndoSteps)
	}
	typeInto(t, driver, "撤销步数", "2")
	if m.ws.Settings.UndoSteps != 2 {
		t.Fatalf("undo steps setting = %d, want 2", m.ws.Settings.UndoSteps)
	}
	clickLabel(t, driver, "关闭")

	for _, v := range []string{"a", "b", "c"} {
		m.undoEditPaths = nil // three separate operations
		m.ws.ActiveRequest().Request.Params[0].Value = v
		m.persist()
	}
	undo() // back to "b"
	if got := m.ws.ActiveRequest().Request.Params[0].Value; got != "b" {
		t.Fatalf("first undo = %q, want b", got)
	}
	undo() // back to "a"
	if got := m.ws.ActiveRequest().Request.Params[0].Value; got != "a" {
		t.Fatalf("second undo = %q, want a", got)
	}
	undo() // nothing left: "a" stays
	if got := m.ws.ActiveRequest().Request.Params[0].Value; got != "a" {
		t.Fatalf("third undo changed the value to %q with no steps left", got)
	}
	if !shows(driver, "没有可撤销的操作") {
		t.Fatalf("empty undo hint missing: %v", driver.Snapshot().Labels)
	}
}

// Typing into a row that was just added must undo the typing alone; the row
// itself stays until the undo before it.
func TestUndoAfterAddingRowKeepsTheRow(t *testing.T) {
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.Params = []store.KV{{ID: "row1", Key: "q", Value: "1", Type: store.ParamString, Enabled: true}}
	syncUndo(m)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "＋ 添加参数")
	if got := len(m.ws.ActiveRequest().Request.Params); got != 2 {
		t.Fatalf("add row: %d params", got)
	}
	clickLabelN(t, driver, "参数名", 1)
	for _, ch := range "foo" {
		if err := driver.Type(string(ch)); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	undo := func() {
		t.Helper()
		if err := driver.Chord(ui.Primary, "z"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	undo()
	params := m.ws.ActiveRequest().Request.Params
	if len(params) != 2 {
		t.Fatalf("undo removed the row that was just added: %+v", params)
	}
	if params[1].Key != "" {
		t.Fatalf("undo did not revert the typed key: %+v", params[1])
	}
	undo()
	if got := len(m.ws.ActiveRequest().Request.Params); got != 1 {
		t.Fatalf("second undo did not remove the added row: %d params", got)
	}
}
