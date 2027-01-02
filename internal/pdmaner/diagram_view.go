package pdmaner

import (
	"math"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// diagramView is the pan/zoom state of the relationship diagram on screen.
// The coordinates are in the canvas control's local pixels: a world point w
// lands at pan + w*zoom, and the canvas adds its own top-left corner.
type diagramView struct {
	id     string
	zoom   float32
	panX   float32
	panY   float32
	fitted bool
	fitW   float32
	fitH   float32
	rect   gfx.Rect

	dragging   bool
	panning    bool
	pressX     float32
	pressY     float32
	lastX      float32
	lastY      float32
	pressCell  string
	pressEdge  string
	hoverCell  string
	clickCount int
	dragNodeID string
	dragOrigX  float32
	dragOrigY  float32
	pressWX    float32
	pressWY    float32

	pb      gfx.PathBuilder
	scratch []gfx.Point
}

func (v *diagramView) reset(id string) {
	*v = diagramView{id: id}
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (v *diagramView) applyFit(sc *diagramScene, rect gfx.Rect) {
	v.fitted = true
	v.fitW, v.fitH = rect.Width, rect.Height
	v.zoom = 1
	v.panX, v.panY = 0, 0
	if !sc.bounds.ok {
		v.panX, v.panY = rect.Width/2, rect.Height/2
		return
	}
	bw := sc.bounds.maxX - sc.bounds.minX
	bh := sc.bounds.maxY - sc.bounds.minY
	const margin = float32(28)
	z := float32(1)
	if bw > 0 || bh > 0 {
		zx, zy := float32(1), float32(1)
		if bw > 0 {
			zx = (rect.Width - 2*margin) / bw
		}
		if bh > 0 {
			zy = (rect.Height - 2*margin) / bh
		}
		z = min(min(zx, zy), 1)
		if z < 0.12 {
			z = 0.12
		}
	}
	cx := (sc.bounds.minX + sc.bounds.maxX) / 2
	cy := (sc.bounds.minY + sc.bounds.maxY) / 2
	v.zoom = z
	v.panX = rect.Width/2 - cx*z
	v.panY = rect.Height/2 - cy*z
}

// zoomAt scales the view by factor while keeping the world point under
// (localX, localY) in place.
func (v *diagramView) zoomAt(localX, localY, factor float32) {
	if v.zoom <= 0 {
		v.zoom = 1
	}
	z := clampF(v.zoom*factor, 0.12, 4)
	if z == v.zoom {
		return
	}
	wx := (localX - v.panX) / v.zoom
	wy := (localY - v.panY) / v.zoom
	v.zoom = z
	v.panX = localX - wx*z
	v.panY = localY - wy*z
	v.fitted = false
}

func (m *Model) diagramZoomBy(factor float32) {
	v := &m.diagView
	if v.rect.Width <= 0 || v.rect.Height <= 0 || v.zoom <= 0 {
		return
	}
	v.zoomAt(v.rect.Width/2, v.rect.Height/2, factor)
}

func (m *Model) diagramZoomTo100() {
	v := &m.diagView
	if v.rect.Width <= 0 || v.rect.Height <= 0 || v.zoom <= 0 {
		return
	}
	v.zoomAt(v.rect.Width/2, v.rect.Height/2, 1/v.zoom)
}

func (m *Model) diagramFit(sc *diagramScene) {
	v := &m.diagView
	if v.rect.Width > 0 && v.rect.Height > 0 {
		v.applyFit(sc, v.rect)
		return
	}
	v.zoom = 0
	v.fitted = true
}

// diagramTableAt returns the table under the canvas-local point, or -1.
func (m *Model) diagramTableAt(sc *diagramScene, v *diagramView, lx, ly float32) int {
	if sc == nil || v.zoom <= 0 {
		return -1
	}
	wx := (lx - v.panX) / v.zoom
	wy := (ly - v.panY) / v.zoom
	for i := len(sc.tables) - 1; i >= 0; i-- {
		t := &sc.tables[i]
		if wx >= t.x && wx <= t.x+t.w && wy >= t.y && wy <= t.y+t.h {
			return i
		}
	}
	return -1
}

func (m *Model) diagramPointer(e gfx.PointerEvent) gfx.EventResult {
	v := &m.diagView
	if v.id == "" || v.zoom <= 0 {
		return gfx.EventResult{}
	}
	sc := m.sceneByID(v.id)
	if sc == nil {
		return gfx.EventResult{}
	}
	lx := e.X - v.rect.X
	ly := e.Y - v.rect.Y
	switch e.Kind {
	case gfx.PointerDown:
		if e.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		v.dragging = true
		v.panning = false
		v.pressX, v.pressY = e.X, e.Y
		v.lastX, v.lastY = e.X, e.Y
		v.pressCell, v.pressEdge = "", ""
		v.dragNodeID = ""
		v.clickCount = e.ClickCount
		v.pressWX, v.pressWY = (lx-v.panX)/v.zoom, (ly-v.panY)/v.zoom
		if i := m.diagramTableAt(sc, v, lx, ly); i >= 0 {
			t := &sc.tables[i]
			v.pressCell = t.cellID
			v.dragNodeID = t.cellID
			v.dragOrigX, v.dragOrigY = t.x, t.y
		} else if i := m.diagramEdgeAt(sc, v, lx, ly); i >= 0 {
			v.pressEdge = sc.edges[i].cellID
		}
		return gfx.EventResult{Handled: true}
	case gfx.PointerMove:
		if v.dragging {
			if !v.panning {
				if abs32(e.X-v.pressX)+abs32(e.Y-v.pressY) > 4 {
					v.panning = true
				}
			}
			if !v.panning {
				return gfx.EventResult{Handled: true}
			}
			if v.dragNodeID != "" {
				// Drag a table node: move its cell on the canvas.
				dg := m.diagramByID(v.id)
				cell := diagramCellPtr(dg, v.dragNodeID)
				if dg == nil || cell == nil {
					return gfx.EventResult{Handled: true}
				}
				wx := (lx - v.panX) / v.zoom
				wy := (ly - v.panY) / v.zoom
				nx := float32(math.Round(float64(v.dragOrigX + wx - v.pressWX)))
				ny := float32(math.Round(float64(v.dragOrigY + wy - v.pressWY)))
				if cell.Position.X != nx || cell.Position.Y != ny {
					cell.Position = diagramPoint{X: nx, Y: ny}
					cell.hasPosition = true
					m.diagScenes = nil
					m.selectDiagramCell("table", v.dragNodeID)
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			v.panX += e.X - v.lastX
			v.panY += e.Y - v.lastY
			v.lastX, v.lastY = e.X, e.Y
			v.fitted = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		cell := ""
		if i := m.diagramTableAt(sc, v, lx, ly); i >= 0 {
			cell = sc.tables[i].cellID
		}
		if cell != v.hoverCell {
			v.hoverCell = cell
			return gfx.EventResult{Repaint: true}
		}
		return gfx.EventResult{}
	case gfx.PointerUp:
		if !v.dragging {
			return gfx.EventResult{}
		}
		wasPanning := v.panning
		v.dragging = false
		v.panning = false
		cell := v.pressCell
		edge := v.pressEdge
		nodeMoved := v.dragNodeID != ""
		v.pressCell, v.pressEdge, v.dragNodeID = "", "", ""
		if wasPanning && nodeMoved {
			m.pushUndo("移动表节点")
			m.markDirty()
			m.selectDiagramCell("table", cell)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if !wasPanning {
			switch {
			case cell != "":
				m.selectDiagramCell("table", cell)
				if v.clickCount >= 2 || e.ClickCount >= 2 {
					for i := range sc.tables {
						t := &sc.tables[i]
						if t.cellID == cell && t.targetID != "" && t.targetKind != "" {
							m.openTab(t.targetKind, t.targetID)
							break
						}
					}
				}
			case edge != "":
				m.selectDiagramCell("edge", edge)
			default:
				m.clearDiagramSelection()
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.PointerExit:
		if !v.dragging && v.hoverCell != "" {
			v.hoverCell = ""
			return gfx.EventResult{Repaint: true}
		}
	}
	return gfx.EventResult{}
}

// diagramEdgeAt returns the relation line closest to the canvas-local point,
// when it is within a few pixels of the line.
func (m *Model) diagramEdgeAt(sc *diagramScene, v *diagramView, lx, ly float32) int {
	if sc == nil || v.zoom <= 0 {
		return -1
	}
	wx := (lx - v.panX) / v.zoom
	wy := (ly - v.panY) / v.zoom
	limit := float32(8) / v.zoom
	best, bestDist := -1, limit
	for i := range sc.edges {
		e := &sc.edges[i]
		for j := 1; j < len(e.pts); j++ {
			d := pointSegmentDistance(wx, wy, e.pts[j-1], e.pts[j])
			if d < bestDist {
				best, bestDist = i, d
			}
		}
	}
	return best
}

func pointSegmentDistance(px, py float32, a, b diagramPoint) float32 {
	dx, dy := b.X-a.X, b.Y-a.Y
	length2 := dx*dx + dy*dy
	t := float32(0)
	if length2 > 0 {
		t = ((px-a.X)*dx + (py-a.Y)*dy) / length2
		t = clampF(t, 0, 1)
	}
	cx, cy := a.X+dx*t, a.Y+dy*t
	return float32(math.Hypot(float64(px-cx), float64(py-cy)))
}

func (m *Model) diagramScroll(e gfx.ScrollEvent) gfx.EventResult {
	v := &m.diagView
	if v.id == "" || v.zoom <= 0 || v.rect.Width <= 0 || e.DeltaY == 0 {
		return gfx.EventResult{}
	}
	lx := e.X - v.rect.X
	ly := e.Y - v.rect.Y
	factor := float32(math.Exp(float64(-e.DeltaY * 0.0015)))
	v.zoomAt(lx, ly, factor)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func diagramScreenRect(v *diagramView, rect gfx.Rect, x, y, w, h float32) gfx.Rect {
	return gfx.Rect{
		X:      rect.X + v.panX + x*v.zoom,
		Y:      rect.Y + v.panY + y*v.zoom,
		Width:  w * v.zoom,
		Height: h * v.zoom,
	}
}

func rectsOverlap(a, b gfx.Rect) bool {
	return a.X < b.X+b.Width && a.X+a.Width > b.X && a.Y < b.Y+b.Height && a.Y+a.Height > b.Y
}

// topRoundedRect builds a rectangle whose top corners are rounded and whose
// bottom corners are square, in local view-box coordinates.
func topRoundedRect(pb *gfx.PathBuilder, x, y, w, h, r float32) {
	if r > h {
		r = h
	}
	if r > w/2 {
		r = w / 2
	}
	pb.MoveTo(x+r, y)
	pb.LineTo(x+w-r, y)
	pb.QuadTo(x+w, y, x+w, y+r)
	pb.LineTo(x+w, y+h)
	pb.LineTo(x, y+h)
	pb.LineTo(x, y+r)
	pb.QuadTo(x, y, x+r, y)
	pb.Close()
}

// roundedPolyline appends a polyline with its corners eased by r to pb.
func roundedPolyline(pb *gfx.PathBuilder, pts []gfx.Point, r float32) {
	if len(pts) < 2 {
		return
	}
	pb.MoveTo(pts[0].X, pts[0].Y)
	for i := 1; i < len(pts)-1; i++ {
		prev, cur, next := pts[i-1], pts[i], pts[i+1]
		d1 := float32(math.Hypot(float64(cur.X-prev.X), float64(cur.Y-prev.Y)))
		d2 := float32(math.Hypot(float64(next.X-cur.X), float64(next.Y-cur.Y)))
		if d1 < 0.01 || d2 < 0.01 {
			continue
		}
		rr := min(r, min(d1, d2)/2)
		inX := cur.X + (prev.X-cur.X)*(rr/d1)
		inY := cur.Y + (prev.Y-cur.Y)*(rr/d1)
		outX := cur.X + (next.X-cur.X)*(rr/d2)
		outY := cur.Y + (next.Y-cur.Y)*(rr/d2)
		pb.LineTo(inX, inY)
		pb.QuadTo(cur.X, cur.Y, outX, outY)
	}
	last := pts[len(pts)-1]
	pb.LineTo(last.X, last.Y)
}

func edgeTouches(sc *diagramScene, e *diagramEdge, cellID string) bool {
	if cellID == "" {
		return false
	}
	if e.from >= 0 && sc.tables[e.from].cellID == cellID {
		return true
	}
	return e.to >= 0 && sc.tables[e.to].cellID == cellID
}

// pointAlongPolyline returns the world point at the given fraction of the
// polyline's length.
func pointAlongPolyline(pts []diagramPoint, frac float32) diagramPoint {
	if len(pts) == 0 {
		return diagramPoint{}
	}
	if len(pts) == 1 {
		return pts[0]
	}
	total := float32(0)
	for i := 1; i < len(pts); i++ {
		total += float32(math.Hypot(float64(pts[i].X-pts[i-1].X), float64(pts[i].Y-pts[i-1].Y)))
	}
	if total <= 0 {
		return pts[0]
	}
	want := total * clampF(frac, 0, 1)
	acc := float32(0)
	for i := 1; i < len(pts); i++ {
		seg := float32(math.Hypot(float64(pts[i].X-pts[i-1].X), float64(pts[i].Y-pts[i-1].Y)))
		if seg <= 0 {
			continue
		}
		if acc+seg >= want {
			t := (want - acc) / seg
			return diagramPoint{
				X: pts[i-1].X + (pts[i].X-pts[i-1].X)*t,
				Y: pts[i-1].Y + (pts[i].Y-pts[i-1].Y)*t,
			}
		}
		acc += seg
	}
	return pts[len(pts)-1]
}

func (m *Model) drawDiagram(d *ui.DrawContext, dgID string) {
	v := &m.diagView
	if v.id != dgID {
		v.reset(dgID)
	}
	sc := m.sceneByID(dgID)
	if sc == nil {
		return
	}
	rect := d.Rect
	if rect.Width <= 0 || rect.Height <= 0 {
		return
	}
	v.rect = rect
	if v.zoom <= 0 || (v.fitted && (v.fitW != rect.Width || v.fitH != rect.Height)) {
		v.applyFit(sc, rect)
		// The toolbar above was declared with the previous zoom: repaint once
		// so its percentage matches the view just fitted.
		d.Canvas.RequestFrame()
	}
	t := *d.Theme
	canvas := d.Canvas
	if sc.empty() {
		canvas.LabelCenter("这个关系图还没有内容", rect, gfx.TextStyle{Size: 12, Color: d.Fade(t.MutedForeground)})
		return
	}
	hover := v.hoverCell
	zoom := v.zoom

	// Group frames sit behind everything.
	for i := range sc.frames {
		f := &sc.frames[i]
		r := diagramScreenRect(v, rect, f.x, f.y, f.w, f.h)
		if !rectsOverlap(r, rect) {
			continue
		}
		canvas.Rounded(r, 8, d.Fade(t.Muted.WithAlpha(0.30)))
		canvas.DashedRoundedOutline(r, 8, 1, d.Fade(t.Border))
		if f.label != "" {
			fs := clampF(13*zoom, 9, 14)
			canvas.Label(f.label, gfx.Rect{X: r.X + 10, Y: r.Y + 6, Width: max(r.Width-20, 10), Height: fs + 8},
				gfx.TextStyle{Size: fs, Weight: gfx.WeightBold, Color: d.Fade(t.MutedForeground)})
		}
	}

	// Relation lines, under the nodes so the nodes stay clean.
	edgeIdle := t.Primary.WithAlpha(0.55)
	edgeHot := t.Primary.WithAlpha(0.95)
	edgeDim := t.Primary.WithAlpha(0.16)
	for i := range sc.edges {
		e := &sc.edges[i]
		if len(e.pts) < 2 {
			continue
		}
		pts := v.scratch[:0]
		for _, p := range e.pts {
			pts = append(pts, gfx.Point{X: v.panX + p.X*zoom, Y: v.panY + p.Y*zoom})
		}
		v.scratch = pts
		minX, minY := pts[0].X, pts[0].Y
		maxX, maxY := minX, minY
		for _, p := range pts[1:] {
			minX, minY = min(minX, p.X), min(minY, p.Y)
			maxX, maxY = max(maxX, p.X), max(maxY, p.Y)
		}
		// Culling against the visible local box.
		if minX > rect.Width || minY > rect.Height || maxX < 0 || maxY < 0 {
			continue
		}
		col, width := edgeIdle, float32(1.5)
		if !e.accent {
			col, width = t.MutedForeground.WithAlpha(0.6), 1.5
		}
		if m.diagSelKind == "edge" && m.diagSelID == e.cellID {
			col, width = edgeHot, 2.5
			if !e.accent {
				col = t.MutedForeground
			}
		} else if hover != "" {
			if edgeTouches(sc, e, hover) {
				col, width = edgeHot, 2
				if !e.accent {
					col = t.MutedForeground
				}
			} else {
				col = edgeDim
				if !e.accent {
					col = t.MutedForeground.WithAlpha(0.18)
				}
			}
		}
		pb := &v.pb
		pb.Reset()
		roundedPolyline(pb, pts, 6)
		canvas.DrawPath(pb.Path(rect.Width, rect.Height), rect, gfx.PathStyle{
			Stroke: d.Fade(col), StrokeWidth: width, Cap: gfx.CapRound, Join: gfx.JoinRound,
		})
	}

	// Free-form notes and mind-map nodes.
	for i := range sc.shapes {
		sh := &sc.shapes[i]
		r := diagramScreenRect(v, rect, sh.x, sh.y, sh.w, sh.h)
		if !rectsOverlap(r, rect) {
			continue
		}
		radius := clampF(8*zoom, 2, 10)
		if sh.circle {
			radius = min(r.Width, r.Height) / 2
		}
		canvas.Rounded(r, radius, d.Fade(t.Card))
		canvas.RoundedOutline(r, radius, 1, d.Fade(t.Border))
		if sh.label != "" {
			fs := clampF(12*zoom, 8, 13)
			fit := canvas.FitLine(sh.label, fs, gfx.WeightRegular, max(r.Width-8, 4))
			canvas.LabelCenter(fit, gfx.Rect{X: r.X + 3, Y: r.Y, Width: max(r.Width-6, 4), Height: r.Height},
				gfx.TextStyle{Size: fs, Weight: gfx.WeightRegular, Color: d.Fade(t.Foreground)})
		}
	}

	// Table nodes.
	for i := range sc.tables {
		tb := &sc.tables[i]
		r := diagramScreenRect(v, rect, tb.x, tb.y, tb.w, tb.h)
		if !rectsOverlap(r, rect) {
			continue
		}
		selected := m.diagSelKind == "table" && m.diagSelID == tb.cellID
		m.drawDiagramTable(d, tb, r, tb.cellID != "" && tb.cellID == hover, selected)
	}

	// Relation cardinality marks and the custom labels stored on edges.
	for i := range sc.edges {
		e := &sc.edges[i]
		if len(e.pts) < 2 {
			continue
		}
		hot := hover != "" && edgeTouches(sc, e, hover)
		if hover != "" && !hot {
			continue
		}
		markCol := t.Primary
		if !e.accent {
			markCol = t.MutedForeground
		}
		// At a fitted-out view the ports of a dense diagram sit a few pixels
		// apart: cardinality marks would only pile up over one another.
		if zoom >= 0.8 {
			if e.srcMark != "" {
				drawDiagramEdgeMark(d, rect, v, e.pts[0], e.pts[1], e.srcMark, markCol)
			}
			if e.dstMark != "" {
				drawDiagramEdgeMark(d, rect, v, e.pts[len(e.pts)-1], e.pts[len(e.pts)-2], e.dstMark, markCol)
			}
		}
		for _, lb := range e.labels {
			if zoom < 0.3 {
				continue
			}
			p := pointAlongPolyline(e.pts, lb.frac)
			lx := rect.X + v.panX + p.X*zoom
			ly := rect.Y + v.panY + p.Y*zoom
			fs := clampF(11*zoom, 9, 12)
			style := gfx.TextStyle{Size: fs, Weight: gfx.WeightRegular, Color: d.Fade(t.Foreground)}
			tw := canvas.TextWidthStyle(lb.text, style)
			pr := gfx.Rect{X: lx - tw/2 - 5, Y: ly - fs/2 - 3, Width: tw + 10, Height: fs + 6}
			canvas.Rounded(pr, 4, d.Fade(t.Card.WithAlpha(0.94)))
			canvas.RoundedOutline(pr, 4, 1, d.Fade(t.Border))
			canvas.LabelCenter(lb.text, pr, style)
		}
	}
}

func drawDiagramEdgeMark(d *ui.DrawContext, rect gfx.Rect, v *diagramView, from, toward diagramPoint, mark string, col gfx.Color) {
	dx := (toward.X - from.X) * v.zoom
	dy := (toward.Y - from.Y) * v.zoom
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if length < 1 {
		return
	}
	ux, uy := dx/length, dy/length
	// Start at the port and step a little along the line, offset to the side.
	px := rect.X + v.panX + from.X*v.zoom + ux*13 - uy*8
	py := rect.Y + v.panY + from.Y*v.zoom + uy*13 + ux*8
	fs := clampF(10*v.zoom, 8, 11)
	style := gfx.TextStyle{Size: fs, Weight: gfx.WeightBold, Color: d.Fade(col)}
	tw := d.Canvas.TextWidthStyle(mark, style)
	pr := gfx.Rect{X: px - tw/2 - 3, Y: py - fs/2 - 2, Width: tw + 6, Height: fs + 4}
	d.Canvas.Rounded(pr, 3, d.Fade(d.Theme.Card.WithAlpha(0.92)))
	d.Canvas.LabelCenter(mark, pr, style)
}

func (m *Model) drawDiagramTable(d *ui.DrawContext, tb *diagramTable, r gfx.Rect, hot, selected bool) {
	t := *d.Theme
	canvas := d.Canvas
	v := &m.diagView
	zoom := v.zoom

	radius := clampF(6*zoom, 3, 8)
	canvas.Rounded(r, radius, d.Fade(t.Card))

	hh := diagramHeaderH * zoom
	if hh > r.Height {
		hh = r.Height
	}
	// Header band: rounded on top, square at the bottom.
	pb := &v.pb
	pb.Reset()
	topRoundedRect(pb, r.X-v.rect.X, r.Y-v.rect.Y, r.Width, hh, radius)
	headerCol := t.Card.Mix(t.Primary, 0.14)
	if hot {
		headerCol = t.Card.Mix(t.Primary, 0.26)
	}
	canvas.DrawPath(pb.Path(v.rect.Width, v.rect.Height), v.rect, gfx.PathStyle{Fill: d.Fade(headerCol)})
	if r.Height > hh {
		canvas.Fill(gfx.Rect{X: r.X, Y: r.Y + hh, Width: r.Width, Height: 1}, d.Fade(t.Border))
	}

	font := 12 * zoom
	if font >= 5.5 {
		title := canvas.FitLine(tb.title, font, gfx.WeightBold, max(r.Width-14, 4))
		canvas.LabelCenter(title, gfx.Rect{X: r.X + 6, Y: r.Y, Width: max(r.Width-12, 4), Height: hh},
			gfx.TextStyle{Size: font, Weight: gfx.WeightBold, Color: d.Fade(t.Foreground)})
		if tb.comment != "" {
			rr := clampF(2.5*zoom, 1.5, 3)
			cx := r.X + r.Width - 8*zoom - rr
			cy := r.Y + hh/2
			canvas.Rounded(gfx.Rect{X: cx - rr, Y: cy - rr, Width: 2 * rr, Height: 2 * rr}, rr, d.Fade(t.Primary))
		}
	} else {
		bw := max(r.Width*0.45, 6)
		bh := max(1.5, 2.5*zoom)
		canvas.Rounded(gfx.Rect{X: r.X + (r.Width-bw)/2, Y: r.Y + (hh-bh)/2, Width: bw, Height: bh}, bh/2, d.Fade(t.MutedForeground.WithAlpha(0.5)))
	}

	fitRows := int((tb.h - diagramHeaderH) / diagramRowH)
	if fitRows < 0 {
		fitRows = 0
	}
	truncated := len(tb.fields) > fitRows
	showRows := fitRows
	if let := len(tb.fields); showRows > let {
		showRows = let
	}
	if truncated && showRows > 0 {
		// Keep the last row for the "more fields" hint instead of drawing it
		// over a field.
		showRows--
	}
	rowH := diagramRowH * zoom
	for idx := 0; idx < showRows; idx++ {
		f := &tb.fields[idx]
		rowTop := r.Y + hh + float32(idx)*rowH
		if font < 5 {
			bh := max(1.2, 2*zoom)
			y := rowTop + (rowH-bh)/2
			canvas.Rounded(gfx.Rect{X: r.X + diagramPad*zoom, Y: y, Width: r.Width * 0.30, Height: bh}, bh/2, d.Fade(t.MutedForeground.WithAlpha(0.30)))
			canvas.Rounded(gfx.Rect{X: r.X + r.Width*0.48, Y: y, Width: r.Width * 0.24, Height: bh}, bh/2, d.Fade(t.MutedForeground.WithAlpha(0.20)))
			continue
		}
		colX := diagramPad * zoom
		if f.PK || f.FK {
			mark := "FK"
			markCol := t.Info
			if f.PK {
				mark = "PK"
				markCol = t.Primary
			}
			fo := font * 0.85
			canvas.Label(mark, gfx.Rect{X: r.X + colX, Y: rowTop, Width: tb.colMarker * zoom, Height: rowH},
				gfx.TextStyle{Size: fo, Weight: gfx.WeightBold, Color: d.Fade(markCol)})
		}
		colX += (tb.colMarker + diagramGap) * zoom
		keyWeight := gfx.WeightRegular
		if f.PK {
			keyWeight = gfx.WeightBold
		}
		if w := tb.colKey * zoom; w > 4 {
			keyTxt := canvas.FitLine(f.Key, font, keyWeight, w)
			canvas.Label(keyTxt, gfx.Rect{X: r.X + colX, Y: rowTop, Width: w, Height: rowH},
				gfx.TextStyle{Size: font, Weight: keyWeight, Color: d.Fade(t.Foreground)})
		}
		colX += (tb.colKey + diagramGap) * zoom
		if w := tb.colName * zoom; w > 4 {
			nameTxt := canvas.FitLine(f.Name, font, gfx.WeightRegular, w)
			canvas.Label(nameTxt, gfx.Rect{X: r.X + colX, Y: rowTop, Width: w, Height: rowH},
				gfx.TextStyle{Size: font, Weight: gfx.WeightRegular, Color: d.Fade(t.MutedForeground)})
		}
		colX += (tb.colName + diagramGap) * zoom
		if w := tb.colType * zoom; w > 4 {
			typeTxt := canvas.FitLine(f.Type, font, gfx.WeightRegular, w)
			canvas.Label(typeTxt, gfx.Rect{X: r.X + colX, Y: rowTop, Width: w, Height: rowH},
				gfx.TextStyle{Size: font, Weight: gfx.WeightRegular, Color: d.Fade(t.MutedForeground)})
		}
	}
	if truncated && fitRows > 0 {
		hintTop := r.Y + hh + float32(showRows)*rowH
		if font >= 5 {
			canvas.LabelCenter("…", gfx.Rect{X: r.X, Y: hintTop, Width: r.Width, Height: rowH},
				gfx.TextStyle{Size: font, Weight: gfx.WeightBold, Color: d.Fade(t.MutedForeground)})
		} else {
			bw := max(r.Width*0.18, 5)
			bh := max(1.2, 2*zoom)
			canvas.Rounded(gfx.Rect{X: r.X + (r.Width-bw)/2, Y: hintTop + (rowH-bh)/2, Width: bw, Height: bh}, bh/2, d.Fade(t.MutedForeground.WithAlpha(0.35)))
		}
	}

	borderCol := t.Border
	borderW := float32(1)
	if hot || selected {
		borderCol = t.Primary
	}
	if selected {
		borderW = 2
	}
	canvas.RoundedOutline(r, radius, borderW, d.Fade(borderCol))
}
