package pdmaner

import (
	"encoding/json"
	"fmt"
	"strings"
)

var diagramKnown = []string{
	"defKey", "defName", "comment", "relationType", "canvasData", "id",
}

func (d *diagramInfo) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID           string        `json:"id"`
		DefKey       string        `json:"defKey"`
		DefName      string        `json:"defName"`
		Comment      *string       `json:"comment"`
		RelationType *string       `json:"relationType"`
		CanvasData   diagramCanvas `json:"canvasData"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	extra, err := captureExtra(data, diagramKnown)
	if err != nil {
		return err
	}
	d.ID, d.DefKey, d.DefName = raw.ID, raw.DefKey, raw.DefName
	d.Canvas = raw.CanvasData
	if raw.Comment != nil {
		d.Comment, d.hasComment = *raw.Comment, true
	}
	if raw.RelationType != nil {
		d.RelationType, d.hasRelationType = *raw.RelationType, true
	}
	d.Extra = extra
	return nil
}

func (d diagramInfo) MarshalJSON() ([]byte, error) {
	wire := struct {
		DefKey       string        `json:"defKey"`
		DefName      string        `json:"defName"`
		Comment      *string       `json:"comment,omitempty"`
		RelationType *string       `json:"relationType,omitempty"`
		CanvasData   diagramCanvas `json:"canvasData"`
		ID           string        `json:"id"`
	}{
		DefKey:     d.DefKey,
		DefName:    d.DefName,
		CanvasData: d.Canvas,
		ID:         d.ID,
	}
	if d.Comment != "" || d.hasComment {
		c := d.Comment
		wire.Comment = &c
	}
	if d.RelationType != "" || d.hasRelationType {
		r := d.RelationType
		wire.RelationType = &r
	}
	return marshalMerged(wire, d.Extra)
}

func (c *diagramCanvas) UnmarshalJSON(data []byte) error {
	var raw struct {
		Cells []diagramCell `json:"cells"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	extra, err := captureExtra(data, []string{"cells"})
	if err != nil {
		return err
	}
	c.Cells = raw.Cells
	c.Extra = extra
	return nil
}

func (c diagramCanvas) MarshalJSON() ([]byte, error) {
	cells := c.Cells
	if cells == nil {
		cells = []diagramCell{}
	}
	return marshalMerged(struct {
		Cells []diagramCell `json:"cells"`
	}{Cells: cells}, c.Extra)
}

func (s *diagramSize) UnmarshalJSON(data []byte) error {
	var raw struct {
		Width  float32 `json:"width"`
		Height float32 `json:"height"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	extra, err := captureExtra(data, []string{"width", "height"})
	if err != nil {
		return err
	}
	s.Width, s.Height, s.Extra = raw.Width, raw.Height, extra
	return nil
}

func (s diagramSize) MarshalJSON() ([]byte, error) {
	return marshalMerged(struct {
		Width  float32 `json:"width"`
		Height float32 `json:"height"`
	}{Width: s.Width, Height: s.Height}, s.Extra)
}

var diagramCellKnown = []string{
	"id", "shape", "position", "size", "originKey", "type", "count",
	"label", "parent", "autoSize", "source", "target", "relation",
	"vertices", "labels",
}

func (c *diagramCell) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID        string             `json:"id"`
		Shape     string             `json:"shape"`
		Position  *diagramPoint      `json:"position"`
		Size      *diagramSize       `json:"size"`
		OriginKey string             `json:"originKey"`
		Type      string             `json:"type"`
		Count     *int               `json:"count"`
		Label     string             `json:"label"`
		Parent    string             `json:"parent"`
		AutoSize  bool               `json:"autoSize"`
		Source    *diagramEndpoint   `json:"source"`
		Target    *diagramEndpoint   `json:"target"`
		Relation  string             `json:"relation"`
		Vertices  *[]diagramPoint    `json:"vertices"`
		Labels    *[]json.RawMessage `json:"labels"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	extra, err := captureExtra(data, diagramCellKnown)
	if err != nil {
		return err
	}
	var rawMap map[string]json.RawMessage
	_ = json.Unmarshal(data, &rawMap)
	*c = diagramCell{
		ID:        raw.ID,
		Shape:     raw.Shape,
		OriginKey: raw.OriginKey,
		Type:      raw.Type,
		Label:     raw.Label,
		Parent:    raw.Parent,
		AutoSize:  raw.AutoSize,
		Relation:  raw.Relation,
		Extra:     extra,
	}
	if raw.Position != nil {
		c.Position, c.hasPosition = *raw.Position, true
		c.origPosition = c.Position
		c.rawPosition = rawMap["position"]
	}
	if raw.Size != nil {
		c.Size, c.hasSize = *raw.Size, true
		c.rawSize = rawMap["size"]
	}
	if raw.Count != nil {
		c.Count, c.hasCount = *raw.Count, true
	}
	if raw.Source != nil {
		c.Source = *raw.Source
	}
	if raw.Target != nil {
		c.Target = *raw.Target
	}
	if raw.Vertices != nil {
		c.Vertices, c.hasVertices = *raw.Vertices, true
		c.rawVertices = rawMap["vertices"]
	}
	if raw.Labels != nil {
		c.Labels = *raw.Labels
	}
	return nil
}

func (c diagramCell) MarshalJSON() ([]byte, error) {
	wire := struct {
		ID        string            `json:"id"`
		Shape     string            `json:"shape"`
		Position  json.RawMessage   `json:"position,omitempty"`
		Size      json.RawMessage   `json:"size,omitempty"`
		OriginKey string            `json:"originKey,omitempty"`
		Type      string            `json:"type,omitempty"`
		Count     *int              `json:"count,omitempty"`
		Label     string            `json:"label,omitempty"`
		Parent    string            `json:"parent,omitempty"`
		AutoSize  bool              `json:"autoSize,omitempty"`
		Source    *diagramEndpoint  `json:"source,omitempty"`
		Target    *diagramEndpoint  `json:"target,omitempty"`
		Relation  string            `json:"relation,omitempty"`
		Vertices  json.RawMessage   `json:"vertices,omitempty"`
		Labels    []json.RawMessage `json:"labels,omitempty"`
	}{
		ID:        c.ID,
		Shape:     c.Shape,
		OriginKey: c.OriginKey,
		Type:      c.Type,
		Label:     c.Label,
		Parent:    c.Parent,
		AutoSize:  c.AutoSize,
		Relation:  c.Relation,
	}
	if c.hasPosition || c.Position.X != 0 || c.Position.Y != 0 {
		if len(c.rawPosition) > 0 && c.Position == c.origPosition {
			wire.Position = c.rawPosition
		} else if data, err := json.Marshal(c.Position); err == nil {
			wire.Position = data
		}
	}
	if c.hasSize || c.Size.Width != 0 || c.Size.Height != 0 {
		if len(c.rawSize) > 0 {
			wire.Size = c.rawSize
		} else if data, err := json.Marshal(c.Size); err == nil {
			wire.Size = data
		}
	}
	if c.hasCount || c.Count != 0 {
		n := c.Count
		wire.Count = &n
	}
	if c.Source.Cell != "" || c.Source.Port != "" {
		s := c.Source
		wire.Source = &s
	}
	if c.Target.Cell != "" || c.Target.Port != "" {
		t := c.Target
		wire.Target = &t
	}
	if c.hasVertices || len(c.Vertices) > 0 {
		if len(c.rawVertices) > 0 {
			wire.Vertices = c.rawVertices
		} else {
			v := c.Vertices
			if v == nil {
				v = []diagramPoint{}
			}
			if data, err := json.Marshal(v); err == nil {
				wire.Vertices = data
			}
		}
	}
	if len(c.Labels) > 0 {
		wire.Labels = c.Labels
	}
	return marshalMerged(wire, c.Extra)
}

// newDiagramInfo builds an empty relationship diagram ready to be added.
func newDiagramInfo(defKey, defName string) *diagramInfo {
	return &diagramInfo{
		ID:              newUUID(),
		DefKey:          defKey,
		DefName:         defName,
		RelationType:    "field",
		hasRelationType: true,
		Canvas:          diagramCanvas{Cells: []diagramCell{}},
	}
}

// newTableCell builds a table node for an entity at the given canvas rect.
func newTableCell(originKey string, logic bool, x, y, w, h float32) diagramCell {
	c := diagramCell{
		ID:          newUUID(),
		Shape:       "table",
		OriginKey:   originKey,
		Position:    diagramPoint{X: x, Y: y},
		Size:        diagramSize{Width: w, Height: h},
		hasPosition: true,
		hasSize:     true,
		hasCount:    true,
	}
	if logic {
		c.Type = "L"
	}
	return c
}

// newRelationCell builds an erdRelation edge between two table fields.
func newRelationCell(srcCell, srcField, dstCell, dstField, relation string) diagramCell {
	return diagramCell{
		ID:    newUUID(),
		Shape: "erdRelation",
		Source: diagramEndpoint{
			Cell: srcCell,
			Port: srcField + "%out",
		},
		Target: diagramEndpoint{
			Cell: dstCell,
			Port: dstField + "%in",
		},
		Relation: relation,
		Extra: map[string]json.RawMessage{
			"fillColor": json.RawMessage(`"#ACDAFC"`),
			"router":    json.RawMessage(`{"name":"manhattan"}`),
			"attrs":     json.RawMessage(`{"line":{"strokeDasharray":""}}`),
		},
	}
}

// diagramCellPtr returns the cell with the given id in dg.
func diagramCellPtr(dg *diagramInfo, id string) *diagramCell {
	if dg == nil {
		return nil
	}
	for i := range dg.Canvas.Cells {
		if dg.Canvas.Cells[i].ID == id {
			return &dg.Canvas.Cells[i]
		}
	}
	return nil
}

// removeCell drops one cell from dg and cleans group children lists.
func (m *Model) removeDiagramCell(dg *diagramInfo, id string) {
	if dg == nil {
		return
	}
	kept := dg.Canvas.Cells[:0]
	for _, c := range dg.Canvas.Cells {
		if c.ID == id {
			continue
		}
		kept = append(kept, c)
	}
	dg.Canvas.Cells = kept
	for i := range dg.Canvas.Cells {
		c := &dg.Canvas.Cells[i]
		if c.Shape != "group" || len(c.Extra) == 0 {
			continue
		}
		raw, ok := c.Extra["children"]
		if !ok {
			continue
		}
		var children []string
		if json.Unmarshal(raw, &children) != nil {
			continue
		}
		keptChildren := children[:0]
		for _, ch := range children {
			if ch != id {
				keptChildren = append(keptChildren, ch)
			}
		}
		if len(keptChildren) == len(children) {
			continue
		}
		if data, err := json.Marshal(keptChildren); err == nil {
			c.Extra["children"] = data
		}
	}
}

// addDiagram creates an empty relationship diagram and opens it.
func (m *Model) addDiagram() {
	if m.proj == nil {
		return
	}
	m.pushUndo("新建关系图")
	key := uniqueKey("NEW_DIAGRAM", func(k string) bool {
		for _, d := range m.diagrams {
			if d.DefKey == k {
				return true
			}
		}
		return false
	})
	dg := newDiagramInfo(key, "新关系图")
	m.proj.Diagrams = append(m.proj.Diagrams, dg)
	m.diagrams = m.proj.Diagrams
	m.collapsed["diagrams"] = false
	m.diagScenes = nil
	m.openTab(selDiagram, dg.ID)
	m.markDirty()
}

// removeDiagram deletes a relationship diagram from the model.
func (m *Model) removeDiagram(id string) {
	if m.proj == nil {
		return
	}
	label := "删除关系图"
	if dg := m.diagramByID(id); dg != nil {
		label = "删除关系图「" + titleOf(dg.DefName, dg.DefKey) + "」"
	}
	m.pushUndo(label)
	for i, d := range m.proj.Diagrams {
		if d.ID == id {
			m.proj.Diagrams = append(m.proj.Diagrams[:i], m.proj.Diagrams[i+1:]...)
			break
		}
	}
	m.diagrams = m.proj.Diagrams
	m.closeTabsFor(selDiagram, id)
	if m.diagView.id == id {
		m.diagView.reset("")
		m.clearDiagramSelection()
	}
	m.diagScenes = nil
	m.markDirty()
}

// diagramNodeSize is the default rect size of a new table node: enough for
// the header and one 23px row per field that is drawn on the canvas.
func diagramNodeSize(fields int) (w, h float32) {
	w = 420
	h = diagramHeaderH + float32(fields)*diagramRowH + diagramPad
	if h < 60 {
		h = 60
	}
	return w, h
}

// diagramVisibleFieldCount counts the fields of an entity or logic entity that
// appear on a canvas node.
func (m *Model) diagramVisibleFieldCount(originKey string, logic bool) int {
	if logic {
		for i := range m.logic {
			if m.logic[i].ID == originKey {
				return len(m.logic[i].Fields)
			}
		}
		return 0
	}
	if e := m.entityByID(originKey); e != nil {
		seen := map[string]bool{}
		n := 0
		for _, f := range e.Fields {
			if f == nil || f.HideInGraph {
				continue
			}
			key := strings.TrimSpace(f.DefKey)
			if key == "" {
				key = f.ID
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			n++
		}
		return n
	}
	return 0
}

// diagramOnCanvas reports whether an entity is already a node of dg.
func (m *Model) diagramOnCanvas(dg *diagramInfo, originKey string) bool {
	if dg == nil {
		return false
	}
	for _, c := range dg.Canvas.Cells {
		if c.Shape == "table" && c.OriginKey == originKey {
			return true
		}
	}
	return false
}

// addDiagramTableNode adds a table node for entity originKey at the middle of
// the current viewport, moved aside when it would overlap another node.
func (m *Model) addDiagramTableNode(dg *diagramInfo, originKey string, logic bool) {
	if dg == nil || originKey == "" {
		return
	}
	if m.diagramOnCanvas(dg, originKey) {
		return
	}
	label := "添加表到关系图"
	if logic {
		for i := range m.logic {
			if m.logic[i].ID == originKey {
				label = "添加逻辑实体「" + titleOf(m.logic[i].DefName, m.logic[i].DefKey) + "」到关系图"
				break
			}
		}
	} else if e := m.entityByID(originKey); e != nil {
		label = "添加表「" + titleOf(e.DefName, e.DefKey) + "」到关系图"
	}
	m.pushUndo(label)
	w, h := diagramNodeSize(m.diagramVisibleFieldCount(originKey, logic))
	cx, cy := m.diagramViewportCenter(dg)
	x, y := cx-w/2, cy-h/2
	// Step down-right past nodes already occupying the spot.
	for step := 0; step < 24; step++ {
		if !m.diagramRectOccupied(dg, x, y, w, h) {
			break
		}
		x += 28
		y += 28
	}
	cell := newTableCell(originKey, logic, x, y, w, h)
	dg.Canvas.Cells = append(dg.Canvas.Cells, cell)
	m.diagScenes = nil
	m.selectDiagramCell("table", cell.ID)
	m.diagAddOpen = false
	m.markDirty()
}

// diagramViewportCenter returns the world point at the middle of the diagram
// canvas; before the first paint it is the origin.
func (m *Model) diagramViewportCenter(dg *diagramInfo) (float32, float32) {
	v := &m.diagView
	if v.zoom <= 0 || v.rect.Width <= 0 {
		return 0, 0
	}
	return (v.rect.Width/2 - v.panX) / v.zoom, (v.rect.Height/2 - v.panY) / v.zoom
}

func (m *Model) diagramRectOccupied(dg *diagramInfo, x, y, w, h float32) bool {
	for i := range dg.Canvas.Cells {
		c := &dg.Canvas.Cells[i]
		if c.Shape != "table" {
			continue
		}
		cw, ch := c.Size.Width, c.Size.Height
		if cw <= 0 {
			cw = 420
		}
		if ch <= 0 {
			ch = 60
		}
		if x < c.Position.X+cw && x+w > c.Position.X && y < c.Position.Y+ch && y+h > c.Position.Y {
			return true
		}
	}
	return false
}

// addDiagramRelation adds an erdRelation cell between two fields of tables on
// dg, after validating both endpoints.
func (m *Model) addDiagramRelation(dg *diagramInfo, srcCellID, srcField, dstCellID, dstField, relation string) bool {
	if dg == nil || srcCellID == "" || dstCellID == "" || srcField == "" || dstField == "" {
		return false
	}
	src := diagramCellPtr(dg, srcCellID)
	dst := diagramCellPtr(dg, dstCellID)
	if src == nil || dst == nil || src.Shape != "table" || dst.Shape != "table" {
		return false
	}
	if relation == "" {
		relation = "1:n"
	}
	m.pushUndo("添加关系")
	cell := newRelationCell(srcCellID, srcField, dstCellID, dstField, relation)
	dg.Canvas.Cells = append(dg.Canvas.Cells, cell)
	m.diagScenes = nil
	m.selectDiagramCell("edge", cell.ID)
	m.diagRelOpen = false
	m.markDirty()
	return true
}

// removeDiagramSelection deletes the selected table node (with its relations)
// or the selected relation line from dg.
func (m *Model) removeDiagramSelection(dg *diagramInfo) {
	if dg == nil || m.diagSelID == "" {
		return
	}
	switch m.diagSelKind {
	case "table":
		label := "从关系图删除表"
		if t := m.sceneTableByCell(dg, m.diagSelID); t != nil {
			label = "从关系图删除表「" + t.title + "」"
		}
		m.pushUndo(label)
		// Drop every relation attached to the node too.
		var drop []string
		for _, c := range dg.Canvas.Cells {
			if (c.Shape == "erdRelation" || c.Shape == "mind-edge") &&
				(c.Source.Cell == m.diagSelID || c.Target.Cell == m.diagSelID) {
				drop = append(drop, c.ID)
			}
		}
		for _, id := range drop {
			m.removeDiagramCell(dg, id)
		}
		m.removeDiagramCell(dg, m.diagSelID)
	case "edge":
		m.pushUndo("删除关系")
		m.removeDiagramCell(dg, m.diagSelID)
	default:
		return
	}
	m.clearDiagramSelection()
	m.diagScenes = nil
	m.markDirty()
}

func (m *Model) sceneTableByCell(dg *diagramInfo, cellID string) *diagramTable {
	sc := m.diagramScene(dg)
	for i := range sc.tables {
		if sc.tables[i].cellID == cellID {
			return &sc.tables[i]
		}
	}
	return nil
}

// setDiagramEdgeRelation changes the "1:n" style cardinality text of an edge.
func (m *Model) setDiagramEdgeRelation(dg *diagramInfo, cellID, relation string) {
	if dg == nil {
		return
	}
	c := diagramCellPtr(dg, cellID)
	if c == nil || c.Shape != "erdRelation" || c.Relation == relation {
		return
	}
	m.pushUndo("修改关系类型")
	c.Relation = relation
	m.diagScenes = nil
	m.markDirty()
}

// diagramAddCandidates lists the entities and logic entities that can be put
// on dg: those not already on the canvas, filtered by query.
type diagramAddCandidate struct {
	id    string
	title string
	sub   string
	logic bool
}

func (m *Model) diagramAddCandidates(dg *diagramInfo, query string) []diagramAddCandidate {
	q := strings.ToLower(strings.TrimSpace(query))
	match := func(parts ...string) bool {
		if q == "" {
			return true
		}
		for _, p := range parts {
			if strings.Contains(strings.ToLower(p), q) {
				return true
			}
		}
		return false
	}
	var out []diagramAddCandidate
	for _, e := range m.proj.Entities {
		if e == nil || m.diagramOnCanvas(dg, e.ID) {
			continue
		}
		if !match(e.DefKey, e.DefName) {
			continue
		}
		out = append(out, diagramAddCandidate{
			id:    e.ID,
			title: entityTitle(e),
			sub:   fmt.Sprintf("%d 字段", len(e.Fields)),
		})
	}
	for i := range m.logic {
		l := &m.logic[i]
		if m.diagramOnCanvas(dg, l.ID) || !match(l.DefKey, l.DefName) {
			continue
		}
		out = append(out, diagramAddCandidate{
			id:    l.ID,
			title: pairTitle(l.DefKey, l.DefName),
			sub:   fmt.Sprintf("逻辑 · %d 字段", len(l.Fields)),
			logic: true,
		})
	}
	return out
}
