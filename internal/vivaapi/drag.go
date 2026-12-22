package vivaapi

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/store"
)

// dragTargetKind says what a drop target represents in the interface tree.
type dragTargetKind int

const (
	dragTargetRequest dragTargetKind = iota
	dragTargetFolder
	dragTargetRoot
)

type dragTargetInfo struct {
	kind     dragTargetKind
	itemID   string // request or folder ID; empty for the module root zone
	moduleID string
}

func (m *model) initDrag() {
	m.dragSources = map[gfx.ID]string{}
	m.dragTargets = map[gfx.ID]dragTargetInfo{}
	m.dragRects = map[gfx.ID]gfx.Rect{}
	m.dragAccept = m.acceptDrag
	m.dragDrop = m.handleDrop
	m.drag.OnMove = func(event gfx.PointerEvent) {
		m.dragLastPoint = gfx.Point{X: event.X, Y: event.Y}
	}
}

// clearDragRegistry drops the drag targets registered by the previous paint;
// every paint registers the rows it declares again.
func (m *model) clearDragRegistry() {
	for k := range m.dragSources {
		delete(m.dragSources, k)
	}
	for k := range m.dragTargets {
		delete(m.dragTargets, k)
	}
}

// draggingRequestID returns the request item being dragged, or "".
func (m *model) draggingRequestID() string {
	if !m.drag.Dragging() {
		return ""
	}
	return m.dragSources[m.drag.Source()]
}

func (m *model) acceptDrag(source, target gfx.ID) bool {
	srcItem, ok := m.dragSources[source]
	if !ok || srcItem == "" {
		return false
	}
	tgt, ok := m.dragTargets[target]
	if !ok {
		return false
	}
	if tgt.itemID == srcItem {
		return false
	}
	return true
}

func (m *model) handleDrop(source, target gfx.ID) {
	srcID, ok := m.dragSources[source]
	if !ok || srcID == "" {
		return
	}
	tgt, ok := m.dragTargets[target]
	if !ok || tgt.itemID == srcID {
		return
	}
	mod := m.ws.FindModule(tgt.moduleID)
	if mod == nil {
		return
	}
	if m.moveRequestDrag(mod, srcID, tgt, target) {
		m.persist()
	}
}

// moveRequestDrag moves a request before/after another request, into a folder,
// or to the end of the module root, depending on the target. It reports
// whether anything changed.
func (m *model) moveRequestDrag(mod *store.Module, reqID string, tgt dragTargetInfo, targetHit gfx.ID) bool {
	srcIdx := -1
	var src store.Item
	for i := range mod.Items {
		if mod.Items[i].ID == reqID && mod.Items[i].Kind == store.KindRequest {
			srcIdx = i
			src = mod.Items[i]
			break
		}
	}
	if srcIdx < 0 {
		return false
	}
	switch tgt.kind {
	case dragTargetFolder:
		src.ParentID = tgt.itemID
		delete(m.collapsed, tgt.itemID)
		mod.Items = append(mod.Items[:srcIdx], mod.Items[srcIdx+1:]...)
		mod.Items = append(mod.Items, src)
		return true
	case dragTargetRoot:
		if src.ParentID == "" {
			// Already at the root: move it to the end of the root list.
			mod.Items = append(mod.Items[:srcIdx], mod.Items[srcIdx+1:]...)
			src.ParentID = ""
			mod.Items = append(mod.Items, src)
			return true
		}
		src.ParentID = ""
		mod.Items = append(mod.Items[:srcIdx], mod.Items[srcIdx+1:]...)
		mod.Items = append(mod.Items, src)
		return true
	case dragTargetRequest:
		if srcIdx < 0 {
			return false
		}
		targetParent := ""
		foundTarget := false
		for i := range mod.Items {
			if mod.Items[i].ID == tgt.itemID {
				targetParent = mod.Items[i].ParentID
				foundTarget = true
				break
			}
		}
		if !foundTarget {
			return false
		}
		// Drop below the target when the pointer is in its lower half.
		after := true
		if rect, ok := m.dragRects[targetHit]; ok && rect.Height > 0 {
			// The drag state clears its pointer position before calling drop,
			// so use the last position recorded by OnMove.
			after = m.dragLastPoint.Y >= rect.Y+rect.Height/2
		}
		items := append(mod.Items[:srcIdx], mod.Items[srcIdx+1:]...)
		ti := -1
		for i := range items {
			if items[i].ID == tgt.itemID {
				ti = i
				break
			}
		}
		if ti < 0 {
			return false
		}
		insertAt := ti
		if after {
			insertAt = ti + 1
		}
		src.ParentID = targetParent
		delete(m.collapsed, targetParent)
		items = append(items, src)
		copy(items[insertAt+1:], items[insertAt:])
		items[insertAt] = src
		mod.Items = items
		return true
	}
	return false
}

// paintDropLine draws the insertion line on the request row under the pointer
// while a drag is in progress.
func (m *model) paintDropLine(d *ui.DrawContext, targetID gfx.ID, active bool) {
	if !active || !m.drag.Dragging() || m.drag.Target() != targetID {
		return
	}
	y := d.Rect.Y
	if m.drag.At().Y >= d.Rect.Y+d.Rect.Height/2 {
		y = d.Rect.Y + d.Rect.Height - 2
	}
	theme := d.Theme
	d.Canvas.Fill(gfx.Rect{X: d.Rect.X + 2, Y: y, Width: d.Rect.Width - 4, Height: 2}, theme.Primary)
}

// rootDropZone is the dashed target shown at the bottom while dragging a
// request, so it can be moved out of a folder back to the module root.
func (m *model) rootDropZone(theme gfx.Theme, mod *store.Module) {
	if m.draggingRequestID() == "" {
		return
	}
	id := ui.ID()
	m.dragTargets[id] = dragTargetInfo{kind: dragTargetRoot, moduleID: mod.ID}
	over := m.drag.Target() == id
	bg := gfx.Color{}
	border := theme.Border
	text := "拖到模块根目录"
	if over {
		bg = theme.Primary.WithAlpha(0.14)
		border = theme.Primary
		text = "松开移动到模块根目录"
	}
	zone := ui.Row().FillWidth().Height(34).PadSides(4, 10, 4, 10).Radius(6).Gap(6).Items(ui.Center).
		Background(bg).Border(1, border).Hit(id, "移到模块根目录").
		DropTarget(&m.drag, m.dragAccept, m.dragDrop).Children(func() {
		ui.Text("↓").FontSize(11).Color(theme.MutedForeground)
		ui.Text(text).FontSize(12).Color(theme.MutedForeground)
	})
	zone.Draw(func(d *ui.DrawContext) {
		m.dragRects[id] = d.Rect
	})
}
