package pdmaner

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// Layout constants of a PDManer ER table node, in canvas (world) units. They
// match what PDManer itself draws: a 27px header above 23px field rows, with
// the field ports at 38 + 23*i down the node's side.
const (
	diagramHeaderH = float32(27)
	diagramRowH    = float32(23)
	diagramPortTop = float32(38)
	diagramPad     = float32(8)
	diagramGap     = float32(6)
	diagramStub    = float32(18)
)

type diagramBounds struct {
	minX, minY, maxX, maxY float32
	ok                     bool
}

func (b *diagramBounds) addPoint(x, y float32) {
	if !b.ok {
		*b = diagramBounds{minX: x, minY: y, maxX: x, maxY: y, ok: true}
		return
	}
	if x < b.minX {
		b.minX = x
	}
	if x > b.maxX {
		b.maxX = x
	}
	if y < b.minY {
		b.minY = y
	}
	if y > b.maxY {
		b.maxY = y
	}
}

func (b *diagramBounds) addRect(x, y, w, h float32) {
	b.addPoint(x, y)
	b.addPoint(x+w, y+h)
}

type diagramField struct {
	ID   string
	Key  string
	Name string
	Type string
	PK   bool
	FK   bool
}

type diagramTable struct {
	cellID     string
	originKey  string
	targetKind string
	targetID   string
	title      string
	comment    string
	x, y, w, h float32
	fields     []diagramField
	// Column widths in world units: marker (PK/FK), code, name, type.
	colMarker float32
	colKey    float32
	colName   float32
	colType   float32
}

type diagramEdge struct {
	cellID   string
	from, to int // indexes into scene.tables, -1 when the endpoint is not a table
	pts      []diagramPoint
	srcMark  string
	dstMark  string
	accent   bool
	labels   []diagramEdgeText
}

type diagramEdgeText struct {
	text string
	frac float32 // position along the polyline, 0 at the source, 1 at the target
}

type diagramFrame struct {
	x, y, w, h float32
	label      string
}

type diagramShape struct {
	x, y, w, h float32
	label      string
	circle     bool
}

type diagramScene struct {
	bounds diagramBounds
	tables []diagramTable
	edges  []diagramEdge
	frames []diagramFrame
	shapes []diagramShape
}

func (s *diagramScene) empty() bool {
	return len(s.tables) == 0 && len(s.edges) == 0 && len(s.frames) == 0 && len(s.shapes) == 0
}

// diagramByID returns the parsed diagram with the given id.
func (m *Model) diagramByID(id string) *diagramInfo {
	for _, dg := range m.diagrams {
		if dg != nil && dg.ID == id {
			return dg
		}
	}
	return nil
}

// diagramScene returns the cached scene of dg, building it on first use. The
// cache is dropped when the document changes (rebuildMeta / markDirty).
func (m *Model) diagramScene(dg *diagramInfo) *diagramScene {
	if dg == nil {
		return &diagramScene{}
	}
	if sc, ok := m.diagScenes[dg.ID]; ok {
		return sc
	}
	sc := m.buildDiagramScene(dg)
	if m.diagScenes == nil {
		m.diagScenes = map[string]*diagramScene{}
	}
	m.diagScenes[dg.ID] = sc
	return sc
}

func (m *Model) sceneByID(id string) *diagramScene {
	dg := m.diagramByID(id)
	if dg == nil {
		return nil
	}
	return m.diagramScene(dg)
}

// entityGraphTitle is the name PDManer writes on a table node: sysProps'
// nameTemplate when set (for example "{defKey}[{defName}]"), else the same
// default the editor uses.
func entityGraphTitle(e *Entity) string {
	tpl := ""
	if len(e.SysProps) > 0 {
		var sp struct {
			NameTemplate string `json:"nameTemplate"`
		}
		if json.Unmarshal(e.SysProps, &sp) == nil {
			tpl = strings.TrimSpace(sp.NameTemplate)
		}
	}
	if tpl == "" {
		tpl = "{defKey}[{defName}]"
	}
	out := strings.NewReplacer(
		"{defKey}", strings.TrimSpace(e.DefKey),
		"{defName}", strings.TrimSpace(e.DefName),
		"{comment}", strings.TrimSpace(e.Comment),
	).Replace(tpl)
	out = strings.TrimSpace(out)
	if out == "" {
		return entityTitle(e)
	}
	return out
}

func pairTitle(defKey, defName string) string {
	key := strings.TrimSpace(defKey)
	name := strings.TrimSpace(defName)
	switch {
	case key == "":
		return name
	case name == "":
		return key
	default:
		return key + "[" + name + "]"
	}
}

func diagramFieldType(typ, length, scale string) string {
	typ = strings.TrimSpace(typ)
	length = strings.TrimSpace(length)
	scale = strings.TrimSpace(scale)
	if length == "" && scale == "" {
		return typ
	}
	inner := length
	if scale != "" {
		if inner != "" {
			inner += "," + scale
		} else {
			inner = scale
		}
	}
	if typ == "" {
		return "(" + inner + ")"
	}
	return typ + "(" + inner + ")"
}

func (m *Model) buildDiagramScene(dg *diagramInfo) *diagramScene {
	sc := &diagramScene{}
	if m.proj == nil {
		return sc
	}
	ents := make(map[string]*Entity, len(m.proj.Entities))
	for _, e := range m.proj.Entities {
		if e != nil {
			ents[e.ID] = e
		}
	}
	logics := make(map[string]*logicInfo, len(m.logic))
	for i := range m.logic {
		logics[m.logic[i].ID] = &m.logic[i]
	}
	cells := dg.Canvas.Cells
	if len(cells) == 0 {
		return sc
	}
	tableByCell := map[string]int{}
	for i := range cells {
		c := &cells[i]
		switch c.Shape {
		case "table":
			t := diagramTable{
				cellID:     c.ID,
				originKey:  c.OriginKey,
				targetKind: selEntity,
				targetID:   c.OriginKey,
				x:          c.Position.X,
				y:          c.Position.Y,
			}
			if c.Type == "L" {
				if l := logics[c.OriginKey]; l != nil {
					t.targetKind = selLogic
					t.targetID = l.ID
					t.title = pairTitle(l.DefKey, l.DefName)
					t.comment = l.Comment
					for _, f := range l.Fields {
						t.fields = append(t.fields, diagramField{
							ID:   f.DefKey,
							Key:  f.DefKey,
							Name: f.DefName,
							Type: diagramFieldType(f.Type, string(f.Len), string(f.Scale)),
							PK:   f.PrimaryKey,
						})
					}
				}
			} else if e := ents[c.OriginKey]; e != nil {
				t.title = entityGraphTitle(e)
				t.comment = strings.TrimSpace(e.Comment)
				seen := map[string]bool{}
				for _, f := range e.Fields {
					if f == nil || f.HideInGraph {
						continue
					}
					key := strings.TrimSpace(f.DefKey)
					dedupe := key
					if dedupe == "" {
						dedupe = f.ID
					}
					if seen[dedupe] {
						continue
					}
					seen[dedupe] = true
					t.fields = append(t.fields, diagramField{
						ID:   f.ID,
						Key:  f.DefKey,
						Name: f.DefName,
						Type: diagramFieldType(f.Type, string(f.Len), string(f.Scale)),
						PK:   f.PrimaryKey,
					})
				}
				// Correlations name the foreign-key side of this table.
				if len(e.Correlations) > 0 {
					var rels []struct {
						MyField string `json:"myField"`
					}
					if json.Unmarshal(e.Correlations, &rels) == nil {
						fk := map[string]bool{}
						for _, r := range rels {
							if r.MyField != "" {
								fk[r.MyField] = true
							}
						}
						for j := range t.fields {
							if fk[t.fields[j].ID] && !t.fields[j].PK {
								t.fields[j].FK = true
							}
						}
					}
				}
			}
			if t.title == "" {
				if t.originKey != "" {
					t.title = "（未找到数据表 " + t.originKey + "）"
				} else {
					t.title = "（未找到数据表）"
				}
			}
			if c.Count > 0 {
				t.title = fmt.Sprintf("%s:%d", t.title, c.Count)
			}
			t.w, t.h = c.Size.Width, c.Size.Height
			if t.w <= 0 {
				t.w = 420
			}
			if t.h <= 0 {
				t.h = (float32(len(t.fields))+1)*diagramRowH + diagramPad
				if t.h < 60 {
					t.h = 60
				}
			}
			inner := t.w - 2*diagramPad - 3*diagramGap
			if inner < 30 {
				inner = 30
			}
			marker := float32(24)
			if marker > inner*0.22 {
				marker = inner * 0.22
			}
			rest := inner - marker
			t.colMarker = marker
			t.colKey = rest * 0.36
			t.colName = rest * 0.30
			t.colType = rest - t.colKey - t.colName
			tableByCell[c.ID] = len(sc.tables)
			sc.tables = append(sc.tables, t)
			sc.bounds.addRect(t.x, t.y, t.w, t.h)
		case "group":
			w, h := c.Size.Width, c.Size.Height
			if w > 0 && h > 0 {
				f := diagramFrame{x: c.Position.X, y: c.Position.Y, w: w, h: h, label: diagramLabelText(c.Label)}
				sc.frames = append(sc.frames, f)
				sc.bounds.addRect(f.x, f.y, f.w, f.h)
			}
		case "edit-node", "edit-node-circle", "edit-node-circle-svg", "edit-node-polygon", "mind-topic", "mind-topic-branch":
			w, h := c.Size.Width, c.Size.Height
			if w <= 0 {
				w = 100
			}
			if h <= 0 {
				h = 60
			}
			sh := diagramShape{
				x: c.Position.X, y: c.Position.Y, w: w, h: h,
				label:  diagramLabelText(c.Label),
				circle: strings.Contains(c.Shape, "circle"),
			}
			sc.shapes = append(sc.shapes, sh)
			sc.bounds.addRect(sh.x, sh.y, sh.w, sh.h)
		}
	}

	// Cells indexed for edge endpoint lookup.
	cellByID := make(map[string]*diagramCell, len(cells))
	for i := range cells {
		cellByID[cells[i].ID] = &cells[i]
	}

	for i := range cells {
		c := &cells[i]
		if c.Shape != "erdRelation" && c.Shape != "mind-edge" {
			continue
		}
		srcCell := cellByID[c.Source.Cell]
		dstCell := cellByID[c.Target.Cell]
		if srcCell == nil || dstCell == nil {
			continue
		}
		srcIdx, okS := tableByCell[c.Source.Cell]
		dstIdx, okT := tableByCell[c.Target.Cell]
		from, to := -1, -1
		if okS {
			from = srcIdx
		}
		if okT {
			to = dstIdx
		}
		var srcTable, dstTable *diagramTable
		if from >= 0 {
			srcTable = &sc.tables[from]
		}
		if to >= 0 {
			dstTable = &sc.tables[to]
		}
		sx, sy, sSide := diagramEndpointAt(srcCell, c.Source.Port, srcTable)
		tx, ty, tSide := diagramEndpointAt(dstCell, c.Target.Port, dstTable)
		sRect := diagramCellRect(srcCell, srcTable)
		tRect := diagramCellRect(dstCell, dstTable)
		pts := routeDiagramEdge(sx, sy, sSide, sRect, tx, ty, tSide, tRect, c.Vertices)
		if len(pts) < 2 {
			continue
		}
		e := diagramEdge{cellID: c.ID, from: from, to: to, pts: pts, accent: c.Shape == "erdRelation"}
		if c.Relation != "" {
			parts := strings.SplitN(c.Relation, ":", 2)
			if len(parts) == 2 {
				e.srcMark = relationMark(parts[0])
				e.dstMark = relationMark(parts[1])
			}
		}
		for _, rawLabel := range c.Labels {
			var lw diagramLabelWire
			if json.Unmarshal(rawLabel, &lw) != nil {
				continue
			}
			txt := strings.TrimSpace(lw.Attrs.Text.Text)
			if txt == "" {
				continue
			}
			frac := lw.Position.Distance
			if frac <= 0 || frac > 1 {
				frac = 0.5
			}
			e.labels = append(e.labels, diagramEdgeText{text: txt, frac: frac})
		}
		// PDManer marks the target port of an incoming relation as a foreign key.
		if to >= 0 {
			if fid := portField(c.Target.Port); fid != "" {
				for j := range sc.tables[to].fields {
					f := &sc.tables[to].fields[j]
					if f.ID == fid && !f.PK {
						f.FK = true
					}
				}
			}
		}
		for _, p := range pts {
			sc.bounds.addPoint(p.X, p.Y)
		}
		sc.edges = append(sc.edges, e)
	}
	return sc
}

// diagramLabelWire reads the text and position of an edge label stored as raw
// JSON on the cell; PDManer keeps more attributes (rect, offset, angle) that
// the editor leaves untouched.
type diagramLabelWire struct {
	Attrs struct {
		Text struct {
			Text string `json:"text"`
		} `json:"text"`
	} `json:"attrs"`
	Position struct {
		Distance float32 `json:"distance"`
	} `json:"position"`
}

// diagramLabelText strips the Markdown heading marks PDManer stores in group
// and note labels.
func diagramLabelText(label string) string {
	s := strings.TrimSpace(label)
	for strings.HasPrefix(s, "#") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "#"))
	}
	return s
}

// relationMark maps one side of PDManer's "1:n" relation to the text drawn at
// that end of the line. Unknown marker names (mind-map decorations) draw
// nothing.
func relationMark(part string) string {
	switch strings.TrimSpace(part) {
	case "1":
		return "1"
	case "n":
		return "n"
	case "0":
		return "0"
	case "1,n":
		return "1,n"
	case "0,n":
		return "0,n"
	case "0,1":
		return "0,1"
	}
	return ""
}

// portField returns the field id of a field port ("FIELD-ID%in").
func portField(port string) string {
	if i := strings.IndexByte(port, '%'); i >= 0 {
		return port[:i]
	}
	return ""
}

// portSide names the edge of the node a port attaches to.
func portSide(port string) string {
	p := port
	if i := strings.IndexByte(p, '%'); i >= 0 {
		p = p[i+1:]
	}
	base := strings.TrimRight(p, "0123456789")
	switch {
	case base == "in" || base == "in_more" || base == "left":
		return "left"
	case base == "out" || base == "out_more" || base == "right":
		return "right"
	case base == "top":
		return "top"
	case base == "bottom":
		return "bottom"
	}
	return "right"
}

// diagramCellRect is the world rectangle of a cell: the table node's own rect
// for a table, or the position and size stored on the cell otherwise.
func diagramCellRect(c *diagramCell, t *diagramTable) gfx.Rect {
	if t != nil {
		return gfx.Rect{X: t.x, Y: t.y, Width: t.w, Height: t.h}
	}
	if c == nil {
		return gfx.Rect{}
	}
	w, h := c.Size.Width, c.Size.Height
	if w <= 0 {
		w = 100
	}
	if h <= 0 {
		h = 60
	}
	return gfx.Rect{X: c.Position.X, Y: c.Position.Y, Width: w, Height: h}
}

// diagramEndpointAt finds where an edge attaches to a cell: the field's row on
// a table node, or the side's midpoint for anything else.
func diagramEndpointAt(c *diagramCell, port string, t *diagramTable) (x, y float32, side string) {
	side = portSide(port)
	r := diagramCellRect(c, t)
	if t != nil {
		if fid := portField(port); fid != "" {
			idx := -1
			for i := range t.fields {
				if t.fields[i].ID == fid {
					idx = i
					break
				}
			}
			if idx >= 0 {
				py := r.Y + diagramPortTop + float32(idx)*diagramRowH
				if py > r.Y+r.Height-4 {
					py = r.Y + r.Height - 4
				}
				switch side {
				case "left":
					return r.X, py, side
				case "right":
					return r.X + r.Width, py, side
				case "top":
					return r.X + r.Width/2, r.Y, side
				default:
					return r.X + r.Width/2, r.Y + r.Height, side
				}
			}
		}
		if strings.HasPrefix(port, "in_more") || strings.HasPrefix(port, "out_more") {
			py := r.Y + r.Height - 6
			if side == "left" {
				return r.X, py, side
			}
			return r.X + r.Width, py, side
		}
	}
	switch side {
	case "left":
		return r.X, r.Y + r.Height/2, side
	case "right":
		return r.X + r.Width, r.Y + r.Height/2, side
	case "top":
		return r.X + r.Width/2, r.Y, side
	default:
		return r.X + r.Width/2, r.Y + r.Height, side
	}
}

func sideVector(side string) (dx, dy float32) {
	switch side {
	case "left":
		return -1, 0
	case "right":
		return 1, 0
	case "top":
		return 0, -1
	default:
		return 0, 1
	}
}

func rectRight(r gfx.Rect) float32  { return r.X + r.Width }
func rectBottom(r gfx.Rect) float32 { return r.Y + r.Height }

// routeDiagramEdge lays an orthogonal polyline between the two endpoints:
// through the stored waypoints when the diagram has them, otherwise out from
// each port and around the nodes with axis-aligned segments.
func routeDiagramEdge(sx, sy float32, sSide string, sRect gfx.Rect, tx, ty float32, tSide string, tRect gfx.Rect, vertices []diagramPoint) []diagramPoint {
	if len(vertices) > 0 {
		return routeThroughVertices(diagramPoint{sx, sy}, diagramPoint{tx, ty}, sSide, tSide, vertices)
	}
	stub := diagramStub
	svx, svy := sideVector(sSide)
	tvx, tvy := sideVector(tSide)
	s1x, s1y := sx+svx*stub, sy+svy*stub
	t1x, t1y := tx+tvx*stub, ty+tvy*stub
	horizontal := func(side string) bool { return side == "left" || side == "right" }
	vertical := func(side string) bool { return side == "top" || side == "bottom" }
	var pts []diagramPoint
	switch {
	case horizontal(sSide) && horizontal(tSide):
		if sSide != tSide {
			facing := (sSide == "right" && tSide == "left" && s1x <= t1x) ||
				(sSide == "left" && tSide == "right" && s1x >= t1x)
			if facing {
				midX := (s1x + t1x) / 2
				pts = []diagramPoint{{sx, sy}, {s1x, sy}, {midX, sy}, {midX, ty}, {t1x, ty}, {tx, ty}}
				break
			}
			// Facing but overlapping: go over the top or under the bottom.
			top := min(sRect.Y, tRect.Y)
			bottom := max(rectBottom(sRect), rectBottom(tRect))
			chanY := top - 24
			if (sy+ty)/2 > (top+bottom)/2 {
				chanY = bottom + 24
			}
			pts = []diagramPoint{{sx, sy}, {s1x, sy}, {s1x, chanY}, {t1x, chanY}, {t1x, ty}, {tx, ty}}
			break
		}
		var chanX float32
		if sSide == "right" {
			chanX = max(rectRight(sRect), rectRight(tRect)) + 24
		} else {
			chanX = min(sRect.X, tRect.X) - 24
		}
		pts = []diagramPoint{{sx, sy}, {s1x, sy}, {chanX, sy}, {chanX, ty}, {t1x, ty}, {tx, ty}}
	case vertical(sSide) && vertical(tSide):
		if sSide != tSide {
			facing := (sSide == "bottom" && tSide == "top" && s1y <= t1y) ||
				(sSide == "top" && tSide == "bottom" && s1y >= t1y)
			if facing {
				midY := (s1y + t1y) / 2
				pts = []diagramPoint{{sx, sy}, {sx, s1y}, {sx, midY}, {tx, midY}, {tx, t1y}, {tx, ty}}
				break
			}
			left := min(sRect.X, tRect.X)
			right := max(rectRight(sRect), rectRight(tRect))
			chanX := left - 24
			if (sx+tx)/2 > (left+right)/2 {
				chanX = right + 24
			}
			pts = []diagramPoint{{sx, sy}, {sx, s1y}, {chanX, s1y}, {chanX, t1y}, {tx, t1y}, {tx, ty}}
			break
		}
		var chanY float32
		if sSide == "bottom" {
			chanY = max(rectBottom(sRect), rectBottom(tRect)) + 24
		} else {
			chanY = min(sRect.Y, tRect.Y) - 24
		}
		pts = []diagramPoint{{sx, sy}, {sx, s1y}, {sx, chanY}, {tx, chanY}, {tx, t1y}, {tx, ty}}
	case horizontal(sSide):
		pts = []diagramPoint{{sx, sy}, {s1x, sy}, {s1x, t1y}, {tx, t1y}, {tx, ty}}
	default:
		pts = []diagramPoint{{sx, sy}, {sx, s1y}, {sx, ty}, {t1x, ty}, {tx, ty}}
	}
	return cleanPolyline(pts)
}

// routeThroughVertices connects the endpoints through the stored waypoints
// with axis-aligned segments: out along the source port's axis, a right-angle
// turn at every waypoint, and into the target along its port's axis.
func routeThroughVertices(s, t diagramPoint, sSide, tSide string, vertices []diagramPoint) []diagramPoint {
	pts := []diagramPoint{s}
	lastVertical := sSide == "top" || sSide == "bottom"
	for i, w := range vertices {
		// The last leg is shaped by the target side so the line enters the
		// target horizontally (left/right port) or vertically (top/bottom).
		preferHorizontal := lastVertical
		if i == 0 {
			preferHorizontal = sSide == "left" || sSide == "right"
		}
		cur := pts[len(pts)-1]
		if cur.X != w.X && cur.Y != w.Y {
			if preferHorizontal {
				pts = append(pts, diagramPoint{X: w.X, Y: cur.Y})
			} else {
				pts = append(pts, diagramPoint{X: cur.X, Y: w.Y})
			}
		}
		pts = append(pts, w)
		lastVertical = lastSegmentVertical(pts)
	}
	cur := pts[len(pts)-1]
	if cur.X != t.X && cur.Y != t.Y {
		preferHorizontal := lastVertical
		if len(vertices) == 0 {
			preferHorizontal = sSide == "left" || sSide == "right"
		} else {
			preferHorizontal = tSide == "top" || tSide == "bottom"
		}
		if preferHorizontal {
			pts = append(pts, diagramPoint{X: t.X, Y: cur.Y})
		} else {
			pts = append(pts, diagramPoint{X: cur.X, Y: t.Y})
		}
	}
	pts = append(pts, t)
	return cleanPolyline(pts)
}

// lastSegmentVertical reports the direction of the final non-empty segment.
func lastSegmentVertical(pts []diagramPoint) bool {
	for i := len(pts) - 1; i > 0; i-- {
		a, b := pts[i-1], pts[i]
		if abs32(a.X-b.X) >= abs32(a.Y-b.Y) && abs32(a.X-b.X) > 0.01 {
			return false
		}
		if abs32(a.Y-b.Y) > 0.01 {
			return true
		}
	}
	return false
}

// cleanPolyline drops repeated points and points in the middle of a straight
// run, so the rounded corners are only drawn where the line really turns.
func cleanPolyline(pts []diagramPoint) []diagramPoint {
	out := pts[:0]
	for _, p := range pts {
		if len(out) > 0 {
			last := out[len(out)-1]
			if abs32(p.X-last.X) < 0.01 && abs32(p.Y-last.Y) < 0.01 {
				continue
			}
		}
		if len(out) >= 2 {
			a, b := out[len(out)-2], out[len(out)-1]
			if (abs32(a.X-b.X) < 0.01 && abs32(b.X-p.X) < 0.01) ||
				(abs32(a.Y-b.Y) < 0.01 && abs32(b.Y-p.Y) < 0.01) {
				out[len(out)-1] = p
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
