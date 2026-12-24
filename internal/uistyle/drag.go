// Package uistyle holds small visual treatments shared by the suite's pages.
package uistyle

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// DragSourceOpacity fades the row being dragged while it is in motion.
const DragSourceOpacity float32 = 0.55

// DrawInsertionLine paints the shared drag insertion indicator. The line sits
// inside the target row, a little above the bottom edge or below the top edge,
// and is drawn over the row's children so neighboring rows cannot hide it.
func DrawInsertionLine(d *ui.DrawContext, bottom bool) {
	const lineHeight float32 = 3
	y := d.Rect.Y + 2
	if bottom {
		y = d.Rect.Bottom() - 2 - lineHeight
	}
	d.Canvas.Rounded(gfx.Rect{
		X:      d.Rect.X + 8,
		Y:      y,
		Width:  d.Rect.Width - 16,
		Height: lineHeight,
	}, 1.5, d.Theme.Info)
}

// TitlebarPadding returns the horizontal room a top row keeps for the window
// buttons. A hosted page gets no extra room because its host owns the titlebar.
func TitlebarPadding(hosted bool) (left, right float32) {
	if hosted {
		return 12, 12
	}
	leading, trailing := ui.TitlebarInsets()
	return max(14, leading+8), max(14, trailing+8)
}
