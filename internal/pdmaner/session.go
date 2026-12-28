package pdmaner

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/pathportable"
)

// columnWidths are the field-table column widths. The user can drag the
// dividers in the table header; the widths are remembered in the pdma prefs.
type columnWidths struct {
	Key     float32 `json:"key"`
	Name    float32 `json:"name"`
	Type    float32 `json:"type"`
	Len     float32 `json:"len"`
	Scale   float32 `json:"scale"`
	Check   float32 `json:"check"`
	Spacer  float32 `json:"spacer"`
	Default float32 `json:"default"`
	Comment float32 `json:"comment"`
	Domain  float32 `json:"domain"`
	Dict    float32 `json:"dict"`
	Action  float32 `json:"action"`
}

func defaultColumnWidths() columnWidths {
	return columnWidths{
		Key: 162, Name: 118, Type: 108, Len: 56, Scale: 56, Check: 22,
		Spacer: 10, Default: 38, Comment: 102, Domain: 100, Dict: 110, Action: 28,
	}
}

func (c *columnWidths) normalize() {
	d := defaultColumnWidths()
	fix := func(v *float32, fallback float32) {
		if *v < 18 || *v > 800 {
			*v = fallback
		}
	}
	fix(&c.Key, d.Key)
	fix(&c.Name, d.Name)
	fix(&c.Type, d.Type)
	fix(&c.Len, d.Len)
	fix(&c.Scale, d.Scale)
	fix(&c.Check, d.Check)
	fix(&c.Spacer, d.Spacer)
	fix(&c.Default, d.Default)
	fix(&c.Comment, d.Comment)
	fix(&c.Domain, d.Domain)
	fix(&c.Dict, d.Dict)
	fix(&c.Action, d.Action)
}

// resizableColumns lists the columns with a drag handle on their right edge.
var resizableColumns = []string{"key", "name", "type", "len", "scale", "default", "comment", "domain", "dict"}

func (m *Model) colWidth(key string) float32 {
	switch key {
	case "key":
		return m.cols.Key
	case "name":
		return m.cols.Name
	case "type":
		return max(m.cols.Type, m.autoTypeW)
	case "len":
		return m.cols.Len
	case "scale":
		return m.cols.Scale
	case "default":
		return m.cols.Default
	case "comment":
		return m.cols.Comment
	case "domain":
		return m.cols.Domain
	case "dict":
		return m.cols.Dict
	}
	return 0
}

func (m *Model) setColWidth(key string, w float32) {
	if w < 24 {
		w = 24
	}
	if w > 800 {
		w = 800
	}
	switch key {
	case "key":
		m.cols.Key = w
	case "name":
		m.cols.Name = w
	case "type":
		m.cols.Type = w
	case "len":
		m.cols.Len = w
	case "scale":
		m.cols.Scale = w
	case "default":
		m.cols.Default = w
	case "comment":
		m.cols.Comment = w
	case "domain":
		m.cols.Domain = w
	case "dict":
		m.cols.Dict = w
	}
}

type columnResizer struct {
	key      string
	handlers ui.Handlers
	dragging bool
	startX   float32
	startW   float32
}

func (m *Model) newColumnResizer(key string) *columnResizer {
	r := &columnResizer{key: key}
	r.handlers.Cursor = gfx.PointerCursorResizeHorizontal
	r.handlers.Pointer = func(e gfx.PointerEvent) gfx.EventResult {
		switch e.Kind {
		case gfx.PointerDown:
			if e.Button != gfx.PointerButtonPrimary {
				return gfx.EventResult{}
			}
			r.dragging = true
			r.startX = e.X
			r.startW = m.colWidth(r.key)
			return gfx.EventResult{Handled: true}
		case gfx.PointerMove:
			if !r.dragging {
				return gfx.EventResult{}
			}
			m.setColWidth(r.key, r.startW+(e.X-r.startX))
			return gfx.EventResult{Handled: true, Repaint: true}
		case gfx.PointerUp:
			if r.dragging {
				r.dragging = false
				m.persistState()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		default:
			if r.dragging {
				r.dragging = false
				m.persistState()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
		return gfx.EventResult{}
	}
	return r
}

type prefsState struct {
	Files     []string      `json:"files"`
	LastFile  string        `json:"lastFile,omitempty"`
	Tabs      []tabRef      `json:"tabs,omitempty"`
	ActiveTab int           `json:"activeTab,omitempty"`
	MidWidth  float32       `json:"midWidth,omitempty"`
	Columns   *columnWidths `json:"columns,omitempty"`
}

func (m *Model) loadPrefs() {
	if m.prefsPath == "" {
		return
	}
	raw, err := os.ReadFile(m.prefsPath)
	if err != nil {
		return
	}
	var data prefsState
	if err := json.Unmarshal(raw, &data); err != nil {
		return
	}
	changed := pathportable.NormalizeAll(data.Files)
	resolved, c := pathportable.Normalize(data.LastFile)
	data.LastFile = resolved
	if c {
		changed = true
	}
	if changed {
		writePrefsFile(m.prefsPath, data)
	}
	m.fileList = data.Files
	if data.Columns != nil {
		m.cols = *data.Columns
		m.cols.normalize()
	}
	if data.MidWidth >= 150 && data.MidWidth <= 460 {
		m.midSplit.Pos = data.MidWidth
	}
	m.savedSession = data
}

// writePrefsFile stores the preferences with user-home paths in portable form.
func writePrefsFile(path string, data prefsState) {
	if path == "" {
		return
	}
	data.Files = pathportable.PortableAll(data.Files)
	data.LastFile = pathportable.Portable(data.LastFile)
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, raw, 0o600)
}

func (m *Model) persistState() {
	if m.prefsPath == "" || m.restoring {
		return
	}
	data := prefsState{
		Files:     m.fileList,
		LastFile:  m.path,
		Tabs:      append([]tabRef(nil), m.tabs...),
		ActiveTab: m.activeTab,
		MidWidth:  m.midSplit.Pos,
		Columns:   &m.cols,
	}
	writePrefsFile(m.prefsPath, data)
}

// OnClosed remembers the open document, its tabs and the panel/column widths.
func (m *Model) OnClosed() {
	m.persistState()
}

// restoreSession reopens the last file and its tabs after loadPrefs.
func (m *Model) restoreSession() {
	s := m.savedSession
	if s.LastFile == "" {
		return
	}
	m.restoring = true
	defer func() { m.restoring = false }()
	if err := m.openFile(s.LastFile); err != nil {
		return
	}
	if len(s.Tabs) > 0 {
		tabs := []tabRef{{Kind: selOverview}}
		for _, tab := range s.Tabs {
			if tab.Kind == selOverview {
				continue
			}
			if m.tabExists(tab) {
				tabs = append(tabs, tab)
			}
		}
		m.tabs = tabs
		m.activeTab = s.ActiveTab
		if m.activeTab < 0 || m.activeTab >= len(m.tabs) {
			m.activeTab = len(m.tabs) - 1
		}
		if m.activeTab < 0 {
			m.activeTab = 0
		}
	}
	if s.MidWidth >= 150 && s.MidWidth <= 460 {
		m.midSplit.Pos = s.MidWidth
	}
	if s.Columns != nil {
		m.cols = *s.Columns
		m.cols.normalize()
	}
}

func (m *Model) tabExists(tab tabRef) bool {
	if m.proj == nil {
		return false
	}
	switch tab.Kind {
	case selOverview:
		return true
	case selEntity:
		return m.entityByID(tab.ID) != nil
	case selDict:
		return m.dictByID(tab.ID) != nil
	case selView:
		for _, v := range m.views {
			if v.ID == tab.ID {
				return true
			}
		}
	case selLogic:
		for _, x := range m.logic {
			if x.ID == tab.ID {
				return true
			}
		}
	case selDiagram:
		for _, dg := range m.diagrams {
			if dg.ID == tab.ID {
				return true
			}
		}
	case selDomains:
		return true
	}
	return false
}

func (m *Model) activateTab(i int) {
	if i < 0 || i >= len(m.tabs) || m.activeTab == i {
		return
	}
	m.activeTab = i
	m.detailFieldQuery = ""
	m.touchUndoTabs()
	m.persistState()
}
