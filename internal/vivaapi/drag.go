package vivaapi

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/store"
	"toolpocket/internal/uistyle"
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

func (m *model) canDropModule(source, target gfx.ID) bool {
	if source == target {
		return false
	}
	_, okS := m.moduleTargets[source]
	_, okT := m.moduleTargets[target]
	return okS && okT
}

func (m *model) dropModule(source, target gfx.ID) {
	srcID, okS := m.moduleTargets[source]
	dstID, okT := m.moduleTargets[target]
	if !okS || !okT || srcID == dstID {
		return
	}
	proj := m.ws.ActiveProject()
	if proj == nil {
		return
	}
	srcIdx, dstIdx := -1, -1
	for i := range proj.Modules {
		if proj.Modules[i].ID == srcID {
			srcIdx = i
		}
		if proj.Modules[i].ID == dstID {
			dstIdx = i
		}
	}
	if srcIdx < 0 || dstIdx < 0 || srcIdx == dstIdx {
		return
	}
	if m.ws.MoveModuleTo(srcID, dstID, srcIdx < dstIdx) {
		m.persist()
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

// paintDropLine draws the shared insertion line on the request row under the
// pointer while a drag is in progress.
func (m *model) paintDropLine(d *ui.DrawContext, targetID gfx.ID, active bool) {
	if !active || !m.drag.Dragging() || m.drag.Target() != targetID {
		return
	}
	uistyle.DrawInsertionLine(d, m.drag.At().Y >= d.Rect.Y+d.Rect.Height/2)
}

// rootDropZone is the drop area shown below the tree while dragging a request,
// so it can be moved out of a folder back to the module root.
func (m *model) rootDropZone(theme gfx.Theme, mod *store.Module) {
	if m.draggingRequestID() == "" {
		return
	}
	id := ui.ID()
	m.dragTargets[id] = dragTargetInfo{kind: dragTargetRoot, moduleID: mod.ID}
	over := m.drag.Target() == id
	text := "拖到模块根目录"
	textColor := theme.MutedForeground
	if over {
		text = "松开移动到模块根目录"
		textColor = theme.Primary
	}
	zone := ui.Row().FillWidth().Height(34).PadSides(4, 10, 4, 10).Radius(skin.Radius(6)).Gap(6).Items(ui.Center).
		Hit(id, "移到模块根目录").
		DropTarget(&m.drag, m.dragAccept, m.dragDrop).Children(func() {
		ui.Text("↓").FontSize(11).Color(textColor)
		ui.Text(text).FontSize(12).Color(textColor)
	})
	zone.Draw(func(d *ui.DrawContext) {
		m.dragRects[id] = d.Rect
	})
	if over {
		zone = zone.DrawOver(func(d *ui.DrawContext) {
			uistyle.DrawInsertionLine(d, true)
		})
	}
}
