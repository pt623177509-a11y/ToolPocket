package elk

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"

	"toolpocket/internal/tray"
)

// timeRanges are the time range choices; the key is the Elasticsearch date
// math suffix after "now-".
var timeRanges = []string{"15m", "1h", "4h", "24h", "7d", "30d", "all"}

func timeRangeLabel(key string) string {
	switch key {
	case "15m":
		return "最近 15 分钟"
	case "1h":
		return "最近 1 小时"
	case "4h":
		return "最近 4 小时"
	case "24h":
		return "最近 24 小时"
	case "7d":
		return "最近 7 天"
	case "30d":
		return "最近 30 天"
	case "all":
		return "全部时间"
	}
	return key
}

func timeRangeFrom(key string) string {
	if key == "all" || key == "" {
		return ""
	}
	return "now-" + key
}

// filterOps are the filter operators in display order.
var filterOps = []string{"=", "!=", "contains", "exists"}

func filterOpLabel(op string) string {
	switch op {
	case "=":
		return "等于"
	case "!=":
		return "不等于"
	case "contains":
		return "包含"
	case "exists":
		return "存在"
	}
	return op
}

func filterText(f Filter) string {
	if normalizeOp(f.Op) == "exists" {
		return f.Field + " 存在"
	}
	return f.Field + " " + filterOpLabel(normalizeOp(f.Op)) + " " + f.Value
}

const pageSize = 50

// ViewGroup is one section of the data view sidebar: a group name ("" is
// the ungrouped section) and the data views in it.
type ViewGroup struct {
	Key   string // underlying group key: manual group name, project folder, or "" (未定义)
	Name  string // display name (alias applied)
	Views []DataView
}

// dragItem identifies a sidebar row being dragged: a group header or a data
// view row.
type dragItem struct {
	kind  string // "group" or "view"
	group string // group key
	title string // data view title (for kind "view")
}

// listSnapshot is the results list saved while the around view is shown.
type listSnapshot struct {
	hits        []Hit
	rowViews    []textview.View
	total       int64
	relation    string
	took        int
	page        int
	selectedHit int
	searchErr   string
}

// Model is the ELK page state. It owns the connection settings, the current
// query and the results; all network calls run off the window thread and
// deliver their outcome back through post.
type Model struct {
	cfgPath string
	post    func(func())

	cfg    Config
	client *Client

	// loaded guards Activate, which runs once.
	loaded bool

	activeConn string // connection name bound to the header dropdown
	connected  string // connection the current client belongs to
	version    string
	connErr    string
	views      []DataView
	viewsLoad  bool
	viewsErr   string
	viewQuery  string

	groupExpanded map[string]bool

	detail     DataViewDetail
	fieldsLoad bool
	fieldsErr  string
	queryField string
	queryText  string
	timeRange  string
	filters    []Filter
	addOpen    bool
	draftField string
	draftOp    string
	draftValue string

	hits        []Hit
	total       int64
	relation    string
	took        int
	page        int
	loading     bool
	searched    bool
	searchErr   string
	selectedHit int
	pageSize    int
	detailText  textview.View
	rowViews    []textview.View

	// Around-documents mode: the results table temporarily shows the window
	// before/after the clicked hit instead of opening a dialog. aroundSaved
	// holds the list on screen so cancelling restores it.
	aroundMode      bool
	aroundTarget    Hit
	aroundPos       int
	aroundCenter    int
	aroundCount     int
	aroundCountText string
	aroundLoading   bool
	aroundErr       string
	aroundSaved     listSnapshot
	aroundSeq       int
	aroundCancel    context.CancelFunc

	// resultReq is the query that produced the hits currently shown; the
	// around view always queries with this snapshot, never with edits the
	// user has typed but not searched yet.
	resultReq  SearchRequest
	resultPage int

	// Repository scan for automatic grouping by spring.application.name.
	repoDir      string
	repoIdx      *repoIndex
	repoScanning bool

	// tray is set by the standalone app (Elk.app) for the settings gear and
	// theme dialog; nil inside ToolPocket's own tab.
	tray *tray.Shell

	// Settings modal: a draft of every connection, the one being edited and
	// its form fields.
	showSettings bool
	editConns    []Connection
	editConnIdx  int
	setConnName  string
	setURL       string
	setUser      string
	setPass      string
	setField     string
	setTimeRange string
	setErr       string

	// Data view editor modal: note and group of one data view.
	noteOpen  bool
	noteTitle string
	noteText  string
	noteGroup string
	noteErr   string

	status string

	viewsSeq, fieldsSeq, searchSeq          int
	viewsCancel, fieldsCancel, searchCancel context.CancelFunc

	renameGroupOpen bool
	renameGroupKey  string
	renameGroupOld  string
	renameGroupName string
	renameGroupErr  string

	// Sidebar drag reordering (groups and views inside/between groups).
	drag        ui.DragState
	dragTargets map[gfx.ID]dragItem
}

// New loads the config at cfgPath (iCloud ToolPocket/elk.json) and creates
// the model. post delivers background results to the window thread.
func New(cfgPath string, post func(func())) *Model {
	m := &Model{
		cfgPath:     cfgPath,
		post:        post,
		pageSize:    pageSize,
		selectedHit: -1,
		draftOp:     "=",
	}
	m.cfg, _ = LoadConfig(cfgPath)
	m.activeConn = m.cfg.ActiveConnection
	m.connected = m.cfg.ActiveConnection
	if conn := m.cfg.ActiveConn(); conn.URL != "" {
		m.client = NewClient(conn)
	}
	m.queryField = m.cfg.DefaultField
	if m.queryField == "" {
		m.queryField = DefaultField
	}
	m.timeRange = m.cfg.DefaultTimeRange
	if m.timeRange == "" {
		m.timeRange = DefaultTimeRange
	}
	m.filters = append([]Filter(nil), m.cfg.DefaultFilters...)
	m.draftField = m.queryField
	return m
}

// SetTray connects the standalone app's tray shell (theme and settings).
func (m *Model) SetTray(sh *tray.Shell) { m.tray = sh }

// Activate starts the first connection and search when the tab becomes
// visible. Calling it on every paint is safe.
func (m *Model) Activate() {
	if m.loaded {
		return
	}
	m.loaded = true
	m.Reload()
}

// Reload re-reads elk.json (so edits synced from iCloud take effect), builds
// a fresh client for the active connection and loads the data views.
func (m *Model) Reload() {
	cfg, err := LoadConfig(m.cfgPath)
	m.cfg = cfg
	m.activeConn = cfg.ActiveConnection
	m.status = ""
	m.connErr = ""
	if err != nil {
		m.connErr = "读取 elk.json 失败: " + err.Error()
	}
	m.queryField = m.cfg.DefaultField
	if m.queryField == "" {
		m.queryField = DefaultField
	}
	m.timeRange = m.cfg.DefaultTimeRange
	if m.timeRange == "" {
		m.timeRange = DefaultTimeRange
	}
	m.filters = append([]Filter(nil), m.cfg.DefaultFilters...)
	m.draftField = m.queryField
	m.ensureRepoIndex()
	m.connectActive()
}

// connectActive points the client at the active connection and starts
// loading its data views; results of the previous connection are dropped.
func (m *Model) connectActive() {
	if m.viewsCancel != nil {
		m.viewsCancel()
	}
	if m.fieldsCancel != nil {
		m.fieldsCancel()
	}
	if m.searchCancel != nil {
		m.searchCancel()
	}
	m.views = nil
	m.detail = DataViewDetail{}
	m.hits = nil
	m.rowViews = nil
	m.detailText.Selection.Clear()
	m.total = 0
	m.searched = false
	m.loading = false
	m.viewsLoad = false
	m.fieldsLoad = false
	m.viewsErr = ""
	m.fieldsErr = ""
	m.searchErr = ""
	m.selectedHit = -1
	m.version = ""
	m.clearAround()
	conn := m.cfg.ActiveConn()
	m.connected = m.cfg.ActiveConnection
	if conn.URL == "" {
		m.client = nil
		if m.connErr == "" {
			m.connErr = "尚未配置 elk.json"
		}
		return
	}
	password, err := m.cfg.ConnectionPassword(conn)
	if err != nil {
		m.client = nil
		m.connErr = err.Error()
		return
	}
	conn.Password = password
	m.client = NewClient(conn)
	m.loadViews()
}

// SwitchConnection switches to another configured ELK connection and
// remembers it in elk.json.
func (m *Model) SwitchConnection(name string) {
	if name == "" || name == m.connected {
		m.activeConn = m.connected
		return
	}
	if !m.cfg.hasConnection(name) {
		return
	}
	m.activeConn = name
	cfg := m.cfg
	cfg.ActiveConnection = name
	if err := m.persistConfig(cfg); err != nil {
		m.status = "保存连接选择失败: " + err.Error()
	} else {
		m.status = "已切换连接：" + name
	}
	m.connErr = ""
	m.connectActive()
}

// persistConfig seals (encrypts passwords), saves elk.json and adopts the
// saved config.
func (m *Model) persistConfig(cfg Config) error {
	sealed, err := SealConfig(cfg)
	if err != nil {
		return err
	}
	if err := SaveConfig(m.cfgPath, sealed); err != nil {
		return err
	}
	m.cfg = sealed
	return nil
}

// Refresh reloads the data views and repeats the current search.
func (m *Model) Refresh() {
	if m.client == nil {
		m.Reload()
		return
	}
	m.loadViews()
}

func (m *Model) deliver(fn func()) {
	if m.post != nil {
		m.post(fn)
		return
	}
	fn()
}

func (m *Model) loadViews() {
	if m.client == nil {
		return
	}
	m.viewsLoad = true
	m.viewsErr = ""
	m.viewsSeq++
	seq := m.viewsSeq
	if m.viewsCancel != nil {
		m.viewsCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.viewsCancel = cancel
	client := m.client
	go func() {
		ver, _ := client.Status(ctx)
		views, err := client.DataViews(ctx)
		m.deliver(func() {
			if seq != m.viewsSeq {
				return
			}
			m.viewsLoad = false
			if ver != "" {
				m.version = ver
			}
			if err != nil {
				m.viewsErr = err.Error()
				m.connErr = err.Error()
				return
			}
			m.connErr = ""
			m.views = views
			m.pickDefaultView()
		})
	}()
}

func (m *Model) pickDefaultView() {
	if len(m.views) == 0 {
		m.viewsErr = "当前空间没有数据视图"
		return
	}
	want := m.cfg.DefaultDataView
	chosen := ""
	if want != "" {
		for _, v := range m.views {
			if v.Title == want || v.ID == want || v.Name == want {
				chosen = v.ID
				break
			}
		}
	}
	if chosen == "" {
		for _, v := range m.views {
			if v.Title == "*log" {
				chosen = v.ID
				break
			}
		}
	}
	if chosen == "" {
		chosen = m.views[0].ID
	}
	// Keep the current data view when it still exists (a refresh).
	if m.detail.ID != "" {
		for _, v := range m.views {
			if v.ID == m.detail.ID {
				chosen = v.ID
				break
			}
		}
	}
	m.selectView(chosen)
}

// SelectView switches the data view, loads its fields and searches.
func (m *Model) SelectView(id string) {
	m.selectView(id)
}

func (m *Model) selectView(id string) {
	if m.client == nil || id == "" {
		return
	}
	if m.detail.ID == id {
		m.search(0)
		return
	}
	m.fieldsLoad = true
	m.fieldsErr = ""
	m.fieldsSeq++
	seq := m.fieldsSeq
	if m.fieldsCancel != nil {
		m.fieldsCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.fieldsCancel = cancel
	client := m.client
	go func() {
		detail, err := client.DataViewFields(ctx, id)
		m.deliver(func() {
			if seq != m.fieldsSeq {
				return
			}
			m.fieldsLoad = false
			if err != nil {
				m.fieldsErr = err.Error()
				return
			}
			m.detail = detail
			m.draftField = m.queryField
			m.selectedHit = -1
			m.search(0)
		})
	}()
}

// Search runs the current query from the first page.
func (m *Model) Search() {
	m.search(0)
}

func (m *Model) search(page int) {
	if m.client == nil || m.detail.Title == "" {
		return
	}
	if m.aroundMode || m.aroundSaved.hits != nil {
		m.aroundSeq++
		if m.aroundCancel != nil {
			m.aroundCancel()
		}
		m.aroundMode = false
		m.aroundSaved = listSnapshot{}
		m.aroundLoading = false
		m.aroundErr = ""
	}
	if page < 0 {
		page = 0
	}
	m.page = page
	m.loading = true
	m.searchErr = ""
	m.searchSeq++
	seq := m.searchSeq
	if m.searchCancel != nil {
		m.searchCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.searchCancel = cancel
	client := m.client
	req := SearchRequest{
		Index:      m.detail.Title,
		TimeField:  m.detail.TimeField,
		TimeFrom:   timeRangeFrom(m.timeRange),
		TimeTo:     "now",
		QueryField: m.queryField,
		QueryText:  m.queryText,
		Filters:    append([]Filter(nil), m.filters...),
		From:       page * m.pageSize,
		Size:       m.pageSize,
		Fields:     m.detail.ByName,
	}
	go func() {
		res, err := client.Search(ctx, req)
		m.deliver(func() {
			if seq != m.searchSeq {
				return
			}
			m.loading = false
			m.searched = true
			if err != nil {
				m.searchErr = err.Error()
				m.hits = nil
				m.rowViews = nil
				m.total = 0
				m.selectedHit = -1
				return
			}
			m.hits = res.Hits
			m.total = res.Total
			m.relation = res.Relation
			m.took = res.Took
			m.selectedHit = -1
			m.rowViews = make([]textview.View, len(res.Hits))
			m.resultReq = req
			m.resultPage = page
		})
	}()
}

// NextPage and PrevPage move through the result pages.
func (m *Model) NextPage() {
	if m.loading || !m.hasNext() {
		return
	}
	m.search(m.page + 1)
}

func (m *Model) PrevPage() {
	if m.loading || m.page <= 0 {
		return
	}
	m.search(m.page - 1)
}

func (m *Model) hasNext() bool {
	if m.page*m.pageSize+m.pageSize >= 10000 {
		return false
	}
	if m.relation == "gte" {
		return len(m.hits) == m.pageSize
	}
	shown := m.page*m.pageSize + len(m.hits)
	return int64(shown) < m.total && len(m.hits) == m.pageSize
}

// AddFilter appends a filter chip and searches from the first page.
func (m *Model) AddFilter(f Filter) {
	f.Field = strings.TrimSpace(f.Field)
	f.Op = normalizeOp(f.Op)
	if f.Field == "" {
		return
	}
	if f.Op != "exists" && strings.TrimSpace(f.Value) == "" {
		return
	}
	m.filters = append(m.filters, f)
	m.addOpen = false
	m.search(0)
}

// RemoveFilter removes one chip and searches from the first page.
func (m *Model) RemoveFilter(i int) {
	if i < 0 || i >= len(m.filters) {
		return
	}
	m.filters = append(m.filters[:i:i], m.filters[i+1:]...)
	m.search(0)
}

func (m *Model) ClearFilters() {
	if len(m.filters) == 0 {
		return
	}
	m.filters = nil
	m.search(0)
}

// SaveAsDefault writes the current data view, time range, search field and
// filters into elk.json so the next open configures them automatically.
func (m *Model) SaveAsDefault() {
	if m.cfgPath == "" {
		return
	}
	cfg := m.cfg
	if m.detail.Title != "" {
		cfg.DefaultDataView = m.detail.Title
	}
	cfg.DefaultField = m.queryField
	cfg.DefaultTimeRange = m.timeRange
	cfg.DefaultFilters = append([]Filter(nil), m.filters...)
	if err := m.persistConfig(cfg); err != nil {
		m.status = "保存默认配置失败: " + err.Error()
		return
	}
	m.status = "已保存为默认配置：" + cfg.DefaultDataView + " · " + timeRangeLabel(cfg.DefaultTimeRange) + " · 搜索字段 " + cfg.DefaultField
}

// OpenSettings fills the settings form with every connection and the
// defaults; the connection being edited starts as the active one.
func (m *Model) OpenSettings() {
	m.editConns = append([]Connection(nil), m.cfg.Connections...)
	if len(m.editConns) == 0 {
		m.editConns = []Connection{{Name: "默认"}}
	}
	m.editConnIdx = 0
	for i, c := range m.editConns {
		if c.Name == m.cfg.ActiveConnection {
			m.editConnIdx = i
			break
		}
	}
	m.loadConnDraft()
	m.setField = m.cfg.DefaultField
	m.setTimeRange = m.cfg.DefaultTimeRange
	m.setErr = ""
	m.showSettings = true
}

func (m *Model) loadConnDraft() {
	if m.editConnIdx < 0 || m.editConnIdx >= len(m.editConns) {
		return
	}
	c := m.editConns[m.editConnIdx]
	m.setConnName = c.Name
	m.setURL = c.URL
	m.setUser = c.Username
	plain, err := m.cfg.ConnectionPassword(c)
	if err != nil {
		m.setPass = ""
		m.setErr = err.Error()
	} else {
		m.setPass = plain
	}
}

// stashConnDraft copies the form fields into the connection draft at idx.
func (m *Model) stashConnDraft(idx int) {
	if idx < 0 || idx >= len(m.editConns) {
		return
	}
	c := m.editConns[idx]
	c.Name = strings.TrimSpace(m.setConnName)
	c.URL = strings.TrimSpace(m.setURL)
	c.Username = strings.TrimSpace(m.setUser)
	c.Password = m.setPass
	c.PasswordEnc = ""
	m.editConns[idx] = c
}

// SelectEditConn switches the connection being edited in the settings modal.
func (m *Model) SelectEditConn(prevIdx, newIdx int) {
	m.stashConnDraft(prevIdx)
	m.editConnIdx = newIdx
	m.loadConnDraft()
	m.setErr = ""
}

// AddEditConn appends a blank connection to the settings draft and edits it.
func (m *Model) AddEditConn() {
	m.stashConnDraft(m.editConnIdx)
	names := map[string]bool{}
	for _, c := range m.editConns {
		names[c.Name] = true
	}
	name := "新连接"
	for n := 2; names[name]; n++ {
		name = "新连接 " + strconv.Itoa(n)
	}
	m.editConns = append(m.editConns, Connection{Name: name})
	m.editConnIdx = len(m.editConns) - 1
	m.loadConnDraft()
	m.setErr = ""
}

// RemoveEditConn removes the connection being edited (the last one stays).
func (m *Model) RemoveEditConn() {
	if len(m.editConns) <= 1 {
		return
	}
	idx := m.editConnIdx
	m.editConns = append(m.editConns[:idx], m.editConns[idx+1:]...)
	if idx >= len(m.editConns) {
		idx = len(m.editConns) - 1
	}
	m.editConnIdx = idx
	m.loadConnDraft()
	m.setErr = ""
}

// SaveSettings stores the connection draft and defaults into elk.json and
// reconnects to the connection being edited.
func (m *Model) SaveSettings() {
	m.stashConnDraft(m.editConnIdx)
	seen := map[string]bool{}
	for _, c := range m.editConns {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			m.setErr = "连接名称不能为空"
			return
		}
		if seen[name] {
			m.setErr = "连接名称重复：" + name
			return
		}
		seen[name] = true
		if strings.TrimSpace(c.URL) == "" {
			m.setErr = "连接「" + name + "」的地址不能为空"
			return
		}
	}
	cfg := m.cfg
	cfg.Connections = append([]Connection(nil), m.editConns...)
	cfg.URL, cfg.Username, cfg.Password, cfg.InsecureTLS = "", "", "", false
	cfg.ActiveConnection = cfg.Connections[m.editConnIdx].Name
	cfg.DefaultField = m.setField
	cfg.DefaultTimeRange = m.setTimeRange
	if err := m.persistConfig(cfg); err != nil {
		m.setErr = "保存失败: " + err.Error()
		return
	}
	m.showSettings = false
	cfg = m.cfg
	m.activeConn = cfg.ActiveConnection
	m.queryField = cfg.DefaultField
	m.timeRange = cfg.DefaultTimeRange
	m.filters = append([]Filter(nil), cfg.DefaultFilters...)
	m.draftField = m.queryField
	m.connectActive()
}

// SelectHit opens one hit in the detail pane (-1 closes it).
func (m *Model) SelectHit(i int) {
	if i < 0 || i >= len(m.hits) {
		m.selectedHit = -1
		return
	}
	if m.selectedHit != i {
		m.detailText.Selection.Clear()
	}
	m.selectedHit = i
}

// SelectDetailAll selects everything in the open detail pane (as Cmd/Ctrl+A
// does) and returns the selected text.
func (m *Model) SelectDetailAll() string {
	if m.selectedHit < 0 || m.selectedHit >= len(m.hits) {
		return ""
	}
	m.detailText.SelectAll()
	return m.detailText.Text()
}

// SelectRowTextAll selects everything in row i's message cell (as Cmd/Ctrl+A
// does) and returns the selected text.
func (m *Model) SelectRowTextAll(i int) string {
	if i < 0 || i >= len(m.rowViews) {
		return ""
	}
	m.rowViews[i].SelectAll()
	return m.rowViews[i].Text()
}

// RowMessage returns the single-line message of hit i as shown in the table.
func rowMessage(h Hit) string {
	return strings.Join(strings.Fields(hitMessage(h)), " ")
}

// OpenAround replaces the results table with the documents around hit n in
// the current result order (aroundCount before and after), remembering the
// list so CancelAround restores it.
func (m *Model) OpenAround(n int) {
	if n < 0 || n >= len(m.hits) {
		return
	}
	abs := m.resultPage*m.pageSize + n
	if m.aroundMode {
		// Re-center from a row already inside the around view: map it back to
		// its position in the original result set.
		abs = m.aroundPos - m.aroundCenter + n
	} else {
		m.aroundSaved = listSnapshot{
			hits:        m.hits,
			rowViews:    m.rowViews,
			total:       m.total,
			relation:    m.relation,
			took:        m.took,
			page:        m.page,
			selectedHit: m.selectedHit,
			searchErr:   m.searchErr,
		}
	}
	m.aroundTarget = m.hits[n]
	m.aroundPos = abs
	if m.aroundCount <= 0 {
		m.aroundCount = 5
	}
	m.aroundCountText = strconv.Itoa(m.aroundCount)
	m.fetchAround()
}

// SetAroundCount parses the count field, clamps it to 1..50 and reloads the
// surrounding documents.
func (m *Model) SetAroundCount(text string) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		m.aroundErr = "前后条数请输入数字"
		return
	}
	if n < 1 {
		n = 1
	}
	if n > 50 {
		n = 50
	}
	m.aroundCount = n
	m.aroundCountText = strconv.Itoa(n)
	m.aroundErr = ""
	m.fetchAround()
}

func (m *Model) fetchAround() {
	if m.client == nil || m.detail.Title == "" {
		return
	}
	n := m.aroundCount
	if n <= 0 {
		n = 5
	}
	start := m.aroundPos - n
	if start < 0 {
		start = 0
	}
	size := 2*n + 1
	if start+size > 10000 {
		start = 10000 - size
		if start < 0 {
			start = 0
		}
	}
	m.aroundLoading = true
	m.aroundErr = ""
	m.aroundSeq++
	seq := m.aroundSeq
	if m.aroundCancel != nil {
		m.aroundCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.aroundCancel = cancel
	client := m.client
	// Use the exact criteria of the list on screen (the snapshot taken when
	// those hits arrived), not unsent edits in the search box or draft filters.
	req := m.resultReq
	if req.Index == "" {
		req = SearchRequest{
			Index:      m.detail.Title,
			TimeField:  m.detail.TimeField,
			TimeFrom:   timeRangeFrom(m.timeRange),
			TimeTo:     "now",
			QueryField: m.queryField,
			Filters:    append([]Filter(nil), m.filters...),
			Fields:     m.detail.ByName,
		}
	}
	req.Filters = append([]Filter(nil), req.Filters...)
	req.From = start
	req.Size = size
	abs := m.aroundPos
	targetID, targetIndex := m.aroundTarget.ID, m.aroundTarget.Index
	go func() {
		res, err := client.Search(ctx, req)
		m.deliver(func() {
			if seq != m.aroundSeq {
				return
			}
			m.aroundLoading = false
			if err != nil {
				m.aroundErr = err.Error()
				return
			}
			// Replace the table with the surrounding window.
			m.aroundMode = true
			m.hits = res.Hits
			m.rowViews = make([]textview.View, len(res.Hits))
			m.selectedHit = -1
			m.searchErr = ""
			m.took = res.Took
			m.aroundCenter = abs - start
			// Prefer the clicked document itself when it is in the window
			// (identical timestamps can reorder between two requests).
			for i, h := range res.Hits {
				if h.ID == targetID && h.Index == targetIndex {
					m.aroundCenter = i
					// Remember the clicked document's verified absolute position so
					// later count changes keep it in the middle.
					m.aroundPos = start + i
					break
				}
			}
			if m.aroundCenter < 0 {
				m.aroundCenter = 0
			}
			if m.aroundCenter >= len(res.Hits) {
				m.aroundCenter = len(res.Hits) - 1
			}
		})
	}()
}

// CancelAround leaves the around view and restores the list that was on
// screen before it opened.
func (m *Model) CancelAround() {
	m.clearAround()
}

func (m *Model) clearAround() {
	m.aroundSeq++
	if m.aroundCancel != nil {
		m.aroundCancel()
	}
	m.aroundLoading = false
	m.aroundErr = ""
	if m.aroundMode {
		s := m.aroundSaved
		m.hits = s.hits
		m.rowViews = s.rowViews
		m.total = s.total
		m.relation = s.relation
		m.took = s.took
		m.page = s.page
		m.selectedHit = s.selectedHit
		m.searchErr = s.searchErr
	}
	m.aroundMode = false
	m.aroundSaved = listSnapshot{}
}

// AroundMode reports whether the table is currently showing surrounding
// documents.
func (m *Model) AroundMode() bool { return m.aroundMode }

// AroundCount is the current number of surrounding documents asked for on
// each side.
func (m *Model) AroundCount() int { return m.aroundCount }

// AroundHits returns the surrounding documents currently shown.
func (m *Model) AroundHits() []Hit {
	if m.aroundMode {
		return m.hits
	}
	return nil
}

// AroundCenter is the index of the clicked document in AroundHits.
func (m *Model) AroundCenter() int { return m.aroundCenter }

// hitDetailLines builds the selectable text of the detail pane: the time,
// the index, the full message and every other field.
func hitDetailLines(h Hit) []string {
	lines := []string{
		"时间  " + hitTime(h.Timestamp),
		"索引  " + h.Index,
		"",
	}
	lines = append(lines, strings.Split(hitMessage(h), "\n")...)
	lines = append(lines, "")
	fields := sourceFields(h.Source)
	for _, key := range fields {
		if key == "message" {
			continue
		}
		for i, ln := range strings.Split(formatValue(h.Source[key]), "\n") {
			if i == 0 {
				lines = append(lines, key+": "+ln)
			} else {
				lines = append(lines, "  "+ln)
			}
		}
	}
	return lines
}

// CurrentField is the field the search box searches by default.
func (m *Model) CurrentField() string { return m.queryField }

// DraftField is the field chosen (or typed) in the filter builder.
func (m *Model) DraftField() string { return m.draftField }

// GroupOf returns the group a data view title is shown under: the manual
// override, else the project folder matched by spring.application.name, else
// "" (the 未定义 group).
func (m *Model) GroupOf(title string) string {
	return m.GroupKey(DataView{Title: title})
}

// NoteGroupValue is the group shown in the open note/group editor.
func (m *Model) NoteGroupValue() string { return m.noteGroup }

// SettingsOpen reports whether the connection settings dialog is open.
func (m *Model) SettingsOpen() bool { return m.showSettings }

// ActiveConnection is the connection name shown in the switcher.
func (m *Model) ActiveConnection() string { return m.activeConn }

// StatusText is the last status message shown in the sidebar.
func (m *Model) StatusText() string { return m.status }

// ensureRepoIndex scans the configured epur repository once per RepoDir to
// learn which project folder owns each spring.application.name.
func (m *Model) ensureRepoIndex() {
	dir := m.cfg.RepoDir
	if dir == "" {
		m.repoDir = ""
		m.repoIdx = nil
		return
	}
	if dir == m.repoDir && (m.repoIdx != nil || m.repoScanning) {
		return
	}
	m.repoDir = dir
	m.repoIdx = nil
	m.repoScanning = true
	go func() {
		idx := scanRepo(dir)
		m.deliver(func() {
			m.repoScanning = false
			if m.repoDir == dir {
				m.repoIdx = idx
			}
		})
	}()
}

// autoGroup returns the epur project folder name for a data view title, or
// "" when no project's spring.application.name matches it.
func (m *Model) autoGroup(title string) string {
	return m.repoIdx.groupFor(title)
}

// VisibleViews returns the data views matching the sidebar filter (title or
// note).
func (m *Model) VisibleViews() []DataView {
	q := strings.ToLower(strings.TrimSpace(m.viewQuery))
	if q == "" {
		return m.views
	}
	out := make([]DataView, 0, len(m.views))
	for _, v := range m.views {
		if strings.Contains(strings.ToLower(v.Title), q) ||
			strings.Contains(strings.ToLower(v.Name), q) ||
			strings.Contains(strings.ToLower(m.cfg.ViewNote(v.Title)), q) {
			out = append(out, v)
		}
	}
	return out
}

// GroupKey is the underlying group of a data view: its manual override, or
// the epur project folder matched by spring.application.name, or "".
func (m *Model) GroupKey(v DataView) string {
	g := m.cfg.ViewGroup(v.Title)
	if g == ungroupedName {
		return ""
	}
	if g != "" {
		return g
	}
	return m.autoGroup(v.Title)
}

// GroupDisplay is what a group key is shown as: its alias after a rename,
// the key itself, or 未定义 for the unmatched group.
func (m *Model) GroupDisplay(key string) string {
	if key == "" {
		return ungroupedName
	}
	if a := strings.TrimSpace(m.cfg.GroupAliases[key]); a != "" {
		return a
	}
	return key
}

// GroupedViews arranges the visible data views into their groups: the order
// the user dragged them into (elk.json groupOrder / viewOrder), other groups
// sorted by display name, then the 未定义 section.
func (m *Model) GroupedViews() []ViewGroup {
	by := map[string][]DataView{}
	for _, v := range m.VisibleViews() {
		key := m.GroupKey(v)
		by[key] = append(by[key], v)
	}
	for key, views := range by {
		rank := map[string]int{}
		for i, t := range m.cfg.ViewOrder[key] {
			rank[t] = i
		}
		order := make([]DataView, len(views))
		copy(order, views)
		sort.SliceStable(order, func(i, j int) bool {
			ri, iOK := rank[order[i].Title]
			rj, jOK := rank[order[j].Title]
			switch {
			case iOK && jOK:
				return ri < rj
			case iOK:
				return true
			case jOK:
				return false
			}
			return false
		})
		by[key] = order
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	groupRank := map[string]int{}
	for i, k := range m.cfg.GroupOrder {
		groupRank[k] = i
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		ri, iOK := groupRank[a]
		rj, jOK := groupRank[b]
		if iOK && jOK {
			return ri < rj
		}
		if iOK != jOK {
			return iOK
		}
		if (a == "") != (b == "") {
			return b == "" // 未定义 stays last until the user drags it
		}
		di, dj := m.GroupDisplay(a), m.GroupDisplay(b)
		if di == dj {
			return a < b
		}
		return di < dj
	})
	out := make([]ViewGroup, 0, len(by))
	for _, k := range keys {
		out = append(out, ViewGroup{Key: k, Name: m.GroupDisplay(k), Views: by[k]})
	}
	return out
}

const ungroupedName = "未定义"

// orderedGroupKeys returns every group key currently in use in the order it
// is displayed (dragged order from groupOrder, then the rest).
func (m *Model) orderedGroupKeys() []string {
	present := map[string]bool{"": false}
	for _, v := range m.views {
		present[m.GroupKey(v)] = true
	}
	out := make([]string, 0, len(present))
	seen := map[string]bool{}
	for _, k := range m.cfg.GroupOrder {
		if k == "" {
			if present[""] && !seen[""] {
				out = append(out, "")
				seen[""] = true
			}
			continue
		}
		if present[k] && !seen[k] {
			out = append(out, k)
			seen[k] = true
		}
	}
	rest := make([]string, 0)
	for k := range present {
		if k != "" && !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		di, dj := m.GroupDisplay(rest[i]), m.GroupDisplay(rest[j])
		if di == dj {
			return rest[i] < rest[j]
		}
		return di < dj
	})
	out = append(out, rest...)
	if present[""] && !seen[""] {
		out = append(out, "")
	}
	return out
}

// orderedTitlesForGroup returns all data view titles of a group (over all
// views, not only the filtered ones) in their current order.
func (m *Model) orderedTitlesForGroup(key string) []string {
	views := make([]DataView, 0)
	for _, v := range m.views {
		if m.GroupKey(v) == key {
			views = append(views, v)
		}
	}
	rank := map[string]int{}
	for i, t := range m.cfg.ViewOrder[key] {
		rank[t] = i
	}
	sort.SliceStable(views, func(i, j int) bool {
		ri, iOK := rank[views[i].Title]
		rj, jOK := rank[views[j].Title]
		switch {
		case iOK && jOK:
			return ri < rj
		case iOK:
			return true
		case jOK:
			return false
		}
		return false
	})
	titles := make([]string, len(views))
	for i, v := range views {
		titles[i] = v.Title
	}
	return titles
}

// canDropDrag accepts group→group and view→view/group drags.
func (m *Model) canDropDrag(source, target gfx.ID) bool {
	if source == target {
		return false
	}
	src, okS := m.dragTargets[source]
	dst, okT := m.dragTargets[target]
	if !okS || !okT {
		return false
	}
	if src.kind == "group" {
		return dst.kind == "group"
	}
	return dst.kind == "view" || dst.kind == "group"
}

// dropDrag applies a sidebar drag: groups reorder in groupOrder; data views
// reorder inside a group, move between groups (updating the manual group),
// or move to the end of a group when dropped on its header.
func (m *Model) dropDrag(source, target gfx.ID) {
	src, okS := m.dragTargets[source]
	dst, okT := m.dragTargets[target]
	if !okS || !okT || source == target {
		return
	}
	if src.kind == "group" && dst.kind == "group" {
		m.moveGroupKey(src.group, dst.group)
		return
	}
	if src.kind == "view" {
		m.moveViewKey(src.title, src.group, dst.kind, dst.group, dst.title)
	}
}

// moveGroupKey moves group src to the position of dst (after it when src
// comes before dst, as the insertion line shows) and saves groupOrder.
func (m *Model) moveGroupKey(src, dst string) {
	if src == dst {
		return
	}
	keys := m.orderedGroupKeys()
	srcIdx, dstIdx := -1, -1
	for i, k := range keys {
		if k == src {
			srcIdx = i
		}
		if k == dst {
			dstIdx = i
		}
	}
	if srcIdx < 0 || dstIdx < 0 {
		return
	}
	after := srcIdx < dstIdx
	keys = append(keys[:srcIdx], keys[srcIdx+1:]...)
	insertAt := -1
	for i, k := range keys {
		if k == dst {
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
	out := make([]string, 0, len(keys)+1)
	out = append(out, keys[:insertAt]...)
	out = append(out, src)
	out = append(out, keys[insertAt:]...)
	cfg := m.cfg
	cfg.GroupOrder = out
	if err := m.persistConfig(cfg); err != nil {
		m.status = "保存分组排序失败: " + err.Error()
	}
}

// moveViewKey moves a view to dstGroup before/after dstTitle (or to the end
// of dstGroup when dstKind is "group"), updates the manual group when it
// crosses groups, saves viewOrder and the group assignment.
func (m *Model) moveViewKey(srcTitle, srcGroup, dstKind, dstGroup, dstTitle string) {
	if srcTitle == "" {
		return
	}
	// Flattened visual order decides before/after: moving down inserts after
	// the target, moving up inserts before it (matches insertion line).
	srcFlat, dstFlat := -1, -1
	flat := 0
	for _, g := range m.orderedGroupKeys() {
		for _, t := range m.orderedTitlesForGroup(g) {
			if t == srcTitle {
				srcFlat = flat
			}
			if dstKind == "view" && t == dstTitle {
				dstFlat = flat
			}
			flat++
		}
	}
	after := dstKind == "group" || (srcFlat >= 0 && dstFlat >= 0 && srcFlat < dstFlat)

	cfg := m.cfg
	groups := make(map[string]string, len(cfg.ViewGroups)+1)
	for k, v := range cfg.ViewGroups {
		groups[k] = v
	}
	orders := make(map[string][]string, len(cfg.ViewOrder)+1)
	for k, v := range cfg.ViewOrder {
		orders[k] = append([]string(nil), v...)
	}
	// Remove from the source group's order.
	if srcGroup != dstGroup {
		trimmed := make([]string, 0, len(orders[srcGroup]))
		for _, t := range orders[srcGroup] {
			if t != srcTitle {
				trimmed = append(trimmed, t)
			}
		}
		if len(trimmed) > 0 {
			orders[srcGroup] = trimmed
		} else {
			delete(orders, srcGroup)
		}
		if dstGroup == "" {
			groups[srcTitle] = ungroupedName
		} else {
			groups[srcTitle] = dstGroup
		}
		cfg.ViewGroups = groups
	}
	// Destination order from the full current order of that group.
	dest := m.orderedTitlesForGroup(dstGroup)
	filtered := make([]string, 0, len(dest))
	for _, t := range dest {
		if t != srcTitle {
			filtered = append(filtered, t)
		}
	}
	insertAt := len(filtered)
	if dstKind == "view" && dstTitle != "" {
		for i, t := range filtered {
			if t == dstTitle {
				insertAt = i
				if after {
					insertAt++
				}
				break
			}
		}
	}
	out := make([]string, 0, len(filtered)+1)
	out = append(out, filtered[:insertAt]...)
	out = append(out, srcTitle)
	out = append(out, filtered[insertAt:]...)
	orders[dstGroup] = out
	cfg.ViewOrder = orders
	if err := m.persistConfig(cfg); err != nil {
		m.status = "保存索引排序失败: " + err.Error()
	}
}

// GroupCollapsed reports whether a sidebar group is folded. Groups start
// folded (collapsed) until the user opens them.
func (m *Model) GroupCollapsed(key string) bool {
	return !m.groupExpanded[key]
}

// groupOpen reports whether a group's views are shown: opened by the user,
// or temporarily opened while filtering the data views.
func (m *Model) groupOpen(key string) bool {
	return !m.GroupCollapsed(key) || strings.TrimSpace(m.viewQuery) != ""
}

// ToggleGroup folds or unfolds a sidebar group.
func (m *Model) ToggleGroup(key string) {
	if m.groupExpanded == nil {
		m.groupExpanded = map[string]bool{}
	}
	m.groupExpanded[key] = !m.groupExpanded[key]
}

// OpenRenameGroup opens the rename dialog for a group; the unmatched 未定义
// group cannot be renamed.
func (m *Model) OpenRenameGroup(key string) {
	if key == "" {
		return
	}
	m.renameGroupKey = key
	m.renameGroupOld = m.GroupDisplay(key)
	m.renameGroupName = m.GroupDisplay(key)
	m.renameGroupErr = ""
	m.renameGroupOpen = true
}

// SaveRenameGroup renames the group in elk.json: manual group assignments
// are rewritten, while an automatic project group gets an alias so every
// data view of that project (including future ones) shows the new name.
func (m *Model) SaveRenameGroup() {
	newName := strings.TrimSpace(m.renameGroupName)
	if newName == "" {
		m.renameGroupErr = "分组名称不能为空"
		return
	}
	key := m.renameGroupKey
	cfg := m.cfg
	groups := make(map[string]string, len(cfg.ViewGroups)+1)
	for k, v := range cfg.ViewGroups {
		groups[k] = v
	}
	aliases := make(map[string]string, len(cfg.GroupAliases)+1)
	for k, v := range cfg.GroupAliases {
		aliases[k] = v
	}
	touchedManual, touchedAuto := false, false
	for _, v := range m.views {
		manual := m.cfg.ViewGroup(v.Title)
		base := manual
		if base == "" {
			base = m.autoGroup(v.Title)
		}
		if base != key {
			continue
		}
		if manual != "" {
			groups[v.Title] = newName
			touchedManual = true
		} else {
			touchedAuto = true
		}
	}
	if touchedAuto {
		aliases[key] = newName
	}
	if !touchedManual && !touchedAuto {
		// No view currently carries it; still rename the configured group.
		if _, ok := groups[key]; ok {
			for title, g := range groups {
				if g == key {
					groups[title] = newName
				}
			}
		} else {
			aliases[key] = newName
		}
	}
	cfg.ViewGroups = groups
	cfg.GroupAliases = aliases
	// Freeze the current group order so renaming never re-sorts the sidebar:
	// the renamed group keeps its slot and every other group stays put.
	current := m.orderedGroupKeys()
	if touchedManual && !touchedAuto {
		for i, k := range current {
			if k == key {
				current[i] = newName
			}
		}
		// Carry the expanded/collapsed state to the renamed group.
		if v, ok := m.groupExpanded[key]; ok {
			delete(m.groupExpanded, key)
			m.groupExpanded[newName] = v
		}
		if order, ok := cfg.ViewOrder[key]; ok {
			orders := make(map[string][]string, len(cfg.ViewOrder)+1)
			for k, v := range cfg.ViewOrder {
				if k != key {
					orders[k] = v
				}
			}
			orders[newName] = order
			cfg.ViewOrder = orders
		}
	}
	cfg.GroupOrder = current
	if err := m.persistConfig(cfg); err != nil {
		m.renameGroupErr = "保存失败: " + err.Error()
		return
	}
	m.renameGroupOpen = false
}

// DisplayName is what the sidebar calls a data view: its note when it has
// one, otherwise its index name (title).
func (m *Model) DisplayName(v DataView) string {
	if note := m.cfg.ViewNote(v.Title); note != "" {
		return note
	}
	return v.Title
}

// ExistingGroups returns the distinct group display names already used,
// sorted.
func (m *Model) ExistingGroups() []string {
	seen := map[string]bool{}
	for _, g := range m.cfg.ViewGroups {
		if g = strings.TrimSpace(g); g != "" {
			seen[g] = true
		}
	}
	for _, v := range m.views {
		if g := m.autoGroup(v.Title); g != "" {
			seen[m.GroupDisplay(g)] = true
		}
	}
	if m.repoIdx != nil {
		for _, p := range m.repoIdx.projects() {
			seen[m.GroupDisplay(p)] = true
		}
	}
	out := make([]string, 0, len(seen))
	for g := range seen {
		out = append(out, g)
	}
	sort.Strings(out)
	return out
}

// GroupChoices returns the group choices for the view editor, always
// including the current value so it is visible in the field.
func (m *Model) GroupChoices(current string) []string {
	choices := m.ExistingGroups()
	current = strings.TrimSpace(current)
	if current == "" || current == ungroupedName {
		return choices
	}
	for _, c := range choices {
		if c == current {
			return choices
		}
	}
	return append([]string{current}, choices...)
}

// OpenViewEditor opens the note/group editor for one data view.
func (m *Model) OpenViewEditor(v DataView) {
	m.noteTitle = v.Title
	m.noteText = m.cfg.ViewNote(v.Title)
	// Show the group currently in effect (manual override or automatic
	// project group / alias), not just the manual override.
	m.noteGroup = m.GroupDisplay(m.GroupKey(v))
	if m.GroupKey(v) == "" {
		m.noteGroup = ""
	}
	m.noteErr = ""
	m.noteOpen = true
}

// SaveViewEditor stores the note and group of the data view in elk.json.
func (m *Model) SaveViewEditor() {
	cfg := m.cfg
	notes := make(map[string]string, len(cfg.ViewNotes)+1)
	for k, v := range cfg.ViewNotes {
		notes[k] = v
	}
	groups := make(map[string]string, len(cfg.ViewGroups)+1)
	for k, v := range cfg.ViewGroups {
		groups[k] = v
	}
	if note := strings.TrimSpace(m.noteText); note == "" {
		delete(notes, m.noteTitle)
	} else {
		notes[m.noteTitle] = note
	}
	if group := strings.TrimSpace(m.noteGroup); group == "" || group == ungroupedName {
		delete(groups, m.noteTitle)
	} else {
		groups[m.noteTitle] = group
	}
	cfg.ViewNotes = notes
	cfg.ViewGroups = groups
	if err := m.persistConfig(cfg); err != nil {
		m.noteErr = "保存失败: " + err.Error()
		return
	}
	m.noteOpen = false
}

// FieldNames returns the selected data view's field names, always including
// the current search field so the default "message" is selectable even when
// the view lacks it.
func (m *Model) FieldNames() []string {
	names := make([]string, 0, len(m.detail.Fields)+1)
	has := false
	for _, f := range m.detail.Fields {
		names = append(names, f.Name)
		if f.Name == m.queryField {
			has = true
		}
	}
	if m.queryField != "" && !has {
		names = append([]string{m.queryField}, names...)
	}
	if len(names) == 0 && m.queryField != "" {
		names = append(names, m.queryField)
	}
	return names
}

// DraftFieldNames returns the choices for the add-filter field picker.
func (m *Model) DraftFieldNames() []string {
	names := m.FieldNames()
	if m.draftField != "" {
		found := false
		for _, n := range names {
			if n == m.draftField {
				found = true
				break
			}
		}
		if !found {
			names = append([]string{m.draftField}, names...)
		}
	}
	return names
}

// hitMessage returns a hit's log message.
func hitMessage(h Hit) string {
	for _, key := range []string{"message", "msg"} {
		if v, ok := h.Source[key]; ok {
			switch t := v.(type) {
			case string:
				if t != "" {
					return t
				}
			default:
				return formatValue(v)
			}
		}
	}
	if v, ok := h.Source["log"]; ok {
		if m, ok := v.(map[string]any); ok {
			if s, ok := m["message"].(string); ok && s != "" {
				return s
			}
		}
	}
	// No message field (access records, for example): show the document's
	// fields compactly so the row still says something useful.
	if raw, err := json.Marshal(h.Source); err == nil && len(raw) > 0 {
		return string(raw)
	}
	return fmt.Sprintf("%v", h.Source)
}

// hitTime formats the hit timestamp in local time.
func hitTime(ts string) string {
	if ts == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
		return t.Local().Format("2006-01-02 15:04:05.000")
	}
	return ts
}

// formatValue renders a source value for display.
func formatValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(raw)
	}
}

// sourceFields returns the hit's top-level fields sorted by name.
func sourceFields(src map[string]any) []string {
	keys := make([]string, 0, len(src))
	for k := range src {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// HitJSON returns the hit source pretty-printed.
func HitJSON(h Hit) string {
	raw, err := json.MarshalIndent(h.Source, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", h.Source)
	}
	return string(raw)
}
