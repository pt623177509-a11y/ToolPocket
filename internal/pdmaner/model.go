package pdmaner

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/store"
	"toolpocket/internal/tray"
)

//go:embed empty.pdma.json
var emptyProjectJSON []byte

const (
	entityHeadersJSON  = `[{"refKey":"hideInGraph","hideInGraph":true,"freeze":true},{"refKey":"defKey","hideInGraph":false,"freeze":false},{"refKey":"defName","hideInGraph":false,"freeze":false},{"refKey":"primaryKey","hideInGraph":false,"freeze":false},{"refKey":"notNull","hideInGraph":true,"freeze":false},{"refKey":"autoIncrement","hideInGraph":true,"freeze":false},{"refKey":"domain","hideInGraph":true,"freeze":false},{"refKey":"type","hideInGraph":false,"freeze":false},{"refKey":"len","hideInGraph":false,"freeze":false},{"refKey":"scale","hideInGraph":false,"freeze":false},{"refKey":"comment","hideInGraph":true,"freeze":false},{"refKey":"refDict","hideInGraph":true,"freeze":false},{"refKey":"defaultValue","hideInGraph":true,"freeze":false},{"refKey":"isStandard","hideInGraph":false,"freeze":false},{"freeze":false,"refKey":"uiHint","hideInGraph":true},{"refKey":"extProps","hideInGraph":true,"freeze":false}]`
	entitySysPropsJSON = `{"nameTemplate":"{defKey}[{defName}]"}`
	entityPropsJSON    = `{"partitionBy":""}`
)

const (
	selOverview = "overview"
	selEntity   = "entity"
	selLogic    = "logic"
	selView     = "view"
	selDict     = "dict"
	selDomains  = "domains"
	selDiagram  = "diagram"
)

// tabRef is one open tab in the right pane: a document section or item.
type tabRef struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Pinned bool   `json:"pinned,omitempty"`
}

type viewGroupInfo struct {
	ID               string   `json:"id"`
	DefKey           string   `json:"defKey"`
	DefName          string   `json:"defName"`
	RefEntities      []string `json:"refEntities"`
	RefDicts         []string `json:"refDicts"`
	RefViews         []string `json:"refViews"`
	RefDiagrams      []string `json:"refDiagrams"`
	RefLogicEntities []string `json:"refLogicEntities"`
}

type logicInfo struct {
	ID      string          `json:"id"`
	DefKey  string          `json:"defKey"`
	DefName string          `json:"defName"`
	Comment string          `json:"comment"`
	Fields  []viewFieldInfo `json:"fields"`
}

type typeOption struct {
	ID      string
	Label   string
	SQLType string
}

type viewFieldInfo struct {
	DefKey     string   `json:"defKey"`
	DefName    string   `json:"defName"`
	Type       string   `json:"type"`
	Len        JSONText `json:"len"`
	Scale      JSONText `json:"scale"`
	PrimaryKey bool     `json:"primaryKey"`
	NotNull    bool     `json:"notNull"`
	Comment    string   `json:"comment"`
}

type viewInfo struct {
	ID      string          `json:"id"`
	DefKey  string          `json:"defKey"`
	DefName string          `json:"defName"`
	Comment string          `json:"comment"`
	Fields  []viewFieldInfo `json:"fields"`
}

type diagramInfo struct {
	ID           string
	DefKey       string
	DefName      string
	Comment      string
	RelationType string
	Canvas       diagramCanvas
	Extra        map[string]json.RawMessage

	hasComment      bool
	hasRelationType bool
}

type diagramCanvas struct {
	Cells []diagramCell
	Extra map[string]json.RawMessage
}

type diagramPoint struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

type diagramSize struct {
	Width  float32
	Height float32
	Extra  map[string]json.RawMessage
}

type diagramEndpoint struct {
	Cell string `json:"cell"`
	Port string `json:"port"`
}

// diagramCell is one item of a diagram canvas: a table node, a relation edge,
// a group frame or a free-form note of a mind map. PDManer stores the layout
// positions in these cells; the fields and titles come from the model. Keys
// the editor does not change are kept in Extra so saving never loses them.
type diagramCell struct {
	ID        string
	Shape     string
	Position  diagramPoint
	Size      diagramSize
	OriginKey string
	Type      string
	Count     int
	Label     string
	Parent    string
	AutoSize  bool
	Source    diagramEndpoint
	Target    diagramEndpoint
	Relation  string
	Vertices  []diagramPoint
	Labels    []json.RawMessage
	Extra     map[string]json.RawMessage

	hasPosition bool
	hasSize     bool
	hasCount    bool
	hasVertices bool

	// The raw JSON of layout values as the file had them, so saving an
	// untouched diagram writes the original numbers back exactly.
	rawPosition  json.RawMessage
	rawSize      json.RawMessage
	rawVertices  json.RawMessage
	origPosition diagramPoint
}

// Model is the PDManer .pdma.json viewer and editor page.
type Model struct {
	path   string
	proj   *Project
	dirty  bool
	status string
	errMsg string

	tabs         []tabRef
	activeTab    int
	prefsPath    string
	fileSessions map[string]fileSession
	tray         *tray.Shell
	fileList     []string
	groupMode    bool
	collapsed    map[string]bool
	drag         ui.DragState
	midSplit     ui.SplitterState
	cols         columnWidths
	colResizers  map[string]*columnResizer
	autoTypeW    float32
	savedSession prefsState
	restoring    bool

	// deleteArmed is the id of the delete button pressed once; pressing it
	// again removes the item.
	deleteArmed   string
	deleteArmedAt time.Time
	undoStack     []undoEntry
	// Undo bookkeeping: the project as it was at the last recorded point, the
	// change pushUndo named, and the string values last edited (keystrokes in
	// the same field merge into one step).
	undoBaseProj  []byte
	undoBaseTabs  []tabRef
	undoBaseTab   int
	undoLabel     string
	undoEditPaths []string

	tableQuery string
	fieldQuery string
	// detailFieldQuery filters the field list in the right-hand detail pane
	// by field code or name.
	detailFieldQuery string

	// Field search follow-up in the right-hand detail pane: a change of the
	// active tab or of a field search term re-arms the scroll, and the first
	// matching field row is brought into view once. The row is measured after
	// a paint and the measured offset is applied at the next declaration.
	fieldScrollCtx        string
	fieldScrollArmed      bool
	fieldScrollPending    float32
	fieldScrollPendingSet bool
	fieldScrollRev        ui.Var[int] // poked after a measurement to declare again

	fileTargets map[gfx.ID]string

	// Read-only indexes parsed from the document.
	dbID          string
	dbName        string
	typeOptions   []typeOption
	typeIDs       []string
	defaultTypeID string
	defaultSQL    string
	initFields    []json.RawMessage
	dictIDs       []string
	domainIDs     []string
	views         []viewInfo
	logic         []logicInfo
	groups        []viewGroupInfo
	diagrams      []*diagramInfo

	// Relationship diagram viewer: parsed scenes per diagram, rebuilt when
	// the document changes, and the pan/zoom state of the diagram on screen.
	diagScenes   map[string]*diagramScene
	diagView     diagramView
	diagHandlers ui.Handlers

	// Relationship diagram editing: the selection on the canvas, the add-table
	// and add-relation dialogs, and the node being dragged.
	diagSelKind     string
	diagSelID       string
	diagAddOpen     bool
	diagAddQuery    string
	diagRelOpen     bool
	diagRelSrc      string
	diagRelSrcField string
	diagRelDst      string
	diagRelDstField string
	diagRelType     string
	diagRelErr      string
}

// New builds an empty PDManer page (no document opened yet).
func New() *Model {
	m := &Model{
		collapsed:    map[string]bool{},
		midSplit:     ui.SplitterState{Pos: 176},
		cols:         defaultColumnWidths(),
		colResizers:  map[string]*columnResizer{},
		fileSessions: map[string]fileSession{},
	}
	m.diagHandlers.Pointer = m.diagramPointer
	m.diagHandlers.Scroll = m.diagramScroll
	for _, key := range resizableColumns {
		m.colResizers[key] = m.newColumnResizer(key)
	}
	m.resetTabs()
	return m
}

// NewWithPrefs builds a model that remembers recent files, the last open
// document and tabs, and the panel and column widths in prefsPath.
func NewWithPrefs(prefsPath string) *Model {
	m := New()
	m.prefsPath = prefsPath
	m.loadPrefs()
	m.restoreSession()
	return m
}

// OpenPath loads a .pdma.json file from path (used by tests and 打开).
func OpenPath(path string) (*Model, error) {
	m := New()
	if err := m.openFile(path); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Model) resetTabs() {
	m.detailFieldQuery = ""
	m.tabs = []tabRef{{Kind: selOverview}}
	m.activeTab = 0
}

func (m *Model) activeTabRef() tabRef {
	if len(m.tabs) == 0 {
		m.resetTabs()
	}
	if m.activeTab < 0 || m.activeTab >= len(m.tabs) {
		m.activeTab = 0
	}
	return m.tabs[m.activeTab]
}

func (m *Model) openTab(kind, id string) {
	for i, t := range m.tabs {
		if t.Kind == kind && t.ID == id {
			if m.activeTab != i {
				m.activeTab = i
				m.detailFieldQuery = ""
				m.touchUndoTabs()
				m.persistState()
			}
			return
		}
	}
	m.tabs = append(m.tabs, tabRef{Kind: kind, ID: id})
	m.activeTab = len(m.tabs) - 1
	m.detailFieldQuery = ""
	m.touchUndoTabs()
	m.persistState()
}

func (m *Model) closeTab(i int) {
	if i <= 0 || i >= len(m.tabs) || m.tabs[i].Pinned {
		return
	}
	m.tabs = append(m.tabs[:i], m.tabs[i+1:]...)
	if m.activeTab >= len(m.tabs) {
		m.activeTab = len(m.tabs) - 1
	}
	if m.activeTab < 0 {
		m.activeTab = 0
	}
	m.touchUndoTabs()
	m.persistState()
}

func (m *Model) tabIndex(tab tabRef) int {
	for i, t := range m.tabs {
		if t.Kind == tab.Kind && t.ID == tab.ID {
			return i
		}
	}
	return -1
}

// pruneTabs removes tabs matched by remove, keeping the active tab when it
// survives and otherwise clamping the selection.
func (m *Model) pruneTabs(remove func(i int, tab tabRef) bool) {
	oldActive := m.activeTab
	oldTab := m.activeTabRef()
	kept := make([]tabRef, 0, len(m.tabs))
	for i, t := range m.tabs {
		if i > 0 && remove(i, t) {
			continue
		}
		kept = append(kept, t)
	}
	m.tabs = kept
	m.activeTab = oldActive
	if idx := m.tabIndex(oldTab); idx >= 0 {
		m.activeTab = idx
	} else if m.activeTab >= len(m.tabs) {
		m.activeTab = len(m.tabs) - 1
	}
	if m.activeTab < 0 {
		m.activeTab = 0
	}
	m.persistState()
}

func (m *Model) closeTabRef(tab tabRef) {
	if i := m.tabIndex(tab); i > 0 {
		m.closeTab(i)
	}
}

func (m *Model) closeOtherTabs(tab tabRef) {
	m.pruneTabs(func(i int, t tabRef) bool {
		return !(t.Kind == tab.Kind && t.ID == tab.ID) && !t.Pinned
	})
}

func (m *Model) closeTabsLeft(tab tabRef) {
	idx := m.tabIndex(tab)
	if idx < 0 {
		return
	}
	m.pruneTabs(func(i int, t tabRef) bool { return i < idx && !t.Pinned })
}

func (m *Model) closeTabsRight(tab tabRef) {
	idx := m.tabIndex(tab)
	if idx < 0 {
		return
	}
	m.pruneTabs(func(i int, t tabRef) bool { return i > idx && !t.Pinned })
}

func (m *Model) closeAllTabs() {
	m.pruneTabs(func(i int, t tabRef) bool { return !t.Pinned })
}

func (m *Model) setTabPinned(tab tabRef, pinned bool) {
	if i := m.tabIndex(tab); i > 0 {
		m.tabs[i].Pinned = pinned
		m.persistState()
	}
}

func (m *Model) closeTabsFor(kind, id string) {
	kept := m.tabs[:0]
	for _, t := range m.tabs {
		if t.Kind == kind && t.ID == id {
			continue
		}
		kept = append(kept, t)
	}
	m.tabs = kept
	if len(m.tabs) == 0 {
		m.tabs = []tabRef{{Kind: selOverview}}
	}
	if m.activeTab >= len(m.tabs) {
		m.activeTab = len(m.tabs) - 1
	}
	m.persistState()
}

// rememberFile appends a file that is not in the list yet; an existing file
// keeps its position, so opening files never reorders the list.
func (m *Model) rememberFile(path string) {
	if path == "" {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	for _, p := range m.fileList {
		if p == path {
			return
		}
	}
	m.fileList = append(m.fileList, path)
	if len(m.fileList) > 50 {
		m.fileList = m.fileList[:50]
	}
	m.persistState()
}

func (m *Model) canDropFile(source, target gfx.ID) bool {
	if source == target {
		return false
	}
	_, okS := m.fileTargets[source]
	_, okT := m.fileTargets[target]
	return okS && okT
}

func (m *Model) dropFile(source, target gfx.ID) {
	srcPath, okS := m.fileTargets[source]
	dstPath, okT := m.fileTargets[target]
	if !okS || !okT || srcPath == dstPath {
		return
	}
	srcIdx, dstIdx := -1, -1
	for i, p := range m.fileList {
		if p == srcPath {
			srcIdx = i
		}
		if p == dstPath {
			dstIdx = i
		}
	}
	if srcIdx < 0 || dstIdx < 0 {
		return
	}
	item := m.fileList[srcIdx]
	after := srcIdx < dstIdx
	m.fileList = append(m.fileList[:srcIdx], m.fileList[srcIdx+1:]...)
	insertAt := -1
	for i, p := range m.fileList {
		if p == dstPath {
			insertAt = i
			break
		}
	}
	if insertAt < 0 {
		return
	}
	if after {
		insertAt++
	}
	out := make([]string, 0, len(m.fileList)+1)
	out = append(out, m.fileList[:insertAt]...)
	out = append(out, item)
	out = append(out, m.fileList[insertAt:]...)
	m.fileList = out
	m.persistState()
}

// openPath opens the file at p and reports the outcome in the header status.
func (m *Model) openPath(p string) {
	p = strings.TrimSpace(p)
	if err := m.openFile(p); err != nil {
		m.errMsg = err.Error()
		m.status = ""
		return
	}
	m.errMsg = ""
	m.status = fmt.Sprintf("已打开 · %d 张表", len(m.proj.Entities))
}

func (m *Model) openFile(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取文件失败: %v", err)
	}
	var p Project
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("不是有效的 .pdma.json 文件: %v", err)
	}
	if p.Entities == nil {
		p.Entities = []*Entity{}
	}
	if p.Dicts == nil {
		p.Dicts = []*Dict{}
	}
	if p.Domains == nil {
		p.Domains = []*Domain{}
	}
	if len(p.Views) == 0 {
		p.Views = json.RawMessage(`[]`)
	}
	if p.Diagrams == nil {
		p.Diagrams = []*diagramInfo{}
	}
	m.stashSession()
	m.proj = &p
	m.path = path
	m.dirty = false
	m.undoStack = nil
	m.deleteArmed = ""
	m.resetTabs()
	m.rebuildMeta()
	m.restoreFileSession(path)
	m.resetUndoBase()
	m.rememberFile(path)
	m.persistState()
	return nil
}

// undoEntry is a structural change snapshot: the project plus the open tabs.
type undoEntry struct {
	label     string
	projJSON  []byte
	tabs      []tabRef
	activeTab int
}

// pushUndo names the change that follows; recordUndoChange, run from
// markDirty once the change is in the project, snapshots the state from
// before it.
func (m *Model) pushUndo(label string) { m.undoLabel = label }

// recordUndoChange records an undo step for the change markDirty just saw.
// Consecutive keystrokes in one field merge into a single step; adding or
// removing a row, toggling a switch or a named structural change starts a new
// one, so undoing typed text never drops the row it was typed into.
func (m *Model) recordUndoChange() {
	if m.proj == nil {
		return
	}
	cur, err := json.Marshal(m.proj)
	if err != nil {
		return
	}
	label := m.undoLabel
	m.undoLabel = ""
	if m.undoBaseProj == nil {
		m.undoBaseProj = cur
		m.undoBaseTabs = append([]tabRef(nil), m.tabs...)
		m.undoBaseTab = m.activeTab
		m.undoEditPaths = nil
		return
	}
	if bytes.Equal(cur, m.undoBaseProj) {
		return
	}
	merged := false
	if paths, ok := store.JSONStringDiff(m.undoBaseProj, cur); ok && len(paths) > 0 && label == "" {
		merged = slices.Equal(paths, m.undoEditPaths)
		m.undoEditPaths = paths
	} else {
		m.undoEditPaths = nil
	}
	if !merged {
		if label == "" {
			label = "编辑"
		}
		m.undoStack = append(m.undoStack, undoEntry{
			label:     label,
			projJSON:  m.undoBaseProj,
			tabs:      m.undoBaseTabs,
			activeTab: m.undoBaseTab,
		})
		if len(m.undoStack) > 50 {
			m.undoStack = m.undoStack[len(m.undoStack)-50:]
		}
	}
	m.undoBaseProj = cur
	m.undoBaseTabs = append([]tabRef(nil), m.tabs...)
	m.undoBaseTab = m.activeTab
}

// resetUndoBase takes the current project as the state undo returns to.
// touchUndoTabs keeps the undo base's tabs in step with the window's tabs, so
// an undo returns to the tabs that were open when the change started. A
// structural change that closes tabs keeps the old ones: pushUndo named it
// first.
func (m *Model) touchUndoTabs() {
	if m.undoLabel != "" {
		return
	}
	m.undoBaseTabs = append([]tabRef(nil), m.tabs...)
	m.undoBaseTab = m.activeTab
}

func (m *Model) resetUndoBase() {
	m.undoBaseProj, m.undoBaseTabs, m.undoBaseTab = nil, nil, 0
	m.undoEditPaths, m.undoLabel = nil, ""
	if m.proj == nil {
		return
	}
	if raw, err := json.Marshal(m.proj); err == nil {
		m.undoBaseProj = raw
	}
	m.undoBaseTabs = append([]tabRef(nil), m.tabs...)
	m.undoBaseTab = m.activeTab
}

func (m *Model) canUndo() bool { return len(m.undoStack) > 0 }

func (m *Model) undo() {
	if len(m.undoStack) == 0 || m.proj == nil {
		return
	}
	last := m.undoStack[len(m.undoStack)-1]
	m.undoStack = m.undoStack[:len(m.undoStack)-1]
	var p Project
	if err := json.Unmarshal(last.projJSON, &p); err != nil {
		return
	}
	m.proj = &p
	m.tabs = append([]tabRef(nil), last.tabs...)
	m.activeTab = last.activeTab
	m.rebuildMeta()
	m.rebuildSelects()
	m.resetUndoBase()
	m.dirty = true
	m.errMsg = ""
	m.status = "已撤回：" + last.label
	m.persistState()
}

func (m *Model) pickFile() {
	paths, err := app.OpenFiles(app.OpenFileOptions{
		Title:   "打开 PDManer 文件",
		Filters: []app.FileFilter{{Name: "PDManer 模型 (*.pdma.json)", Pattern: "*.json"}},
	})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			m.errMsg = err.Error()
		}
		return
	}
	if len(paths) == 0 {
		return
	}
	m.openPath(paths[0])
}

func (m *Model) newProject() {
	var p Project
	if err := json.Unmarshal(emptyProjectJSON, &p); err != nil {
		m.errMsg = "加载内置模板失败: " + err.Error()
		return
	}
	p.Name = "新建模型"
	p.Describe = ""
	now := nowStamp()
	p.CreatedTime = now
	p.UpdatedTime = now
	m.stashSession()
	m.proj = &p
	m.path = ""
	m.dirty = true
	m.undoStack = nil
	m.deleteArmed = ""
	m.errMsg = ""
	m.status = "已新建空白模型，保存时填写路径或使用「另存为…」"
	m.resetTabs()
	m.rebuildMeta()
	m.resetUndoBase()
	m.persistState()
}

func (m *Model) save() {
	if m.proj == nil {
		return
	}
	if strings.TrimSpace(m.path) == "" {
		m.saveAs()
		return
	}
	m.saveTo(m.path)
}

func (m *Model) saveAs() {
	if m.proj == nil {
		return
	}
	name := strings.TrimSpace(m.proj.Name)
	if name == "" {
		name = "model"
	}
	path, err := app.SaveFile(app.SaveFileOptions{
		Title:            "保存 PDManer 文件",
		SuggestedName:    name + ".pdma.json",
		DefaultExtension: "json",
		Filters:          []app.FileFilter{{Name: "PDManer 模型 (*.pdma.json)", Pattern: "*.json"}},
	})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			m.errMsg = err.Error()
		}
		return
	}
	if strings.TrimSpace(path) == "" {
		return
	}
	m.saveTo(path)
}

func (m *Model) saveTo(path string) {
	if m.proj == nil {
		return
	}
	if err := m.saveFile(path); err != nil {
		m.errMsg = err.Error()
		return
	}
	m.errMsg = ""
	m.status = "已保存 " + filepath.Base(path)
}

func (m *Model) saveFile(path string) error {
	data, err := encodeWithUpdatedTime(m.proj)
	if err != nil {
		return fmt.Errorf("生成 JSON 失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建目录失败: %v", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写入文件失败: %v", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("保存文件失败: %v", err)
	}
	m.path = path
	m.dirty = false
	m.rememberFile(path)
	return nil
}

func encodeWithUpdatedTime(p *Project) ([]byte, error) {
	now := nowStamp()
	if p.UpdatedTime == p.CreatedTime || p.UpdatedTime == "" {
		p.CreatedTime = now
	}
	p.UpdatedTime = now
	return encodeProject(p)
}

func nowStamp() string {
	now := time.Now()
	return fmt.Sprintf("%d-%d-%d %02d:%02d:%02d",
		now.Year(), int(now.Month()), now.Day(), now.Hour(), now.Minute(), now.Second())
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		now := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(now >> (uint(i%8) * 8))
		}
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return strings.ToUpper(fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]))
}

// rebuildMeta reparses the read-only profile, mapping, views and diagrams of
// the open project.
func (m *Model) rebuildMeta() {
	m.typeOptions = nil
	m.typeIDs = nil
	m.dbID, m.dbName = "", ""
	m.initFields = nil
	m.views = nil
	m.logic = nil
	m.diagrams = nil
	m.diagScenes = nil
	m.diagView = diagramView{}
	m.defaultTypeID, m.defaultSQL = "", ""
	if m.proj == nil {
		return
	}
	var prof struct {
		Default struct {
			DB               string            `json:"db"`
			EntityInitFields []json.RawMessage `json:"entityInitFields"`
		} `json:"default"`
		DataTypeSupports []struct {
			DefKey string `json:"defKey"`
			ID     string `json:"id"`
		} `json:"dataTypeSupports"`
	}
	if len(m.proj.Profile) > 0 {
		_ = json.Unmarshal(m.proj.Profile, &prof)
	}
	m.dbID = prof.Default.DB
	m.initFields = append([]json.RawMessage(nil), prof.Default.EntityInitFields...)
	for _, t := range prof.DataTypeSupports {
		if t.ID == m.dbID {
			m.dbName = t.DefKey
			break
		}
	}
	var dm struct {
		Mappings []map[string]json.RawMessage `json:"mappings"`
	}
	if len(m.proj.DataTypeMapping) > 0 {
		_ = json.Unmarshal(m.proj.DataTypeMapping, &dm)
	}
	for _, raw := range dm.Mappings {
		opt := typeOption{}
		_ = json.Unmarshal(raw["id"], &opt.ID)
		defKey, defName := "", ""
		_ = json.Unmarshal(raw["defKey"], &defKey)
		_ = json.Unmarshal(raw["defName"], &defName)
		for k, v := range raw {
			if k == "id" || k == "defKey" || k == "defName" {
				continue
			}
			if k == m.dbID {
				_ = json.Unmarshal(v, &opt.SQLType)
				break
			}
		}
		label := defName
		if label == "" {
			label = defKey
		}
		if opt.SQLType != "" {
			label += " · " + opt.SQLType
		}
		opt.Label = label
		if opt.ID != "" {
			m.typeOptions = append(m.typeOptions, opt)
			m.typeIDs = append(m.typeIDs, opt.ID)
			if defKey == "string" && m.defaultTypeID == "" {
				m.defaultTypeID = opt.ID
				m.defaultSQL = opt.SQLType
			}
		}
	}
	if m.defaultTypeID == "" && len(m.typeOptions) > 0 {
		m.defaultTypeID = m.typeOptions[0].ID
		m.defaultSQL = m.typeOptions[0].SQLType
	}
	if len(m.proj.Views) > 0 {
		_ = json.Unmarshal(m.proj.Views, &m.views)
	}
	m.logic = nil
	if len(m.proj.LogicEntities) > 0 {
		_ = json.Unmarshal(m.proj.LogicEntities, &m.logic)
	}
	m.groups = nil
	if len(m.proj.ViewGroups) > 0 {
		_ = json.Unmarshal(m.proj.ViewGroups, &m.groups)
	}
	m.diagrams = m.proj.Diagrams
	m.rebuildSelects()
}

func (m *Model) rebuildSelects() {
	m.dictIDs = m.dictIDs[:0]
	m.dictIDs = append(m.dictIDs, "")
	m.domainIDs = m.domainIDs[:0]
	m.domainIDs = append(m.domainIDs, "")
	if m.proj == nil {
		return
	}
	for _, d := range m.proj.Dicts {
		m.dictIDs = append(m.dictIDs, d.ID)
	}
	for _, d := range m.proj.Domains {
		m.domainIDs = append(m.domainIDs, d.ID)
	}
}

func (m *Model) sqlTypeFor(baseType string) string {
	for _, o := range m.typeOptions {
		if o.ID == baseType {
			return o.SQLType
		}
	}
	return ""
}

func (m *Model) domainLabel(id string) string {
	if id == "" {
		return "无"
	}
	for _, d := range m.proj.Domains {
		if d.ID == id {
			if d.DefName != "" {
				return d.DefName + " (" + d.DefKey + ")"
			}
			return d.DefKey
		}
	}
	return "未知域"
}

func (m *Model) typeLabel(id string) string {
	for _, o := range m.typeOptions {
		if o.ID == id {
			return o.Label
		}
	}
	if id == "" {
		return "未指定"
	}
	return "未知类型"
}

// typeShortLabel is the compact type name for the one-line field table.
func (m *Model) typeShortLabel(id string) string {
	for _, o := range m.typeOptions {
		if o.ID == id {
			if o.SQLType != "" {
				return o.SQLType
			}
			return o.Label
		}
	}
	if id == "" {
		return "未指定"
	}
	return "未知"
}

func (m *Model) domainShortLabel(id string) string {
	if id == "" {
		return "无"
	}
	for _, d := range m.proj.Domains {
		if d.ID == id {
			if d.DefName != "" {
				return d.DefName
			}
			return d.DefKey
		}
	}
	return "未知"
}

func (m *Model) dictShortLabel(id string) string {
	if id == "" {
		return "无"
	}
	for _, d := range m.proj.Dicts {
		if d.ID == id {
			if d.DefName != "" {
				return d.DefName
			}
			return d.DefKey
		}
	}
	return "未知"
}

// entityMatches reports whether an entity matches the fuzzy table-name and
// field-name filters typed in the middle pane.
func (m *Model) entityMatches(e *Entity) bool {
	if q := strings.ToLower(strings.TrimSpace(m.tableQuery)); q != "" {
		if !strings.Contains(strings.ToLower(e.DefKey), q) &&
			!strings.Contains(strings.ToLower(e.DefName), q) &&
			!strings.Contains(strings.ToLower(entityTitle(e)), q) {
			return false
		}
	}
	if q := strings.ToLower(strings.TrimSpace(m.fieldQuery)); q != "" {
		found := false
		for _, f := range e.Fields {
			if strings.Contains(strings.ToLower(f.DefKey), q) || strings.Contains(strings.ToLower(f.DefName), q) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// fieldNameMatches reports whether a field code or name matches the field
// search box in the right-hand detail pane.
func (m *Model) fieldNameMatches(key, name string) bool {
	q := strings.ToLower(strings.TrimSpace(m.detailFieldQuery))
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(key), q) || strings.Contains(strings.ToLower(name), q)
}

// detailFieldTerm is the term the right-hand detail pane highlights: its own
// field-name filter when set, otherwise the middle pane's field search.
func (m *Model) detailFieldTerm() string {
	if q := strings.ToLower(strings.TrimSpace(m.detailFieldQuery)); q != "" {
		return q
	}
	return strings.ToLower(strings.TrimSpace(m.fieldQuery))
}

// fieldHighlighted reports whether a field in the right-hand detail pane is
// hit by the current field search and should stand out there.
func (m *Model) fieldHighlighted(key, name string) bool {
	q := m.detailFieldTerm()
	if q == "" {
		return false
	}
	return strings.Contains(strings.ToLower(key), q) || strings.Contains(strings.ToLower(name), q)
}

func (m *Model) filteredEntities() []*Entity {
	out := make([]*Entity, 0, len(m.proj.Entities))
	for _, e := range m.proj.Entities {
		if m.entityMatches(e) {
			out = append(out, e)
		}
	}
	return out
}

// entityTitle formats an entity as table_name[显示名称], the PDManer
// nameTemplate default.
func entityTitle(e *Entity) string {
	if e == nil {
		return ""
	}
	key := strings.TrimSpace(e.DefKey)
	name := strings.TrimSpace(e.DefName)
	switch {
	case key == "":
		return name
	case name == "":
		return key
	default:
		return key + "[" + name + "]"
	}
}

func (m *Model) dictLabel(id string) string {
	if id == "" {
		return "无"
	}
	for _, d := range m.proj.Dicts {
		if d.ID == id {
			if d.DefName != "" {
				return d.DefName + " (" + d.DefKey + ")"
			}
			return d.DefKey
		}
	}
	return "未知字典"
}

func (m *Model) entityByID(id string) *Entity {
	if m.proj == nil {
		return nil
	}
	for _, e := range m.proj.Entities {
		if e.ID == id {
			return e
		}
	}
	return nil
}

func (m *Model) dictByID(id string) *Dict {
	if m.proj == nil {
		return nil
	}
	for _, d := range m.proj.Dicts {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func uniqueKey(base string, exists func(string) bool) string {
	if !exists(base) {
		return base
	}
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s_%d", base, i)
		if !exists(candidate) {
			return candidate
		}
	}
}

func (m *Model) addEntity() {
	if m.proj == nil {
		return
	}
	m.pushUndo("新增表")
	key := uniqueKey("NEW_TABLE", func(k string) bool {
		for _, e := range m.proj.Entities {
			if e.DefKey == k {
				return true
			}
		}
		return false
	})
	fields := make([]*Field, 0, len(m.initFields))
	for _, raw := range m.initFields {
		f, err := fieldFromRaw(raw)
		if err != nil {
			continue
		}
		f.ID = newUUID()
		fields = append(fields, f)
	}
	e := &Entity{
		DefKey:       key,
		DefName:      "新表",
		Comment:      "",
		Properties:   json.RawMessage(entityPropsJSON),
		Headers:      json.RawMessage(entityHeadersJSON),
		Fields:       fields,
		Correlations: json.RawMessage(`[]`),
		Indexes:      json.RawMessage(`[]`),
		ID:           newUUID(),
		Type:         "P",
		SysProps:     json.RawMessage(entitySysPropsJSON),
	}
	m.proj.Entities = append(m.proj.Entities, e)
	m.collapsed["entities"] = false
	m.openTab(selEntity, e.ID)
	m.markDirty()
}

func (m *Model) cloneEntity(id string) {
	if m.proj == nil {
		return
	}
	src := m.entityByID(id)
	if src == nil {
		return
	}
	m.pushUndo("复制表「" + titleOf(src.DefName, src.DefKey) + "」")
	raw, err := json.Marshal(src)
	if err != nil {
		return
	}
	var cp Entity
	if err := json.Unmarshal(raw, &cp); err != nil {
		return
	}
	cp.ID = newUUID()
	cp.DefKey = uniqueKey(src.DefKey+"_COPY", func(k string) bool {
		for _, e := range m.proj.Entities {
			if e.DefKey == k {
				return true
			}
		}
		return false
	})
	cp.DefName = src.DefName + " 副本"
	for _, f := range cp.Fields {
		f.ID = newUUID()
	}
	m.proj.Entities = append(m.proj.Entities, &cp)
	m.openTab(selEntity, cp.ID)
	m.markDirty()
}

func (m *Model) removeEntity(id string) {
	if m.proj == nil {
		return
	}
	label := "删除表"
	if e := m.entityByID(id); e != nil {
		label = "删除表「" + titleOf(e.DefName, e.DefKey) + "」"
	}
	m.pushUndo(label)
	for i, e := range m.proj.Entities {
		if e.ID == id {
			m.proj.Entities = append(m.proj.Entities[:i], m.proj.Entities[i+1:]...)
			break
		}
	}
	m.closeTabsFor(selEntity, id)
	m.markDirty()
}

func (m *Model) addField(entityID string) {
	e := m.entityByID(entityID)
	if e == nil {
		return
	}
	m.pushUndo("新增字段")
	key := uniqueKey("NEW_FIELD", func(k string) bool {
		for _, f := range e.Fields {
			if f.DefKey == k {
				return true
			}
		}
		return false
	})
	f := &Field{
		DefKey:   key,
		DefName:  "新字段",
		Type:     m.defaultSQL,
		Len:      "",
		Scale:    "",
		ID:       newUUID(),
		BaseType: m.defaultTypeID,
	}
	e.Fields = append(e.Fields, f)
	m.markDirty()
}

func (m *Model) removeField(entityID, fieldID string) {
	e := m.entityByID(entityID)
	if e == nil {
		return
	}
	label := "删除字段"
	for _, f := range e.Fields {
		if f.ID == fieldID {
			label = "删除字段「" + titleOf(f.DefName, f.DefKey) + "」"
			break
		}
	}
	m.pushUndo(label)
	for i, f := range e.Fields {
		if f.ID == fieldID {
			e.Fields = append(e.Fields[:i], e.Fields[i+1:]...)
			break
		}
	}
	m.markDirty()
}

func (m *Model) addDict() {
	if m.proj == nil {
		return
	}
	m.pushUndo("新增字典")
	key := uniqueKey("NEW_DICT", func(k string) bool {
		for _, d := range m.proj.Dicts {
			if d.DefKey == k {
				return true
			}
		}
		return false
	})
	d := &Dict{
		DefKey:  key,
		DefName: "新建字典",
		Sort:    "",
		Intro:   "",
		Items:   []*DictItem{},
		ID:      newUUID(),
	}
	m.proj.Dicts = append(m.proj.Dicts, d)
	m.collapsed["dicts"] = false
	m.rebuildSelects()
	m.openTab(selDict, d.ID)
	m.markDirty()
}

func (m *Model) removeDict(id string) {
	if m.proj == nil {
		return
	}
	label := "删除字典"
	if d := m.dictByID(id); d != nil {
		label = "删除字典「" + titleOf(d.DefName, d.DefKey) + "」"
	}
	m.pushUndo(label)
	for i, d := range m.proj.Dicts {
		if d.ID == id {
			m.proj.Dicts = append(m.proj.Dicts[:i], m.proj.Dicts[i+1:]...)
			break
		}
	}
	m.closeTabsFor(selDict, id)
	m.rebuildSelects()
	m.markDirty()
}

func (m *Model) addDictItem(dictID string) {
	d := m.dictByID(dictID)
	if d == nil {
		return
	}
	m.pushUndo("新增选项")
	exists := func(k string) bool {
		for _, it := range d.Items {
			if it.DefKey == k {
				return true
			}
		}
		return false
	}
	key := "0"
	allNum := true
	maxN := -1
	for _, it := range d.Items {
		var n int
		if _, err := fmt.Sscanf(it.DefKey, "%d", &n); err != nil || fmt.Sprintf("%d", n) != it.DefKey {
			allNum = false
			break
		}
		if n > maxN {
			maxN = n
		}
	}
	if len(d.Items) > 0 && allNum {
		key = fmt.Sprintf("%d", maxN+1)
	} else if exists("0") {
		key = uniqueKey("item", exists)
	}
	it := &DictItem{
		DefKey:  key,
		DefName: "选项",
		Enabled: true,
		ID:      newUUID(),
	}
	d.Items = append(d.Items, it)
	m.markDirty()
}

func (m *Model) removeDictItem(dictID, itemID string) {
	d := m.dictByID(dictID)
	if d == nil {
		return
	}
	label := "删除选项"
	for _, it := range d.Items {
		if it.ID == itemID {
			label = "删除选项「" + titleOf(it.DefName, it.DefKey) + "」"
			break
		}
	}
	m.pushUndo(label)
	for i, it := range d.Items {
		if it.ID == itemID {
			d.Items = append(d.Items[:i], d.Items[i+1:]...)
			break
		}
	}
	m.markDirty()
}

func (m *Model) addDomain() {
	if m.proj == nil {
		return
	}
	m.pushUndo("新增域")
	key := uniqueKey("NewDomain", func(k string) bool {
		for _, d := range m.proj.Domains {
			if d.DefKey == k {
				return true
			}
		}
		return false
	})
	d := &Domain{
		DefKey:   key,
		DefName:  "新建域",
		ApplyFor: m.defaultTypeID,
		ID:       newUUID(),
	}
	m.proj.Domains = append(m.proj.Domains, d)
	m.rebuildSelects()
	m.markDirty()
}

func (m *Model) removeDomain(id string) {
	if m.proj == nil {
		return
	}
	label := "删除域"
	for _, d := range m.proj.Domains {
		if d.ID == id {
			label = "删除域「" + titleOf(d.DefName, d.DefKey) + "」"
			break
		}
	}
	m.pushUndo(label)
	for i, d := range m.proj.Domains {
		if d.ID == id {
			m.proj.Domains = append(m.proj.Domains[:i], m.proj.Domains[i+1:]...)
			break
		}
	}
	m.rebuildSelects()
	m.markDirty()
}

func (m *Model) markDirty() {
	m.dirty = true
	m.diagScenes = nil
	m.recordUndoChange()
}

func shortcutKey(key string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}
