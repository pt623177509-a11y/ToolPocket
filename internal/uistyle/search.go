package uistyle

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// ClearIcon is the × glyph shown at the end of a search field.
var ClearIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 7), gfx.LineTo(17, 17),
	gfx.MoveTo(17, 7), gfx.LineTo(7, 17),
}}

// ClearAction adds a × button at the end of a search field while it holds
// text and clears the bound string when pressed. It returns the field and
// whether this paint cleared the value, so the page can refresh what it shows.
func ClearAction(field ui.Box, value *string) (ui.Box, bool) {
	if *value == "" {
		return field, false
	}
	field = field.Action(ClearIcon, "清除搜索")
	if field.ActionClicked() {
		*value = ""
		return field, true
	}
	return field, false
}
