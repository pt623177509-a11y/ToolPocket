package vivaapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
	uiimage "github.com/vivaui/viva/ui/image"
	"github.com/vivaui/viva/ui/textview"
	"github.com/vivaui/viva/window"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/importer"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
	"toolpocket/internal/tray"
)

type contextCancel = context.CancelFunc

// requestRun is the response state of one request tab.
type requestRun struct {
	sending   bool
	canceling bool
	startedAt time.Time
	resp      *httpclient.Response

	// caseID and caseName record that this response came from calling a saved
	// interface case directly; they are empty for a normal request send.
	caseID   string
	caseName string

	version        int
	pretty         string
	prettyLanguage string
	bitmap         *gfx.Bitmap
	image          *uiimage.State

	// detailDecoded is the response's base64 detailMessage decoded, empty when
	// it has none or is not base64.
	detailDecoded string

	// Results of pre/post operations for this run.
	assertions    []assertionResult
	extracts      []extractResult
	logs          []string
	scriptErrors  []string
	visualization string

	// Streaming state: SSE event stream.
	isSSE     bool
	streaming bool
	sseDone   bool
	sseEvents []sseEventRecord

	// WebSocket session state.
	isWS         bool
	wsConnecting bool
	wsConnected  bool
	wsConn       *httpclient.WSConn
	wsMessages   []wsMessageRecord
	wsErr        string
}

// sseEventRecord is one received Server-Sent Event.
type sseEventRecord struct {
	Event string
	Data  string
	ID    string
	Retry string
	At    time.Time
}

// wsMessageRecord is one WebSocket frame in the session log.
type wsMessageRecord struct {
	Outgoing bool
	Opcode   int
	Data     string
	At       time.Time
}

// postContext carries the post-operations snapshot and temporary variables
// from the moment the request was sent to the response handling.
type postContext struct {
	postOps  []store.PostOperation
	temp     map[string]string
	vault    map[string]string
	logs     []string
	caseID   string
	caseName string
}

func runHasResults(run *requestRun) bool {
	if run == nil {
		return false
	}
	return len(run.assertions) > 0 || len(run.extracts) > 0 || len(run.logs) > 0 || len(run.scriptErrors) > 0 || run.visualization != ""
}

type highlightFunc = func(language, line string, dst []components.CodeEditorRun) []components.CodeEditorRun

// model is everything the window shows and the state behind it.
type model struct {
	ws      *store.Workspace
	path    string
	secrets store.SecretStore
	saver   *saver
	client  *httpclient.Client

	// quickDraftID is the blank request the 快捷调用 entry opens and the user
	// has not edited yet: it stays out of the saved workspace, the interface
	// list and undo until its content changes, and is dropped when the user
	// leaves it untouched.
	quickDraftID   string
	quickDraftBase string

	delivery    app.Delivery
	invalidator app.Invalidator
	tray        *tray.Shell
	extraMu     sync.Mutex
	extraInv    []*app.Invalidator

	theme  gfx.Theme
	isDark bool
	skinID string
	hlJSON highlightFunc
	hlXML  highlightFunc
	hlHTML highlightFunc

	sideSplit      ui.SplitterState
	respSplit      ui.SplitterState
	respWidthSplit ui.SplitterState
	sideManual     bool
	sidePosSeen    float32
	respPosSeen    float32
	respSpanSeen   float32
	respWidthSeen  float32
	respWidthSpan  float32

	// Request settings tab drafts, tied to the active request tab and the
	// stored values they were filled from.
	settingsReqKey   string
	settingsTimeout  string
	settingsProxy    string
	settingsNoProxy  string
	settingsSeenMs   int
	settingsSeenProx string
	settingsSeenNo   string
	urlPrefixMenu    bool
	previewOpen      bool

	cookieManagerOpen bool
	certManagerOpen   bool

	protocolMenu bool
	methodMenu   bool
	wsTab        string
	wsDraft      string
	wsDraftKey   string

	gqlOpen    bool
	gqlLoading bool
	gqlErr     string
	gqlSchema  *gqlSchema
	gqlSearch  string
	gqlKey     string

	// Unified import review dialog.
	importReviewOpen   bool
	importText         string
	importName         string
	importURL          string
	importLoading      bool
	importData         []byte
	importOpts         importer.Options
	importResult       importer.Result
	importErr          string
	importAck          bool
	importTargetMode   string
	importTargetModule string
	importModuleName   string

	// Quick open palette and closed tab stack.
	quickOpen  bool
	quickQuery string
	closedTabs []closedTab

	// Find bar focus binding for contextual ⌘F.
	findFocus    int64
	findFocusReq int64

	// Send button dropdown state and pending "发送并下载" downloads by tab key.
	sendMenu        bool
	pendingDownload map[string]bool

	sideTab         string
	reqTab          string
	reqTabKey       string
	respTab         string
	respBodyMode    string
	respFindOpen    bool
	respFindQuery   string
	respFindIndex   int
	respFindKey     string
	respMatches     []respMatch
	respFoldState   map[string]map[int]bool
	respFoldKey     string
	respFoldFolds   []jsonFold
	respFoldTrails  map[int]foldTrail
	respFoldHeaders map[int]int
	respMatchByLine map[int][]int
	respFindScroll  string
	respFilterOpen  bool
	respFilterQuery string
	respFilterBody  string
	respFilterOut   string
	respFilterCount int
	respFilterErr   string
	respBaselines   map[string]*responseBaseline
	respCompareOpen bool
	respCompareKey  string
	respCompareDiff responseDiff
	envTab          string
	ifaceSearch     string
	moduleSearch    string
	historySearch   string
	ifaceFocus      int64
	ifaceFocusReq   int64
	historyFocus    int64
	historyFocusReq int64
	focusSeq        int64
	envSelect       string
	envMenuOpen     bool

	collapsed       map[string]bool
	caseExpanded    map[string]bool
	caseCollapsed   map[string]string // item ID -> search query during which the user hid auto-shown cases
	sideAutoKey     string
	selectedFolder  string
	editingFolderID string

	// URL bar state: when the URL starts with a base URL variable
	// ({{baseUrl}}/path) the editable field holds only the path and the
	// resolved base URL is shown as a tag.
	urlEditKey   string
	urlEditURL   string
	urlEdit      string
	urlPrefix    string
	urlInherited bool

	kvMenus map[string]*bool

	// Locating the active interface in the sidebar: phase 1 measures the row
	// after switching module, phase 2 scrolls it into view.
	locateItemID   string
	locatePhase    int
	locateQueued   bool
	locateSearchAt float32
	treeViewport   gfx.Rect
	locateRow      gfx.Rect

	// Drag and drop of interface rows in the tree.
	moduleDrag    ui.DragState
	moduleTargets map[gfx.ID]string
	drag          ui.DragState
	dragSources   map[gfx.ID]string
	dragTargets   map[gfx.ID]dragTargetInfo
	dragRects     map[gfx.ID]gfx.Rect
	dragAccept    func(gfx.ID, gfx.ID) bool
	dragDrop      func(gfx.ID, gfx.ID)
	dragLastPoint gfx.Point

	runs    map[string]*requestRun
	cancels map[string]context.CancelFunc
	// manualCookies keeps one in-memory cookie jar per module/environment for
	// requests that turned on 使用临时 Cookie 会话.
	manualCookies map[string]*httpclient.Client

	// Local credential storage (per-machine, outside the workspace): persisted
	// cookies and per-host mTLS client certificates.
	localDir      string
	cookies       []persistedCookie
	tlsCerts      []tlsCertEntry
	certHostDraft string
	certCertDraft string
	certKeyDraft  string
	certErr       string

	systemDark        bool
	systemSynced      bool
	nativeSyncPending bool

	// Request body editor state, tied to one request and body type.
	bodyEditor *codeeditor.Editor
	bodyDoc    *text.Editor
	bodyKey    string
	bodyType   string
	bodyReqID  string
	bodySynced string
	bodyInput  window.TextInput

	// Response viewer state: a read-only selectable text view tied to one tab
	// and response version.
	respView  textview.View
	respLines textview.Strings
	respKey   string

	// Decoded detailMessage viewer: selectable text tied to one tab response.
	detailView    textview.View
	detailLines   textview.Strings
	detailViewKey string

	// Dialogs.
	inputOpen   bool
	inputKind   string
	inputTitle  string
	inputValue  string
	inputTarget string
	inputParent string
	inputModule string

	confirmOpen    bool
	confirmTitle   string
	confirmMessage string
	confirmLabel   string
	confirmAction  func()

	curlOpen bool
	curlText string

	envOpen   bool
	envEditID string
	envSearch string

	authEditorOpen     bool
	authEditorKind     string // "module" | "folder"
	authEditorTitle    string
	authEditorModuleID string
	authEditorFolderID string
	authDraft          store.Auth
	authVarMenus       map[string]*bool

	urlPrefixOpen     bool
	urlPrefixModuleID string
	urlPrefixDraft    string

	settingsOpen     bool
	settingsTab      string
	timeoutText      string
	historyLimitText string
	undoStepsText    string

	importMenuOpen  bool
	moduleMenuOpen  bool
	projectMenuOpen bool

	// JSON body structure editor state.
	jsonView      string
	jsonRoot      *jsonTree
	jsonKey       string
	jsonSyncedRaw string
	jsonErr       string
	jsonSeq       int

	pendingToast [3]string
	toaster      ui.Toaster

	wsFileHash         [32]byte
	wsModTime          time.Time
	lastWorkspaceCheck time.Time

	// Undo history: the workspace at the last change and the steps before it.
	// undoEditPaths are the string values last edited, so the next keystroke in
	// the same field merges into that step instead of making a new one.
	undoStack       []undoStep
	undoBase        []byte
	undoBaseContent []byte
	undoBaseHash    [32]byte
	undoEditPaths   []string

	// deleteArmed is the row whose delete button was pressed once; pressing it
	// again removes the row.
	deleteArmed   string
	deleteArmedAt time.Time

	// Detail decode panel: its splitter position, the response it was last
	// opened for, and the response whose panel the user closed.
	detailSplit  ui.SplitterState
	detailPosKey string
	detailClosed string
}

// ---------- persistence & theme ----------

// post applies a background update on the window thread; when the window is
// closing the update is dropped.
func (m *model) post(update func()) {
	if !m.delivery.Post(update) {
		return
	}
}

// syncUIState copies the selected view tabs into the workspace before saving.
func (m *model) syncUIState() {
	m.ws.UI = store.UIState{
		ReqTab:       m.reqTab,
		ReqTabs:      m.ws.UI.ReqTabs,
		RespTab:      m.respTab,
		RespMode:     m.respBodyMode,
		JSONView:     m.jsonView,
		SideTab:      m.sideTab,
		SidebarWidth: m.ws.UI.SidebarWidth,
		RespHeight:   m.ws.UI.RespHeight,
		ReqLayout:    m.ws.UI.ReqLayout,
		RespWidth:    m.ws.UI.RespWidth,
		WindowWidth:  m.ws.UI.WindowWidth,
		WindowHeight: m.ws.UI.WindowHeight,
	}
}

// rememberWindowSize persists the content size after a window resize.
func (m *model) rememberWindowSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	if m.ws.UI.WindowWidth == width && m.ws.UI.WindowHeight == height {
		return
	}
	m.ws.UI.WindowWidth = width
	m.ws.UI.WindowHeight = height
	m.persist()
}

func (m *model) persist() {
	m.syncUIState()
	if m.quickDraftID != "" {
		m.settleQuickDraft()
	}
	if m.quickDraftID != "" {
		// An untouched draft is saved without itself, so it never lands in the
		// workspace file or the undo history before the user saves it.
		detached := m.detachQuickDraft()
		raw := marshalWorkspace(m.ws)
		if raw != nil {
			m.recordUndo(raw)
			m.saver.schedule(raw)
		}
		m.attachQuickDraft(detached)
		return
	}
	if raw := marshalWorkspace(m.ws); raw != nil {
		m.recordUndo(raw)
		m.saver.schedule(raw)
	}
}

// settleQuickDraft decides the fate of the blank bench request the 快捷调用
// entry opened: once its content changed it is saved like any other request,
// and when the user leaves without changing it, it is dropped so it never
// grows the bench.
func (m *model) settleQuickDraft() {
	it := m.ws.FindRequest(m.quickDraftID)
	if it == nil {
		m.clearQuickDraft()
		return
	}
	if itemSnapshot(it) != m.quickDraftBase {
		m.clearQuickDraft()
		return
	}
	if !m.quickDraftActive() {
		m.dropQuickDraft()
	}
}

func (m *model) clearQuickDraft() {
	m.quickDraftID, m.quickDraftBase = "", ""
}

// isQuickDraft reports whether id names the untouched blank bench request.
func (m *model) isQuickDraft(id string) bool {
	return m.quickDraftID != "" && id == m.quickDraftID
}

func itemSnapshot(it *store.Item) string {
	raw, err := json.Marshal(it)
	if err != nil {
		return ""
	}
	return string(raw)
}

// quickDraftActive says the draft is still the open request of the active
// project's quick bench.
func (m *model) quickDraftActive() bool {
	if m.quickDraftID == "" || m.ws.ActiveTabID() != m.quickDraftID {
		return false
	}
	p := m.ws.ActiveProject()
	if p == nil || p.Quick == nil || p.Quick.ID != m.ws.ActiveModuleID {
		return false
	}
	return p.Quick.FindItem(m.quickDraftID) != nil
}

// dropQuickDraft removes an untouched draft from the bench and closes its tab.
func (m *model) dropQuickDraft() {
	if m.quickDraftID == "" {
		return
	}
	id := m.quickDraftID
	m.clearQuickDraft()
	for pi := range m.ws.Projects {
		q := m.ws.Projects[pi].Quick
		if q == nil {
			continue
		}
		kept := q.Items[:0]
		for i := range q.Items {
			if q.Items[i].ID != id {
				kept = append(kept, q.Items[i])
			}
		}
		q.Items = kept
	}
	m.ws.CloseTab(id)
	delete(m.runs, id)
	delete(m.pendingDownload, id)
	m.resetRequestView()
}

// detachedDraft remembers where an untouched draft was taken out of the
// workspace while saving, so it can be put back right after.
type detachedDraft struct {
	projIdx   int
	quickID   string
	itemIdx   int
	item      store.Item
	tabs      []detachedDraftTab
	activeTab string
}

type detachedDraftTab struct {
	idx int
	tab store.Tab
}

func (m *model) detachQuickDraft() detachedDraft {
	d := detachedDraft{projIdx: -1, itemIdx: -1}
	id := m.quickDraftID
	for pi := range m.ws.Projects {
		p := &m.ws.Projects[pi]
		found := false
		if p.Quick != nil {
			for i := range p.Quick.Items {
				if p.Quick.Items[i].ID == id {
					d.projIdx, d.quickID, d.itemIdx, d.item = pi, p.Quick.ID, i, p.Quick.Items[i]
					p.Quick.Items = append(p.Quick.Items[:i], p.Quick.Items[i+1:]...)
					found = true
					break
				}
			}
		}
		if !found {
			continue
		}
		d.activeTab = p.ActiveTab
		kept := p.Tabs[:0]
		for i := range p.Tabs {
			t := p.Tabs[i]
			if t.ItemID == id {
				d.tabs = append(d.tabs, detachedDraftTab{idx: i, tab: t})
				continue
			}
			kept = append(kept, t)
		}
		p.Tabs = kept
		if p.ActiveTab != "" && p.FindTab(p.ActiveTab) == nil {
			p.ActiveTab = ""
			if n := len(p.Tabs); n > 0 {
				p.ActiveTab = p.Tabs[n-1].ID
			}
		}
		break
	}
	return d
}

func (m *model) attachQuickDraft(d detachedDraft) {
	if d.projIdx < 0 || d.projIdx >= len(m.ws.Projects) {
		return
	}
	p := &m.ws.Projects[d.projIdx]
	if p.Quick == nil || p.Quick.ID != d.quickID {
		return
	}
	if d.itemIdx >= 0 {
		idx := d.itemIdx
		if idx > len(p.Quick.Items) {
			idx = len(p.Quick.Items)
		}
		p.Quick.Items = append(p.Quick.Items, store.Item{})
		copy(p.Quick.Items[idx+1:], p.Quick.Items[idx:])
		p.Quick.Items[idx] = d.item
	}
	for _, t := range d.tabs {
		idx := t.idx
		if idx > len(p.Tabs) {
			idx = len(p.Tabs)
		}
		p.Tabs = append(p.Tabs, store.Tab{})
		copy(p.Tabs[idx+1:], p.Tabs[idx:])
		p.Tabs[idx] = t.tab
	}
	if d.activeTab != "" {
		p.ActiveTab = d.activeTab
	}
}

func (m *model) flushSave() {
	m.persist()
	m.saver.flushNow()
}

// appTheme builds the classic skin for the given appearance.
func appTheme(dark bool) gfx.Theme { return skin.Theme(skin.Classic, dark) }

// skin returns the selected skin identifier, falling back to classic.
func (m *model) skin() string { return skin.Normalize(m.skinID) }

// setSkinID changes the skin, applies it and wakes every window.
func (m *model) setSkinID(id string) {
	id = skin.Normalize(id)
	if m.skinID == id {
		return
	}
	m.skinID = id
	m.applyTheme()
	m.syncNativeAppearance()
	m.notify()
}

// accentText is the brand accent for text and indicators on this theme.
func (m *model) accentText() gfx.Color { return skin.AccentText(m.isDark) }

// accentSoft is a translucent brand tint for selected rows and badges.
func (m *model) accentSoft(alpha float32) gfx.Color { return skin.AccentSoft(m.isDark, alpha) }

// applyTheme recomputes the theme from the settings and the last known
// system appearance. It never asks the platform directly: the window may not
// exist yet (tests and startup), so syncSystemAppearance does that on the
// window thread and page applies the native appearance before painting.
func (m *model) applyTheme() {
	dark := false
	switch m.ws.Settings.Theme {
	case store.ThemeDark:
		dark = true
	case store.ThemeLight:
		dark = false
	default:
		dark = m.systemDark
	}
	id := skin.Normalize(m.skinID)
	m.skinID = id
	theme := skin.Theme(id, dark)
	skin.Activate(id)
	m.theme = theme
	m.isDark = dark
	m.nativeSyncPending = true
	m.hlJSON = makeJSONHighlighter(theme)
	m.hlXML = makeMarkupHighlighter(theme)
	m.hlHTML = makeMarkupHighlighter(theme)
}

// syncSystemAppearance reads the system's light/dark look and switches the
// theme when following the system. It must run on the window thread (a page
// paint or the appearance callback), never before the window exists.
func (m *model) syncSystemAppearance() {
	dark := app.SystemAppearance() == app.AppearanceDark
	if dark != m.systemDark {
		m.systemDark = dark
		if m.ws.Settings.Theme == store.ThemeSystem {
			m.applyTheme()
		}
	}
}

// syncNativeAppearance tells the platform which appearance the application
// draws itself in, so native window parts match a manual choice.
func (m *model) syncNativeAppearance() {
	m.nativeSyncPending = false
	switch m.ws.Settings.Theme {
	case store.ThemeDark:
		app.SetNativeAppearance(app.AppearanceDark)
	case store.ThemeLight:
		app.SetNativeAppearance(app.AppearanceLight)
	default:
		if m.systemDark {
			app.SetNativeAppearance(app.AppearanceDark)
		} else if m.systemSynced {
			app.SetNativeAppearance(app.AppearanceLight)
		} else {
			app.SetNativeAppearance(app.AppearanceUnknown)
		}
	}
}

func (m *model) highlighterFor(language string) highlightFunc {
	switch language {
	case "json":
		return m.hlJSON
	case "xml":
		return m.hlXML
	case "html":
		return m.hlHTML
	default:
		return nil
	}
}

func (m *model) syncDialogFields() {
	m.timeoutText = strconv.Itoa(m.ws.Settings.TimeoutSeconds)
	m.historyLimitText = strconv.Itoa(m.ws.Settings.HistoryLimit)
	m.undoStepsText = strconv.Itoa(m.ws.Settings.UndoSteps)
	if m.ws.FindEnvironment(m.envEditID) == nil {
		m.envEditID = m.ws.ActiveEnvID
		if m.ws.FindEnvironment(m.envEditID) == nil && len(m.ws.Environments) > 0 {
			m.envEditID = m.ws.Environments[0].ID
		}
	}
}

// ---------- variables & requests ----------

func (m *model) resolver() *httpclient.Resolver {
	var envVars []store.Var
	if env := m.ws.ActiveEnvironment(); env != nil {
		envVars = env.Vars
	}
	return httpclient.NewResolver(envVars, m.ws.Globals)
}

func validReqTab(tab string) bool {
	return oneOf(tab, "参数", "请求头", "请求体", "认证", "脚本", "设置")
}

// normalizeReqTab maps tabs remembered by older versions onto the current
// request sections.
func normalizeReqTab(tab string) string {
	switch tab {
	case "前置操作", "后置操作":
		return "脚本"
	case "编辑":
		return ""
	}
	if validReqTab(tab) {
		return tab
	}
	return ""
}

// activeReqKey identifies the interface or case shown by the active tab for
// remembering its selected request sub-tab.
func (m *model) activeReqKey() string {
	tab := m.ws.CurrentTab()
	if tab == nil {
		if it := m.ws.ActiveRequest(); it != nil {
			return it.ID
		}
		return ""
	}
	if tab.CaseID != "" {
		return tab.ItemID + "|" + tab.CaseID
	}
	return tab.ItemID
}

// defaultReqTab selects the request sub-tab an interface opens with: GET and
// similar methods show parameters, POST/PUT/PATCH show the body, and any
// interface that carries a body (JSON, form, text…) opens on its body.
func (m *model) defaultReqTab() string {
	item := m.ws.ActiveRequest()
	if item == nil || item.Request == nil {
		return "参数"
	}
	req := item.Request
	if cs := m.activeCaseFor(item); cs != nil {
		req = &cs.Request
	}
	if req.Body.Type != "" && req.Body.Type != store.BodyNone {
		return "请求体"
	}
	switch strings.ToUpper(req.Method) {
	case "POST", "PUT", "PATCH":
		return "请求体"
	}
	return "参数"
}

// restoreReqTabForActiveTab picks the remembered sub-tab of the active
// interface (or its method/body default when it has none yet).
func (m *model) restoreReqTabForActiveTab() {
	key := m.activeReqKey()
	m.reqTabKey = key
	if key != "" {
		if saved := normalizeReqTab(m.ws.UI.ReqTabs[key]); saved != "" {
			m.reqTab = saved
			return
		}
	}
	m.reqTab = m.defaultReqTab()
}

// syncReqTabForActiveTab switches m.reqTab when another tab becomes active.
func (m *model) syncReqTabForActiveTab() {
	if m.activeReqKey() == m.reqTabKey {
		return
	}
	m.restoreReqTabForActiveTab()
}

// rememberReqTab stores the active interface's chosen request sub-tab.
func (m *model) rememberReqTab() {
	key := m.activeReqKey()
	if key == "" || !validReqTab(m.reqTab) {
		return
	}
	if m.ws.UI.ReqTabs == nil {
		m.ws.UI.ReqTabs = map[string]string{}
	}
	if m.ws.UI.ReqTabs[key] == m.reqTab {
		return
	}
	m.ws.UI.ReqTabs[key] = m.reqTab
}

func (m *model) resetRequestView() {
	m.bodyKey = ""
	m.jsonKey = ""
	m.jsonRoot = nil
	m.jsonErr = ""
	m.urlEditKey = ""
	m.urlPrefixMenu = false
	m.settingsReqKey = ""
}

// openRequest focuses the interface tab of a request, opening it when needed.
func (m *model) openRequest(id string) {
	m.editingFolderID = ""
	m.ws.OpenTab(id)
	m.resetRequestView()
	m.persist()
}

// openNewTab opens a fresh independent tab for an interface (caseID empty) or
// a saved case so both interfaces and cases can be opened multiple times.
func (m *model) openNewTab(itemID, caseID string) {
	m.editingFolderID = ""
	if m.ws.OpenNewTab(itemID, caseID) == nil {
		return
	}
	m.resetRequestView()
	m.persist()
}

// openCaseTab focuses the case tab of an interface or opens a new one.
func (m *model) openCaseTab(itemID, caseID string) {
	m.editingFolderID = ""
	if m.ws.OpenCaseTab(itemID, caseID) == nil {
		return
	}
	m.resetRequestView()
	m.persist()
}

func (m *model) activateTab(tabID string) {
	m.editingFolderID = ""
	if m.ws.ActiveTabKey() == tabID {
		return
	}
	if m.ws.ActivateTab(tabID) {
		m.resetRequestView()
		m.persist()
	}
}

// closeTab closes one tab instance; pinned tabs refuse to close.
func (m *model) closeTab(tabID string) bool {
	p := m.ws.ActiveProject()
	if p == nil {
		return false
	}
	t := p.FindTab(tabID)
	if t == nil {
		return false
	}
	if t.Pinned {
		m.toaster.Show("标签已固定", "请先取消固定再关闭", ui.ToastWarning)
		return false
	}
	m.cancelRequest(tabID)
	m.recordClosedTab(t.ItemID, t.CaseID)
	if !m.ws.CloseTabByID(tabID) {
		return false
	}
	delete(m.runs, tabID)
	delete(m.pendingDownload, tabID)
	m.resetRequestView()
	m.persist()
	return true
}

// pruneTabs runs a workspace tab-closing action and drops the closed tabs'
// response state.
func (m *model) pruneTabs(action func() int) int {
	p := m.ws.ActiveProject()
	if p == nil {
		return 0
	}
	before := make(map[string]store.Tab, len(p.Tabs))
	for i := range p.Tabs {
		before[p.Tabs[i].ID] = p.Tabs[i]
	}
	n := action()
	after := map[string]bool{}
	if np := m.ws.ActiveProject(); np != nil {
		for i := range np.Tabs {
			after[np.Tabs[i].ID] = true
		}
	}
	for id, tab := range before {
		if !after[id] {
			m.cancelRequest(id)
			delete(m.runs, id)
			delete(m.pendingDownload, id)
			m.recordClosedTab(tab.ItemID, tab.CaseID)
		}
	}
	m.resetRequestView()
	if n > 0 {
		m.persist()
	}
	return n
}

func (m *model) pinTab(tabID string, pinned bool) {
	if m.ws.SetTabPinned(tabID, pinned) {
		m.persist()
	}
}

func (m *model) closeOtherTabs(tabID string) {
	m.pruneTabs(func() int { return m.ws.CloseOtherTabs(tabID) })
}

func (m *model) closeTabsLeft(tabID string) {
	m.pruneTabs(func() int { return m.ws.CloseTabsLeft(tabID) })
}

func (m *model) closeTabsRight(tabID string) {
	m.pruneTabs(func() int { return m.ws.CloseTabsRight(tabID) })
}

func (m *model) closeUnpinnedTabs() {
	m.pruneTabs(func() int { return m.ws.CloseUnpinnedTabs() })
}

func (m *model) activeTabKey() string {
	return m.ws.ActiveTabKey()
}

func (m *model) currentFolder() string {
	mod := m.ws.ActiveModule()
	if mod == nil || m.selectedFolder == "" {
		return ""
	}
	item := mod.FindItem(m.selectedFolder)
	if item == nil || item.Kind != store.KindFolder {
		return ""
	}
	return m.selectedFolder
}

func (m *model) newProjectDialog() {
	m.openInput("project", "新建项目", "", "", "", "")
}

func (m *model) renameProjectDialog(id, name string) {
	m.openInput("rename", "重命名项目", name, id, "", "")
}

func (m *model) deleteProject(id, name string) {
	m.askConfirm("删除项目「"+name+"」？", "项目里的所有模块、文件夹和接口都会删除，已打开的标签也会关闭。", "删除", func() {
		if m.ws.RemoveProject(id) {
			m.selectedFolder = ""
			m.bodyKey = ""
			m.cleanupRuns()
			m.persist()
		} else {
			m.toaster.Show("无法删除", "至少要保留一个项目", ui.ToastWarning)
		}
	})
}

func (m *model) moveProject(id string, dir int) {
	if m.ws.MoveProject(id, dir) {
		m.persist()
	}
}

func (m *model) switchProject(id string) {
	if m.ws.ActiveProjectID == id {
		return
	}
	m.ws.ActiveProjectID = id
	m.ws.ActiveModuleID = ""
	m.ws.EnsureActiveModule()
	m.selectedFolder = ""
	m.editingFolderID = ""
	m.bodyKey = ""
	m.persist()
}

func (m *model) moveModule(id string, dir int) {
	if m.ws.MoveModule(id, dir) {
		m.persist()
	}
}

func (m *model) exportModuleByID(id string) {
	mod := m.ws.FindModule(id)
	if mod == nil {
		return
	}
	m.exportModulePostman(mod, mod.Name, nil)
}

// locateActiveRequest switches to the module of the active tab's interface,
// reveals its folder chain and scrolls its row into view in the sidebar.
func (m *model) locateActiveRequest() {
	item := m.ws.ActiveRequest()
	if item == nil {
		return
	}
	mod, target := m.ws.FindItem(item.ID)
	if mod == nil || target == nil {
		return
	}
	if m.sideTab != "接口" {
		m.sideTab = "接口"
	}
	if m.ws.ActiveModuleID != mod.ID {
		m.ws.ActiveModuleID = mod.ID
		m.selectedFolder = ""
	}
	if strings.TrimSpace(m.ifaceSearch) != "" {
		vis := m.computeVisible(mod, strings.TrimSpace(m.ifaceSearch))
		if vis != nil && !vis[target.ID] {
			m.ifaceSearch = ""
		}
	}
	for parentID := target.ParentID; parentID != ""; {
		delete(m.collapsed, parentID)
		_, parent := m.ws.FindItem(parentID)
		if parent == nil || parent.ParentID == parentID {
			break
		}
		parentID = parent.ParentID
	}
	if tab := m.ws.CurrentTab(); tab != nil && tab.CaseID != "" && target.FindCase(tab.CaseID) != nil {
		m.caseExpanded[target.ID] = true
	}
	m.locateItemID = target.ID
	m.locatePhase = 1
	m.locateQueued = false
	m.locateSearchAt = 0
	m.treeViewport = gfx.Rect{}
	m.locateRow = gfx.Rect{}
	m.persist()
}

// notify wakes the main window and any attached quick window.
func (m *model) notify() {
	m.invalidator.Invalidate()
	m.extraMu.Lock()
	extra := append([]*app.Invalidator(nil), m.extraInv...)
	m.extraMu.Unlock()
	for _, inv := range extra {
		inv.Invalidate()
	}
}

func (m *model) addInvalidator(inv *app.Invalidator) {
	if inv == nil || inv == &m.invalidator {
		return
	}
	m.extraMu.Lock()
	for _, existing := range m.extraInv {
		if existing == inv {
			m.extraMu.Unlock()
			return
		}
	}
	m.extraInv = append(m.extraInv, inv)
	m.extraMu.Unlock()
}

func (m *model) removeInvalidator(inv *app.Invalidator) {
	if inv == nil {
		return
	}
	m.extraMu.Lock()
	defer m.extraMu.Unlock()
	for i, existing := range m.extraInv {
		if existing == inv {
			m.extraInv = append(m.extraInv[:i], m.extraInv[i+1:]...)
			return
		}
	}
}

// scheduleLocateNext asks for the next paint of the sidebar locate pass.
func (m *model) scheduleLocateNext() {
	if m.locateQueued {
		return
	}
	m.locateQueued = true
	m.post(func() {
		m.locateQueued = false
		if m.locateItemID == "" {
			return
		}
		if m.locatePhase == 1 {
			m.locatePhase = 2
		}
		m.notify()
	})
}

func (m *model) finishLocate() {
	m.locateItemID = ""
	m.locatePhase = 0
	m.locateQueued = false
	m.locateSearchAt = 0
	m.treeViewport = gfx.Rect{}
	m.locateRow = gfx.Rect{}
}

func (m *model) switchModule(id string) {
	if m.ws.ActiveModuleID == id {
		return
	}
	m.ws.ActiveModuleID = id
	m.selectedFolder = ""
	m.editingFolderID = ""
	m.persist()
}

// ---------- input dialog ----------

func (m *model) openInput(kind, title, initial, target, parent, module string) {
	m.inputOpen = true
	m.inputKind = kind
	m.inputTitle = title
	m.inputValue = initial
	m.inputTarget = target
	m.inputParent = parent
	m.inputModule = module
}

func (m *model) newModuleDialog() {
	m.openInput("module", "新建模块", "", "", "", "")
}

func (m *model) newFolderDialog(parentID string) {
	mod := m.ws.ActiveModule()
	if mod == nil {
		m.openInput("module", "新建模块", "", "", "", "")
		return
	}
	if parentID == "" {
		parentID = m.currentFolder()
	}
	m.openInput("folder", "新建文件夹", "", "", parentID, mod.ID)
}

func (m *model) newRequestDialog(parentID string) {
	mod := m.ws.ActiveModule()
	if mod == nil {
		m.newModuleDialog()
		return
	}
	if parentID == "" {
		parentID = m.currentFolder()
	}
	m.openInput("request", "新建接口", "", "", parentID, mod.ID)
}

func (m *model) renameDialog(targetID, current string) {
	m.openInput("rename", "重命名", current, targetID, "", "")
}

func (m *model) submitInput() {
	name := strings.TrimSpace(m.inputValue)
	if name == "" {
		m.toaster.Show("名称不能为空", "", ui.ToastWarning)
		return
	}
	switch m.inputKind {
	case "project":
		p := m.ws.AddProject(name)
		m.ws.ActiveProjectID = p.ID
		m.ws.ActiveModuleID = ""
		m.ws.EnsureActiveModule()
		m.selectedFolder = ""
		m.bodyKey = ""
	case "module":
		mod := m.ws.AddModule(name)
		m.ws.ActiveModuleID = mod.ID
		m.selectedFolder = ""
	case "folder":
		if it := m.ws.AddFolder(m.inputModule, m.inputParent, name); it != nil {
			delete(m.collapsed, m.inputParent)
		}
	case "request":
		if it := m.ws.AddRequest(m.inputModule, m.inputParent, name); it != nil {
			delete(m.collapsed, m.inputParent)
			m.openRequest(it.ID)
		}
	case "rename":
		if p := m.ws.FindProject(m.inputTarget); p != nil {
			p.Name = name
		} else if mod := m.ws.FindModule(m.inputTarget); mod != nil {
			mod.Name = name
		} else if _, it := m.ws.FindItem(m.inputTarget); it != nil {
			it.Name = name
		}
	case "case-save":
		if _, it := m.ws.FindItem(m.inputTarget); it != nil && it.Request != nil {
			cs := store.Case{ID: store.NewID("case"), Name: name, Request: store.CloneRequest(*it.Request)}
			it.Cases = append(it.Cases, cs)
			m.caseExpanded[it.ID] = true
			m.toaster.Show("已保存用例", "用例「"+name+"」", ui.ToastSuccess)
		}
	case "case-rename":
		if _, it := m.ws.FindItem(m.inputParent); it != nil {
			if cs := it.FindCase(m.inputTarget); cs != nil {
				cs.Name = name
			}
		}
	}
	m.inputOpen = false
	m.inputValue = ""
	m.persist()
}

// ---------- confirm dialog ----------

func removeKVByID(list *[]store.KV, id string) {
	kept := (*list)[:0]
	for _, kv := range *list {
		if kv.ID != id {
			kept = append(kept, kv)
		}
	}
	*list = kept
}

func removeVarByID(list *[]store.Var, id string) {
	kept := (*list)[:0]
	for _, v := range *list {
		if v.ID != id {
			kept = append(kept, v)
		}
	}
	*list = kept
}

func (m *model) askDeleteEnvironment(id string) {
	env := m.ws.FindEnvironment(id)
	if env == nil {
		return
	}
	name := env.Name
	m.askConfirm("删除环境「"+name+"」？", "环境中的全部变量会一起删除，此操作不可恢复。", "删除", func() {
		m.deleteEnvironment(id)
		m.envSearch = ""
	})
}

func (m *model) askConfirm(title, message, label string, action func()) {
	m.confirmOpen = true
	m.confirmTitle = title
	m.confirmMessage = message
	m.confirmLabel = label
	m.confirmAction = action
}

func (m *model) deleteItem(moduleID, itemID, name string) {
	m.askConfirm("删除「"+name+"」？", "文件夹里的接口会一起删除，已打开的标签也会关闭。此操作不可撤销。", "删除", func() {
		m.ws.RemoveItem(moduleID, itemID)
		if m.selectedFolder == itemID {
			m.selectedFolder = ""
		}
		if m.editingFolderID == itemID {
			m.editingFolderID = ""
		}
		m.cleanupRuns()
		m.persist()
	})
}

func (m *model) deleteModule(moduleID, name string) {
	m.askConfirm("删除模块「"+name+"」？", "模块里的所有文件夹和接口都会删除，已打开的标签也会关闭。", "删除", func() {
		m.ws.RemoveModule(moduleID)
		m.selectedFolder = ""
		m.editingFolderID = ""
		m.cleanupRuns()
		m.persist()
	})
}

// cleanupRuns drops response state of tabs that no longer exist.
func (m *model) cleanupRuns() {
	live := map[string]bool{}
	for pi := range m.ws.Projects {
		for ti := range m.ws.Projects[pi].Tabs {
			live[m.ws.Projects[pi].Tabs[ti].ID] = true
		}
	}
	for id := range m.runs {
		if !live[id] {
			m.cancelRequest(id)
			delete(m.runs, id)
		}
	}
	if m.bodyReqID != "" && m.ws.FindRequest(m.bodyReqID) == nil {
		m.bodyKey = ""
		m.bodyReqID = ""
	}
	for id := range m.caseExpanded {
		if m.ws.FindRequest(id) == nil {
			delete(m.caseExpanded, id)
		}
	}
}

// reloadWorkspaceIfChanged reloads the workspace when another app instance
// saved newer changes (for example a folder auth setting changed in one window
// while another window kept its own copy). Local unsaved edits are never
// overwritten: a pending save keeps this instance's copy as the source of truth.
func (m *model) reloadWorkspaceIfChanged() bool {
	if m.path == "" || m.saver == nil {
		return false
	}
	info, err := os.Stat(m.path)
	if err != nil || !info.ModTime().After(m.wsModTime) {
		return false
	}
	raw, err := os.ReadFile(m.path)
	if err != nil {
		return false
	}
	hash := sha256.Sum256(raw)
	if hash == m.wsFileHash {
		m.wsModTime = info.ModTime()
		return false
	}
	if h, ok := m.saver.savedHash(); ok && h == hash {
		m.wsFileHash = hash
		m.wsModTime = info.ModTime()
		return false
	}
	if m.saver.hasPending() {
		return false
	}
	ws, err := store.Load(m.path, m.secrets)
	if err != nil {
		return false
	}
	// Keep this window's current page/tab selection when the loaded workspace
	// still has the same project, module and tab.
	projID, modID, tabID := m.ws.ActiveProjectID, m.ws.ActiveModuleID, m.ws.ActiveTabKey()
	ws.Normalize()
	if p := ws.FindProject(projID); p != nil {
		ws.ActiveProjectID = p.ID
		if p.ModuleByID(modID) != nil {
			ws.ActiveModuleID = modID
		}
		if p.FindTab(tabID) != nil {
			p.ActiveTab = tabID
		}
	}
	m.ws = ws
	m.wsFileHash, m.wsModTime = hash, info.ModTime()
	m.resetUndo()
	m.restoreWorkspace(ws)
	return true
}

// ---------- sending ----------

// effectiveRequest returns a copy of the request with the authentication it
// effectively uses: its own auth, or the one inherited from its folder chain
// or module.
func (m *model) effectiveRequest(item *store.Item) store.Request {
	if item == nil || item.Request == nil {
		return store.Request{}
	}
	req := *item.Request
	if mod, it := m.ws.FindItem(item.ID); mod != nil && it != nil {
		if eff, _ := mod.EffectiveAuth(it); eff.Type != "" {
			req.Auth = eff
		}
	}
	return req
}

func (m *model) openModuleAuthDialog(moduleID string) {
	mod := m.ws.FindModule(moduleID)
	if mod == nil {
		return
	}
	draft := mod.Auth
	if draft.Type == "" {
		draft.Type = store.AuthNone
	}
	m.authEditorOpen = true
	m.authEditorKind = "module"
	m.authEditorTitle = "模块认证 · " + mod.Name
	m.authEditorModuleID = mod.ID
	m.authEditorFolderID = ""
	m.authDraft = draft
}

func (m *model) openModuleAuthDialogActive() {
	if mod := m.ws.ActiveModule(); mod != nil {
		m.openModuleAuthDialog(mod.ID)
	}
}

func (m *model) openFolderAuthDialog(moduleID, folderID string) {
	mod := m.ws.FindModule(moduleID)
	if mod == nil {
		return
	}
	folder := mod.FindItem(folderID)
	if folder == nil || folder.Kind != store.KindFolder {
		return
	}
	draft := store.Auth{Type: store.AuthInherit}
	if folder.Auth != nil {
		draft = *folder.Auth
	}
	if draft.Type == "" {
		draft.Type = store.AuthInherit
	}
	m.authEditorOpen = true
	m.authEditorKind = "folder"
	m.authEditorTitle = "文件夹认证 · " + folder.Name
	m.authEditorModuleID = moduleID
	m.authEditorFolderID = folderID
	m.authDraft = draft
}

func (m *model) saveAuthDialog() {
	switch m.authEditorKind {
	case "module":
		if mod := m.ws.FindModule(m.authEditorModuleID); mod != nil {
			draft := m.authDraft
			if draft.Type == "" {
				draft.Type = store.AuthNone
			}
			mod.Auth = draft
		}
	case "folder":
		if mod := m.ws.FindModule(m.authEditorModuleID); mod != nil {
			if folder := mod.FindItem(m.authEditorFolderID); folder != nil && folder.Kind == store.KindFolder {
				draft := m.authDraft
				if draft.Type == "" {
					draft.Type = store.AuthInherit
				}
				if folder.Auth == nil {
					folder.Auth = &store.Auth{}
				}
				*folder.Auth = draft
			}
		}
	}
	m.authEditorOpen = false
	m.persist()
	m.toaster.Show("认证设置已保存", m.authEditorTitle, ui.ToastSuccess)
}

func (m *model) send(reqItem *store.Item) {
	if reqItem == nil || reqItem.Request == nil {
		return
	}
	if m.reloadWorkspaceIfChanged() {
		reqItem = m.ws.FindRequest(reqItem.ID)
		if reqItem == nil || reqItem.Request == nil {
			return
		}
	}
	sessionKey := m.cookieSessionKey(reqItem)
	tab := m.ws.CurrentTab()
	if tab != nil && tab.ItemID == reqItem.ID && tab.CaseID != "" {
		if cs := reqItem.FindCase(tab.CaseID); cs != nil {
			req := m.effectiveCaseRequest(reqItem, *cs)
			m.applyURLPrefix(reqItem, &req)
			m.startSend(tab.ID, req, cs.ID, cs.Name, sessionKey)
			return
		}
	}
	id := reqItem.ID
	if tab != nil && tab.ItemID == reqItem.ID {
		id = tab.ID
	}
	req := m.effectiveRequest(reqItem)
	m.applyURLPrefix(reqItem, &req)
	m.startSend(id, req, "", "", sessionKey)
}

// startSend runs the pre-operations and sends req for the tab id. caseID and
// caseName are set when the request came from a saved interface case.
// cookieSessionKey identifies one in-memory cookie session: the interface's
// module together with the active environment.
func (m *model) cookieSessionKey(item *store.Item) string {
	modID := ""
	if item != nil {
		if mod, _ := m.ws.FindItem(item.ID); mod != nil {
			modID = mod.ID
		}
	}
	return modID + "|" + m.ws.ActiveEnvID
}

func (m *model) startSend(id string, req store.Request, caseID, caseName, sessionKey string) {
	if run := m.runs[id]; run != nil && (run.sending || run.streaming || run.wsConnecting || run.wsConnected) {
		return
	}
	vars := newExecVars(m)
	req, preLogs, preErr := m.runPreOps(req, vars)
	if vars.envDirty || vars.globDirty {
		m.persist()
	}
	if preErr != nil {
		resp := httpclient.Response{Error: "前置操作失败: " + preErr.Error()}
		m.finishSend(id, req.Method, req.URL, resp, &postContext{logs: preLogs, caseID: caseID, caseName: caseName})
		return
	}
	r := m.resolverWithVars(vars)
	if missing := r.MissingInRequest(req); len(missing) > 0 {
		names := make([]string, len(missing))
		for i, n := range missing {
			names[i] = "{{" + n + "}}"
		}
		m.toaster.Show("存在未定义变量", "已按原样发送："+strings.Join(names, "、"), ui.ToastWarning)
	}
	resolved := r.ResolveRequest(req)
	m.attachPersistedCookies(&resolved)
	settings := m.ws.Settings
	switch req.RequestProtocol() {
	case store.ProtocolSSE:
		m.startSSE(id, req, resolved, settings, caseID, caseName, sessionKey)
		return
	case store.ProtocolWebSocket:
		m.startWS(id, resolved, settings, sessionKey)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancels[id] = cancel
	m.runs[id] = &requestRun{sending: true, startedAt: time.Now(), caseID: caseID, caseName: caseName}
	pc := &postContext{
		postOps:  append([]store.PostOperation{}, req.PostOps...),
		temp:     copyStringMap(vars.temp),
		vault:    copyStringMap(vars.vault),
		logs:     preLogs,
		caseID:   caseID,
		caseName: caseName,
	}
	client := m.clientFor(resolved, sessionKey)
	go func() {
		resp := client.Send(ctx, resolved, settings)
		m.post(func() {
			m.recordResponseCookies(&resp)
			m.finishSend(id, req.Method, req.URL, resp, pc)
		})
	}()
}

func (m *model) cancelRequest(id string) {
	if cancel, ok := m.cancels[id]; ok {
		cancel()
		delete(m.cancels, id)
		if run := m.runs[id]; run != nil && (run.sending || run.streaming) {
			run.canceling = true
		}
	}
	if run := m.runs[id]; run != nil && run.wsConn != nil {
		conn := run.wsConn
		run.wsConn = nil
		run.wsConnected = false
		go func() { _ = conn.Close() }()
	}
}

func (m *model) finishSend(id, method, resolvedURL string, resp httpclient.Response, pc *postContext) {
	delete(m.cancels, id)
	run := m.runs[id]
	if run == nil {
		run = &requestRun{}
		m.runs[id] = run
	}
	run.sending = false
	run.canceling = false
	if pc != nil {
		run.caseID = pc.caseID
		run.caseName = pc.caseName
	}
	run.version++
	r := resp
	run.resp = &r
	run.pretty, run.prettyLanguage = "", "text"
	run.bitmap, run.image = nil, nil
	run.assertions, run.extracts, run.logs, run.scriptErrors, run.visualization = nil, nil, nil, nil, ""
	m.prepareResponse(run)

	if pc != nil {
		run.logs = append(run.logs, pc.logs...)
		if resp.Error == "" && len(pc.postOps) > 0 {
			vars := newExecVars(m)
			if len(pc.temp) > 0 {
				vars.temp = copyStringMap(pc.temp)
			}
			if len(pc.vault) > 0 {
				vars.vault = copyStringMap(pc.vault)
			}
			assertions, extracts, logs, scriptErrors := m.runPostOps(pc.postOps, &resp, vars)
			run.assertions = assertions
			run.extracts = extracts
			run.logs = append(run.logs, logs...)
			run.scriptErrors = scriptErrors
			if vars.visualization != "" {
				run.visualization = vars.visualization
			}
			if vars.envDirty || vars.globDirty {
				m.persist()
			}
		}
	}
	if m.respTab == "测试" && !runHasResults(run) {
		m.respTab = "美化"
	}

	entry := store.HistoryEntry{
		Method:     method,
		URL:        resolvedURL,
		Status:     resp.StatusCode,
		DurationMs: resp.Duration.Milliseconds(),
		Error:      resp.Error,
	}
	m.ws.AddHistory(entry)
	if resp.Error != "" {
		m.toaster.Show("请求失败", resp.Error, ui.ToastError)
	}
	m.persist()
	// finishSend runs on the window thread through Delivery.Post, which does
	// not repaint by itself: wake the window so the response and its pretty
	// view appear as soon as it arrives.
	m.notify()
	m.handlePendingDownload(id, run)
}

func (m *model) activeRun() *requestRun {
	if key := m.activeTabKey(); key != "" {
		return m.runs[key]
	}
	return nil
}

// ---------- history ----------

func (m *model) applyHistory(h store.HistoryEntry) {
	item := m.ws.ActiveRequest()
	if item == nil {
		mod := m.ws.ActiveModule()
		if mod == nil {
			mod = m.ws.AddModule("默认模块")
		}
		name := h.Method + " " + shortURL(h.URL)
		item = m.ws.AddRequest(mod.ID, m.currentFolder(), name)
		m.ws.OpenTab(item.ID)
	}
	req := item.Request
	if cs := m.activeCaseFor(item); cs != nil {
		req = &cs.Request
	}
	if req != nil {
		req.Method = h.Method
		req.URL = h.URL
		store.ParseURLIntoParams(req)
		store.ParseURLIntoPathParams(req)
	}
	delete(m.runs, m.activeTabKey())
	m.resetRequestView()
	m.persist()
	m.toaster.Show("已回填到当前请求", h.Method+" "+h.URL, ui.ToastSuccess)
}

func shortURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	p := u.Path
	if p == "" {
		p = "/"
	}
	return u.Host + p
}

func (m *model) deleteHistory(id string) {
	out := m.ws.History[:0]
	for _, h := range m.ws.History {
		if h.ID != id {
			out = append(out, h)
		}
	}
	m.ws.History = out
	m.persist()
}

func (m *model) clearHistory() {
	m.ws.History = nil
	m.persist()
	m.toaster.Show("历史记录已清空", "", ui.ToastSuccess)
}

// ---------- environments ----------

func (m *model) addEnvironment() {
	env := store.Environment{ID: store.NewID("env"), Name: "新环境"}
	m.ws.Environments = append(m.ws.Environments, env)
	m.envEditID = env.ID
	if m.ws.ActiveEnvID == "" {
		m.ws.ActiveEnvID = env.ID
	}
	m.persist()
}

func (m *model) deleteEnvironment(id string) {
	env := m.ws.FindEnvironment(id)
	if env == nil {
		return
	}
	name := env.Name
	for i := range m.ws.Environments {
		if m.ws.Environments[i].ID == id {
			m.ws.Environments = append(m.ws.Environments[:i], m.ws.Environments[i+1:]...)
			break
		}
	}
	if m.ws.ActiveEnvID == id {
		m.ws.ActiveEnvID = ""
	}
	m.envEditID = ""
	m.syncDialogFields()
	m.persist()
	m.toaster.Show("已删除环境", name, ui.ToastSuccess)
}

func (m *model) duplicateEnvironment(id string) {
	src := m.ws.FindEnvironment(id)
	if src == nil {
		return
	}
	dup := store.Environment{ID: store.NewID("env"), Name: src.Name + " 副本"}
	for _, v := range src.Vars {
		v.ID = store.NewID("var")
		dup.Vars = append(dup.Vars, v)
	}
	m.ws.Environments = append(m.ws.Environments, dup)
	m.envEditID = dup.ID
	m.envSearch = ""
	m.persist()
	m.toaster.Show("已复制环境", dup.Name, ui.ToastSuccess)
}

func (m *model) openEnvDialog() {
	m.envOpen = true
	m.envSearch = ""
	m.syncDialogFields()
}

// ---------- cURL & import/export ----------

func (m *model) pasteCurlInto(reqItem *store.Item, command string) bool {
	parsed, err := httpclient.ParseCurl(command)
	if err != nil {
		return false
	}
	reqItem.Request.Method = parsed.Method
	reqItem.Request.URL = parsed.URL
	reqItem.Request.Params = parsed.Params
	reqItem.Request.PathParams = parsed.PathParams
	reqItem.Request.Headers = parsed.Headers
	reqItem.Request.Body = parsed.Body
	reqItem.Request.Auth = parsed.Auth
	m.bodyKey = ""
	m.persist()
	m.toaster.Show("已解析 cURL", parsed.Method+" "+parsed.URL, ui.ToastSuccess)
	return true
}

func (m *model) submitCurlDialog() {
	parsed, err := httpclient.ParseCurl(m.curlText)
	if err != nil {
		m.toaster.Show("解析失败", err.Error(), ui.ToastError)
		return
	}
	mod := m.ws.ActiveModule()
	if mod == nil {
		mod = m.ws.AddModule("默认模块")
	}
	item := m.ws.AddRequest(mod.ID, m.currentFolder(), "cURL "+shortURL(parsed.URL))
	*item.Request = parsed
	m.curlOpen = false
	m.curlText = ""
	m.openRequest(item.ID)
	m.toaster.Show("已导入 cURL", parsed.Method+" "+parsed.URL, ui.ToastSuccess)
}

func (m *model) openImportFiles() {
	m.openImportReviewFiles()
}

func (m *model) exportProjectByID(id string) {
	p := m.ws.FindProject(id)
	if p == nil {
		return
	}
	data, err := importer.ExportProject(*p, m.ws.Environments, m.ws.Globals)
	if err != nil {
		m.toaster.Show("导出失败", err.Error(), ui.ToastError)
		return
	}
	m.saveFileDialog("导出项目 JSON", safeFileName(p.Name, "project")+".vivaapi-project.json", data)
}

func (m *model) openProjectImportFiles() {
	app.OpenFilesAsync(app.OpenFileOptions{
		Title:   "导入 VivaAPI 项目 JSON",
		Filters: []app.FileFilter{{Name: "JSON", Pattern: "*.json"}},
	}, func(refs []app.FileRef, err error) {
		if err != nil || len(refs) == 0 {
			return
		}
		ref := refs[0]
		ref.ReadAll(func(data []byte, rerr error) {
			if rerr != nil {
				msg := rerr.Error()
				m.post(func() { m.toaster.Show("读取文件失败", msg, ui.ToastError) })
				return
			}
			name := ref.Name()
			m.post(func() { m.applyProjectImport(data, name) })
		})
	})
}

func (m *model) applyProjectImport(data []byte, filename string) {
	proj, envs, globals, err := importer.ImportProject(data)
	if err != nil {
		m.toaster.Show("导入失败", filename+" 不是有效的 VivaAPI 项目 JSON", ui.ToastError)
		return
	}
	used := map[string]bool{}
	for i := range m.ws.Projects {
		used[m.ws.Projects[i].Name] = true
	}
	name := proj.Name
	if used[name] {
		for i := 2; ; i++ {
			candidate := fmt.Sprintf("%s (%d)", proj.Name, i)
			if !used[candidate] {
				name = candidate
				break
			}
		}
	}
	proj.Name = name
	m.ws.Projects = append(m.ws.Projects, proj)
	m.ws.ActiveProjectID = proj.ID
	m.ws.ActiveModuleID = ""
	envNames := map[string]bool{}
	for i := range m.ws.Environments {
		envNames[m.ws.Environments[i].Name] = true
	}
	for _, e := range envs {
		if e.Name == "" || envNames[e.Name] {
			continue
		}
		envNames[e.Name] = true
		m.ws.Environments = append(m.ws.Environments, e)
	}
	globalKeys := map[string]bool{}
	for i := range m.ws.Globals {
		globalKeys[m.ws.Globals[i].Key] = true
	}
	for _, g := range globals {
		if g.Key == "" || globalKeys[g.Key] {
			continue
		}
		globalKeys[g.Key] = true
		m.ws.Globals = append(m.ws.Globals, g)
	}
	m.ws.EnsureActiveModule()
	m.selectedFolder = ""
	m.resetRequestView()
	m.persist()
	m.toaster.Show("导入成功", fmt.Sprintf("项目「%s」已导入（%d 个模块）", proj.Name, len(proj.Modules)), ui.ToastSuccess)
}

func (m *model) saveFileDialog(title, suggested string, data []byte) {
	app.SaveFileAsync(app.SaveFileOptions{
		Title:            title,
		SuggestedName:    suggested,
		DefaultExtension: "json",
		Filters:          []app.FileFilter{{Name: "JSON", Pattern: "*.json"}},
	}, func(sink *app.FileSink, err error) {
		if err != nil || sink == nil {
			return
		}
		name := sink.Name()
		sink.Write(data, func(werr error) {
			if werr != nil {
				msg := werr.Error()
				m.post(func() { m.toaster.Show("导出失败", msg, ui.ToastError) })
				return
			}
			sink.Close(func(cerr error) {
				m.post(func() {
					if cerr != nil {
						m.toaster.Show("导出失败", cerr.Error(), ui.ToastError)
						return
					}
					m.toaster.Show("已导出", name, ui.ToastSuccess)
				})
			})
		})
	})
}

func safeFileName(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return fallback
	}
	repl := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	name = repl.Replace(name)
	return name
}

// requestForAction returns the request shown for the item: its selected case
// when one is chosen, otherwise the interface's own request, with effective auth.
func (m *model) requestForAction(item *store.Item) store.Request {
	if tab := m.ws.CurrentTab(); tab != nil && item != nil && tab.ItemID == item.ID && tab.CaseID != "" {
		if cs := item.FindCase(tab.CaseID); cs != nil {
			return m.effectiveCaseRequest(item, *cs)
		}
	}
	return m.effectiveRequest(item)
}

func (m *model) exportRequestPostman(item *store.Item) {
	data, err := importer.ExportPostmanRequest(item.Name, m.requestForAction(item))
	if err != nil {
		m.toaster.Show("导出失败", err.Error(), ui.ToastError)
		return
	}
	m.saveFileDialog("导出请求为 Postman JSON", safeFileName(item.Name, "request")+".postman_collection.json", data)
}

func (m *model) exportModulePostman(mod *store.Module, nameOverride string, subset *store.Module) {
	target := *mod
	if subset != nil {
		target = *subset
	}
	data, err := importer.ExportPostmanModule(target)
	if err != nil {
		m.toaster.Show("导出失败", err.Error(), ui.ToastError)
		return
	}
	base := nameOverride
	if base == "" {
		base = target.Name
	}
	m.saveFileDialog("导出为 Postman JSON", safeFileName(base, "collection")+".postman_collection.json", data)
}

func (m *model) exportFolderPostman(mod *store.Module, folder *store.Item) {
	sub := folderModule(mod, folder)
	m.exportModulePostman(mod, folder.Name, &sub)
}

func folderModule(mod *store.Module, folder *store.Item) store.Module {
	out := store.Module{ID: store.NewID("mod"), Name: folder.Name, Auth: store.Auth{Type: store.AuthNone}}
	if eff, _ := mod.EffectiveFolderAuth(folder); eff.Type != "" {
		out.Auth = eff
	}
	var add func(parentID, newParent string)
	add = func(parentID, newParent string) {
		for i := range mod.Items {
			it := mod.Items[i]
			if it.ParentID != parentID {
				continue
			}
			clone := it
			clone.ParentID = newParent
			if it.Request != nil {
				r := *it.Request
				clone.Request = &r
			}
			out.Items = append(out.Items, clone)
			if it.Kind == store.KindFolder {
				add(it.ID, it.ID)
			}
		}
	}
	add(folder.ID, "")
	return out
}

func (m *model) copyAsCurl(reqItem *store.Item) {
	cmd := httpclient.ExportCurl(m.requestForAction(reqItem), m.resolver())
	if err := ui.SetClipboardText(cmd); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	m.toaster.Show("已复制为 cURL", reqItem.Name, ui.ToastSuccess)
}

func (m *model) copyResponse(run *requestRun) {
	if run == nil || run.resp == nil {
		return
	}
	if err := ui.SetClipboardText(string(run.resp.Body)); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	m.toaster.Show("已复制响应体", "", ui.ToastSuccess)
}

func (m *model) saveResponseFile(run *requestRun) {
	if run == nil || run.resp == nil {
		return
	}
	ext := "txt"
	if strings.Contains(run.resp.ContentType, "json") {
		ext = "json"
	} else if strings.Contains(run.resp.ContentType, "xml") {
		ext = "xml"
	} else if strings.Contains(run.resp.ContentType, "html") {
		ext = "html"
	}
	m.saveFileDialog("保存响应到文件", "response."+ext, run.resp.Body)
}

// ---------- upload files ----------

func (m *model) pickUploadFile(requestID, kvID string) {
	app.OpenFilesAsync(app.OpenFileOptions{Title: "选择上传文件"}, func(refs []app.FileRef, err error) {
		if err != nil || len(refs) == 0 {
			return
		}
		path := refs[0].Path()
		if path == "" {
			path = refs[0].Name()
		}
		m.post(func() {
			item := m.ws.FindRequest(requestID)
			if item == nil || item.Request == nil {
				return
			}
			for i := range item.Request.Body.Form {
				if item.Request.Body.Form[i].ID == kvID {
					item.Request.Body.Form[i].Value = path
				}
			}
			m.persist()
		})
	})
}

func (m *model) pickBinaryFile(requestID string) {
	app.OpenFilesAsync(app.OpenFileOptions{Title: "选择上传文件"}, func(refs []app.FileRef, err error) {
		if err != nil || len(refs) == 0 {
			return
		}
		path := refs[0].Path()
		if path == "" {
			path = refs[0].Name()
		}
		m.post(func() {
			item := m.ws.FindRequest(requestID)
			if item == nil || item.Request == nil {
				return
			}
			item.Request.Body.File = path
			m.persist()
		})
	})
}

// ---------- settings helpers ----------

func (m *model) onSettingsChanged() {
	if n, err := strconv.Atoi(strings.TrimSpace(m.timeoutText)); err == nil && n > 0 {
		m.ws.Settings.TimeoutSeconds = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(m.historyLimitText)); err == nil && n > 0 {
		m.ws.Settings.HistoryLimit = n
		if len(m.ws.History) > n {
			m.ws.History = m.ws.History[:n]
		}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(m.undoStepsText)); err == nil && n > 0 {
		if n > 200 {
			n = 200
		}
		m.ws.Settings.UndoSteps = n
		m.trimUndo()
	}
	m.persist()
}

func (m *model) revealDataFile() {
	// Make sure the file exists before asking Finder to show it.
	m.flushSave()
	if err := app.RevealPath(m.path); err != nil {
		m.toaster.Show("打开失败", err.Error(), ui.ToastError)
	}
}

func formatSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.2f MB", float64(n)/(1024*1024))
}

func formatDuration(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%d ms", ms)
	}
	return fmt.Sprintf("%.2f s", float64(ms)/1000)
}

func shortcutLabel(key string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}
