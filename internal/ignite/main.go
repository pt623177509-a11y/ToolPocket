package ignite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/multiselect"
	"github.com/vivaui/viva/ui/textview"

	"toolpocket/internal/skin"
	"toolpocket/internal/tray"
	"toolpocket/internal/uistyle"
)

func init() { runtime.LockOSThread() }

var chevronDownIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(6, 9), gfx.LineTo(12, 15), gfx.LineTo(18, 9),
}}

var chevronRightIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(9, 6), gfx.LineTo(15, 12), gfx.LineTo(9, 18),
}}

var playIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 5), gfx.LineTo(19, 12), gfx.LineTo(7, 19), gfx.ClosePath(),
}}

var stopIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(6, 6), gfx.LineTo(18, 6), gfx.LineTo(18, 18), gfx.LineTo(6, 18), gfx.ClosePath(),
}}

var restartIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(21, 12),
	gfx.CubicTo(21, 16.97, 16.97, 21, 12, 21),
	gfx.CubicTo(7.03, 21, 3, 16.97, 3, 12),
	gfx.CubicTo(3, 7.03, 7.03, 3, 12, 3),
	gfx.CubicTo(14.52, 3, 16.93, 4, 18.74, 5.74),
	gfx.LineTo(21, 8),
	gfx.MoveTo(21, 3), gfx.LineTo(21, 8), gfx.LineTo(16, 8),
}}

// folderIconButton renders one of the compact folder action buttons. It uses
// ButtonBase with an Icon child rather than Button(label).Icon().IconOnly():
// the button would measure the long accessible label and clip the icon.
// applyDragLook paints the source and drop target above each row's own
// background and children, so adjacent rows and list edges cannot cover it.
func applyDragLook(b ui.Box, _ *ui.Theme, source, target, lineBottom bool) ui.Box {
	if target {
		b = b.DrawOver(func(d *ui.DrawContext) {
			uistyle.DrawInsertionLine(d, lineBottom)
		})
	}
	if source {
		b = b.Opacity(uistyle.DragSourceOpacity)
	}
	return b
}

func treeChevronButton(t *ui.Theme, label string, icon gfx.Icon, onClick func()) {
	b := ui.ButtonBase(label).Size(16, 16).Shrink(0).Radius(skin.Radius(4)).Center().Tooltip(label).
		Hover(ui.Look{}.Background(t.Hover))
	b.Children(func() {
		ui.Icon(icon).Size(12, 12).Color(t.Foreground)
	})
	if b.Clicked() {
		ui.After(onClick)
	}
}

func folderIconButton(t *ui.Theme, label string, icon gfx.Icon, tip string, disabled bool, color gfx.Color, onClick func()) {
	b := ui.ButtonBase(label).Size(24, 24).Shrink(0).Radius(skin.Radius(6)).Center().Tooltip(tip)
	if disabled {
		b = b.Disabled(true)
		color = t.MutedForeground
	} else {
		b = b.Hover(ui.Look{}.Background(t.Hover))
	}
	b.Children(func() {
		ui.Icon(icon).Size(16, 16).Color(color)
	})
	if b.Clicked() && !disabled {
		ui.After(onClick)
	}
}

type portConflict struct {
	ServiceName string
	Port        int
	Holder      PortHolder
}

type portCheckState struct {
	Port   int
	Busy   bool
	Holder PortHolder
}

// dragItem is what a sidebar row or group header represents in a drag.
type dragItem struct {
	Kind    string // "group", "folder" or "service"
	Name    string // group or folder name
	Project string // project a folder or service row belongs to
	Svc     Service
	Order   int // visual position among the rows of its own list
}

type scanKey struct {
	Eng  *Engine
	Root string
	Gen  int
}

type scanOut struct {
	Items []importItem
}

type importItem struct {
	Service  Service
	Project  string // source project the candidate was scanned from
	Orig     string // stable label for accessible names
	Sub      string // "project · module" shown muted
	Scripts  []string
	Selected bool
}

// importProjectName is a scanned project and the display name (group) the
// services imported from it will get.
type importProjectName struct {
	Orig string
	Name string
}

type model struct {
	eng             *Engine
	selected        string
	selectedProject string
	expanded        map[string]bool
	query           string
	follow          bool

	logView    textview.View
	logSource  textview.Strings
	logRev     uint64
	logVersion uint64
	logQuery   string
	logSvc     string

	detailTab  string
	sqlView    textview.View
	sqlSource  textview.Strings
	sqlCopy    []string
	sqlRev     uint64
	sqlVersion uint64
	sqlQuery   string
	sqlSvc     string

	toaster ui.Toaster

	tray *tray.Shell

	importOpen     bool
	importRoot     string
	importFilter   string
	importItems    []importItem
	importProjects []importProjectName
	importScanning bool
	importScanned  bool
	scanRoot       string
	scanGen        int
	scanEffect     *ui.EffectState[scanOut, scanKey]

	drag       ui.DragState
	dragItems  map[gfx.ID]dragItem
	groupOrder []string

	selectedFolder string
	hosted         bool // hosted inside ToolPocket, whose own titlebar owns the window buttons

	folderModalOpen    bool
	folderModalMode    string // "new" or "rename"
	folderModalProject string
	folderModalOld     string
	folderModalText    string

	renameOpen bool
	renameFrom string
	renameText string

	removeOpen bool
	removeSvc  Service

	logWrap       bool
	failNoted     map[string]bool
	scrollToError bool

	editOpen       bool
	editSvc        Service
	editPort       string
	editDeps       []string
	editAutoDeps   []string
	editAutoHealth string
	editIsNew      bool
	editGroups     multiselect.State
	groupPicker    *multiselect.Picker
	jdkOptions     []string

	npmScripts  []string
	npmCommands map[string]string
	npmPaths    []string

	portConflictOpen bool
	portConflicts    []portConflict
	pendingStarts    []string
	portChecks       map[string][]portCheckState

	// session UI state
	svcFilter    string
	onlyProblems bool
	split        ui.SplitterState
	splitProj    ui.SplitterState
	wasSplitting bool
	savedFrame   *frameState
	lastFrame    *frameState
	win          *app.Window
	lastTitle    string
	keepServices bool // keep running services when Ignite exits (default on)

	matches        []int
	matchPos       int
	logProblems    bool
	pendingRefresh bool
	logJumpEnd     bool
}

func newModel(eng *Engine) *model {
	m := &model{eng: eng, follow: true, logWrap: true, keepServices: true, failNoted: map[string]bool{}, importRoot: eng.projectsRoot, expanded: map[string]bool{}, portChecks: map[string][]portCheckState{}, detailTab: "日志", dragItems: map[gfx.ID]dragItem{}}
	m.split.Pos = 330
	m.splitProj.Pos = 200
	m.scanEffect = ui.NewEffectKeyed(func(ctx context.Context, key scanKey) (scanOut, error) {
		scanned := key.Eng.ScanProjects(key.Root, key.Eng.existingIDs())
		items := make([]importItem, 0, len(scanned))
		for _, sc := range scanned {
			sub := sc.Sub
			if sub == "" {
				sub = sc.Project + " · " + sc.Service.ModuleName
			}
			items = append(items, importItem{
				Service: sc.Service,
				Project: sc.Project,
				Orig:    sc.Project + "/" + sc.Service.Name,
				Sub:     sub,
				Scripts: sc.Scripts,
			})
		}
		return scanOut{Items: items}, nil
	})
	m.groupPicker = multiselect.New(&m.editGroups)
	m.editGroups.AllowCreate = true
	m.editGroups.MatchCaseInsensitive = true
	m.jdkOptions = []string{""}
	for _, j := range eng.JDKs() {
		m.jdkOptions = append(m.jdkOptions, j.Home)
	}
	m.npmPaths = []string{""}
	for _, o := range eng.NPMs() {
		m.npmPaths = append(m.npmPaths, o.Path)
	}
	m.loadUIState()
	m.ensureSelection()
	return m
}

func (m *model) firstServiceOfGroup(name string) (Service, bool) {
	var javaSvc *Service
	for _, s := range m.eng.Services() {
		if !serviceInGroup(s, name) {
			continue
		}
		if s.isNPM() {
			return s, true
		}
		if javaSvc == nil {
			cp := s
			javaSvc = &cp
		}
	}
	if javaSvc != nil {
		return *javaSvc, true
	}
	return Service{}, false
}

// ensureSelection keeps selectedProject and selected consistent: both exist,
// and the selected service belongs to the selected project.
func (m *model) ensureSelection() {
	svcs := m.eng.Services()
	if len(svcs) == 0 {
		m.selectedProject = ""
		m.selected = ""
		m.selectedFolder = ""
		return
	}
	all := groupServices(svcs)
	m.syncGroupOrder(all)
	sortGroupsByOrder(all, m.groupOrder)
	svc, ok := m.eng.Service(m.selected)
	if !ok {
		m.selected = ""
	} else if m.selectedProject == "" {
		m.selectedProject = groupNameOf(svc)
	}
	found := false
	for _, g := range all {
		if g.name == m.selectedProject {
			found = true
			break
		}
	}
	if !found {
		m.selectedProject = all[0].name
		svc, ok = m.eng.Service(m.selected)
	}
	// A remembered folder that no longer exists falls back to the project.
	if m.selectedFolder != "" && !containsFolder(m.eng.Folders(m.selectedProject), m.selectedFolder) {
		m.selectedFolder = ""
	}
	if !ok || !serviceInGroup(svc, m.selectedProject) {
		if s, ok2 := m.firstServiceOfGroup(m.selectedProject); ok2 {
			m.selected = s.ID
		} else {
			m.selected = ""
		}
	}
}

func (m *model) firstServiceInFolder(project, folder string) (Service, bool) {
	var javaSvc *Service
	for _, s := range m.eng.Services() {
		if !serviceInGroup(s, project) || s.folderInGroup(project) != folder {
			continue
		}
		if s.isNPM() {
			return s, true
		}
		if javaSvc == nil {
			cp := s
			javaSvc = &cp
		}
	}
	if javaSvc != nil {
		return *javaSvc, true
	}
	return Service{}, false
}

func (m *model) toggleProjectCollapsed(name string) {
	expanded, saved := m.expanded[name]
	collapsed := saved && !expanded
	m.expanded[name] = collapsed
	m.saveUIState()
}

type frameState struct {
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

type uiState struct {
	Expanded       map[string]bool `json:"expanded"`
	Selected       string          `json:"selected"`
	SelectedProj   string          `json:"selected_project"`
	DetailTab      string          `json:"detail_tab"`
	Query          string          `json:"query"`
	SvcFilter      string          `json:"service_filter"`
	OnlyProblems   bool            `json:"only_problems"`
	LogNoWrap      bool            `json:"log_no_wrap"`
	SidebarWidth   float32         `json:"sidebar_width"`
	ProjectWidth   float32         `json:"project_width"`
	GroupOrder     []string        `json:"group_order"`
	SelectedFolder string          `json:"selected_folder,omitempty"`
	Frame          *frameState     `json:"frame,omitempty"`
	// KeepServicesOnExit keeps started services running after Ignite exits;
	// missing (older ui.json) means on.
	KeepServicesOnExit *bool `json:"keep_services_on_exit,omitempty"`
}

func (m *model) uiStatePath() string {
	return filepath.Join(m.eng.dataDir, "ui.json")
}

// loadUIState restores the session: expanded groups, selected service, tab,
// search text, sidebar filter/width and the last window frame.
func (m *model) loadUIState() {
	b, err := os.ReadFile(m.uiStatePath())
	if err != nil {
		return
	}
	var st uiState
	if json.Unmarshal(b, &st) != nil {
		return
	}
	if st.Expanded != nil {
		m.expanded = st.Expanded
	}
	if st.DetailTab == "SQL" || st.DetailTab == "日志" {
		m.detailTab = st.DetailTab
	}
	m.query = st.Query
	m.svcFilter = st.SvcFilter
	m.onlyProblems = st.OnlyProblems
	m.logWrap = !st.LogNoWrap
	if st.SidebarWidth >= 220 && st.SidebarWidth <= 620 {
		m.split.Pos = st.SidebarWidth
	}
	if st.ProjectWidth >= 140 && st.ProjectWidth <= 420 {
		m.splitProj.Pos = st.ProjectWidth
	}
	m.selectedProject = st.SelectedProj
	if st.Frame != nil {
		m.savedFrame = st.Frame
	}
	m.groupOrder = st.GroupOrder
	m.selectedFolder = st.SelectedFolder
	if st.KeepServicesOnExit != nil {
		m.keepServices = *st.KeepServicesOnExit
	}
	remapped := false
	if st.Selected != "" {
		sel := st.Selected
		if mapped, ok := m.eng.idRemap[sel]; ok {
			sel = mapped
		}
		if _, ok := m.eng.Service(sel); ok {
			m.selected = sel
			if sel != st.Selected {
				remapped = true
			}
		}
	}
	if remapped {
		m.saveUIState()
	}
}

func (m *model) saveUIState() {
	_ = os.MkdirAll(m.eng.dataDir, 0o755)
	frame := m.lastFrame
	if frame == nil {
		frame = m.savedFrame
	}
	st := uiState{
		Expanded:       m.expanded,
		Selected:       m.selected,
		SelectedProj:   m.selectedProject,
		DetailTab:      m.detailTab,
		Query:          m.query,
		SvcFilter:      m.svcFilter,
		OnlyProblems:   m.onlyProblems,
		LogNoWrap:      !m.logWrap,
		SidebarWidth:   m.split.Pos,
		ProjectWidth:   m.splitProj.Pos,
		GroupOrder:     m.groupOrder,
		SelectedFolder: m.selectedFolder,
		Frame:          frame,
	}
	keep := m.keepServices
	st.KeepServicesOnExit = &keep
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(m.uiStatePath(), b, 0o644)
}

// keepServicesOnExit reports whether quitting Ignite leaves started services
// running; it defaults to true for older ui.json files.
func (m *model) keepServicesOnExit() bool {
	return m.keepServices
}

// onExit saves the session and stops services only when the setting asks for
// it. With the default (keep running) the service processes are left alone and
// the next launch adopts them from running.json.
func (m *model) onExit() {
	m.saveUIState()
	if !m.keepServicesOnExit() {
		m.eng.StopAllSync()
	}
}

// SettingsView is Ignite's own settings page in the shared settings dialog.
func (m *model) SettingsView(t gfx.Theme) {
	ui.Column().Gap(14).Children(func() {
		ui.Column().Gap(6).Children(func() {
			ui.Text("服务运行").FontSize(12).Bold()
			on := m.keepServicesOnExit()
			if ui.Switch(&on, "退出时保留服务运行").Changed() {
				m.keepServices = on
				m.saveUIState()
			}
			ui.Text("关闭 Ignite 或退出 ToolPocket 时，已启动的服务继续运行；再次打开 Ignite 会自动识别并恢复状态与日志。").FontSize(12).Muted()
		})
	})
}

func (m *model) jdkLabel(home string) string {
	if home == "" {
		return "自动（项目配置）"
	}
	for _, j := range m.eng.JDKs() {
		if j.Home == home {
			return j.Name
		}
	}
	return jdkDisplayName(home)
}

func (m *model) npmLabel(path string) string {
	if path == "" {
		return "自动（默认）"
	}
	for _, o := range m.eng.NPMs() {
		if o.Path == path {
			return o.Label
		}
	}
	return path
}

func (m *model) selectProject(name string) {
	m.selectedProject = name
	m.selectedFolder = ""
	if svc, ok := m.eng.Service(m.selected); !ok || !serviceInGroup(svc, name) {
		if s, ok2 := m.firstServiceOfGroup(name); ok2 {
			m.selected = s.ID
			m.resetDetailViews()
		}
	}
	m.saveUIState()
}

func (m *model) selectFolder(project, folder string) {
	if m.selectedProject == project && m.selectedFolder == folder {
		return
	}
	m.selectedProject = project
	m.selectedFolder = folder
	if svc, ok := m.eng.Service(m.selected); !ok || !serviceInGroup(svc, project) || svc.folderInGroup(project) != folder {
		if s, ok2 := m.firstServiceInFolder(project, folder); ok2 {
			m.selected = s.ID
			m.resetDetailViews()
		}
	}
	m.saveUIState()
}

// resetDetailViews clears the log/SQL panes after the selected service changes.
func (m *model) resetDetailViews() {
	m.logSvc = ""
	m.logView = textview.View{}
	m.follow = true
	m.logJumpEnd = true
	m.sqlSvc = ""
	m.sqlView = textview.View{}
}

func (m *model) selectSvc(id string) {
	if m.selected == id {
		return
	}
	if svc, ok := m.eng.Service(id); ok {
		if !serviceInGroup(svc, m.selectedProject) {
			m.selectedProject = groupNameOf(svc)
		}
		if m.selectedFolder != "" && svc.folderInGroup(m.selectedProject) != m.selectedFolder {
			m.selectedFolder = svc.folderInGroup(m.selectedProject)
			if m.selectedFolder != "" && !containsFolder(m.eng.Folders(m.selectedProject), m.selectedFolder) {
				m.selectedFolder = ""
			}
		}
	}
	m.selected = id
	m.resetDetailViews()
	m.saveUIState()
}

// openImport opens the dialog without choosing or scanning a directory: the
// user picks one with 选择目录 (or types a path and presses 扫描).
func (m *model) openImport() {
	m.scanGen++ // cancel any scan still running from a previous open
	m.importOpen = true
	m.importRoot = ""
	m.scanRoot = ""
	m.importItems = nil
	m.importProjects = nil
	m.importFilter = ""
	m.importScanning = false
	m.importScanned = false
}

// startImportScan opens the dialog's scanning state; the actual scan runs in
// the page's scanEffect so the UI stays responsive.
func (m *model) startImportScan() {
	m.scanGen++
	m.importItems = nil
	m.importFilter = ""
	m.importScanning = true
	m.importScanned = false
}

func (m *model) scanImport() {
	m.importRoot = strings.TrimSpace(m.importRoot)
	if m.importRoot == "" {
		m.toaster.Show("请选择工程目录", "点「选择目录」，或在输入框填写目录后点「扫描」", ui.ToastWarning)
		return
	}
	m.scanRoot = m.importRoot
	m.startImportScan()
}

func (m *model) doImport() {
	var add []Service
	for _, it := range m.importItems {
		if !it.Selected {
			continue
		}
		svc := it.Service
		for _, p := range m.importProjects {
			if p.Orig == it.Project && strings.TrimSpace(p.Name) != "" {
				svc.Group = strings.TrimSpace(p.Name)
				break
			}
		}
		if svc.isNPM() {
			svc.ID = serviceID("npm:"+svc.NpmScript, svc.ModuleDir)
			if strings.TrimSpace(svc.Name) == "" {
				svc.Name = filepath.Base(svc.ModuleDir) + " · " + svc.NpmScript
			}
		}
		add = append(add, svc)
	}
	n := m.eng.AddServices(add)
	if n > 0 && m.selected == "" {
		m.selected = add[0].ID
	}
	m.ensureSelection()
	m.saveUIState()
	m.importOpen = false
	m.toaster.Show("已导入", fmt.Sprintf("%d 个服务", n), ui.ToastSuccess)
}

// importVisible reports whether an import item passes the filter box.
func (m *model) importVisible(it importItem) bool {
	q := strings.ToLower(strings.TrimSpace(m.importFilter))
	if q == "" {
		return true
	}
	hay := strings.ToLower(it.Sub + " " + it.Service.Name + " " + it.Service.NpmScript + " " + it.Service.MainClass)
	return strings.Contains(hay, q)
}

func (m *model) openEdit(svc Service) {
	m.editSvc = svc
	m.editIsNew = false
	if svc.Port > 0 {
		m.editPort = strconv.Itoa(svc.Port)
	} else {
		m.editPort = ""
	}
	m.editDeps = normalizeDeps(svc.Deps)
	m.editAutoDeps = m.autoDepsForEdit()
	m.editAutoHealth = m.eng.autoHealthHint(svc)
	if svc.isNPM() {
		m.loadNpmScripts()
	} else {
		m.npmScripts, m.npmCommands = nil, nil
	}
	m.prepareEditGroups(svc)
	m.editOpen = true
}

func (m *model) openAddNpm() {
	m.editSvc = Service{Kind: "npm", CompileMode: "auto"}
	m.editPort = ""
	m.editDeps = nil
	m.editAutoDeps = nil
	m.editAutoHealth = ""
	m.editIsNew = true
	m.prepareEditGroups(m.editSvc)
	m.npmScripts, m.npmCommands = nil, nil
	m.editOpen = true
}

func (m *model) prepareEditGroups(svc Service) {
	groups := m.existingGroupNames()
	options := make([]multiselect.Option, 0, len(groups))
	for _, g := range groups {
		options = append(options, multiselect.Option{Value: g, Label: g})
	}
	m.editGroups.SetOptions(options)
	values := make([]string, 0, len(svc.Groups)+1)
	for _, g := range serviceGroupNames(svc) {
		if g != "未分组" {
			values = append(values, g)
		}
	}
	m.editGroups.SetValues(values)
	m.editGroups.Query = text.Editor{}
	m.editGroups.Open = false
}

// loadNpmScripts reads the scripts of the edit dialog's directory package.json.
func (m *model) loadNpmScripts() {
	dir := strings.TrimSpace(m.editSvc.ModuleDir)
	if dir == "" {
		m.npmScripts, m.npmCommands = nil, nil
		m.toaster.Show("请先选择目录", "请先选择或填写包含 package.json 的目录", ui.ToastWarning)
		return
	}
	names, cmds, err := readPackageScripts(dir)
	if err != nil {
		m.npmScripts, m.npmCommands = nil, nil
		m.toaster.Show("读取 package.json 失败", err.Error(), ui.ToastError)
		return
	}
	// keep a previously chosen script selectable even if it vanished
	if sc := m.editSvc.NpmScript; sc != "" {
		found := false
		for _, n := range names {
			if n == sc {
				found = true
				break
			}
		}
		if !found {
			names = append(names, sc)
		}
	}
	m.npmScripts, m.npmCommands = names, cmds
}

func (m *model) saveEdit() {
	svc := m.editSvc
	svc.Port = 0
	if p := strings.TrimSpace(m.editPort); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 && n < 65536 {
			svc.Port = n
		}
	}
	svc.Name = strings.TrimSpace(svc.Name)
	setServiceGroups(&svc, m.editGroups.Values())
	svc.Profile = strings.TrimSpace(svc.Profile)
	svc.CompileMode = strings.TrimSpace(svc.CompileMode)
	if svc.CompileMode == "" {
		svc.CompileMode = "auto"
	}
	if svc.isNPM() {
		svc.ModuleDir = strings.TrimSpace(svc.ModuleDir)
		if svc.ModuleDir == "" || !isDir(svc.ModuleDir) {
			m.toaster.Show("目录无效", "请填写包含 package.json 的目录", ui.ToastError)
			return
		}
		if svc.NpmScript == "" {
			m.toaster.Show("请选择启动脚本", "点「读取脚本」后在 package.json 的 scripts 中选择", ui.ToastError)
			return
		}
		svc.NpmBin = strings.TrimSpace(svc.NpmBin)
		if svc.NpmBin != "" && !fileExists(svc.NpmBin) {
			m.toaster.Show("npm 路径无效", svc.NpmBin, ui.ToastError)
			return
		}
		if svc.Name == "" {
			svc.Name = filepath.Base(svc.ModuleDir) + " · " + svc.NpmScript
		}
		if m.editIsNew {
			svc.ID = serviceID("npm:"+svc.NpmScript, svc.ModuleDir)
			m.eng.AddServices([]Service{svc})
			m.selectSvc(svc.ID)
		} else {
			m.eng.UpdateService(svc)
		}
		m.editOpen = false
		m.toaster.Show("已保存", svc.Name, ui.ToastSuccess)
		return
	}
	deps := normalizeDeps(m.editDeps)
	for _, d := range deps {
		if !isDir(d) || !fileExists(filepath.Join(d, "pom.xml")) {
			m.toaster.Show("依赖模块无效", d+" 不是包含 pom.xml 的 Maven 目录", ui.ToastError)
			return
		}
	}
	svc.Deps = deps
	svc.HealthURL = strings.TrimSpace(svc.HealthURL)
	if svc.HealthURL != "" {
		cleaned := cleanHealthURL(svc.HealthURL)
		if cleaned == "" {
			m.toaster.Show("可用性检查 URL 无效", "请填写 http(s):// 地址或以 / 开头的路径", ui.ToastError)
			return
		}
		svc.HealthURL = cleaned
	}
	if svc.Name == "" {
		svc.Name = svc.ModuleName
	}
	m.eng.UpdateService(svc)
	m.editOpen = false
	m.toaster.Show("已保存", svc.Name, ui.ToastSuccess)
}

// autoDepsForEdit lists the auto-detected dependency modules that the user has
// not already added manually, so a path is shown once with its primary source.
func (m *model) autoDepsForEdit() []string {
	manual := map[string]bool{}
	for _, d := range normalizeDeps(m.editDeps) {
		manual[filepath.Clean(d)] = true
	}
	var out []string
	for _, d := range m.eng.autoDependencyModules(m.editSvc) {
		if !manual[filepath.Clean(d)] {
			out = append(out, d)
		}
	}
	return out
}

// appendDep adds a chosen directory to the edit dialog's manual dependency list.
func (m *model) appendDep(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	for _, existing := range normalizeDeps(m.editDeps) {
		if filepath.Clean(existing) == filepath.Clean(path) {
			return
		}
	}
	m.editDeps = append(normalizeDeps(m.editDeps), filepath.Clean(path))
}

// removeEditDep drops one manual dependency row from the edit dialog.
func (m *model) removeEditDep(i int) {
	deps := normalizeDeps(m.editDeps)
	if i < 0 || i >= len(deps) {
		return
	}
	deps = append(deps[:i], deps[i+1:]...)
	m.editDeps = deps
	m.editAutoDeps = m.autoDepsForEdit()
}

func autoNpmName(dir, script string) string {
	return filepath.Base(dir) + " · " + script
}

// syncWindowChrome updates the window title and Dock badge when the count of
// running services changes.
func (m *model) syncWindowChrome(running int) {
	title := "Ignite"
	if running > 0 {
		title = fmt.Sprintf("Ignite · %d 个运行中", running)
	}
	if title == m.lastTitle {
		return
	}
	m.lastTitle = title
	if m.win != nil {
		_ = m.win.SetTitle(title)
	}
}

// syncAutoNpmName keeps an auto-generated display name in step with a newly
// chosen npm script; a name the user typed by hand is left alone.
func syncAutoNpmName(name, dir, oldScript, newScript string) string {
	if strings.TrimSpace(name) == "" || name == autoNpmName(dir, oldScript) {
		return autoNpmName(dir, newScript)
	}
	return name
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func (m *model) startGroup(name string) {
	var list []Service
	for _, s := range m.eng.Services() {
		if serviceInGroup(s, name) {
			if st, _ := m.eng.StatusOf(s.ID); !statusActive(st) {
				list = append(list, s)
			}
		}
	}
	m.requestStart(list...)
}

// requestStart checks the services' known ports first. When any is occupied a
// dialog lists the holders and asks whether to end them before starting.
func (m *model) requestStart(svcs ...Service) {
	var conflicts []portConflict
	var toStart []string
	for _, svc := range svcs {
		if st, _ := m.eng.StatusOf(svc.ID); statusActive(st) {
			continue
		}
		toStart = append(toStart, svc.ID)
		for _, p := range m.eng.targetPorts(svc) {
			if h, busy := checkPort(p); busy {
				conflicts = append(conflicts, portConflict{ServiceName: svc.Name, Port: p, Holder: h})
			}
		}
	}
	if len(toStart) == 0 {
		return
	}
	if len(conflicts) > 0 {
		m.portConflicts = conflicts
		m.pendingStarts = toStart
		m.portConflictOpen = true
		return
	}
	for _, id := range toStart {
		m.eng.Start(id)
	}
}

func (m *model) cancelPortConflict() {
	m.portConflictOpen = false
	m.portConflicts = nil
	m.pendingStarts = nil
}

func (m *model) confirmPortConflict() {
	for _, c := range m.portConflicts {
		if c.Holder.PID > 0 {
			if err := killPortHolder(c.Holder); err != nil {
				m.toaster.Show("结束进程失败", err.Error(), ui.ToastError)
				return
			}
		}
	}
	ids := m.pendingStarts
	m.cancelPortConflict()
	for _, id := range ids {
		m.eng.Start(id)
	}
}

// checkServicePorts refreshes the port occupancy result shown for svc.
func (m *model) checkServicePorts(svc Service) {
	ports := m.eng.targetPorts(svc)
	if len(ports) == 0 {
		m.toaster.Show("没有已知端口", "请先在「编辑」里填写端口，或先启动一次", ui.ToastWarning)
		return
	}
	out := make([]portCheckState, 0, len(ports))
	for _, p := range ports {
		h, busy := checkPort(p)
		out = append(out, portCheckState{Port: p, Busy: busy, Holder: h})
	}
	m.portChecks[svc.ID] = out
}

func (m *model) killCheckedHolder(svcID string, port int) {
	for _, ck := range m.portChecks[svcID] {
		if ck.Port != port || !ck.Busy {
			continue
		}
		if err := killPortHolder(ck.Holder); err != nil {
			m.toaster.Show("结束进程失败", err.Error(), ui.ToastError)
		} else {
			m.toaster.Show("已结束占用进程", fmt.Sprintf("端口 %d · %s", port, ck.Holder.describe()), ui.ToastSuccess)
		}
	}
	if svc, ok := m.eng.Service(svcID); ok {
		m.checkServicePorts(svc)
	}
}

func (m *model) stopGroup(name string) {
	for _, s := range m.eng.Services() {
		if serviceInGroup(s, name) {
			m.eng.Stop(s.ID)
		}
	}
}

// folderServices lists the services of one folder in a project.
func (m *model) folderServices(project, folder string) []Service {
	var out []Service
	for _, s := range m.eng.Services() {
		if serviceInGroup(s, project) && s.folderInGroup(project) == folder {
			out = append(out, s)
		}
	}
	return out
}

const folderRestartLabel = "参与文件夹批量重启"
const folderRestartTip = "重启该文件夹中已勾选且正在运行或启动中的服务；启动中会先停止再启动"

func canRestartInFolder(s Service, st Status) bool {
	return s.FolderRestart && (st == StatusRunning || st == StatusStarting)
}

func (m *model) folderRestartTargets(project, folder string) []Service {
	var out []Service
	for _, s := range m.folderServices(project, folder) {
		if st, _ := m.eng.StatusOf(s.ID); canRestartInFolder(s, st) {
			out = append(out, s)
		}
	}
	return out
}

func (m *model) startFolder(project, folder string) {
	var list []Service
	for _, s := range m.folderServices(project, folder) {
		if st, _ := m.eng.StatusOf(s.ID); !statusActive(st) {
			list = append(list, s)
		}
	}
	m.requestStart(list...)
}

func (m *model) stopFolder(project, folder string) {
	for _, s := range m.folderServices(project, folder) {
		m.eng.Stop(s.ID)
	}
}

func (m *model) restartFolder(project, folder string) {
	for _, s := range m.folderRestartTargets(project, folder) {
		m.eng.Restart(s.ID)
	}
}

func (m *model) projectRestartTargets(project string) []Service {
	var out []Service
	for _, s := range m.eng.Services() {
		if !serviceInGroup(s, project) {
			continue
		}
		if st, _ := m.eng.StatusOf(s.ID); canRestartInFolder(s, st) {
			out = append(out, s)
		}
	}
	return out
}

func (m *model) restartProject(project string) {
	for _, s := range m.projectRestartTargets(project) {
		m.eng.Restart(s.ID)
	}
}

// syncLog rebuilds the textview source from the service's log buffer when new
// output arrived, the service changed or the search query changed.
func (m *model) syncLog(id string) {
	r := m.eng.Runtime(id)
	rev := r.Revision()
	if m.logSvc == id && m.logRev == rev && m.logQuery == m.query && m.logProblems == m.onlyProblems && m.logSource != nil {
		return
	}
	if m.logSvc == id && (m.logQuery != m.query || m.logProblems != m.onlyProblems) {
		m.pendingRefresh = true
	}
	lines := r.Lines()
	out := make(textview.Strings, 0, len(lines))
	for _, l := range lines {
		if m.onlyProblems && !strings.Contains(l, "ERROR") && !strings.Contains(l, "WARN") {
			continue
		}
		out = append(out, l)
	}
	m.logSource = out
	m.logRev = rev
	m.logQuery = m.query
	m.logProblems = m.onlyProblems
	m.logSvc = id
	m.logVersion++
	m.matches = computeMatches(out, m.query)
	m.matchPos = 0
}

// computeMatches lists the source lines containing query (case-insensitive).
func computeMatches(lines []string, query string) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var out []int
	for i, l := range lines {
		if strings.Contains(strings.ToLower(l), q) {
			out = append(out, i)
		}
	}
	return out
}

// activeView is the text view of the tab currently shown.
func (m *model) activeView() *textview.View {
	if m.detailTab == "SQL" {
		return &m.sqlView
	}
	return &m.logView
}

// jumpMatch moves the search position by dir (+1 / -1, wrapping) and scrolls
// the active view to that match.
func (m *model) jumpMatch(dir int) {
	if len(m.matches) == 0 {
		return
	}
	m.matchPos = (m.matchPos + dir + len(m.matches)) % len(m.matches)
	m.activeView().ScrollTo(m.matches[m.matchPos])
}

// syncSQL rebuilds the SQL view's lines from the service's captured MyBatis
// statements (parameters substituted, newest last).
func (m *model) syncSQL(id string) {
	r := m.eng.Runtime(id)
	rev := r.SQLRevision()
	if m.sqlSvc == id && m.sqlRev == rev && m.sqlQuery == m.query && m.sqlSource != nil {
		return
	}
	if m.sqlSvc == id && m.sqlQuery != m.query {
		m.pendingRefresh = true
	}
	entries := r.SQLs()
	svcName := ""
	if svc, ok := m.eng.Service(id); ok {
		svcName = svc.Name
	}
	out := make(textview.Strings, 0, len(entries))
	copyLines := make([]string, 0, len(entries))
	for _, e := range entries {
		sql := strings.TrimSpace(strings.ReplaceAll(e.SQL, "\n", " "))
		line := "[" + e.Time.Format("15:04:05") + "] "
		// "服务名.方法名: SQL"
		switch {
		case svcName != "" && e.Method != "":
			line += svcName + "." + e.Method + ": "
		case e.Method != "":
			line += e.Method + ": "
		case svcName != "":
			line += svcName + ": "
		}
		line += sql
		if e.Total >= 0 {
			line += fmt.Sprintf("    -- rows: %d", e.Total)
		}
		out = append(out, line)
		copyLines = append(copyLines, sql)
	}
	m.sqlSource = out
	m.sqlCopy = copyLines
	m.sqlRev = rev
	m.sqlQuery = m.query
	m.sqlSvc = id
	m.sqlVersion++
	m.matches = computeMatches(out, m.query)
	m.matchPos = 0
}

// copySQL puts one statement on the clipboard.
func (m *model) copySQL(n int) {
	if n < 0 || n >= len(m.sqlCopy) {
		return
	}
	if err := app.SetClipboardText(m.sqlCopy[n]); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	m.toaster.Show("已复制 SQL", "", ui.ToastSuccess)
}

// copyAllSQL puts every statement currently shown in the SQL tab on the
// clipboard, one per line.
func (m *model) copyAllSQL() {
	if len(m.sqlCopy) == 0 {
		m.toaster.Show("没有 SQL 可复制", "", ui.ToastWarning)
		return
	}
	if err := app.SetClipboardText(strings.Join(m.sqlCopy, "\n")); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	m.toaster.Show("已复制 SQL", fmt.Sprintf("%d 条", len(m.sqlCopy)), ui.ToastSuccess)
}

// copyText puts text on the clipboard with a toast naming what was copied.
func (m *model) copyText(text, what string) {
	if err := app.SetClipboardText(text); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	m.toaster.Show("已复制"+what, "", ui.ToastSuccess)
}

func safeFileName(s string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_")
	return r.Replace(strings.TrimSpace(s))
}

// exportLog writes what the active tab currently shows to a file the user picks.
func (m *model) exportLog(svc Service) {
	var lines []string
	sqlTab := !svc.isNPM() && m.detailTab == "SQL"
	if sqlTab {
		lines = m.sqlSource
	} else {
		lines = m.logSource
	}
	suggested := safeFileName(svc.Name) + ".log"
	if suggested == ".log" {
		suggested = "service.log"
	}
	path, err := app.SaveFile(app.SaveFileOptions{Title: "导出日志", SuggestedName: suggested, DefaultExtension: "log"})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			m.toaster.Show("导出失败", err.Error(), ui.ToastError)
		}
		return
	}
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		m.toaster.Show("导出失败", err.Error(), ui.ToastError)
		return
	}
	m.toaster.Show("已导出", path, ui.ToastSuccess)
}

// startCommandText is a copyable shell command that launches the service the
// way the launcher does (best effort; uses the cached classpath when present).
func (e *Engine) startCommandText(svc Service) string {
	return e.startCommandTextFor(runtime.GOOS, svc)
}

func (e *Engine) startCommandTextFor(goos string, svc Service) string {
	cp := "<classpath>"
	rt := e.Runtime(svc.ID)
	rt.mu.Lock()
	if rt.classpath != "" {
		cp = rt.classpath
	}
	rt.mu.Unlock()
	if goos == "windows" {
		var b strings.Builder
		b.WriteString("cd /d " + quoteCmdToken(svc.ModuleDir) + "\n")
		if svc.isNPM() {
			b.WriteString(quoteCmdToken(e.npmPathFor(svc)) + " run " + quoteCmdToken(svc.NpmScript))
			return b.String()
		}
		if svc.Profile != "" {
			b.WriteString(`set "PROFILES_ACTIVE=` + svc.Profile + `"` + "\n")
		}
		if svc.JDK != "" {
			b.WriteString(`set "JAVA_HOME=` + svc.JDK + `"` + "\n")
		}
		b.WriteString(quoteCmdToken(javaExecutableFor(goos, svc.JDK)))
		if strings.TrimSpace(svc.VMOptions) != "" {
			b.WriteString(" " + strings.TrimSpace(svc.VMOptions))
		}
		b.WriteString(" -cp " + quoteCmdToken(cp) + " " + svc.MainClass)
		return b.String()
	}
	var b strings.Builder
	b.WriteString("cd " + shellQuote(svc.ModuleDir) + "\n")
	if svc.isNPM() {
		b.WriteString(shellQuote(e.npmPathFor(svc)) + " run " + shellQuote(svc.NpmScript))
		return b.String()
	}
	if svc.Profile != "" {
		b.WriteString("PROFILES_ACTIVE=" + shellQuote(svc.Profile) + " ")
	}
	if svc.JDK != "" {
		b.WriteString("JAVA_HOME=" + shellQuote(svc.JDK) + " ")
	}
	java := javaExecutableFor(goos, svc.JDK)
	b.WriteString(shellQuote(java))
	if strings.TrimSpace(svc.VMOptions) != "" {
		b.WriteString(" " + strings.TrimSpace(svc.VMOptions))
	}
	b.WriteString(" -cp " + shellQuote(cp) + " " + svc.MainClass)
	return b.String()
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func openURL(url string) {
	_ = app.OpenURL(url)
}

// openPath reveals a directory in the file manager or opens a file with its
// default application. RevealPath can wait for the file manager, so it runs
// away from the window thread; callers may wait on the returned channel.
func openPath(path string) <-chan struct{} {
	done := make(chan struct{})
	path = strings.TrimSpace(path)
	if path == "" {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			_ = app.OpenPath(path)
			return
		}
		_ = app.RevealPath(path)
	}()
	return done
}

func indexFoldASCII(s, sub string) int {
	if sub == "" {
		return -1
	}
	n := len(sub)
	for i := 0; i+n <= len(s); i++ {
		ok := true
		for j := 0; j < n; j++ {
			a, b := s[i+j], sub[j]
			if 'A' <= a && a <= 'Z' {
				a += 'a' - 'A'
			}
			if 'A' <= b && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

func statusColor(t *ui.Theme, st Status) gfx.Color {
	switch st {
	case StatusRunning:
		return t.Success
	case StatusFailed:
		return t.Danger
	case StatusCompiling, StatusStarting, StatusStopping:
		return t.Warning
	default:
		return t.MutedForeground
	}
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

type group struct {
	name string
	svcs []Service
}

func groupNameOf(s Service) string {
	return serviceGroupNames(s)[0]
}

// syncGroupOrder keeps m.groupOrder holding every current group once.
func (m *model) syncGroupOrder(all []group) {
	present := map[string]bool{}
	for _, g := range all {
		present[g.name] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(all))
	for _, n := range m.groupOrder {
		if present[n] && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, g := range all {
		if !seen[g.name] {
			seen[g.name] = true
			out = append(out, g.name)
		}
	}
	m.groupOrder = out
}

func sortGroupsByOrder(groups []group, order []string) {
	pos := map[string]int{}
	for i, n := range order {
		pos[n] = i
	}
	sort.SliceStable(groups, func(i, j int) bool {
		pi, oki := pos[groups[i].name]
		pj, okj := pos[groups[j].name]
		if !oki || !okj {
			return false
		}
		return pi < pj
	})
}

func indexOfName(list []string, name string) int {
	for i, n := range list {
		if n == name {
			return i
		}
	}
	return -1
}

// canDrop allows groups onto groups, folders onto folders of the same project,
// and service rows onto any other service of the same project.
func (m *model) canDrop(source, target gfx.ID) bool {
	s, ok1 := m.dragItems[source]
	t, ok2 := m.dragItems[target]
	if !ok1 || !ok2 || source == target {
		return false
	}
	switch s.Kind {
	case "group":
		return t.Kind == "group"
	case "folder":
		return t.Kind == "folder" && s.Project == t.Project && s.Name != t.Name
	case "service":
		return t.Kind == "service" && s.Project == t.Project
	}
	return false
}

// dropItem applies a drop that reorders groups, folders or service rows.
func (m *model) dropItem(source, target gfx.ID) {
	s, ok1 := m.dragItems[source]
	t, ok2 := m.dragItems[target]
	if !ok1 || !ok2 || !m.canDrop(source, target) {
		return
	}
	switch s.Kind {
	case "group":
		after := indexOfName(m.groupOrder, s.Name) < indexOfName(m.groupOrder, t.Name)
		m.reorderGroup(s.Name, t.Name, after)
	case "folder":
		list := m.eng.Folders(s.Project)
		after := indexOfName(list, s.Name) < indexOfName(list, t.Name)
		m.reorderFolder(s.Project, s.Name, t.Name, after)
	case "service":
		if s.Svc.folderInGroup(s.Project) == t.Svc.folderInGroup(t.Project) {
			ids := m.projectFolderIDs(s.Project, s.Svc.folderInGroup(s.Project))
			m.reorderServices(s.Svc, t.Svc, s.Project, slices.Index(ids, s.Svc.ID) < slices.Index(ids, t.Svc.ID))
		} else {
			m.moveServiceBeside(s.Svc, t.Svc, s.Project)
		}
	}
}

func insertMoved[T comparable](list []T, dragged, target T, after bool) ([]T, bool) {
	di, ti := slices.Index(list, dragged), slices.Index(list, target)
	if di < 0 || ti < 0 || di == ti {
		return list, false
	}
	item := list[di]
	if di < ti {
		ti--
	}
	rest := slices.Delete(slices.Clone(list), di, di+1)
	if after {
		ti++
	}
	out := make([]T, 0, len(rest)+1)
	out = append(out, rest[:ti]...)
	out = append(out, item)
	out = append(out, rest[ti:]...)
	return out, true
}

func (m *model) projectFolderIDs(project, folder string) []string {
	folder = normalizeFolder(folder)
	var ids []string
	for _, s := range m.eng.Services() {
		if serviceInGroup(s, project) && s.folderInGroup(project) == folder {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

func (m *model) moveServiceToFolder(svc Service, project, folder string) {
	if !serviceInGroup(svc, project) {
		return
	}
	m.eng.MoveServiceToFolderInGroup(svc.ID, project, folder)
}

func (m *model) moveServiceBeside(dragSvc, targetSvc Service, project string) {
	m.eng.MoveServiceToFolderInGroup(dragSvc.ID, project, targetSvc.folderInGroup(project))
	updated, ok := m.eng.Service(dragSvc.ID)
	if !ok {
		return
	}
	m.reorderServices(updated, targetSvc, project, true)
}

func (m *model) reorderServices(dragSvc, targetSvc Service, project string, after bool) {
	ids, ok := insertMoved(m.projectFolderIDs(project, dragSvc.folderInGroup(project)), dragSvc.ID, targetSvc.ID, after)
	if !ok {
		return
	}
	m.eng.ReorderServices(ids)
}

func (m *model) reorderGroup(dragName, targetName string, after bool) {
	list, ok := insertMoved(m.groupOrder, dragName, targetName, after)
	if !ok {
		return
	}
	m.groupOrder = list
	m.saveUIState()
}

func (m *model) openRemove(svc Service) {
	m.removeSvc = svc
	m.removeOpen = true
}

func (m *model) confirmRemove() {
	svc := m.removeSvc
	if st, _ := m.eng.StatusOf(svc.ID); statusActive(st) {
		m.eng.Stop(svc.ID)
	}
	m.eng.RemoveService(svc.ID)
	delete(m.failNoted, svc.ID)
	m.ensureSelection()
	m.saveUIState()
	m.removeOpen = false
	m.toaster.Show("已移除", svc.Name, ui.ToastSuccess)
}

func (m *model) openRenameGroup(name string) {
	m.renameFrom = name
	m.renameText = name
	m.renameOpen = true
}

func (m *model) openNewFolder(project string) {
	m.folderModalOpen = true
	m.folderModalMode = "new"
	m.folderModalProject = project
	m.folderModalOld = ""
	m.folderModalText = ""
}

func (m *model) openRenameFolder(project, folder string) {
	m.folderModalOpen = true
	m.folderModalMode = "rename"
	m.folderModalProject = project
	m.folderModalOld = folder
	m.folderModalText = folder
}

func (m *model) saveFolderModal() {
	project := m.folderModalProject
	name := normalizeFolder(m.folderModalText)
	if name == "" {
		m.toaster.Show("文件夹名不能为空", "", ui.ToastWarning)
		return
	}
	if name == rootFolderTitle {
		m.toaster.Show("文件夹名不可用", "「"+rootFolderTitle+"」是保留名称", ui.ToastWarning)
		return
	}
	if m.folderModalMode == "new" {
		if !m.eng.AddFolder(project, name) {
			m.toaster.Show("文件夹已存在", name, ui.ToastWarning)
			return
		}
		m.folderModalOpen = false
		m.saveUIState()
		m.toaster.Show("已新建文件夹", name, ui.ToastSuccess)
		return
	}
	old := m.folderModalOld
	if name == old {
		m.folderModalOpen = false
		return
	}
	if !m.eng.RenameFolder(project, old, name) {
		m.toaster.Show("文件夹已存在", name, ui.ToastWarning)
		return
	}
	if m.selectedProject == project && m.selectedFolder == old {
		m.selectedFolder = name
	}
	m.folderModalOpen = false
	m.saveUIState()
	m.toaster.Show("已重命名", name, ui.ToastSuccess)
}

func (m *model) deleteFolder(project, folder string) {
	if !m.eng.RemoveFolder(project, folder) {
		return
	}
	if m.selectedProject == project && m.selectedFolder == folder {
		m.selectedFolder = ""
	}
	m.saveUIState()
	m.toaster.Show("已删除文件夹", folder, ui.ToastSuccess)
}

func (m *model) reorderFolder(project, dragName, targetName string, after bool) {
	list, ok := insertMoved(m.eng.Folders(project), dragName, targetName, after)
	if !ok {
		return
	}
	m.eng.ReorderFolders(project, list)
}

func (m *model) saveRenameGroup() {
	oldName := m.renameFrom
	newName := strings.TrimSpace(m.renameText)
	if newName == "" {
		m.toaster.Show("项目名不能为空", "", ui.ToastWarning)
		return
	}
	if newName != oldName {
		m.eng.RenameGroup(oldName, newName)
		if v, ok := m.expanded[oldName]; ok {
			delete(m.expanded, oldName)
			m.expanded[newName] = v
		}
		for i, n := range m.groupOrder {
			if n == oldName {
				m.groupOrder[i] = newName
			}
		}
		if m.selectedProject == oldName {
			m.selectedProject = newName
		}
		m.saveUIState()
	}
	m.renameOpen = false
	m.toaster.Show("已重命名", newName, ui.ToastSuccess)
}

func groupServices(svcs []Service) []group {
	var groups []group
	idx := map[string]int{}
	for _, s := range svcs {
		for _, g := range serviceGroupNames(s) {
			i, ok := idx[g]
			if !ok {
				i = len(groups)
				idx[g] = i
				groups = append(groups, group{name: g})
			}
			groups[i].svcs = append(groups[i].svcs, s)
		}
	}
	return groups
}

func (m *model) page() {
	t := ui.PageTheme()
	if m.split.Dragging() || m.splitProj.Dragging() {
		m.wasSplitting = true
	} else if m.wasSplitting {
		m.wasSplitting = false
		m.saveUIState()
	}
	svcs := m.eng.Services()
	runningTotal := 0
	for _, s := range svcs {
		if st, _ := m.eng.StatusOf(s.ID); st == StatusRunning {
			runningTotal++
		}
	}
	m.syncWindowChrome(runningTotal)
	allGroups := groupServices(svcs)
	m.syncGroupOrder(allGroups)
	sortGroupsByOrder(allGroups, m.groupOrder)
	groups := allGroups
	filterQ := strings.ToLower(strings.TrimSpace(m.svcFilter))
	var gSel *group
	for i := range groups {
		if groups[i].name == m.selectedProject {
			gSel = &groups[i]
			break
		}
	}
	if gSel == nil && len(groups) > 0 {
		gSel = &groups[0]
	}
	var svcList []Service
	if gSel != nil {
		svcList = gSel.svcs
	}
	selectedFolder := ""
	if gSel != nil && m.selectedFolder != "" && containsFolder(m.eng.Folders(gSel.name), m.selectedFolder) {
		selectedFolder = m.selectedFolder
	}
	if selectedFolder != "" {
		inFolder := make([]Service, 0, len(svcList))
		for _, s := range svcList {
			if s.folderInGroup(gSel.name) == selectedFolder {
				inFolder = append(inFolder, s)
			}
		}
		svcList = inFolder
	}
	shown := svcList
	if filterQ != "" {
		shown = make([]Service, 0, len(svcList))
		for _, s := range svcList {
			hay := strings.ToLower(s.Name + " " + serviceGroupsText(s) + " " + s.ModuleName + " " + s.MainClass + " " + s.NpmScript + " " + s.Kind)
			if strings.Contains(hay, filterQ) {
				shown = append(shown, s)
			}
		}
	}
	filtering := filterQ != ""
	// macOS 的窗口按钮在左侧栏内；Windows 的窗口按钮在窗口最右侧。
	leading, _ := ui.TitlebarInsets()
	titleLeft := max(16, leading+6)
	if m.hosted {
		titleLeft = 16
	}
	// 侧栏需要同时容纳项目操作按钮、名称和计数，缩窄时也不裁切。
	projectMinWidth := titleLeft + 164
	if m.tray != nil {
		projectMinWidth += 34 // 独立版还需要为设置齿轮留位。
	}
	// island layout: same outer padding, gap, radius and shadow as the other
	// pages of the suite.
	drawSplit := func(b ui.Box, st *ui.SplitterState) {
		b.Draw(func(d *ui.DrawContext) {
			// cover the built-in hairline; show a subtle bar only on hover/drag
			d.Canvas.Fill(ui.Rect{X: d.Rect.X - 4, Y: d.Rect.Y, Width: d.Rect.Width + 8, Height: d.Rect.Height}, t.Background)
			if d.State.Hovered || d.State.Pressed || st.Dragging() {
				barW := float32(3)
				x := d.Rect.X + (d.Rect.Width-barW)/2
				d.Canvas.Rounded(ui.Rect{X: x, Y: d.Rect.Y + 16, Width: barW, Height: d.Rect.Height - 32}, 2, t.Border)
			}
		})
	}
	ui.Column().Fill().Background(t.Background).Children(func() {
		ui.Row().Grow(1).FillWidth().Pad(skin.IslandPad()).Children(func() {
			m.dragItems = map[gfx.ID]dragItem{}
			// col 1: projects (groups)
			ui.Column().Width(max(projectMinWidth, m.splitProj.Pos)).FillHeight().Background(t.Card).Radius(skin.IslandRadius()).Border(1, t.Border).Shadow(skin.Shadow()).Clip().Children(func() {
				ui.Row().FillWidth().Height(38).PadLeft(titleLeft).PadRight(10).Gap(6).Items(ui.Center).MovesWindow().Children(func() {
					ui.Text("Ignite").FontSize(13).Bold()
					ui.Spacer()
					if ui.Button("添加 npm 服务").XSmall().Outline().Tooltip("添加 npm 服务").Children(func() {
						ui.Text("+ npm").FontSize(12)
					}).Clicked() {
						m.openAddNpm()
					}
					if ui.Button("导入服务").XSmall().Primary().Tooltip("从 IDEA 工程导入服务").Children(func() {
						ui.Text("导入").FontSize(12)
					}).Clicked() {
						m.openImport()
					}
					if m.tray != nil {
						m.tray.GearButton(*t)
					}
				})
				if len(groups) == 0 {
					ui.Column().Fill().Center().Pad(16).Gap(8).Children(func() {
						ui.Text("还没有项目").Muted()
						ui.Text("点击上方「导入」添加").FontSize(12).Muted()
					})
					return
				}
				ui.Scroll().Grow(1).FillWidth().PadY(4).Children(func() {
					for gi, g := range groups {
						g := g
						running, activeCount, restartableCount := 0, 0, 0
						for _, s := range g.svcs {
							st, _ := m.eng.StatusOf(s.ID)
							if st == StatusRunning {
								running++
							}
							if statusActive(st) {
								activeCount++
							}
							if canRestartInFolder(s, st) {
								restartableCount++
							}
						}
						bg := t.Card
						selected := gSel != nil && g.name == gSel.name && m.selectedFolder == ""
						if selected {
							bg = t.Selection
						}
						folders := m.eng.Folders(g.name)
						expanded, saved := m.expanded[g.name]
						projectCollapsed := saved && !expanded
						ui.Key("proj-" + g.name)
						pid := ui.ID()
						m.dragItems[pid] = dragItem{Kind: "group", Name: g.name, Order: gi}
						row := ui.Row().FillWidth().PadY(6).PadLeft(6).PadRight(8).Gap(4).Items(ui.Center).
							Radius(skin.Radius(6)).MarginX(6).Background(bg).
							Hit(pid, "选择项目 "+g.name).
							DragSource(&m.drag).
							DropTarget(&m.drag, m.canDrop, m.dropItem)
						dragging := m.drag.Dragging()
						targeted := dragging && m.drag.Target() == pid
						if !selected && !targeted {
							row = row.Hover(ui.Look{}.Background(t.Hover))
						}
						lineBottom := true
						if src, ok := m.dragItems[m.drag.Source()]; targeted && ok && src.Kind == "group" {
							lineBottom = src.Order < gi
						}
						row = applyDragLook(row, t, dragging && m.drag.Source() == pid, targeted, lineBottom)
						row = row.Children(func() {
							if len(folders) > 0 {
								chevron, arrowLabel := chevronDownIcon, "折叠项目 "+g.name
								if projectCollapsed {
									chevron, arrowLabel = chevronRightIcon, "展开项目 "+g.name
								}
								treeChevronButton(t, arrowLabel, chevron, func() {
									m.toggleProjectCollapsed(g.name)
								})
							} else {
								ui.Row().Size(16, 16)
							}
							ui.Text(g.name).FontSize(13).Grow(1).Ellipsis()
							if activeCount > 0 {
								ui.Text(fmt.Sprintf("%d/%d", running, len(g.svcs))).FontSize(11).Color(t.Success)
							} else {
								ui.Text(strconv.Itoa(len(g.svcs))).FontSize(11).Muted()
							}
						})
						if row.Clicked() {
							m.selectProject(g.name)
						}
						ui.ContextMenu(row, func(menu *ui.MenuItems) {
							if menu.Item("新建文件夹…").Clicked() {
								ui.After(func() { m.openNewFolder(g.name) })
							}
							if menu.Item("重命名…").Clicked() {
								ui.After(func() { m.openRenameGroup(g.name) })
							}
							menu.Separator()
							if menu.Item("启动组").Clicked() {
								ui.After(func() { m.startGroup(g.name) })
							}
							if menu.Item("停止组").Clicked() {
								ui.After(func() { m.stopGroup(g.name) })
							}
							if menu.Item("重启组").Disabled(restartableCount == 0).Clicked() {
								ui.After(func() { m.restartProject(g.name) })
							}
						})
						if projectCollapsed {
							continue
						}
						for fi, folder := range folders {
							folder := folder
							ui.Key("fold-" + g.name + "/" + folder)
							fSvcs := m.folderServices(g.name, folder)
							fRunning, fActive, fInactive, fRestartable := 0, 0, 0, 0
							for _, s := range fSvcs {
								st, _ := m.eng.StatusOf(s.ID)
								if st == StatusRunning {
									fRunning++
								}
								if statusActive(st) {
									fActive++
								} else {
									fInactive++
								}
								if canRestartInFolder(s, st) {
									fRestartable++
								}
							}
							empty := len(fSvcs) == 0
							fSelected := gSel != nil && g.name == gSel.name && selectedFolder == folder
							fbg := t.Card
							if fSelected {
								fbg = t.Selection
							}
							fid := ui.ID()
							m.dragItems[fid] = dragItem{Kind: "folder", Name: folder, Project: g.name, Order: fi}
							frow := ui.Row().FillWidth().PadY(4).PadLeft(34).PadRight(8).Gap(2).Items(ui.Center).
								Radius(skin.Radius(6)).MarginX(6).Background(fbg).
								Hit(fid, "选择文件夹 "+folder).
								DragSource(&m.drag).
								DropTarget(&m.drag, m.canDrop, m.dropItem).
								Draw(func(d *ui.DrawContext) {
									// 竖线对齐项目名称文字下方，标示文件夹属于该项目；最后一项用圆角弯钩收尾。
									uistyle.TreeGuide(d, d.Rect.X+26, d.Rect.X+32, fi < len(folders)-1, t.Border)
								})
							fDragging := m.drag.Dragging()
							fTargeted := fDragging && m.drag.Target() == fid
							if !fSelected && !fTargeted {
								frow = frow.Hover(ui.Look{}.Background(t.Hover))
							}
							fLineBottom := true
							if src, ok := m.dragItems[m.drag.Source()]; fTargeted && ok && src.Kind == "folder" && src.Project == g.name {
								fLineBottom = src.Order < fi
							}
							frow = applyDragLook(frow, t, fDragging && m.drag.Source() == fid, fTargeted, fLineBottom)
							frow = frow.Children(func() {
								ui.Text(folder).FontSize(13).Grow(1).Basis(0).Ellipsis()
								if fActive > 0 {
									ui.Text(fmt.Sprintf("%d/%d", fRunning, len(fSvcs))).FontSize(11).Color(t.Success)
								} else {
									ui.Text(strconv.Itoa(len(fSvcs))).FontSize(11).Muted()
								}
								folderIconButton(t, "启动文件夹 "+folder, playIcon, "启动组：启动该文件夹全部服务",
									empty || fInactive == 0, t.Success, func() { m.startFolder(g.name, folder) })
								folderIconButton(t, "停止文件夹 "+folder, stopIcon, "停止组：停止该文件夹全部服务",
									fActive == 0, t.Foreground, func() { m.stopFolder(g.name, folder) })
								folderIconButton(t, "重启文件夹 "+folder, restartIcon, folderRestartTip,
									fRestartable == 0, t.Foreground, func() { m.restartFolder(g.name, folder) })
							})
							if frow.Clicked() {
								m.selectFolder(g.name, folder)
							}
							ui.ContextMenu(frow, func(menu *ui.MenuItems) {
								if menu.Item("启动组").Disabled(empty || fInactive == 0).Clicked() {
									ui.After(func() { m.startFolder(g.name, folder) })
								}
								if menu.Item("停止组").Disabled(fActive == 0).Clicked() {
									ui.After(func() { m.stopFolder(g.name, folder) })
								}
								if menu.Item("重启组").Disabled(fRestartable == 0).Clicked() {
									ui.After(func() { m.restartFolder(g.name, folder) })
								}
								menu.Separator()
								if menu.Item("重命名…").Clicked() {
									ui.After(func() { m.openRenameFolder(g.name, folder) })
								}
								if menu.Item("删除文件夹").Destructive().Clicked() {
									ui.After(func() { m.deleteFolder(g.name, folder) })
								}
							})
						}
					}
				})
			})
			splitProjBar := ui.Splitter(&m.splitProj).SplitterThickness(0.5).Mins(projectMinWidth, 200).MarginX(3.75)
			drawSplit(splitProjBar, &m.splitProj)

			// col 2: services of the selected project
			ui.Column().Width(m.split.Pos).FillHeight().Background(t.Card).Radius(skin.IslandRadius()).Border(1, t.Border).Shadow(skin.Shadow()).Clip().Children(func() {
				ui.Row().FillWidth().PadX(8).PadY(8).Gap(6).Items(ui.Center).Children(func() {
					if gSel != nil {
						tf := ui.TextField(&m.svcFilter, "筛选服务", "筛选服务…").Grow(1)
						var cleared bool
						tf, cleared = uistyle.ClearAction(tf, &m.svcFilter)
						if tf.Changed() || cleared {
							m.saveUIState()
						}
					} else {
						ui.Spacer()
					}
				})
				if gSel == nil {
					ui.Column().Fill().Center().Pad(16).Gap(8).Children(func() {
						ui.Text("选择左侧项目").Muted()
					})
					return
				}
				ui.Row().FillWidth().PadX(10).PadY(2).Gap(6).Items(ui.Center).Children(func() {
					countText := fmt.Sprintf("%d 个服务", len(svcList))
					if filtering {
						countText = fmt.Sprintf("匹配 %d 个服务", len(shown))
					}
					ui.Text(countText).FontSize(12).Muted().Grow(1)
					if selectedFolder != "" {
						fSvcs := m.folderServices(gSel.name, selectedFolder)
						fActive, fInactive, fRestartable := 0, 0, 0
						for _, s := range fSvcs {
							st, _ := m.eng.StatusOf(s.ID)
							if statusActive(st) {
								fActive++
							} else {
								fInactive++
							}
							if canRestartInFolder(s, st) {
								fRestartable++
							}
						}
						empty := len(fSvcs) == 0
						if ui.Button("启动组").XSmall().Ghost().Color(t.Success).Tooltip("启动该文件夹全部服务").
							Disabled(empty || fInactive == 0).Clicked() {
							m.startFolder(gSel.name, selectedFolder)
						}
						if ui.Button("停止组").XSmall().Ghost().Tooltip("停止该文件夹全部服务").
							Disabled(fActive == 0).Clicked() {
							m.stopFolder(gSel.name, selectedFolder)
						}
						if ui.Button("重启组").XSmall().Ghost().Tooltip(folderRestartTip).
							Disabled(fRestartable == 0).Clicked() {
							m.restartFolder(gSel.name, selectedFolder)
						}
					} else {
						if ui.Button("启动组").XSmall().Ghost().Color(t.Success).Tooltip("启动该组全部服务").Clicked() {
							m.startGroup(gSel.name)
						}
						if ui.Button("停止组").XSmall().Ghost().Tooltip("停止该组全部服务").Clicked() {
							m.stopGroup(gSel.name)
						}
					}
				})
				ui.Scroll().Grow(1).FillWidth().PadY(4).Children(func() {
					if selectedFolder != "" {
						if len(shown) == 0 {
							ui.Text("没有匹配的服务").Muted().FontSize(12).Pad(16)
						}
						for si, s := range shown {
							m.serviceRow(t, s, gSel.name, si)
						}
						return
					}
					if filtering && len(shown) == 0 {
						ui.Text("没有匹配的服务").Muted().FontSize(12).Pad(16)
						return
					}
					projectFolders := m.eng.Folders(gSel.name)
					var rootSvcs []Service
					for _, s := range gSel.svcs {
						if s.folderInGroup(gSel.name) == "" {
							rootSvcs = append(rootSvcs, s)
						}
					}
					renderSection := func(title, folder string, list []Service) {
						empty := len(list) == 0
						fActive, fInactive, fRestartable := 0, 0, 0
						for _, s := range list {
							st, _ := m.eng.StatusOf(s.ID)
							if statusActive(st) {
								fActive++
							} else {
								fInactive++
							}
							if canRestartInFolder(s, st) {
								fRestartable++
							}
						}
						if filtering {
							filtered := make([]Service, 0, len(list))
							for _, s := range list {
								hay := strings.ToLower(s.Name + " " + serviceGroupsText(s) + " " + s.ModuleName + " " + s.MainClass + " " + s.NpmScript + " " + s.Kind)
								if strings.Contains(hay, filterQ) {
									filtered = append(filtered, s)
								}
							}
							list = filtered
							if len(list) == 0 {
								return
							}
						}
						ui.Row().FillWidth().PadLeft(14).PadRight(8).PadTop(6).PadBottom(2).Gap(2).Items(ui.Center).Children(func() {
							ui.Text(title).FontSize(11).Bold().Muted().Grow(1).Ellipsis()
							if folder != "" {
								folderIconButton(t, "启动组 "+folder, playIcon, "启动组：启动该文件夹全部服务",
									empty || fInactive == 0, t.Success, func() { m.startFolder(gSel.name, folder) })
								folderIconButton(t, "停止组 "+folder, stopIcon, "停止组：停止该文件夹全部服务",
									fActive == 0, t.Foreground, func() { m.stopFolder(gSel.name, folder) })
								folderIconButton(t, "重启组 "+folder, restartIcon, folderRestartTip,
									fRestartable == 0, t.Foreground, func() { m.restartFolder(gSel.name, folder) })
							}
						})
						if len(list) == 0 {
							ui.Text("暂无服务").FontSize(11).Muted().PadLeft(18).PadY(4)
							return
						}
						for si, s := range list {
							m.serviceRow(t, s, gSel.name, si)
						}
					}
					if len(rootSvcs) > 0 {
						renderSection(rootFolderTitle, "", rootSvcs)
					}
					for _, folder := range projectFolders {
						fSvcs := m.folderServices(gSel.name, folder)
						if filtering && len(fSvcs) == 0 {
							continue
						}
						renderSection(folder, folder, fSvcs)
					}
					if !filtering && len(gSel.svcs) == 0 {
						ui.Text("没有匹配的服务").Muted().FontSize(12).Pad(16)
					}
				})
			})
			splitSvcBar := ui.Splitter(&m.split).SplitterThickness(0.5).Mins(200, 380).MarginX(3.75)
			drawSplit(splitSvcBar, &m.split)
			// right: detail and logs, as a rounded island
			ui.Column().Grow(1).FillHeight().Background(t.Card).Radius(skin.IslandRadius()).Border(1, t.Border).Shadow(skin.Shadow()).Clip().Children(func() {
				m.rightPane(t)
			})
		})
		m.renderImportModal()
		m.renderEditModal()
		m.renderPortConflictModal(t)
		m.renderRenameModal()
		m.renderFolderModal()
		m.renderRemoveModal()
		ui.Toasts(&m.toaster)
	})
	if m.tray != nil {
		m.tray.SettingsDialog(*t)
	}
}

func serviceKindTag(t *ui.Theme, s Service) {
	label, color := "Java", t.MutedForeground
	if s.isNPM() {
		label, color = "npm", t.Info
	}
	ui.Text(label).FontSize(9).Bold().Color(color).PadX(4).PadY(1).Background(t.Muted).Radius(skin.Radius(4))
}

// healthLabel describes the availability probe result in the detail pane.
func healthLabel(t *ui.Theme, h HealthState) (string, gfx.Color) {
	switch h.State {
	case HealthOK:
		if h.Custom {
			return "接口可用", t.Success
		}
		// The built-in actuator check only proves the service itself is up;
		// it must not claim the business interface (or its gateway route) works.
		return "服务健康 · 未检测接口", t.Info
	case HealthFail:
		label := "健康检查失败"
		if h.Custom {
			label = "接口异常"
		}
		if h.Message != "" {
			label += " · " + h.Message
		}
		return label, t.Danger
	case HealthAuth:
		if h.Custom {
			return "接口需鉴权 · " + h.Message, t.Info
		}
		return "健康检查需鉴权 · " + h.Message, t.Info
	case HealthNoEndpoint:
		return "未找到健康检查接口（可在编辑服务填写检查 URL）", t.MutedForeground
	case HealthChecking:
		return "健康检查中…", t.MutedForeground
	}
	return "", t.MutedForeground
}

// healthRowTag shows availability beside the service name: only a passing
// probe of a configured interface URL gets the green "可用" tag. The built-in
// actuator probe is labelled "健康" so it cannot be mistaken for interface
// availability, and Nacos registration alone no longer looks ready.
func healthRowTag(t *ui.Theme, h HealthState) {
	switch h.State {
	case HealthOK:
		if h.Custom {
			ui.Text("可用").FontSize(9).Bold().Color(t.Success).
				PadX(4).PadY(1).Background(t.Success.WithAlpha(0.14)).Radius(skin.Radius(4))
			return
		}
		ui.Text("健康").FontSize(9).Bold().Color(t.Info).
			PadX(4).PadY(1).Background(t.Info.WithAlpha(0.14)).Radius(skin.Radius(4))
	case HealthFail:
		label := "健康异常"
		if h.Custom {
			label = "接口异常"
		}
		ui.Text(label).FontSize(9).Bold().Color(t.Danger).
			PadX(4).PadY(1).Background(t.Danger.WithAlpha(0.14)).Radius(skin.Radius(4))
	case HealthAuth:
		ui.Text("需鉴权").FontSize(9).Bold().Color(t.Info).
			PadX(4).PadY(1).Background(t.Info.WithAlpha(0.14)).Radius(skin.Radius(4))
	case HealthNoEndpoint:
		ui.Text("未检测").FontSize(9).Bold().Color(t.MutedForeground).
			PadX(4).PadY(1).Background(t.Muted).Radius(skin.Radius(4))
	}
}

// autoHealthHint describes the URL Ignite will probe when the per-service
// HealthURL is left empty.
func (e *Engine) autoHealthHint(svc Service) string {
	targets := e.healthTargets(svc, e.Runtime(svc.ID))
	if len(targets) == 0 {
		return ""
	}
	t := targets[0]
	if t.Interface && t.Auto {
		return "自动识别接口检查: " + t.URL
	}
	if !t.Interface {
		return "自动检查服务健康: " + t.URL + "（未检测业务接口）"
	}
	return ""
}

func depSourceTag(t *ui.Theme, label string, auto bool) {
	color := t.Primary
	if auto {
		color = t.Info
	}
	ui.Text(label).FontSize(10).Bold().Color(color).PadX(5).PadY(2).Background(t.Card).Radius(skin.Radius(4)).Shrink(0)
}

// serviceRow renders one service in the middle pane (folder view or a
// project-view section).
func (m *model) serviceRow(t *ui.Theme, s Service, project string, order int) {
	ui.Key("svc-" + s.ID)
	st, _ := m.eng.StatusOf(s.ID)
	bg := t.Card
	selected := m.selected == s.ID
	if selected {
		bg = t.Selection
	}
	sid := ui.ID()
	m.dragItems[sid] = dragItem{Kind: "service", Svc: s, Project: project, Order: order}
	row := ui.Row().FillWidth().PadY(6).PadLeft(10).PadRight(8).Gap(8).Items(ui.Center).
		Radius(skin.Radius(6)).MarginX(6).
		Background(bg).
		Hit(sid, "选择 "+s.Name).
		DragSource(&m.drag).
		DropTarget(&m.drag, m.canDrop, m.dropItem)
	dragging := m.drag.Dragging()
	targeted := dragging && m.drag.Target() == sid
	if !selected && !targeted {
		row = row.Hover(ui.Look{}.Background(t.Hover))
	}
	lineBottom := true
	if src, ok := m.dragItems[m.drag.Source()]; targeted && ok && src.Kind == "service" && src.Project == project {
		lineBottom = src.Svc.folderInGroup(project) != s.folderInGroup(project) || src.Order < order
	}
	row = applyDragLook(row, t, dragging && m.drag.Source() == sid, targeted, lineBottom)
	row = row.Children(func() {
		ui.Column().Size(8, 8).Radius(skin.Radius(4)).Background(statusColor(t, st))
		serviceKindTag(t, s)
		ui.Text(s.Name).FontSize(13).Grow(1).Ellipsis()
		if _, _, ok := m.eng.Runtime(s.ID).NacosRegistration(); ok {
			ui.Text("Nacos").FontSize(9).Bold().Color(t.Info).
				PadX(4).PadY(1).Background(t.Info.WithAlpha(0.14)).Radius(skin.Radius(4))
		}
		healthRowTag(t, m.eng.Runtime(s.ID).Health())
		for _, p := range m.eng.Runtime(s.ID).Ports() {
			pstr := strconv.Itoa(p)
			if ui.Row().PadX(5).PadY(1).Radius(skin.Radius(4)).Background(t.Muted).
				Hit(ui.ID(), "打开端口 "+pstr).
				Hover(ui.Look{}.Background(t.Hover)).
				Tooltip("在浏览器打开 http://localhost:" + pstr).
				Children(func() {
					ui.Text(pstr).FontSize(10).Mono().Muted()
				}).Clicked() {
				openURL("http://localhost:" + pstr)
			}
		}
		if statusActive(st) {
			if ui.Button("停止").XSmall().Outline().Clicked() {
				m.eng.Stop(s.ID)
			}
			if st == StatusRunning {
				if ui.Button("重启 " + s.Name).XSmall().Outline().Tooltip("重启当前服务").Children(func() {
					ui.Text("重启").FontSize(11)
				}).Clicked() {
					m.eng.Restart(s.ID)
				}
			}
		} else {
			if ui.Button("启动").XSmall().Ghost().Color(t.Success).
				Hover(ui.Look{}.Background(t.Success.WithAlpha(0.12))).
				Clicked() {
				m.selectSvc(s.ID)
				m.requestStart(s)
			}
		}
	})
	if row.Clicked() {
		m.selectSvc(s.ID)
	}
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		if menu.Item("启动").Clicked() {
			ui.After(func() {
				m.selectSvc(s.ID)
				m.requestStart(s)
			})
		}
		if menu.Item("停止").Clicked() {
			ui.After(func() { m.eng.Stop(s.ID) })
		}
		if menu.Item(folderRestartLabel).Checked(s.FolderRestart).Clicked() {
			ui.After(func() {
				updated := s
				updated.FolderRestart = !updated.FolderRestart
				m.eng.UpdateService(updated)
			})
		}
		if menu.Item("编辑…").Clicked() {
			ui.After(func() { m.openEdit(s) })
		}
		menu.Sub("移动到文件夹", func(to *ui.MenuItems) {
			cur := s.folderInGroup(project)
			folders := m.eng.Folders(project)
			for _, f := range folders {
				f := f
				if to.Item(f).Checked(f == cur).Clicked() {
					ui.After(func() { m.moveServiceToFolder(s, project, f) })
				}
			}
			if len(folders) > 0 {
				to.Separator()
			}
			item := to.Item("移出文件夹").Disabled(cur == "")
			if item.Clicked() {
				ui.After(func() { m.moveServiceToFolder(s, project, "") })
			}
		})
		menu.Separator()
		if menu.Item("打开目录").Clicked() {
			ui.After(func() { openPath(s.ModuleDir) })
		}
		if menu.Item("在 IDEA 中打开").Clicked() {
			ui.After(func() { openInIDEA(s.ProjectDir) })
		}
		if menu.Item("复制启动命令").Clicked() {
			cmdText := m.eng.startCommandText(s)
			ui.After(func() { m.copyText(cmdText, "启动命令") })
		}
		if menu.Item("复制日志路径").Clicked() {
			logPath := m.eng.LogPath(s.ID)
			ui.After(func() { m.copyText(logPath, "日志路径") })
		}
		if menu.Item("清空日志").Clicked() {
			ui.After(func() { m.eng.ClearLog(s.ID) })
		}
		menu.Separator()
		if menu.Item("从列表移除").Destructive().Clicked() {
			ui.After(func() { m.openRemove(s) })
		}
	})
}

func (m *model) rightPane(t *ui.Theme) {
	svc, ok := m.eng.Service(m.selected)
	if !ok {
		ui.Column().Fill().MovesWindow().Center().Gap(8).Children(func() {
			ui.Text("从左侧选择一个服务").Muted()
			ui.Text("或点击左上角「导入」添加").FontSize(12).Muted()
		})
		return
	}
	st, detail := m.eng.StatusOf(svc.ID)
	active := statusActive(st)
	if st == StatusFailed && !m.failNoted[svc.ID] {
		// jump to the failure: show the log tab, stop auto-follow and scroll to the first error
		m.failNoted[svc.ID] = true
		m.detailTab = "日志"
		m.follow = false
		m.scrollToError = true
	} else if st != StatusFailed {
		delete(m.failNoted, svc.ID)
	}
	if active && svc.isNPM() {
		// npm has no log/SQL tab row; keep a draggable strip above the search bar
		ui.Row().FillWidth().Height(30).MovesWindow().Children(func() { ui.Spacer() })
	}
	// While a service is active the log/SQL view takes the whole right pane;
	// the name, status and action rows are only shown when it is stopped.
	if !active {
		ui.Row().FillWidth().PadSides(8, 16, 12, 16).Gap(8).Items(ui.Center).MovesWindow().Children(func() {
			ui.Text(svc.Name).FontSize(18).Bold().Ellipsis().MaxWidth(220)
			label := statusLabel(st)
			if st == StatusFailed && detail != "" {
				label += " · " + detail
			}
			ui.Text(label).FontSize(12).Color(statusColor(t, st)).Ellipsis().MaxWidth(200)
			ui.Spacer()
			if ui.Button("启动").Success().Disabled(active).Clicked() {
				m.requestStart(svc)
			}
			if ui.Button("停止").Disabled(!active).Clicked() {
				m.eng.Stop(svc.ID)
			}
			if ui.Button("编辑").Outline().Clicked() {
				m.openEdit(svc)
			}
		})
		ui.Row().FillWidth().PadSides(16, 16, 6, 16).Gap(16).MovesWindow().Children(func() {
			if svc.isNPM() {
				ui.Text("脚本: " + dash(svc.NpmScript)).FontSize(12).Muted()
				dirName := ""
				if strings.TrimSpace(svc.ModuleDir) != "" {
					dirName = filepath.Base(svc.ModuleDir)
				}
				ui.Text("目录: " + dash(dirName)).FontSize(12).Muted().Ellipsis().Grow(1).MaxWidth(200)
				if svc.NpmBin != "" {
					ui.Text("npm: " + m.npmLabel(svc.NpmBin)).FontSize(12).Muted()
				}
			} else {
				ui.Text("Profile: " + dash(svc.Profile)).FontSize(12).Muted()
				ui.Text("模块: " + dash(svc.MavenModule)).FontSize(12).Muted().Ellipsis().Grow(1).MaxWidth(260)
			}
			if svc.Port > 0 {
				ui.Text("端口: " + strconv.Itoa(svc.Port)).FontSize(12).Muted()
			} else if ports := m.eng.Runtime(svc.ID).Ports(); len(ports) > 0 {
				ui.Text("端口: " + joinPorts(ports)).FontSize(12).Color(t.Success)
			}
			ui.Spacer()
			if ui.Button("检查端口").XSmall().Outline().Clicked() {
				m.checkServicePorts(svc)
			}
		})
		for _, ck := range m.portChecks[svc.ID] {
			ck := ck
			ui.Key(fmt.Sprintf("pc-%s-%d", svc.ID, ck.Port))
			txt := fmt.Sprintf("端口 %d 空闲", ck.Port)
			col := t.Success
			if ck.Busy {
				txt = fmt.Sprintf("端口 %d 被占用 · %s", ck.Port, ck.Holder.describe())
				col = t.Danger
			}
			ui.Row().FillWidth().PadX(16).PadY(2).Gap(8).Items(ui.Center).MovesWindow().Children(func() {
				ui.Text(txt).FontSize(12).Color(col).Ellipsis().Grow(1)
				if ck.Busy && ck.Holder.PID > 0 {
					if ui.Button("结束占用进程").XSmall().DangerOutline().Clicked() {
						m.killCheckedHolder(svc.ID, ck.Port)
					}
				}
			})
		}
	}
	sqlTab := false
	if !svc.isNPM() {
		ui.Row().FillWidth().PadSides(0, 16, 0, 16).Gap(10).Items(ui.Center).MovesWindow().Children(func() {
			tabs := ui.Tabs(&m.detailTab, []string{"日志", "SQL"}, nil).Line().Width(160)
			if tabs.Changed() {
				m.saveUIState()
			}
			sqlTab = m.detailTab == "SQL"
			if c := len(m.eng.Runtime(svc.ID).SQLs()); c > 0 {
				ui.Text(fmt.Sprintf("%d 条 SQL", c)).FontSize(12).Muted()
			}
			ui.Spacer()
			h := m.eng.Runtime(svc.ID).Health()
			if h.State != "" {
				label, col := healthLabel(t, h)
				ui.Text(label).FontSize(12).Color(col).Ellipsis().MaxWidth(230)
			}
			if n, _, ok := m.eng.Runtime(svc.ID).NacosRegistration(); ok {
				nacosText := "Nacos 已注册 · " + n
				maxWidth := float32(280)
				if h.State != "" {
					nacosText = "Nacos 已注册"
					maxWidth = 110
				}
				ui.Text(nacosText).FontSize(12).Color(t.Info).Ellipsis().MaxWidth(maxWidth)
			}
		})
	}
	ui.Row().FillWidth().PadSides(8, 16, 6, 16).Gap(8).Items(ui.Center).Children(func() {
		placeholder := "搜索关键字…"
		if sqlTab {
			placeholder = "搜索 SQL…"
		}
		sf := ui.TextField(&m.query, "搜索日志", placeholder).Grow(1)
		var cleared bool
		sf, cleared = uistyle.ClearAction(sf, &m.query)
		if sf.Changed() || cleared {
			m.saveUIState()
		}
		// the field just wrote m.query: rebuild the source/matches before the
		// counter and buttons of this row read them
		if sqlTab {
			m.syncSQL(svc.ID)
		} else {
			m.syncLog(svc.ID)
		}
		q := strings.TrimSpace(m.query)
		if q != "" {
			if len(m.matches) == 0 {
				ui.Text("无匹配").FontSize(12).Muted()
			} else {
				ui.Text(fmt.Sprintf("%d/%d", m.matchPos+1, len(m.matches))).FontSize(12).Muted()
				if ui.Button("上一个").XSmall().Ghost().Tooltip("上一处匹配").Clicked() {
					m.jumpMatch(-1)
				}
				if ui.Button("下一个").XSmall().Ghost().Tooltip("下一处匹配").Clicked() {
					m.jumpMatch(1)
				}
			}
		}
		chkWrap := ui.Checkbox(&m.logWrap, "").Label("自动换行")
		ui.Text("自动换行").FontSize(12)
		if chkWrap.Changed() {
			m.saveUIState()
		}
	})
	ui.Row().FillWidth().PadSides(4, 16, 2, 16).Gap(8).Items(ui.Center).Children(func() {
		if !sqlTab {
			chk := ui.Checkbox(&m.onlyProblems, "").Label("只看错误")
			ui.Text("只看错误").FontSize(12)
			if chk.Changed() {
				m.saveUIState()
			}
		}
		chkFollow := ui.Checkbox(&m.follow, "").Label("自动滚动")
		ui.Text("自动滚动").FontSize(12)
		if chkFollow.Changed() {
			m.saveUIState()
		}
		if sqlTab {
			if ui.Button("复制全部 SQL").XSmall().Outline().Clicked() {
				m.copyAllSQL()
			}
		}
		ui.Spacer()
		if st == StatusFailed {
			if sum := m.eng.Runtime(svc.ID).FailureSummary(); sum != "" {
				if ui.Button("复制错误").XSmall().Outline().Tooltip("复制启动失败摘要").Clicked() {
					m.copyText(sum, "错误摘要")
				}
			}
		}
		if ui.Button("回到底部").XSmall().Ghost().Tooltip("滚动到最新一行").Clicked() {
			m.follow = true
			m.activeView().ScrollToEnd()
		}
		if ui.Button("清空").XSmall().Ghost().Tooltip("清空当前服务的日志").Clicked() {
			m.eng.ClearLog(svc.ID)
		}
		if ui.Button("导出").XSmall().Outline().Tooltip("导出当前显示的内容").Clicked() {
			ui.After(func() { m.exportLog(svc) })
		}
	})
	// controls above may have changed the query / filter: rebuild the source and
	// matches now, and ask for one more frame so the toolbar shows the new counts
	if sqlTab {
		m.syncSQL(svc.ID)
	} else {
		m.syncLog(svc.ID)
	}
	if m.pendingRefresh {
		m.pendingRefresh = false
		ui.Canvas().RequestFrame()
	}
	lowQuery := strings.ToLower(strings.TrimSpace(m.query))
	matchBg := t.Warning.WithAlpha(0.35)
	mono := gfx.TextStyle{Size: 12, Mono: true, Color: t.CardForeground}
	ui.Column().Grow(1).FillWidth().PadSides(8, 16, 12, 16).Children(func() {
		innerBg := t.Muted
		if t.Background.Red < 0.5 {
			innerBg = t.Background
		} else {
			innerBg = t.Muted.Mix(t.Border, 0.25)
		}
		ui.Column().Grow(1).FillWidth().Pad(1).Radius(skin.Radius(8)).Border(1, t.Border).Background(innerBg).Children(func() {
			if sqlTab {
				prefixColor := t.MutedForeground
				trailStyle := gfx.TextStyle{Size: 11, Color: t.MutedForeground}
				m.sqlView.Declare(textview.Spec{
					Label:      "SQL 日志",
					Source:     m.sqlSource,
					Font:       mono,
					LineHeight: 18,
					PadX:       8,
					PadY:       8,
					Selection:  t.Selection,
					Scroll:     true,
					Follow:     m.follow,
					Wrap:       true,
					Revision:   m.sqlVersion,
					Trail: func(n int) textview.Trail {
						return textview.Trail{Text: "复制", Style: trailStyle, Button: true}
					},
					PressTrail: func(n int) {
						m.copySQL(n)
					},
					Spans: func(n int, text string, dst []textview.Span) []textview.Span {
						if len(text) >= 11 && text[0] == '[' && text[9] == ']' && text[10] == ' ' {
							dst = append(dst, textview.Span{From: 0, To: 11, Color: prefixColor})
						}
						if lowQuery != "" {
							start := 0
							for start < len(text) {
								i := indexFoldASCII(text[start:], lowQuery)
								if i < 0 {
									break
								}
								a := start + i
								b := a + len(lowQuery)
								dst = append(dst, textview.Span{From: a, To: b, Background: matchBg, Bold: true})
								start = b
							}
						}
						return dst
					},
				}).Grow(1).FillWidth()
			} else {
				errColor := t.Danger
				warnColor := gfx.RGB24(0xd97706)
				logBox := m.logView.Declare(textview.Spec{
					Label:      "日志",
					Source:     m.logSource,
					Font:       mono,
					LineHeight: 18,
					PadX:       8,
					PadY:       8,
					Selection:  t.Selection,
					Scroll:     true,
					Follow:     m.follow,
					Wrap:       m.logWrap,
					Revision:   m.logVersion,
					Spans: func(n int, text string, dst []textview.Span) []textview.Span {
						if strings.Contains(text, "ERROR") {
							dst = append(dst, textview.Span{From: 0, To: len(text), Color: errColor})
						} else if strings.Contains(text, "WARN") {
							dst = append(dst, textview.Span{From: 0, To: len(text), Color: warnColor})
						}
						if lowQuery != "" {
							start := 0
							for start < len(text) {
								i := indexFoldASCII(text[start:], lowQuery)
								if i < 0 {
									break
								}
								a := start + i
								b := a + len(lowQuery)
								dst = append(dst, textview.Span{From: a, To: b, Background: matchBg, Bold: true})
								start = b
							}
						}
						return dst
					},
				}).Grow(1).FillWidth()
				_ = logBox
				if m.logJumpEnd {
					m.logJumpEnd = false
					m.logView.ScrollToEnd()
				} else if m.scrollToError {
					m.scrollToError = false
					idx := errorStartIndex(m.logSource)
					if idx < 0 && len(m.logSource) > 0 {
						idx = len(m.logSource) - 1
					}
					if idx >= 0 {
						m.logView.ScrollTo(idx)
					}
				}
			}
		})
	})
}

func (m *model) renderImportModal() {
	ui.Modal(&m.importOpen, "导入服务", ui.ModalSpec{
		Width:       920,
		Description: "扫描本机 IDEA 工程里的 Spring Boot 启动配置和 npm 前端工程。勾选要导入的服务，可修改显示名称；npm 服务可改启动脚本。",
	}, func() {
		// scanning runs in the page's Effect so opening the dialog never blocks
		ui.Effect(m.scanEffect, scanKey{Eng: m.eng, Root: m.scanRoot, Gen: m.scanGen})
		if out, err, ok := m.scanEffect.Take(); ok {
			m.importScanning = false
			m.importScanned = true
			if err != nil {
				m.toaster.Show("扫描失败", err.Error(), ui.ToastError)
			}
			m.importItems = out.Items
			// collect distinct projects, keeping any display name already typed
			known := map[string]string{}
			for _, p := range m.importProjects {
				known[p.Orig] = p.Name
			}
			seen := map[string]bool{}
			projects := make([]importProjectName, 0)
			for _, it := range out.Items {
				proj := it.Project
				if proj == "" || seen[proj] {
					continue
				}
				seen[proj] = true
				name := known[proj]
				if strings.TrimSpace(name) == "" {
					name = proj
				}
				projects = append(projects, importProjectName{Orig: proj, Name: name})
			}
			m.importProjects = projects
		}
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.TextField(&m.importRoot, "工程根目录", "请选择工程目录…").Grow(1)
				if ui.Button("选择目录").Outline().Clicked() {
					// open the native panel after the paint finishes: running its
					// modal loop inside the click's paint re-enters the event loop
					// and can replay the click / drop the app on cancel
					ui.After(func() {
						startDir := safeInitialDir(m.importRoot, m.eng.projectsRoot)
						path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: "选择工程目录", InitialDirectory: startDir})
						if err != nil {
							if !errors.Is(err, app.ErrCanceled) {
								m.toaster.Show("选择目录失败", err.Error(), ui.ToastError)
							}
							return
						}
						if path != "" {
							m.importRoot = path
							m.scanImport()
						}
					})
				}
				if ui.Button("扫描").Outline().Clicked() {
					ui.After(func() { m.scanImport() })
				}
			})
			if !m.importScanning && len(m.importProjects) > 0 {
				ui.Column().FillWidth().Gap(4).Children(func() {
					ui.Text("项目显示名（导入后服务归属的分组）").FontSize(12).Muted()
					ui.Flow().FillWidth().Gap(8).LineGap(6).Children(func() {
						for i := range m.importProjects {
							pr := &m.importProjects[i]
							ui.Key("projname-" + pr.Orig)
							ui.Row().Gap(4).Items(ui.Center).Children(func() {
								ui.Text(pr.Orig).FontSize(12).Muted().Ellipsis().MaxWidth(140)
								ui.TextField(&pr.Name, "项目显示名 "+pr.Orig, "").Width(150)
							})
						}
					})
				})
			}
			if m.importScanning {
				ui.Row().FillWidth().Height(200).Gap(10).Items(ui.Center).Justify(ui.Center).Children(func() {
					ui.Spinner()
					ui.Text("正在扫描工程…").Muted()
				})
			} else if !m.importScanned && len(m.importItems) == 0 {
				ui.Text("请选择工程目录：点「选择目录」，或填写目录后点「扫描」").Muted().PadY(24)
			} else {
				_, _ = uistyle.ClearAction(ui.TextField(&m.importFilter, "筛选", "按工程 / 模块 / 名称筛选…").FillWidth(), &m.importFilter)
				visible := 0
				selCount := 0
				for _, it := range m.importItems {
					if !m.importVisible(it) {
						continue
					}
					visible++
					if it.Selected {
						selCount++
					}
				}
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					if ui.Button("全选").XSmall().Outline().Clicked() {
						for i := range m.importItems {
							if m.importVisible(m.importItems[i]) {
								m.importItems[i].Selected = true
							}
						}
					}
					if ui.Button("全不选").XSmall().Outline().Clicked() {
						for i := range m.importItems {
							m.importItems[i].Selected = false
						}
					}
					ui.Text(fmt.Sprintf("共 %d 个（显示 %d 个），已选 %d 个", len(m.importItems), visible, selCount)).FontSize(12).Muted()
				})
				if visible == 0 {
					ui.Text("没有发现新的启动配置").Muted().PadY(16)
				} else {
					ui.Scroll().Height(400).FillWidth().Gap(4).Lazy().Children(func() {
						for i := range m.importItems {
							if !m.importVisible(m.importItems[i]) {
								continue
							}
							it := &m.importItems[i]
							ui.Key("imp-" + it.Service.ID)
							ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
								ui.Checkbox(&it.Selected, "").Label("选择 " + it.Orig)
								ui.Text(it.Sub).Width(230).Ellipsis().EllipsisTooltip(true).Muted().FontSize(12)
								if it.Service.isNPM() {
									prevScript := it.Service.NpmScript
									sel := ui.Select(&it.Service.NpmScript, it.Scripts, nil).Label("脚本 " + it.Orig).Width(140)
									if sel.Changed() {
										it.Service.Name = syncAutoNpmName(it.Service.Name, it.Service.ModuleDir, prevScript, it.Service.NpmScript)
										it.Service.Port = detectNpmPort(it.Service.ModuleDir, it.Service.NpmScript)
									}
								}
								ui.TextField(&it.Service.Name, "显示名称 "+it.Orig, "").Grow(1).Tooltip(it.Service.Name)
							})
						}
					})
				}
			}
		})
	}, func() {
		selCount := 0
		for _, it := range m.importItems {
			if it.Selected {
				selCount++
			}
		}
		ui.Row().Gap(8).Justify(ui.End).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.importOpen = false
			}
			if ui.Button(fmt.Sprintf("导入 %d 个", selCount)).Primary().Disabled(selCount == 0).Clicked() {
				m.doImport()
			}
		})
	})
}

func formRow(label string, body func()) {
	ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
		ui.Text(label).Width(92).Shrink(0).Muted().FontSize(12)
		body()
	})
}

var compileModes = []string{"auto", "compile", "direct"}

func compileModeLabel(mode string) string {
	switch mode {
	case "compile":
		return "编译并启动"
	case "direct":
		return "直接启动"
	default:
		return "自动判断"
	}
}

func npmModeLabel(mode string) string {
	switch mode {
	case "compile":
		return "启动前安装"
	case "direct":
		return "直接启动"
	default:
		return "自动（缺依赖才安装）"
	}
}

func joinPorts(ports []int) string {
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = strconv.Itoa(p)
	}
	return strings.Join(parts, ", ")
}

func (m *model) renderEditModal() {
	if m.editSvc.isNPM() {
		m.renderNpmEditModal()
		return
	}
	t := ui.PageTheme()
	ui.Modal(&m.editOpen, "编辑服务", ui.ModalSpec{
		Width:       640,
		Description: "启动时写入 PROFILES_ACTIVE；端口可选，填了会在启动前检测占用。",
	}, func() {
		ui.Scroll().FillWidth().MaxHeight(max(64, ui.PageBounds().Height-176)).Scrollbars().PadRight(8).Gap(10).Children(func() {
			formRow("显示名称", func() {
				ui.TextField(&m.editSvc.Name, "显示名称", "").Grow(1)
			})
			formRow("分组", func() {
				m.renderGroupField()
			})
			ui.Checkbox(&m.editSvc.FolderRestart, folderRestartLabel)
			formRow("Profile", func() {
				ui.TextField(&m.editSvc.Profile, "Profile", "dev / uat / fat / pro").Grow(1)
			})
			formRow("JDK", func() {
				ui.Select(&m.editSvc.JDK, m.jdkOptions, m.jdkLabel).Label("JDK").Grow(1)
			})
			formRow("编译模式", func() {
				ui.Choice(&m.editSvc.CompileMode, compileModes, compileModeLabel)
			})
			formRow("依赖模块", func() {
				ui.Column().Grow(1).Gap(6).Children(func() {
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						if ui.Button("添加目录").Outline().Small().Clicked() {
							ui.After(func() {
								var firstDep string
								if deps := normalizeDeps(m.editDeps); len(deps) > 0 {
									firstDep = deps[len(deps)-1]
								}
								startDir := safeInitialDir(firstDep, m.editSvc.ProjectDir, m.eng.projectsRoot)
								path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: "选择依赖模块目录", InitialDirectory: startDir})
								if err != nil {
									if !errors.Is(err, app.ErrCanceled) {
										m.toaster.Show("选择目录失败", err.Error(), ui.ToastError)
									}
									return
								}
								m.appendDep(path)
							})
						}
						ui.Text("编译前按列表顺序 mvn install").FontSize(11).Muted()
					})
					manual := normalizeDeps(m.editDeps)
					if len(manual) == 0 && len(m.editAutoDeps) == 0 {
						ui.Text("未识别到本地依赖模块，可点「添加目录」手动指定").FontSize(11).Muted()
						return
					}
					ui.Column().FillWidth().Gap(4).Children(func() {
						for i, dir := range manual {
							idx := i
							ui.Key("dep-manual-" + strconv.Itoa(i))
							ui.Row().FillWidth().Gap(8).Items(ui.Center).PadSides(6, 6, 6, 6).PadY(5).Radius(skin.Radius(6)).Background(t.Muted).Children(func() {
								depSourceTag(t, "手动添加", false)
								ui.Wrap(dir).FontSize(11).Mono().Grow(1).OverflowWrap(ui.OverflowWrapAnywhere)
								if ui.Button("移除").Ghost().XSmall().Shrink(0).Tooltip("移除该依赖模块").Clicked() {
									ui.After(func() { m.removeEditDep(idx) })
								}
							})
						}
						for i, dir := range m.editAutoDeps {
							ui.Key("dep-auto-" + strconv.Itoa(i))
							ui.Row().FillWidth().Gap(8).Items(ui.Center).PadSides(6, 6, 6, 6).PadY(5).Radius(skin.Radius(6)).Background(t.Muted).Children(func() {
								depSourceTag(t, "自动识别", true)
								ui.Wrap(dir).FontSize(11).Mono().Grow(1).OverflowWrap(ui.OverflowWrapAnywhere)
							})
						}
					})
				})
			})
			formRow("可用性检查", func() {
				ui.Column().Grow(1).Gap(4).Children(func() {
					ui.TextField(&m.editSvc.HealthURL, "可用性检查 URL", "留空自动检查，也可填页面实际调用的网关/接口 URL").FillWidth()
					if strings.TrimSpace(m.editSvc.HealthURL) == "" && m.editAutoHealth != "" {
						ui.Wrap(m.editAutoHealth).FontSize(11).Muted().OverflowWrap(ui.OverflowWrapAnywhere)
					}
				})
			})
			formRow("端口", func() {
				ui.TextField(&m.editPort, "端口", "可选，如 8080").Grow(1)
			})
			formRow("VM 参数", func() {
				ui.TextField(&m.editSvc.VMOptions, "VM 参数", "-Xmx1g").Grow(1)
			})
			ui.Column().Gap(4).FillWidth().Children(func() {
				ui.Text("环境变量").Muted().FontSize(12)
				ui.TextArea(&m.editSvc.Env, "环境变量", "KEY=VALUE 每行一个").Height(90)
			})
			ui.Text("主类: " + m.editSvc.MainClass).FontSize(11).Muted().Ellipsis()
			ui.Text("目录: " + m.editSvc.ModuleDir).FontSize(11).Muted().Ellipsis()
		})
	}, func() {
		ui.Row().Gap(8).Justify(ui.End).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.editOpen = false
			}
			if ui.Button("保存").Primary().Clicked() {
				m.saveEdit()
			}
		})
	})
}

func (m *model) renderNpmEditModal() {
	title := "添加 npm 服务"
	if !m.editIsNew {
		title = "编辑 npm 服务"
	}
	ui.Modal(&m.editOpen, title, ui.ModalSpec{
		Width:       640,
		Description: "填写含 package.json 的目录，读取并选择启动脚本。",
	}, func() {
		// 留出标题和底部按钮的空间，较矮的快速窗口只滚动表单。
		ui.Scroll().FillWidth().MaxHeight(max(64, ui.PageBounds().Height-176)).Scrollbars().PadRight(8).Gap(10).Children(func() {
			formRow("显示名称", func() {
				ui.TextField(&m.editSvc.Name, "显示名称", "留空自动生成").Grow(1)
			})
			formRow("分组", func() {
				m.renderGroupField()
			})
			ui.Checkbox(&m.editSvc.FolderRestart, folderRestartLabel)
			formRow("目录", func() {
				ui.TextField(&m.editSvc.ModuleDir, "目录", "请选择或填写含 package.json 的目录").Grow(1)
				if ui.Button("选择目录").Outline().Clicked() {
					ui.After(func() {
						startDir := safeInitialDir(m.editSvc.ModuleDir, m.importRoot, m.eng.projectsRoot)
						path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: "选择前端项目目录", InitialDirectory: startDir})
						if err != nil {
							if !errors.Is(err, app.ErrCanceled) {
								m.toaster.Show("选择目录失败", err.Error(), ui.ToastError)
							}
							return
						}
						if path != "" {
							m.editSvc.ModuleDir = path
							m.loadNpmScripts()
						}
					})
				}
				if ui.Button("读取脚本").Outline().Clicked() {
					ui.After(func() { m.loadNpmScripts() })
				}
			})
			formRow("启动脚本", func() {
				if len(m.npmScripts) == 0 {
					ui.Text("先填目录并点「读取脚本」").FontSize(12).Muted()
				} else {
					prevScript := m.editSvc.NpmScript
					sel := ui.Select(&m.editSvc.NpmScript, m.npmScripts, nil).Label("启动脚本").Grow(1)
					if sel.Changed() {
						m.editSvc.Name = syncAutoNpmName(m.editSvc.Name, m.editSvc.ModuleDir, prevScript, m.editSvc.NpmScript)
					}
				}
			})
			if m.editSvc.NpmScript != "" && m.npmCommands != nil {
				if cmd := m.npmCommands[m.editSvc.NpmScript]; cmd != "" {
					ui.Text("npm run " + m.editSvc.NpmScript + " → " + cmd).FontSize(11).Muted().Ellipsis()
				}
			}
			formRow("npm 版本", func() {
				ui.Select(&m.editSvc.NpmBin, m.npmPaths, m.npmLabel).Label("npm 版本").Grow(1)
			})
			ui.Column().FillWidth().Gap(4).Children(func() {
				ui.Text("依赖安装").Muted().FontSize(12)
				ui.Select(&m.editSvc.CompileMode, compileModes, npmModeLabel).Label("依赖安装").FillWidth()
			})
			formRow("端口", func() {
				ui.TextField(&m.editPort, "端口", "可选，启动前检测占用").Grow(1)
			})
			ui.Column().Gap(4).FillWidth().Children(func() {
				ui.Text("环境变量").Muted().FontSize(12)
				ui.TextArea(&m.editSvc.Env, "环境变量", "KEY=VALUE 每行一个").Height(80)
			})
		})
	}, func() {
		ui.Row().Gap(8).Justify(ui.End).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.editOpen = false
			}
			if ui.Button("保存").Primary().Clicked() {
				m.saveEdit()
			}
		})
	})
}

func (m *model) renderPortConflictModal(t *ui.Theme) {
	ui.Modal(&m.portConflictOpen, "端口被占用", ui.ModalSpec{
		Width:       540,
		Description: "以下端口已被其他进程占用。结束占用进程后继续启动？",
	}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			for i, c := range m.portConflicts {
				c := c
				ui.Key(fmt.Sprintf("pconf-%d-%d", i, c.Port))
				ui.Column().FillWidth().Gap(2).Pad(10).Radius(skin.Radius(6)).Background(t.Muted).Children(func() {
					ui.Text(fmt.Sprintf("%s · 端口 %d", c.ServiceName, c.Port)).FontSize(13).Bold()
					ui.Text("占用进程: " + c.Holder.describe()).FontSize(12).Color(t.Danger).Ellipsis()
				})
			}
		})
	}, func() {
		ui.Row().Gap(8).Justify(ui.End).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.cancelPortConflict()
			}
			if ui.Button("结束进程并启动").Primary().Clicked() {
				m.confirmPortConflict()
			}
		})
	})
}

func (m *model) renderRemoveModal() {
	ui.Modal(&m.removeOpen, "移除服务", ui.ModalSpec{
		Width:       420,
		Description: "只从列表移除，不删除工程文件；正在运行的会先停止。",
	}, func() {
		ui.Text("确定移除「" + m.removeSvc.Name + "」吗？").FontSize(14)
	}, func() {
		ui.Row().Gap(8).Justify(ui.End).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.removeOpen = false
			}
			if ui.Button("移除").Danger().Clicked() {
				m.confirmRemove()
			}
		})
	})
}

func (m *model) renderRenameModal() {
	ui.Modal(&m.renameOpen, "重命名项目", ui.ModalSpec{
		Width:       420,
		Description: "该项下所有服务的分组名会一起修改。",
	}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			formRow("项目名", func() {
				ui.TextField(&m.renameText, "项目名", "").Grow(1)
			})
		})
	}, func() {
		ui.Row().Gap(8).Justify(ui.End).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.renameOpen = false
			}
			if ui.Button("保存").Primary().Clicked() {
				m.saveRenameGroup()
			}
		})
	})
}

func (m *model) renderFolderModal() {
	title := "新建文件夹"
	fieldLabel := "文件夹名"
	if m.folderModalMode == "rename" {
		title = "重命名文件夹"
	}
	ui.Modal(&m.folderModalOpen, title, ui.ModalSpec{
		Width:       420,
		Description: "文件夹只在当前项目内生效，服务可在文件夹之间拖动。",
	}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			formRow(fieldLabel, func() {
				ui.TextField(&m.folderModalText, fieldLabel, "请输入文件夹名称").Grow(1).AutoFocus()
			})
		})
	}, func() {
		ui.Row().Gap(8).Justify(ui.End).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.folderModalOpen = false
			}
			if ui.Button("保存").Primary().Clicked() {
				m.saveFolderModal()
			}
		})
	})
}

func config() app.Config {
	return app.Config{
		Title: "Ignite", Width: 1120, Height: 740, MinWidth: 1100, MinHeight: 560,
	}
}

// safeInitialDir returns the first existing directory from candidates, falling
// back to the user's home directory so Windows' shell picker never fails with
// ERROR_FILE_NOT_FOUND (0x80070002).
func safeInitialDir(candidates ...string) string {
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if st, err := os.Stat(home); err == nil && st.IsDir() {
			return home
		}
	}
	return ""
}

// existingGroupNames returns distinct non-empty service group names ordered by
// m.groupOrder first, then by discovery order.
func (m *model) existingGroupNames() []string {
	present := map[string]bool{}
	var discovered []string
	if m.eng != nil {
		for _, s := range m.eng.Services() {
			for _, g := range serviceGroupNames(s) {
				if g == "未分组" || present[g] {
					continue
				}
				present[g] = true
				discovered = append(discovered, g)
			}
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(discovered))
	for _, g := range m.groupOrder {
		if present[g] && !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	for _, g := range discovered {
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	return out
}

func (m *model) renderGroupField() {
	tree := ui.Canvas().Tree()
	base := tree.Feature("ignite-group-picker")
	m.groupPicker.View(multiselect.Spec{
		Label:        "分组",
		Placeholder:  "留空为未分组，可输入选择多个分组",
		CreatePrefix: "新建分组：",
		Options:      tree.Sub(base, tree.Name("options")),
		Removes:      tree.Sub(base, tree.Name("removes")),
	}).Grow(1)
}
