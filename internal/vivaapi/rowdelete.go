package vivaapi

import (
	"time"

	"github.com/vivaui/viva/ui"
)

// deleteArmWindow is how long a row's delete button waits for the second
// press before it turns back into "删除" on its own.
const deleteArmWindow = 4 * time.Second

// deleteButton is a row's delete action. The first press arms it and shows
// "确认"; the second removes the row. No dialog interrupts the work, and
// ⌘Z/Ctrl+Z restores a row deleted by mistake.
func (m *model) deleteButton(id, tip string, remove func()) {
	if m.deleteArmed == id {
		if ui.Button("确认").XSmall().Danger().Tooltip("再点一次删除，⌘Z 可撤销").Clicked() {
			m.deleteArmed = ""
			// The row is declared inside the list it removes from: change the
			// list after the paint.
			ui.After(remove)
		}
		return
	}
	if ui.Button("删除").XSmall().Ghost().Tooltip(tip).Clicked() {
		m.deleteArmed = id
		m.deleteArmedAt = time.Now()
		ui.Canvas().RequestFrameIn(deleteArmWindow)
	}
}
