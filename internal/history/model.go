package history

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/pathportable"
	"toolpocket/internal/tray"
)

// listItem is one row in the left session list: either a project heading or a
// session.
type listItem struct {
	header  bool
	label   string
	sub     string
	count   int
	meta    SessionMeta
	key     int
	project Project
}

const (
	// Parsed transcripts kept in memory for quick switching back to a recently
	// opened session. Large sessions are left out so the cache stays small.
	maxCachedTranscripts     = 3
	maxCachedTranscriptBytes = 8 << 20
)

type cachedTranscript struct {
	size    int64
	modTime int64
	tr      *Transcript
}

// Message type filters for the transcript.
const (
	typeUser      = "user"
	typeAssistant = "assistant"
	typeThinking  = "thinking"
	typeTools     = "tools"
	typeMeta      = "meta"
	typeSystem    = "system"
)

var typeFilterOrder = []string{typeUser, typeAssistant, typeThinking, typeTools, typeMeta, typeSystem}

func typeLabel(kind string) string {
	switch kind {
	case typeUser:
		return "用户"
	case typeAssistant:
		return "助手"
	case typeThinking:
		return "思考"
	case typeTools:
		return "工具"
	case typeMeta:
		return "元信息"
	case typeSystem:
		return "系统"
	}
	return kind
}

type projectSort string

const (
	projectSortRecent   projectSort = ""
	projectSortNameAsc  projectSort = "nameAsc"
	projectSortNameDesc projectSort = "nameDesc"
)

// Model is the AI history page (Claude Code, Codex, Gemini CLI, ...).
type Model struct {
	root        string
	tray        *tray.Shell
	sources     []Source
	rootsHint   string
	agentFilter string
	allProjects []Project
	cachePath   string
	prefsPath   string
	post        func(func())
	invalidate  func()

	projects        []Project
	sidebarProjects []Project
	scanned         bool
	scanning        bool
	scanErr         string
	scanGen         int
	scanMu          sync.Mutex

	projectFilter string
	rows          []listItem

	selectedID         string
	selectedProjectDir string
	selectedMeta       *SessionMeta
	transcript         *Transcript
	loadingTranscript  bool
	loadErr            string
	loadGen            int

	expanded   map[string]bool
	subagents  map[string]*Transcript
	subagentEr map[string]string

	outline    []OutlineItem
	visibleIdx []int

	hiddenTypes map[string]bool

	searchQuery   string
	searchResults []SearchHit
	searched      bool
	searching     bool
	searchGen     int
	searchCancel  context.CancelFunc
	searchCache   *searchCache
	searchMu      sync.Mutex

	transcriptCache map[string]cachedTranscript
	transcriptOrder []string

	findQuery    string
	findMatches  []FindMatch
	findPos      int
	findFocus    int64
	findFocusReq int64

	outlineOpen  bool
	projectSplit ui.SplitterState
	listSplit    ui.SplitterState

	sessionList    ui.ListState
	resultList     ui.ListState
	transcriptList ui.ListState
	outlineList    ui.ListState

	wasSplitting bool

	highlightEntry int
	jumpPending    bool
	jumpEntry      int
	jumpBlock      int

	prefs Prefs

	toaster ui.Toaster
}

// New builds a Claude Code-only history page. post delivers updates from
// background work to the window thread; invalidate asks for a repaint.
func New(root, cachePath, prefsPath string, post func(func()), invalidate func()) *Model {
	return NewWithRoots(Roots{Claude: root}, cachePath, prefsPath, post, invalidate)
}

// NewWithRoots builds the AI history page over every configured tool root.
func NewWithRoots(roots Roots, cachePath, prefsPath string, post func(func()), invalidate func()) *Model {
	if roots.Claude == "" {
		home, _ := os.UserHomeDir()
		roots.Claude = filepath.Join(home, ".claude", "projects")
	}
	sources := roots.sources()
	root := roots.Claude
	var hints []string
	for _, src := range sources {
		if src.Root != "" {
			hints = append(hints, src.Root)
		}
	}
	m := &Model{
		root:            root,
		sources:         sources,
		rootsHint:       strings.Join(hints, "、"),
		cachePath:       cachePath,
		prefsPath:       prefsPath,
		post:            post,
		invalidate:      invalidate,
		expanded:        map[string]bool{},
		subagents:       map[string]*Transcript{},
		subagentEr:      map[string]string{},
		projectSplit:    ui.SplitterState{Pos: 220},
		listSplit:       ui.SplitterState{Pos: 300},
		highlightEntry:  -1,
		jumpEntry:       -1,
		jumpBlock:       -1,
		hiddenTypes:     map[string]bool{},
		transcriptCache: map[string]cachedTranscript{},
	}
	m.prefs = loadPrefs(prefsPath)
	if m.prefs.ProjectSort != projectSortNameAsc && m.prefs.ProjectSort != projectSortNameDesc {
		m.prefs.ProjectSort = projectSortRecent
	}
	if m.prefs.ProjectWidth >= 170 && m.prefs.ProjectWidth <= 420 {
		m.projectSplit.Pos = m.prefs.ProjectWidth
	}
	if m.prefs.ListWidth >= 220 && m.prefs.ListWidth <= 520 {
		m.listSplit.Pos = m.prefs.ListWidth
	}
	for _, kind := range m.prefs.HiddenTypes {
		switch kind {
		case typeUser, typeAssistant, typeThinking, typeTools, typeMeta, typeSystem:
			m.hiddenTypes[kind] = true
		}
	}
	m.projectFilter = m.prefs.ProjectFilter
	if isKnownAgent(m.prefs.AgentFilter) {
		m.agentFilter = m.prefs.AgentFilter
	}
	m.sessionList.NoTypeahead = true
	m.resultList.NoTypeahead = true
	m.transcriptList.NoTypeahead = true
	m.outlineList.NoTypeahead = true
	return m
}

func loadPrefs(path string) Prefs {
	var p Prefs
	if path == "" {
		return p
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	_ = json.Unmarshal(raw, &p)
	resolved, changed := prefProjectDir(p.ProjectDir, pathportable.Normalize)
	p.ProjectDir = resolved
	if changed {
		writePrefs(path, p)
	}
	return p
}

// prefProjectDir applies fn to the path part of a preference project key,
// keeping an agent prefix such as "codex:" when present.
func prefProjectDir(p string, fn func(string) (string, bool)) (string, bool) {
	for _, prefix := range []string{AgentClaude + ":", AgentCodex + ":", AgentGemini + ":", AgentQwen + ":"} {
		if strings.HasPrefix(p, prefix) {
			rest, changed := fn(p[len(prefix):])
			return prefix + rest, changed
		}
	}
	return fn(p)
}

// writePrefs stores the preferences with the project path in portable form.
func writePrefs(path string, p Prefs) {
	if path == "" {
		return
	}
	p.ProjectDir, _ = prefProjectDir(p.ProjectDir, func(s string) (string, bool) {
		return pathportable.Portable(s), false
	})
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// SavePrefs stores the UI preferences.
func (m *Model) SavePrefs() {
	if m.prefsPath == "" {
		return
	}
	m.prefs.LastSession = m.selectedID
	m.prefs.ProjectDir = m.selectedProjectDir
	m.prefs.ProjectWidth = m.projectSplit.Pos
	m.prefs.ListWidth = m.listSplit.Pos
	m.prefs.ProjectFilter = m.projectFilter
	m.prefs.AgentFilter = m.agentFilter
	hidden := make([]string, 0, len(m.hiddenTypes))
	for _, kind := range typeFilterOrder {
		if m.hiddenTypes[kind] {
			hidden = append(hidden, kind)
		}
	}
	m.prefs.HiddenTypes = hidden
	writePrefs(m.prefsPath, m.prefs)
}

func (m *Model) postUI(fn func()) {
	if m.post != nil {
		m.post(fn)
	} else {
		fn()
	}
	if m.invalidate != nil {
		m.invalidate()
	}
}

// Activate is called when the history tab becomes visible (and at startup if
// it is the restored tab): it starts the scan and restores the last session.
func (m *Model) Activate() {
	m.scanMu.Lock()
	needScan := !m.scanned && !m.scanning
	if needScan {
		m.scanning = true
	}
	m.scanMu.Unlock()
	if needScan {
		m.startScan()
	}
	if m.scanned {
		m.restoreLastSession()
	}
}

// restoreLastSession loads the previously opened session when none is selected.
func (m *Model) restoreLastSession() {
	if m.selectedID == "" && m.prefs.LastSession != "" {
		if meta, ok := m.findMeta(m.prefs.LastSession, m.prefs.ProjectDir); ok {
			m.startLoad(meta, -1, -1)
		}
	}
}

// ReloadSync scans synchronously (used by tests).
func (m *Model) ReloadSync() error {
	projects, _, err := ScanSources(m.sources, m.cachePath)
	if err != nil {
		return err
	}
	m.applyProjects(projects, "")
	return nil
}

// applyCachedProjects shows the list rebuilt from the index cache while a full
// scan is still running in the background.
func (m *Model) applyCachedProjects(projects []Project) {
	m.allProjects = projects
	m.scanErr = ""
	m.scanned = true
	m.projects = m.allProjects
	m.sortSidebarProjects()
	m.rebuildRows()
}

func (m *Model) applyProjects(projects []Project, errMsg string) {
	m.allProjects = projects
	m.scanErr = errMsg
	m.scanned = true
	m.scanning = false
	m.projects = m.allProjects
	m.sortSidebarProjects()
	// Drop a filter naming a project that no longer exists.
	if m.projectFilter != "" && !m.hasProjectDir(m.projectFilter) {
		m.projectFilter = ""
	}
	m.rebuildRows()
}

// sortSidebarProjects 只对侧栏排序，保留会话列表和搜索的原有顺序。
func (m *Model) sortSidebarProjects() {
	m.sidebarProjects = m.projects
	order := m.prefs.ProjectSort
	if order == projectSortRecent {
		return
	}
	m.sidebarProjects = slices.Clone(m.projects)
	slices.SortFunc(m.sidebarProjects, func(a, b Project) int {
		byName := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		if byName == 0 {
			return strings.Compare(a.Dir, b.Dir)
		}
		if order == projectSortNameDesc {
			return -byName
		}
		return byName
	})
}

// sessionsFor returns a project's sessions that pass the AI tool filter.
func (m *Model) sessionsFor(p Project) []SessionMeta {
	if m.agentFilter == "" {
		return p.Sessions
	}
	var out []SessionMeta
	for _, s := range p.Sessions {
		if s.Agent == m.agentFilter {
			out = append(out, s)
		}
	}
	return out
}

// projectWithSessions returns a copy of p holding only the filtered sessions.
func (m *Model) projectWithSessions(p Project) Project {
	sessions := m.sessionsFor(p)
	fp := p
	fp.Sessions = sessions
	fp.Agents = projectAgents(sessions)
	return fp
}

// AgentFilter returns the selected AI tool ("" = all).
func (m *Model) AgentFilter() string { return m.agentFilter }

// SetAgentFilter filters projects and sessions to one tool ("" = all).
func (m *Model) SetAgentFilter(agent string) {
	if agent != "" && !isKnownAgent(agent) {
		return
	}
	if m.agentFilter == agent {
		return
	}
	m.agentFilter = agent
	m.projects = m.allProjects
	if m.projectFilter != "" && !m.hasProjectDir(m.projectFilter) {
		m.projectFilter = ""
	}
	m.rebuildRows()
	if strings.TrimSpace(m.searchQuery) != "" {
		// Searching builds the search cache lazily, so keep it off the click path.
		m.onSearchChanged()
	}
	m.SavePrefs()
}

func (m *Model) onAgentFilterChanged() {
	m.projects = m.allProjects
	if m.projectFilter != "" && !m.hasProjectDir(m.projectFilter) {
		m.projectFilter = ""
	}
	m.rebuildRows()
	if strings.TrimSpace(m.searchQuery) != "" {
		m.onSearchChanged()
	}
	m.SavePrefs()
}

// AgentCount returns how many sessions a tool has across all projects.
func (m *Model) AgentCount(agent string) int {
	n := 0
	for _, p := range m.allProjects {
		for _, s := range p.Sessions {
			if agent == "" || s.Agent == agent {
				n++
			}
		}
	}
	return n
}

// AgentChoices returns the select options for the tool filter and their labels.
func (m *Model) AgentChoices() ([]string, func(string) string) {
	choices := []string{""}
	for _, agent := range agentOrder {
		if m.AgentCount(agent) > 0 || agent == m.agentFilter {
			choices = append(choices, agent)
		}
	}
	labels := map[string]string{"": "全部工具"}
	for _, agent := range agentOrder {
		labels[agent] = fmt.Sprintf("%s (%d)", agentLabel(agent), m.AgentCount(agent))
	}
	return choices, func(agent string) string { return labels[agent] }
}

// selectProject chooses a project for the middle session list; "" shows all.
func (m *Model) selectProject(dir string) {
	if dir != "" && !m.hasProjectDir(dir) {
		dir = ""
	}
	m.projectFilter = dir
	m.rebuildRows()
	m.SavePrefs()
}

// ProjectFilter returns the currently selected project directory ("" = all).
func (m *Model) ProjectFilter() string { return m.projectFilter }

func (m *Model) hasProjectDir(dir string) bool {
	for _, p := range m.allProjects {
		if p.Dir == dir {
			return true
		}
	}
	return false
}

func (m *Model) startScan() {
	m.scanGen++
	gen := m.scanGen
	cachePath := m.cachePath
	sources := m.sources
	go func() {
		// Show the last saved list at once; the full scan follows and replaces
		// it with fresh metadata.
		if cached := ScanCached(sources, cachePath); len(cached) > 0 {
			m.postUI(func() {
				if m.scanGen != gen {
					return
				}
				m.applyCachedProjects(cached)
				m.restoreLastSession()
			})
		}
		projects, _, err := ScanSources(sources, cachePath)
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		m.postUI(func() {
			if m.scanGen != gen {
				return
			}
			m.applyProjects(projects, msg)
			m.restoreLastSession()
		})
	}()
}

// Refresh rescans in the background.
func (m *Model) Refresh() {
	if m.scanning {
		return
	}
	m.scanning = true
	m.startScan()
}

func (m *Model) findMeta(id, projectDir string) (SessionMeta, bool) {
	var fallback SessionMeta
	found := false
	for _, p := range m.projects {
		for _, s := range p.Sessions {
			if s.ID != id {
				continue
			}
			if projectDir == "" || p.Dir == projectDir {
				return s, true
			}
			// Old preferences stored a tool-specific key; fall back to the
			// session id so a saved session still restores.
			if !found {
				fallback, found = s, true
			}
		}
	}
	return fallback, found
}

func (m *Model) rebuildRows() {
	m.rows = m.rows[:0]
	key := 0
	for _, raw := range m.projects {
		if m.projectFilter != "" && raw.Dir != m.projectFilter {
			continue
		}
		p := m.projectWithSessions(raw)
		if len(p.Sessions) == 0 {
			continue
		}
		key++
		m.rows = append(m.rows, listItem{header: true, label: p.Name, sub: p.Path, count: len(p.Sessions), key: key, project: p})
		for _, s := range p.Sessions {
			key++
			m.rows = append(m.rows, listItem{meta: s, key: key, project: p})
		}
	}
}

// ProjectChoices returns the select choices for the project filter.
func (m *Model) ProjectChoices() ([]string, func(string) string) {
	choices := []string{""}
	labels := map[string]string{"": "全部项目"}
	for _, p := range m.projects {
		choices = append(choices, p.Dir)
		labels[p.Dir] = fmt.Sprintf("%s (%d)", p.Name, len(p.Sessions))
	}
	return choices, func(dir string) string { return labels[dir] }
}

// SelectSync opens a session synchronously (tests).
func (m *Model) SelectSync(meta SessionMeta) error {
	m.selectedID = meta.ID
	m.selectedProjectDir = meta.ProjectDir
	m.selectedMeta = &meta
	m.loadingTranscript = false
	m.loadErr = ""
	m.expanded = map[string]bool{}
	m.subagents = map[string]*Transcript{}
	m.subagentEr = map[string]string{}
	m.findMatches = nil
	m.findPos = 0
	tr := m.cachedTranscript(meta.Path)
	if tr == nil {
		var err error
		tr, err = ParseSessionAgent(meta.Agent, meta.Path)
		if err != nil {
			m.loadErr = err.Error()
			return err
		}
		m.storeTranscript(meta.Path, tr)
	}
	m.jumpPending = false
	m.highlightEntry = -1
	m.applyLoadedTranscript(tr, meta.Title)
	m.transcriptList.ScrollTo(0, ui.ListStart)
	return nil
}

// cachedTranscript returns the parsed transcript kept in memory for path when
// the file has not changed since it was parsed.
func (m *Model) cachedTranscript(path string) *Transcript {
	if path == "" || m.transcriptCache == nil {
		return nil
	}
	ent, ok := m.transcriptCache[path]
	if !ok {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil || st.Size() != ent.size || st.ModTime().UnixNano() != ent.modTime {
		delete(m.transcriptCache, path)
		return nil
	}
	return ent.tr
}

// storeTranscript keeps a small parsed transcript in memory so switching back
// to a recently opened session is instant.
func (m *Model) storeTranscript(path string, tr *Transcript) {
	if path == "" || tr == nil || m.transcriptCache == nil {
		return
	}
	st, err := os.Stat(path)
	if err != nil || st.Size() > maxCachedTranscriptBytes {
		return
	}
	if _, ok := m.transcriptCache[path]; !ok {
		m.transcriptOrder = append(m.transcriptOrder, path)
	}
	m.transcriptCache[path] = cachedTranscript{size: st.Size(), modTime: st.ModTime().UnixNano(), tr: tr}
	for len(m.transcriptOrder) > maxCachedTranscripts {
		oldest := m.transcriptOrder[0]
		m.transcriptOrder = m.transcriptOrder[1:]
		if oldest != path {
			delete(m.transcriptCache, oldest)
		}
	}
}

// applyLoadedTranscript installs a parsed transcript and refreshes the derived
// views. It runs on the window thread.
func (m *Model) applyLoadedTranscript(tr *Transcript, metaTitle string) {
	if tr.Title == "" && metaTitle != "" {
		tr.Title = metaTitle
	}
	m.transcript = tr
	m.rebuildVisible()
	m.recomputeFind()
	if m.jumpPending {
		m.applyJump()
	}
	m.SavePrefs()
}

func (m *Model) startLoad(meta SessionMeta, jumpEntry, jumpBlock int) {
	m.selectedID = meta.ID
	m.selectedProjectDir = meta.ProjectDir
	m.selectedMeta = &meta
	m.transcript = nil
	m.outline = nil
	m.loadingTranscript = true
	m.loadErr = ""
	m.expanded = map[string]bool{}
	m.subagents = map[string]*Transcript{}
	m.subagentEr = map[string]string{}
	m.findMatches = nil
	m.findPos = 0
	m.highlightEntry = -1
	m.loadGen++
	gen := m.loadGen
	m.jumpPending = jumpEntry >= 0
	m.jumpEntry = jumpEntry
	m.jumpBlock = jumpBlock
	m.rebuildRows()
	path := meta.Path
	agent := meta.Agent
	metaTitle := meta.Title
	if tr := m.cachedTranscript(path); tr != nil {
		m.loadingTranscript = false
		m.applyLoadedTranscript(tr, metaTitle)
		return
	}
	go func() {
		tr, err := ParseSessionAgent(agent, path)
		m.postUI(func() {
			if m.loadGen != gen {
				return
			}
			m.loadingTranscript = false
			if err != nil {
				m.loadErr = err.Error()
				return
			}
			m.storeTranscript(path, tr)
			m.applyLoadedTranscript(tr, metaTitle)
		})
	}()
}

func (m *Model) applyJump() {
	m.jumpPending = false
	if m.transcript == nil || m.jumpEntry < 0 || m.jumpEntry >= len(m.transcript.Entries) {
		return
	}
	m.highlightEntry = m.jumpEntry
	// Reveal hidden message types and the matched block when it is inside a
	// tool call or thinking section.
	e := m.transcript.Entries[m.jumpEntry]
	blocks := e.Blocks
	switch e.Role {
	case "user":
		delete(m.hiddenTypes, typeUser)
	case "meta":
		if m.jumpBlock >= 0 && m.jumpBlock < len(blocks) && blocks[m.jumpBlock].Kind == "tool_result" {
			delete(m.hiddenTypes, typeTools)
		} else {
			delete(m.hiddenTypes, typeMeta)
		}
	case "system":
		delete(m.hiddenTypes, typeSystem)
	default:
		if m.jumpBlock == -2 {
			delete(m.hiddenTypes, typeTools)
			for bi, blk := range blocks {
				if blk.Kind == "tool_use" {
					m.expanded[toolKey("", m.jumpEntry, bi)] = true
				}
			}
		} else if m.jumpBlock >= 0 && m.jumpBlock < len(blocks) {
			blk := blocks[m.jumpBlock]
			switch blk.Kind {
			case "thinking":
				delete(m.hiddenTypes, typeThinking)
				m.expanded[thinkingKey("", m.jumpEntry, m.jumpBlock)] = true
			case "tool_use", "tool_result":
				delete(m.hiddenTypes, typeTools)
				if blk.Kind == "tool_use" {
					m.expanded[toolKey("", m.jumpEntry, m.jumpBlock)] = true
				}
			default:
				delete(m.hiddenTypes, typeAssistant)
			}
		} else {
			delete(m.hiddenTypes, typeAssistant)
		}
	}
	m.rebuildVisible()
	if row := m.rowOfEntry(m.jumpEntry); row >= 0 {
		m.transcriptList.ScrollTo(row, ui.ListStart)
	}
}

// ResumeCommand builds the shell command that resumes the session in its own
// tool.
func (m *Model) ResumeCommand(meta SessionMeta) string {
	return resumeCommand(meta, runtime.GOOS)
}

func resumeCommand(meta SessionMeta, goos string) string {
	cmd := "claude --resume"
	switch meta.Agent {
	case AgentCodex:
		cmd = "codex resume"
	case AgentGemini:
		cmd = "gemini --resume"
	case AgentQwen:
		cmd = "qwen --resume"
	}
	cwd := strings.TrimSpace(meta.CWD)
	if goos == "windows" {
		quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		cmd += " " + quote(meta.ID)
		if cwd != "" {
			return "Set-Location -LiteralPath " + quote(cwd) + " -ErrorAction Stop; " + cmd
		}
		return cmd
	}
	id := meta.ID
	if strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) {
		id = "'" + strings.ReplaceAll(id, "'", `'\''`) + "'"
	}
	cmd += " " + id
	if cwd != "" {
		return "cd '" + strings.ReplaceAll(cwd, "'", `'\''`) + "' && " + cmd
	}
	return cmd
}

func (m *Model) copyText(title, text string) {
	if err := app.SetClipboardText(text); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	m.toaster.Show(title, text, ui.ToastSuccess)
}

func (m *Model) CopySessionID(meta SessionMeta) { m.copyText("已复制会话 ID", meta.ID) }
func (m *Model) CopyResumeCommand(meta SessionMeta) {
	m.copyText("已复制恢复命令", m.ResumeCommand(meta))
}

// rowOfEntry maps an entry index to its row in the filtered transcript list.
func (m *Model) rowOfEntry(entry int) int {
	for i, ei := range m.visibleIdx {
		if ei == entry {
			return i
		}
	}
	return -1
}

// isVisible reports whether the message type is currently shown.
func (m *Model) isVisible(kind string) bool { return !m.hiddenTypes[kind] }

// toggleType shows or hides one message type.
func (m *Model) toggleType(kind string) {
	if m.hiddenTypes[kind] {
		delete(m.hiddenTypes, kind)
	} else {
		m.hiddenTypes[kind] = true
	}
	m.rebuildVisible()
	m.SavePrefs()
}

func (m *Model) blockVisible(e Entry, blk Block) bool {
	switch e.Role {
	case "user":
		return m.isVisible(typeUser)
	case "meta":
		if blk.Kind == "tool_result" {
			return m.isVisible(typeTools)
		}
		return m.isVisible(typeMeta)
	case "system":
		return m.isVisible(typeSystem)
	default:
		switch blk.Kind {
		case "thinking":
			return m.isVisible(typeThinking)
		case "tool_use", "tool_result":
			return m.isVisible(typeTools)
		default:
			return m.isVisible(typeAssistant)
		}
	}
}

func (m *Model) entryVisible(e Entry) bool {
	if len(e.Blocks) == 0 {
		switch e.Role {
		case "user":
			return m.isVisible(typeUser)
		case "meta":
			return m.isVisible(typeMeta)
		case "system":
			return m.isVisible(typeSystem)
		default:
			return m.isVisible(typeAssistant)
		}
	}
	for _, b := range e.Blocks {
		if m.blockVisible(e, b) {
			return true
		}
	}
	return false
}

// rebuildVisible recomputes the filtered transcript rows, outline and find
// matches from the current type filters.
func (m *Model) rebuildVisible() {
	m.visibleIdx = m.visibleIdx[:0]
	if m.transcript == nil {
		m.outline = nil
		m.findMatches = nil
		m.findPos = 0
		return
	}
	for _, e := range m.transcript.Entries {
		if m.entryVisible(e) {
			m.visibleIdx = append(m.visibleIdx, e.Index)
		}
	}
	m.outline = m.buildOutline(m.transcript)
	m.recomputeFindQuiet()
}

func (m *Model) buildOutline(tr *Transcript) []OutlineItem {
	var out []OutlineItem
	for _, e := range tr.Entries {
		switch e.Role {
		case "user":
			if !m.isVisible(typeUser) {
				continue
			}
			var parts []string
			for _, b := range e.Blocks {
				if b.Kind == "text" && strings.TrimSpace(b.Text) != "" {
					parts = append(parts, b.Text)
				}
			}
			text := strings.TrimSpace(strings.Join(parts, " "))
			if text == "" {
				continue
			}
			out = append(out, OutlineItem{EntryIndex: e.Index, Role: "user", Label: firstLine(text, 90)})
		case "assistant":
			if !m.isVisible(typeAssistant) {
				continue
			}
			var parts []string
			for _, b := range e.Blocks {
				if b.Kind == "text" && strings.TrimSpace(b.Text) != "" {
					parts = append(parts, b.Text)
				}
			}
			text := strings.TrimSpace(strings.Join(parts, " "))
			if text == "" {
				continue
			}
			out = append(out, OutlineItem{EntryIndex: e.Index, Role: "assistant", Label: firstLine(text, 90)})
		}
	}
	return out
}

// Outline returns the jump targets of the loaded transcript.
func (m *Model) Outline() []OutlineItem { return m.outline }

// Transcript returns the loaded transcript (nil when loading or empty).
func (m *Model) Transcript() *Transcript { return m.transcript }

// Projects returns the scanned projects.
func (m *Model) Projects() []Project { return m.projects }

// filteredProjects returns projects whose sessions are narrowed to the chosen
// AI tool, for global search.
func (m *Model) filteredProjects() []Project {
	if m.agentFilter == "" {
		return m.projects
	}
	var out []Project
	for _, p := range m.projects {
		fp := m.projectWithSessions(p)
		if len(fp.Sessions) > 0 {
			out = append(out, fp)
		}
	}
	return out
}

// cancelSearch stops an in-flight background search.
func (m *Model) cancelSearch() {
	if m.searchCancel != nil {
		m.searchCancel()
		m.searchCancel = nil
	}
}

// SearchSync runs the global search synchronously (tests).
func (m *Model) SearchSync(query string) {
	m.searchQuery = query
	m.searchGen++
	m.cancelSearch()
	q := strings.TrimSpace(query)
	if q == "" {
		m.searchResults = nil
		m.searched = false
		m.searching = false
		return
	}
	m.searchResults = m.runSearch(context.Background(), m.filteredProjects(), q, 80)
	m.searched = true
	m.searching = false
}

// runSearch attaches the lazily built search text to a private copy of the
// projects and searches it. The search cache file is read once per model and
// only refreshed for sessions whose file changed since it was written.
func (m *Model) runSearch(ctx context.Context, projects []Project, query string, limit int) []SearchHit {
	projects = cloneProjectsForSearch(projects)
	m.searchMu.Lock()
	defer m.searchMu.Unlock()
	if ctx.Err() != nil {
		return nil
	}
	if m.searchCache == nil {
		c, _ := loadSearchCache(m.cachePath)
		m.searchCache = c
	}
	if attachSearchCache(projects, m.searchCache) {
		saveSearchCache(m.cachePath, m.searchCache)
	}
	return SearchAllContext(ctx, projects, query, limit)
}

// cloneProjectsForSearch copies the project and session slices so attaching
// search text never writes into the model's slices while the page reads them.
func cloneProjectsForSearch(projects []Project) []Project {
	out := make([]Project, len(projects))
	for i, p := range projects {
		out[i] = p
		out[i].Sessions = slices.Clone(p.Sessions)
		out[i].Agents = slices.Clone(p.Agents)
	}
	return out
}

func (m *Model) onSearchChanged() {
	m.searchGen++
	gen := m.searchGen
	m.cancelSearch()
	q := strings.TrimSpace(m.searchQuery)
	if q == "" {
		m.searchResults = nil
		m.searched = false
		m.searching = false
		return
	}
	m.searching = true
	m.searched = false
	projects := m.filteredProjects()
	ctx, cancel := context.WithCancel(context.Background())
	m.searchCancel = cancel
	go func() {
		timer := time.NewTimer(180 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		res := m.runSearch(ctx, projects, q, 80)
		if ctx.Err() != nil {
			return
		}
		m.postUI(func() {
			if m.searchGen != gen {
				return
			}
			m.searchCancel = nil
			m.searchResults = res
			m.searched = true
			m.searching = false
		})
	}()
}

// OpenSearchHit opens the session of a hit and jumps to its message.
func (m *Model) OpenSearchHit(hit SearchHit) {
	if hit.SessionID == "" {
		return
	}
	meta, ok := m.findMeta(hit.SessionID, hit.ProjectDir)
	if !ok {
		return
	}
	jumpBlock := -1
	if hit.EntryIndex >= 0 && strings.HasPrefix(hit.Field, "工具") {
		// Expand and jump to the matching tool block once loaded.
		jumpBlock = -2
	}
	m.startLoad(meta, hit.EntryIndex, jumpBlock)
}

func (m *Model) recomputeFind() {
	m.recomputeFindQuiet()
	if len(m.findMatches) > 0 {
		m.jumpToFind(0)
	}
}

func (m *Model) recomputeFindQuiet() {
	q := strings.TrimSpace(m.findQuery)
	if m.transcript == nil || q == "" {
		m.findMatches = nil
		m.findPos = 0
		return
	}
	all := FindInTranscript(m.transcript, q)
	out := make([]FindMatch, 0, len(all))
	for _, fm := range all {
		if fm.EntryIndex < 0 || fm.EntryIndex >= len(m.transcript.Entries) {
			continue
		}
		e := m.transcript.Entries[fm.EntryIndex]
		if fm.BlockIndex >= 0 && fm.BlockIndex < len(e.Blocks) {
			if !m.blockVisible(e, e.Blocks[fm.BlockIndex]) {
				continue
			}
		} else if !m.entryVisible(e) {
			continue
		}
		out = append(out, fm)
	}
	m.findMatches = out
	m.findPos = 0
}

func (m *Model) jumpToFind(pos int) {
	if len(m.findMatches) == 0 {
		return
	}
	if pos < 0 {
		pos = len(m.findMatches) - 1
	}
	if pos >= len(m.findMatches) {
		pos = 0
	}
	m.findPos = pos
	fm := m.findMatches[pos]
	m.highlightEntry = fm.EntryIndex
	if m.transcript != nil && fm.EntryIndex >= 0 && fm.EntryIndex < len(m.transcript.Entries) {
		e := m.transcript.Entries[fm.EntryIndex]
		if fm.BlockIndex >= 0 && fm.BlockIndex < len(e.Blocks) {
			blk := e.Blocks[fm.BlockIndex]
			switch blk.Kind {
			case "tool_use":
				m.expanded[toolKey("", fm.EntryIndex, fm.BlockIndex)] = true
			case "thinking":
				m.expanded[thinkingKey("", fm.EntryIndex, fm.BlockIndex)] = true
			}
		}
		if row := m.rowOfEntry(fm.EntryIndex); row >= 0 {
			m.transcriptList.ScrollTo(row, ui.ListStart)
		}
	}
}

// VisibleEntries returns the entry indexes shown under the current filters.
func (m *Model) VisibleEntries() []int { return m.visibleIdx }

func thinkingKey(prefix string, entry, block int) string {
	return fmt.Sprintf("%sthink:%d:%d", prefix, entry, block)
}

func toolKey(prefix string, entry, block int) string {
	return fmt.Sprintf("%stool:%d:%d", prefix, entry, block)
}

func metaKey(prefix string, entry int) string {
	return fmt.Sprintf("%smeta:%d", prefix, entry)
}

// LoadSubagent returns the parsed subagent transcript for a tool call id,
// loading it on first use.
func (m *Model) LoadSubagent(ref *SubagentRef) *Transcript {
	if ref == nil {
		return nil
	}
	if tr, ok := m.subagents[ref.ToolUseID]; ok {
		return tr
	}
	if _, failed := m.subagentEr[ref.ToolUseID]; failed {
		return nil
	}
	tr, err := LoadSubagent(ref.Path)
	if err != nil {
		m.subagentEr[ref.ToolUseID] = err.Error()
		return nil
	}
	m.subagents[ref.ToolUseID] = tr
	return tr
}

// gfx is referenced by view helpers in view.go.
var _ = gfx.Rect{}
