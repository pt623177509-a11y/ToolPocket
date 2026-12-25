package uistyle

import (
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// HoverRevealSlot is the animation slot a row's hover reveal uses on its owner.
const HoverRevealSlot uint8 = 74

// HoverRevealMotion matches Winc's sidebar tree row: the full name eases out
// quickly on hover (cubic ease-out), so the response feels immediate instead of
// waiting for a slow ease-in-out start.
var HoverRevealMotion = gfx.Motion{Duration: 240 * time.Millisecond, Easing: gfx.EaseOut}

// HoverRevealRetractMotion draws the name back faster than it expands when the
// pointer leaves the row.
var HoverRevealRetractMotion = gfx.Motion{Duration: 120 * time.Millisecond, Easing: gfx.EaseOut}

func blendOver(base, top gfx.Color) gfx.Color {
	a := top.Alpha
	return gfx.Color{
		Red:   base.Red*(1-a) + top.Red*a,
		Green: base.Green*(1-a) + top.Green*a,
		Blue:  base.Blue*(1-a) + top.Blue*a,
		Alpha: 1,
	}
}

func mixColor(a, b gfx.Color, t float32) gfx.Color {
	return gfx.Color{
		Red:   a.Red + (b.Red-a.Red)*t,
		Green: a.Green + (b.Green-a.Green)*t,
		Blue:  a.Blue + (b.Blue-a.Blue)*t,
		Alpha: 1,
	}
}

// RevealLabel continues a truncated single-line name over the pane on hover,
// easing out and drawing back on pointer leave. Every app in the suite that
// reveals long row names on hover uses this one implementation so the speed
// and curve stay the same everywhere.
func RevealLabel(theme gfx.Theme, owner gfx.ID, rowRect *gfx.Rect, normalBg, hoverBg gfx.Color, text string, size, weight float32, color gfx.Color) func(*ui.DrawContext) {
	return func(d *ui.DrawContext) {
		r := d.Rect
		if r.Width <= 0 {
			return
		}
		style := gfx.TextStyle{Size: size, Weight: weight, Color: color}
		fullW := d.Canvas.TextWidthStyle(text, style)
		if fullW <= r.Width+0.5 {
			d.Canvas.Animate(owner, HoverRevealSlot, 0, HoverRevealRetractMotion)
			return
		}
		show := !owner.IsZero() && d.Canvas.Hovered() == owner && d.Canvas.Pressed().IsZero() &&
			d.Canvas.WindowActive() && !d.Canvas.HoverFromLayout()
		target := float32(0)
		motion := HoverRevealRetractMotion
		if show {
			target = 1
			motion = HoverRevealMotion
		}
		progress := d.Canvas.Animate(owner, HoverRevealSlot, target, motion)
		if progress <= 0.001 {
			return
		}
		rr := *rowRect
		if rr.Width <= 0 || rr.Height <= 0 {
			rr = r
		}
		bandColor := mixColor(blendOver(theme.Card, normalBg), blendOver(theme.Card, hoverBg), progress)
		extra := fullW - r.Width + 8
		if extra < 0 {
			extra = 0
		}
		right := r.X + r.Width + extra*progress
		if maxRight := d.Frame.Bounds().Right() - 8; right > maxRight {
			right = maxRight
		}
		if right <= r.X+1 {
			return
		}
		band := gfx.Rect{X: r.X, Y: rr.Y + 1, Width: right - r.X, Height: rr.Height - 2}
		if band.Height < 18 {
			band = gfx.Rect{X: r.X, Y: rr.Y, Width: right - r.X, Height: rr.Height}
		}
		d.Canvas.PushLayer(uint16(ui.LayerPaneChrome))
		defer d.Canvas.PopLayer()
		d.Canvas.PushOverlayClip(band)
		defer d.Canvas.PopOverlayClip()
		d.Canvas.Rounded(band, 8, bandColor)
		d.Canvas.Label(text, gfx.Rect{X: r.X, Y: r.Y, Width: fullW, Height: r.Height}, style)
	}
}
