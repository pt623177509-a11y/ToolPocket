package vivaapi

import (
	"crypto/sha256"
	"encoding/json"
	"slices"

	"github.com/vivaui/viva/ui"

	"toolpocket/internal/store"
)

// undoStep is the workspace as it was before a change.
type undoStep struct {
	raw []byte
}

// workspaceContent is the part of the workspace undo treats as data: the view
// state (open tabs, splitters) and the request history change on their own and
// are not undo steps.
func workspaceContent(ws *store.Workspace) []byte {
	if ws == nil {
		return nil
	}
	clone := *ws
	clone.UI = store.UIState{}
	clone.History = nil
	raw, err := json.Marshal(&clone)
	if err != nil {
		return nil
	}
	return raw
}

// recordUndo runs from persist before the new snapshot is written: a change to
// workspace data pushes the state from before it, so every edit is undoable
// without each control keeping its own history. Consecutive keystrokes in the
// same field (the same string values changing) merge into one step; adding or
// deleting a row, toggling a switch or any structural change starts a new one.
func (m *model) recordUndo(raw []byte) {
	contentRaw := workspaceContent(m.ws)
	content := sha256.Sum256(contentRaw)
	if m.undoBase == nil {
		m.undoBase, m.undoBaseHash, m.undoBaseContent = raw, content, contentRaw
		return
	}
	if content == m.undoBaseHash {
		// Only the view state changed: keep the newer snapshot as the base.
		m.undoBase = raw
		return
	}
	merged := false
	if paths, ok := store.JSONStringDiff(m.undoBaseContent, contentRaw); ok && len(paths) > 0 {
		merged = slices.Equal(paths, m.undoEditPaths)
		m.undoEditPaths = paths
	} else {
		m.undoEditPaths = nil
	}
	if !merged {
		m.pushUndoStep(m.undoBase)
	}
	m.undoBase, m.undoBaseHash, m.undoBaseContent = raw, content, contentRaw
}

func (m *model) pushUndoStep(raw []byte) {
	limit := m.ws.Settings.UndoSteps
	if limit < 1 {
		limit = store.DefaultSettings().UndoSteps
	}
	m.undoStack = append(m.undoStack, undoStep{raw: raw})
	if over := len(m.undoStack) - limit; over > 0 {
		m.undoStack = append([]undoStep(nil), m.undoStack[over:]...)
	}
}

func (m *model) resetUndo() {
	m.undoStack, m.undoBase, m.undoBaseContent = nil, nil, nil
	m.undoBaseHash = [32]byte{}
	m.undoEditPaths = nil
}

// trimUndo applies a changed step limit to the steps kept already.
func (m *model) trimUndo() {
	limit := m.ws.Settings.UndoSteps
	if limit < 1 {
		m.undoStack = nil
		return
	}
	if over := len(m.undoStack) - limit; over > 0 {
		m.undoStack = append([]undoStep(nil), m.undoStack[over:]...)
	}
}

// undo restores the workspace to before the last recorded change.
func (m *model) undo() {
	if len(m.undoStack) == 0 {
		m.toaster.Show("没有可撤销的操作", "", ui.ToastInfo)
		return
	}
	step := m.undoStack[len(m.undoStack)-1]
	m.undoStack = m.undoStack[:len(m.undoStack)-1]
	ws, err := store.Decode(step.raw, m.secrets)
	if err != nil {
		m.toaster.Show("撤销失败", err.Error(), ui.ToastError)
		return
	}
	// Sending requests records history; undoing an edit keeps it.
	ws.History = m.ws.History
	m.deleteArmed = ""
	m.restoreWorkspace(ws)
	m.undoBase = marshalWorkspace(m.ws)
	m.undoBaseContent = workspaceContent(m.ws)
	m.undoBaseHash = sha256.Sum256(m.undoBaseContent)
	m.undoEditPaths = nil
	m.persist()
	m.toaster.Show("已撤销", "", ui.ToastInfo)
}

// closeOwnShortcut closes VivaAPI's active right-side tab; it reports false
// when no tab is open, so a close-window shortcut can close the window then.
func (m *model) closeOwnShortcut() bool {
	id := m.ws.ActiveTabKey()
	if id == "" {
		return false
	}
	return m.closeTab(id)
}

// restoreWorkspace swaps in a workspace snapshot and drops the caches tied to
// the objects it replaces.
func (m *model) restoreWorkspace(ws *store.Workspace) {
	m.ws = ws
	if m.quickDraftID != "" && m.ws.FindRequest(m.quickDraftID) == nil {
		m.clearQuickDraft()
	}
	m.bodyKey, m.jsonKey, m.jsonRoot, m.jsonErr = "", "", nil, ""
	m.urlEditKey = ""
	m.reqTabKey = ""
	m.cleanupRuns()
	if m.editingFolderID != "" && m.ws.FindRequest(m.editingFolderID) != nil {
		m.editingFolderID = ""
	}
	m.syncReqTabForActiveTab()
}
