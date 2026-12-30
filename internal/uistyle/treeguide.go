package uistyle

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Tree guide geometry shared by the suite's hierarchical lists: a thin rail,
// a one-pixel reach across row gaps and a soft rounded elbow on the last row.
const (
	treeGuideWidth float32 = 1.5
	treeGuideReach float32 = 1
	treeGuideRound float32 = 4
)

// TreeRail paints a full-height vertical guide rail at x across the current
// row. It reaches a pixel past the row so the gaps between rows never break
// the line.
func TreeRail(d *ui.DrawContext, x float32, color gfx.Color) {
	d.Canvas.Fill(gfx.Rect{
		X:      x - treeGuideWidth/2,
		Y:      d.Rect.Y - treeGuideReach,
		Width:  treeGuideWidth,
		Height: d.Rect.Height + 2*treeGuideReach,
	}, color)
}

// TreeGuide paints the guide of one tree row: a vertical rail at railX that
// runs the whole row when continues is true, or stops at the row's middle and
// curls into the content with a small rounded elbow when the branch ends on
// this row. A short horizontal tick joins the rail to endX.
func TreeGuide(d *ui.DrawContext, railX, endX float32, continues bool, color gfx.Color) {
	r := d.Rect
	if r.Width <= 0 || r.Height <= 0 {
		return
	}
	top := r.Y - treeGuideReach
	height := r.Height + 2*treeGuideReach
	bounds := gfx.Rect{X: r.X, Y: top, Width: r.Width, Height: height}
	lx := railX - r.X
	ly := r.Y + r.Height/2 - top
	ex := endX - r.X
	if ex <= lx {
		return
	}
	style := gfx.PathStyle{Stroke: color, StrokeWidth: treeGuideWidth, Cap: gfx.CapRound, Join: gfx.JoinRound}
	if continues {
		d.Canvas.Fill(gfx.Rect{X: railX - treeGuideWidth/2, Y: top, Width: treeGuideWidth, Height: height}, color)
		d.Canvas.DrawPath(gfx.NewPath(r.Width, height, gfx.MoveTo(lx, ly), gfx.LineTo(ex, ly)), bounds, style)
		return
	}
	corner := treeGuideRound
	if gap := ex - lx; gap < corner {
		corner = gap
	}
	path := gfx.NewPath(r.Width, height,
		gfx.MoveTo(lx, 0),
		gfx.LineTo(lx, ly-corner),
		gfx.QuadTo(lx, ly, lx+corner, ly),
		gfx.LineTo(ex, ly),
	)
	d.Canvas.DrawPath(path, bounds, style)
}
