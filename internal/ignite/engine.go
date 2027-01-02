package ignite

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
)

type Status string

const (
	StatusStopped   Status = "stopped"
	StatusCompiling Status = "compiling"
	StatusStarting  Status = "starting"
	StatusRunning   Status = "running"
	StatusStopping  Status = "stopping"
	StatusFailed    Status = "failed"
)

func statusActive(s Status) bool {
	return s == StatusCompiling || s == StatusStarting || s == StatusRunning || s == StatusStopping
}

func statusLabel(s Status) string {
	switch s {
	case StatusCompiling:
		return "编译中…"
	case StatusStarting:
		return "启动中…"
	case StatusRunning:
		return "运行中"
	case StatusStopping:
		return "停止中…"
	case StatusFailed:
		return "失败"
	default:
		return "已停止"
	}
}

const maxLogLines = 5000

// Runtime is the live state of one service: its status and log buffer.
type Runtime struct {
	mu         sync.Mutex
	status     Status
	detail     string
	lines      []string
	rev        uint64
	cmd        *exec.Cmd
	cancel     context.CancelFunc
	classpath  string
	logFile    *os.File
	ports      []int
	pid        int    // leader pid of the running process; also set for adopted processes
	startToken string // OS process start identity, guards PID reuse on adoption
	logEpoch   uint64 // bumped when the log file is cleared; the tail resets its offset
	tailStop   chan struct{}
	tailDone   chan struct{}

	sqls       []SQLEntry
	sqlRev     uint64
	pendingSQL *SQLEntry
	lastSQL    int

	nacosName string
	nacosAddr string

	health HealthState

	errSummary string
}

// SQLEntry is one SQL statement printed by MyBatis in the service log, with
// its parameters substituted.
type SQLEntry struct {
	Time   time.Time
	Method string // mapper method printed before the log message
	SQL    string
	Raw    string
	Params string
	Total  int // rows reported by "<== Total:", -1 when unknown
}

func newRuntime() *Runtime {
	return &Runtime{status: StatusStopped, lastSQL: -1}
}

func (r *Runtime) Status() (Status, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status, r.detail
}

func (r *Runtime) Revision() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rev
}

func (r *Runtime) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.lines))
	copy(out, r.lines)
	return out
}

func (r *Runtime) Ports() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.ports) == 0 {
		return nil
	}
	out := make([]int, len(r.ports))
	copy(out, r.ports)
	return out
}

func (r *Runtime) setPorts(ports []int) {
	r.mu.Lock()
	r.ports = ports
	r.mu.Unlock()
}

func (r *Runtime) SQLs() []SQLEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]SQLEntry, len(r.sqls))
	copy(out, r.sqls)
	return out
}

func (r *Runtime) SQLRevision() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sqlRev
}

const maxSQLEntries = 300

// captureSQL watches one log line for MyBatis's Preparing / Parameters /
// Total lines. The caller holds r.mu.
func (r *Runtime) captureSQL(line string) {
	if m := reMyBatisPreparing.FindStringSubmatch(line); m != nil {
		if r.pendingSQL != nil {
			r.sqls = append(r.sqls, *r.pendingSQL)
			r.pendingSQL = nil
		}
		raw := strings.TrimSpace(m[1])
		if raw != "" {
			r.pendingSQL = &SQLEntry{Time: time.Now(), Method: extractMyBatisMethod(line), SQL: raw, Raw: raw, Total: -1}
		}
		r.lastSQL = -1
		r.trimSQLs()
		r.sqlRev++
		return
	}
	if m := reMyBatisParameters.FindStringSubmatch(line); m != nil {
		if r.pendingSQL != nil {
			p := strings.TrimSpace(m[1])
			r.pendingSQL.Params = p
			r.pendingSQL.SQL = substituteSQL(r.pendingSQL.Raw, p)
			r.sqls = append(r.sqls, *r.pendingSQL)
			r.pendingSQL = nil
			r.lastSQL = len(r.sqls) - 1
			r.trimSQLs()
			r.sqlRev++
		}
		return
	}
	if m := reMyBatisTotal.FindStringSubmatch(line); m != nil {
		if r.lastSQL >= 0 && r.lastSQL < len(r.sqls) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				r.sqls[r.lastSQL].Total = n
				r.sqlRev++
			}
		}
	}
}

// trimSQLs keeps the newest maxSQLEntries statements. The caller holds r.mu.
func (r *Runtime) trimSQLs() {
	if len(r.sqls) > maxSQLEntries {
		drop := len(r.sqls) - maxSQLEntries
		r.sqls = append([]SQLEntry(nil), r.sqls[drop:]...)
		if r.lastSQL >= 0 {
			r.lastSQL -= drop
			if r.lastSQL < 0 {
				r.lastSQL = -1
			}
		}
	}
}

// flushPendingSQL stores a Preparing statement that never got a Parameters
// line (e.g. the process exited right after).
func (r *Runtime) flushPendingSQL() {
	r.mu.Lock()
	if r.pendingSQL != nil {
		r.sqls = append(r.sqls, *r.pendingSQL)
		r.pendingSQL = nil
		r.trimSQLs()
		r.sqlRev++
	}
	r.mu.Unlock()
}

var reNacosRegister = regexp.MustCompile(`(?i)nacos registry,\s*\S+\s+(\S+)\s+(\S+)\s+register finished`)

// NacosRegistration reports the service registered into Nacos, parsed from
// the "nacos registry, DEFAULT_GROUP <service> <ip>:<port> register finished" log.
func (r *Runtime) NacosRegistration() (name, addr string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nacosName == "" {
		return "", "", false
	}
	return r.nacosName, r.nacosAddr, true
}

func (r *Runtime) captureNacos(line string) {
	if m := reNacosRegister.FindStringSubmatch(line); m != nil {
		r.nacosName = m[1]
		r.nacosAddr = m[2]
	}
}

func (r *Runtime) clearNacos() {
	r.mu.Lock()
	r.nacosName, r.nacosAddr = "", ""
	r.mu.Unlock()
}

// setFailed marks the service failed and keeps a short error summary built
// from the log (for "复制错误").
func (r *Runtime) setFailed(detail string) {
	r.mu.Lock()
	r.status = StatusFailed
	r.detail = detail
	r.errSummary = buildErrorSummary(r.lines)
	r.mu.Unlock()
}

// FailureSummary is the error summary recorded by the last failure, "" when
// none is available.
func (r *Runtime) FailureSummary() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.errSummary
}

// errorStartIndex finds the first interesting error line in lines.
func errorStartIndex(lines []string) int {
	for i, l := range lines {
		for _, key := range []string{"ERROR", "Exception", "Caused by", "找不到符号", "编译失败", "启动失败", "BUILD FAILURE", "npm ERR!"} {
			if strings.Contains(l, key) {
				return i
			}
		}
	}
	return -1
}

func buildErrorSummary(lines []string) string {
	start := errorStartIndex(lines)
	if start < 0 {
		start = len(lines) - 20
		if start < 0 {
			start = 0
		}
	}
	end := start + 30
	if end > len(lines) {
		end = len(lines)
	}
	out := make([]string, 0, end-start)
	for _, l := range lines[start:end] {
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func (r *Runtime) setStatus(s Status, detail string) {
	r.mu.Lock()
	r.status = s
	r.detail = detail
	r.mu.Unlock()
}

// recordLine adds one line to the in-memory buffer and extracts SQL/Nacos
// details. The caller holds r.mu.
func (r *Runtime) recordLine(line string) {
	r.lines = append(r.lines, line)
	if len(r.lines) > maxLogLines {
		n := len(r.lines) - maxLogLines
		r.lines = append([]string(nil), r.lines[n:]...)
	}
	r.rev++
	r.captureSQL(line)
	r.captureNacos(line)
}

func (r *Runtime) append(line string) {
	r.mu.Lock()
	r.recordLine(line)
	f := r.logFile
	r.mu.Unlock()
	if f != nil {
		_, _ = f.WriteString(line + "\n")
	}
}

// ingest adds a line written by the service process directly to the log file.
// It does not write the line back to the file.
func (r *Runtime) ingest(line string) {
	r.mu.Lock()
	r.recordLine(line)
	if startedRe.MatchString(line) && r.status == StatusStarting {
		r.status = StatusRunning
	}
	r.mu.Unlock()
}

// Engine owns the service list, their processes and their logs.
type Engine struct {
	dataDir      string
	projectsRoot string
	mu           sync.RWMutex
	services     []Service
	folders      map[string][]string // project -> folder names in order
	rt           map[string]*Runtime
	inv          *app.Invalidator
	extraMu      sync.Mutex
	extraInv     []*app.Invalidator
	jdks         []JDK
	npms         []NpmOption
	notify       func(title, text string)
	mvnBin       string            // override for the Maven executable; empty resolves the installed mvn
	idRemap      map[string]string // old service ID -> migrated ID from this load
	runMu        sync.Mutex
	running      map[string]runningRecord // services kept alive across exits
}

func homeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

func newEngine(dataDir, projectsRoot string) *Engine {
	if dataDir == "" {
		dataDir = filepath.Join(homeDir(), ".svc")
	}
	if projectsRoot == "" {
		projectsRoot = strings.TrimSpace(os.Getenv("IGNITE_PROJECTS_ROOT"))
	}
	if projectsRoot == "" {
		projectsRoot = filepath.Join(homeDir(), "IdeaProjects")
	}
	svcs, folders, idRemap, storeChanged := loadServiceStore(filepath.Join(dataDir, "services.json"))
	e := &Engine{
		dataDir:      dataDir,
		projectsRoot: projectsRoot,
		services:     svcs,
		folders:      folders,
		idRemap:      idRemap,
		rt:           map[string]*Runtime{},
		jdks:         discoverJDKs(),
		npms:         discoverNpms(),
		notify:       defaultNotify,
		running:      map[string]runningRecord{},
	}
	e.reconcileFolders()
	e.backfillPorts()
	if storeChanged {
		_ = e.save()
	}
	e.restoreRunning()
	return e
}

// backfillPorts fills the port of services saved before ports were read from
// their config files, using the same detectors as the import scan.
func (e *Engine) backfillPorts() {
	changed := false
	for i := range e.services {
		s := &e.services[i]
		if s.Port > 0 {
			continue
		}
		p := 0
		if s.isNPM() {
			p = detectNpmPort(s.ModuleDir, s.NpmScript)
		} else if s.ModuleDir != "" {
			p = detectSpringPort(s.ModuleDir, s.Profile)
		}
		if p > 0 {
			s.Port = p
			changed = true
		}
	}
	if changed {
		_ = e.save()
	}
}

func (e *Engine) SetInvalidator(inv *app.Invalidator) { e.inv = inv }

// AddInvalidator wakes another window (the quick window) on updates.
func (e *Engine) AddInvalidator(inv *app.Invalidator) {
	if inv == nil || inv == e.inv {
		return
	}
	e.extraMu.Lock()
	for _, existing := range e.extraInv {
		if existing == inv {
			e.extraMu.Unlock()
			return
		}
	}
	e.extraInv = append(e.extraInv, inv)
	e.extraMu.Unlock()
}

// RemoveInvalidator stops waking a closed quick window.
func (e *Engine) RemoveInvalidator(inv *app.Invalidator) {
	if inv == nil {
		return
	}
	e.extraMu.Lock()
	defer e.extraMu.Unlock()
	for i, existing := range e.extraInv {
		if existing == inv {
			e.extraInv = append(e.extraInv[:i], e.extraInv[i+1:]...)
			return
		}
	}
}

func (e *Engine) invalidate() {
	if e.inv != nil {
		e.inv.Invalidate()
	}
	e.extraMu.Lock()
	extra := append([]*app.Invalidator(nil), e.extraInv...)
	e.extraMu.Unlock()
	for _, inv := range extra {
		inv.Invalidate()
	}
}

func (e *Engine) JDKs() []JDK { return e.jdks }

func (e *Engine) Services() []Service {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]Service, len(e.services))
	copy(out, e.services)
	return out
}

func (e *Engine) Service(id string) (Service, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, s := range e.services {
		if s.ID == id {
			return s, true
		}
	}
	return Service{}, false
}

func (e *Engine) existingIDs() map[string]bool {
	m := map[string]bool{}
	for _, s := range e.Services() {
		m[s.ID] = true
	}
	return m
}

// reconcileFolders keeps the folder lists valid and stores each service's
// folder per group. A multi-group record written before GroupFolders existed
// keeps its Folder in the primary group only; folders copied into the other
// groups by that older layout are removed again when nothing uses them.
func (e *Engine) reconcileFolders() {
	changed := false
	if e.folders == nil {
		e.folders = map[string][]string{}
	}
	for project, list := range e.folders {
		clean := make([]string, 0, len(list))
		for _, n := range list {
			n = normalizeFolder(n)
			if !validFolderName(n) || containsFolder(clean, n) {
				changed = true
				continue
			}
			clean = append(clean, n)
		}
		if len(clean) != len(list) {
			changed = true
		}
		for i := range list {
			if i < len(clean) && clean[i] != list[i] {
				changed = true
				break
			}
		}
		if len(clean) == 0 {
			delete(e.folders, project)
		} else {
			e.folders[project] = clean
		}
	}
	type inheritedFolder struct{ project, folder string }
	var inherited []inheritedFolder
	for i := range e.services {
		s := &e.services[i]
		before := *s
		names := serviceGroupNames(*s)
		legacyShared := len(s.GroupFolders) == 0 && len(names) > 1 && normalizeFolder(s.Folder) != ""
		setServiceGroups(s, names)
		names = serviceGroupNames(*s)
		folders := serviceGroupFolders(*s)
		for _, project := range names {
			if !validFolderName(folders[project]) {
				folders[project] = ""
			}
		}
		applyServiceGroupFolders(s, names, folders)
		if !sameServicePlacement(before, *s) {
			changed = true
		}
		if legacyShared {
			for _, project := range names[1:] {
				inherited = append(inherited, inheritedFolder{project: project, folder: normalizeFolder(before.Folder)})
			}
		}
		for _, project := range names {
			if folder := s.folderInGroup(project); folder != "" && !containsFolder(e.folders[project], folder) {
				e.folders[project] = append(e.folders[project], folder)
				changed = true
			}
		}
	}
	used := map[string]bool{}
	for _, s := range e.services {
		for _, project := range serviceGroupNames(s) {
			if folder := s.folderInGroup(project); folder != "" {
				used[project+"\x00"+folder] = true
			}
		}
	}
	for _, item := range inherited {
		if used[item.project+"\x00"+item.folder] || !containsFolder(e.folders[item.project], item.folder) {
			continue
		}
		list := e.folders[item.project]
		for i, folder := range list {
			if folder != item.folder {
				continue
			}
			list = append(list[:i], list[i+1:]...)
			break
		}
		if len(list) == 0 {
			delete(e.folders, item.project)
		} else {
			e.folders[item.project] = list
		}
		changed = true
	}
	if changed {
		_ = e.save()
	}
}

func (e *Engine) save() error {
	e.mu.RLock()
	cp := make([]Service, len(e.services))
	copy(cp, e.services)
	folders := make(map[string][]string, len(e.folders))
	for project, list := range e.folders {
		folders[project] = append([]string(nil), list...)
	}
	e.mu.RUnlock()
	return saveServiceStore(filepath.Join(e.dataDir, "services.json"), cp, folders)
}

func (e *Engine) AddServices(list []Service) int {
	e.mu.Lock()
	have := map[string]bool{}
	for _, s := range e.services {
		have[s.ID] = true
	}
	n := 0
	for _, s := range list {
		if have[s.ID] {
			continue
		}
		have[s.ID] = true
		setServiceGroups(&s, serviceGroupNames(s))
		if e.folders == nil {
			e.folders = map[string][]string{}
		}
		names := serviceGroupNames(s)
		folders := serviceGroupFolders(s)
		for _, project := range names {
			if !validFolderName(folders[project]) {
				folders[project] = ""
			}
		}
		applyServiceGroupFolders(&s, names, folders)
		for _, project := range names {
			if folder := s.folderInGroup(project); folder != "" && !containsFolder(e.folders[project], folder) {
				e.folders[project] = append(e.folders[project], folder)
			}
		}
		e.services = append(e.services, s)
		n++
	}
	e.mu.Unlock()
	_ = e.save()
	e.invalidate()
	return n
}

// Folders returns the folder names of a project in their display order.
func (e *Engine) Folders(project string) []string {
	project = projectKey(project)
	e.mu.RLock()
	defer e.mu.RUnlock()
	return append([]string(nil), e.folders[project]...)
}

// AddFolder creates an empty folder in the project. It reports false when the
// name is invalid or already used in that project.
func (e *Engine) AddFolder(project, name string) bool {
	project = projectKey(project)
	name = normalizeFolder(name)
	if !validFolderName(name) {
		return false
	}
	e.mu.Lock()
	if containsFolder(e.folders[project], name) {
		e.mu.Unlock()
		return false
	}
	if e.folders == nil {
		e.folders = map[string][]string{}
	}
	e.folders[project] = append(e.folders[project], name)
	e.mu.Unlock()
	_ = e.save()
	e.invalidate()
	return true
}

// RenameFolder renames a folder and moves every service in it along.
func (e *Engine) RenameFolder(project, oldName, newName string) bool {
	project = projectKey(project)
	oldName = normalizeFolder(oldName)
	newName = normalizeFolder(newName)
	if !validFolderName(newName) || oldName == newName {
		return false
	}
	e.mu.Lock()
	list := e.folders[project]
	idx := indexOfName(list, oldName)
	if idx < 0 || containsFolder(list, newName) {
		e.mu.Unlock()
		return false
	}
	list[idx] = newName
	for i := range e.services {
		if serviceInGroup(e.services[i], project) && e.services[i].folderInGroup(project) == oldName {
			setServiceFolderInGroup(&e.services[i], project, newName)
		}
	}
	e.mu.Unlock()
	_ = e.save()
	e.invalidate()
	return true
}

// RemoveFolder deletes a folder; services inside it stay in the project root.
func (e *Engine) RemoveFolder(project, name string) bool {
	project = projectKey(project)
	name = normalizeFolder(name)
	e.mu.Lock()
	list := e.folders[project]
	idx := indexOfName(list, name)
	if idx < 0 {
		e.mu.Unlock()
		return false
	}
	list = append(list[:idx], list[idx+1:]...)
	if len(list) == 0 {
		delete(e.folders, project)
	} else {
		e.folders[project] = list
	}
	for i := range e.services {
		if serviceInGroup(e.services[i], project) && e.services[i].folderInGroup(project) == name {
			setServiceFolderInGroup(&e.services[i], project, "")
		}
	}
	e.mu.Unlock()
	_ = e.save()
	e.invalidate()
	return true
}

// MoveServiceToFolder sets a service's folder in its primary group ("" for
// that group's root).
func (e *Engine) MoveServiceToFolder(id, folder string) bool {
	folder = normalizeFolder(folder)
	if folder == rootFolderTitle {
		folder = ""
	}
	e.mu.Lock()
	idx := -1
	for i := range e.services {
		if e.services[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		e.mu.Unlock()
		return false
	}
	moved := e.moveServiceToFolderLocked(idx, serviceGroupNames(e.services[idx])[0], folder)
	e.mu.Unlock()
	if !moved {
		return false
	}
	_ = e.save()
	e.invalidate()
	return true
}

// MoveServiceToFolderInGroup sets a service's folder in one of its groups.
// The target folder must exist in that group; its folders in other groups stay
// unchanged.
func (e *Engine) MoveServiceToFolderInGroup(id, project, folder string) bool {
	folder = normalizeFolder(folder)
	if folder == rootFolderTitle {
		folder = ""
	}
	project = projectKey(project)
	e.mu.Lock()
	idx := -1
	for i := range e.services {
		if e.services[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		e.mu.Unlock()
		return false
	}
	moved := e.moveServiceToFolderLocked(idx, project, folder)
	e.mu.Unlock()
	if !moved {
		return false
	}
	_ = e.save()
	e.invalidate()
	return true
}

func (e *Engine) moveServiceToFolderLocked(idx int, project, folder string) bool {
	s := &e.services[idx]
	if !serviceInGroup(*s, project) {
		return false
	}
	if folder != "" && !containsFolder(e.folders[project], folder) {
		return false
	}
	if s.folderInGroup(project) == folder {
		return false
	}
	setServiceFolderInGroup(s, project, folder)
	return true
}

// ReorderFolders puts names (all in project) in their new order; any folder
// missing from names keeps its relative place at the end.
func (e *Engine) ReorderFolders(project string, names []string) {
	project = projectKey(project)
	e.mu.Lock()
	cur := e.folders[project]
	if len(cur) < 2 {
		e.mu.Unlock()
		return
	}
	out := make([]string, 0, len(cur))
	for _, n := range names {
		if containsFolder(cur, n) && !containsFolder(out, n) {
			out = append(out, n)
		}
	}
	for _, n := range cur {
		if !containsFolder(out, n) {
			out = append(out, n)
		}
	}
	e.folders[project] = out
	e.mu.Unlock()
	_ = e.save()
	e.invalidate()
}

// RenameGroup replaces oldName with newName in every service's groups; it
// returns how many services changed.
func (e *Engine) RenameGroup(oldName, newName string) int {
	oldName, newName = projectKey(oldName), projectKey(newName)
	if oldName == newName {
		return 0
	}
	e.mu.Lock()
	n := 0
	for i := range e.services {
		original := e.services[i]
		hadNewGroup := serviceInGroup(original, newName)
		oldFolder := original.folderInGroup(oldName)
		names := serviceGroupNames(original)
		changed := false
		for j, name := range names {
			if name == oldName {
				names[j] = newName
				changed = true
			}
		}
		if !changed {
			continue
		}
		clean := make([]string, 0, len(names))
		for _, name := range names {
			if !containsFolder(clean, name) {
				clean = append(clean, name)
			}
		}
		setServiceGroups(&e.services[i], clean)
		if !hadNewGroup && oldFolder != "" {
			setServiceFolderInGroup(&e.services[i], newName, oldFolder)
		}
		n++
	}
	moved := false
	if list, ok := e.folders[oldName]; ok {
		delete(e.folders, oldName)
		dst := e.folders[newName]
		for _, folder := range list {
			if !containsFolder(dst, folder) {
				dst = append(dst, folder)
			}
		}
		e.folders[newName] = dst
		moved = true
	}
	e.mu.Unlock()
	if n > 0 || moved {
		_ = e.save()
		e.invalidate()
	}
	return n
}

// ReorderServices puts ids (all belonging to the same group and kind, in
// their new order) into the service slots they currently occupy; every other
// service keeps its slot.
func (e *Engine) ReorderServices(ids []string) {
	if len(ids) < 2 {
		return
	}
	e.mu.Lock()
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	byID := map[string]Service{}
	var pos []int
	for i, s := range e.services {
		if want[s.ID] {
			byID[s.ID] = s
			pos = append(pos, i)
		}
	}
	if len(pos) != len(ids) {
		e.mu.Unlock()
		return
	}
	for i, id := range ids {
		e.services[pos[i]] = byID[id]
	}
	e.mu.Unlock()
	_ = e.save()
	e.invalidate()
}

// RemoveService deletes a service from the list and forgets its runtime.
func (e *Engine) RemoveService(id string) {
	e.mu.Lock()
	out := make([]Service, 0, len(e.services))
	for _, s := range e.services {
		if s.ID != id {
			out = append(out, s)
		}
	}
	e.services = out
	delete(e.rt, id)
	e.mu.Unlock()
	_ = e.save()
	e.invalidate()
}

func (e *Engine) UpdateService(svc Service) {
	setServiceGroups(&svc, serviceGroupNames(svc))
	svc.Deps = normalizeDeps(svc.Deps)
	e.mu.Lock()
	names := serviceGroupNames(svc)
	folders := serviceGroupFolders(svc)
	for _, project := range names {
		folder := folders[project]
		if !validFolderName(folder) || folder != "" && !containsFolder(e.folders[project], folder) {
			folders[project] = ""
		}
	}
	applyServiceGroupFolders(&svc, names, folders)
	for i := range e.services {
		if e.services[i].ID == svc.ID {
			// A new dependency list must be installed on the next start even
			// when nothing in the service's own sources changed meanwhile.
			if !slices.Equal(e.services[i].Deps, svc.Deps) {
				svc.LastCompile = time.Time{}
			}
			e.services[i] = svc
			break
		}
	}
	e.mu.Unlock()
	_ = e.save()
	e.invalidate()
}

func (e *Engine) setLastCompile(id string, t time.Time) {
	e.mu.Lock()
	for i := range e.services {
		if e.services[i].ID == id {
			e.services[i].LastCompile = t
			break
		}
	}
	e.mu.Unlock()
	_ = e.save()
}

// setLastPorts remembers the ports a service listened on, so the next start
// can check them for conflicts before launching.
func (e *Engine) setLastPorts(id string, ports []int) {
	e.mu.Lock()
	changed := false
	for i := range e.services {
		if e.services[i].ID == id {
			if !equalInts(e.services[i].LastPorts, ports) {
				e.services[i].LastPorts = append([]int(nil), ports...)
				changed = true
			}
			break
		}
	}
	e.mu.Unlock()
	if changed {
		_ = e.save()
	}
}

// targetPorts are the ports a start or a check should look at: the configured
// port, or else the ports the service listened on last time.
func (e *Engine) targetPorts(svc Service) []int {
	if svc.Port > 0 {
		return []int{svc.Port}
	}
	if len(svc.LastPorts) > 0 {
		out := make([]int, len(svc.LastPorts))
		copy(out, svc.LastPorts)
		return out
	}
	return nil
}

func (e *Engine) Runtime(id string) *Runtime {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rt == nil {
		e.rt = map[string]*Runtime{}
	}
	r, ok := e.rt[id]
	if !ok {
		r = newRuntime()
		e.rt[id] = r
	}
	return r
}

func (e *Engine) StatusOf(id string) (Status, string) {
	return e.Runtime(id).Status()
}

func (e *Engine) sendNotify(title, text string) {
	if e.notify != nil {
		go e.notify(title, text)
	}
}

func defaultNotify(title, text string) {
	_ = app.SendNotification(app.Notification{Title: title, Body: text})
}

func (e *Engine) mvnPath() string {
	if strings.TrimSpace(e.mvnBin) != "" {
		return e.mvnBin
	}
	return mvnPathResolve(runtime.GOOS, os.Getenv, homeDir(), fileExists, func(pattern string) []string {
		matches, _ := filepath.Glob(pattern)
		return matches
	}, exec.LookPath)
}

// buildEnv is the environment for compiling and running svc: the user's own
// environment plus JAVA_HOME/PATH for the chosen JDK, PROFILES_ACTIVE and the
// service's own KEY=VALUE lines.
func (e *Engine) buildEnv(svc Service) []string {
	npm := ""
	if svc.isNPM() {
		npm = e.npmPathFor(svc)
	}
	return buildEnvFor(runtime.GOOS, os.Environ(), svc, npm)
}

func buildEnvFor(goos string, environ []string, svc Service, npm string) []string {
	fold := goos == "windows"
	vals := map[string]string{}
	canonical := map[string]string{}
	setVal := func(k, v string) {
		if fold {
			lk := strings.ToLower(k)
			if old, ok := canonical[lk]; ok && old != k {
				delete(vals, old)
			}
			canonical[lk] = k
		}
		vals[k] = v
	}
	getVal := func(k string) (string, bool) {
		if fold {
			if actual, ok := canonical[strings.ToLower(k)]; ok {
				v, ok := vals[actual]
				return v, ok
			}
			return "", false
		}
		v, ok := vals[k]
		return v, ok
	}
	for _, kv := range environ {
		i := strings.IndexByte(kv, '=')
		if i > 0 {
			setVal(kv[:i], kv[i+1:])
		}
	}
	path, _ := getVal("PATH")
	if goos == "windows" {
		if sr, ok := getVal("SystemRoot"); ok && strings.TrimSpace(sr) != "" {
			path = appendPathDirs(path, goos, joinPathFor(goos, sr, "System32"), sr)
		}
	} else {
		path = appendPathDirs(path, goos, "/usr/bin", "/bin", "/usr/sbin", "/sbin")
		if goos == "darwin" {
			path = prependPathDirs(path, goos, "/opt/homebrew/bin", "/usr/local/bin")
		} else {
			path = prependPathDirs(path, goos, "/usr/local/bin")
		}
	}
	if svc.JDK != "" {
		setVal("JAVA_HOME", svc.JDK)
		path = prependPathDirs(path, goos, joinPathFor(goos, svc.JDK, "bin"))
	}
	if svc.isNPM() {
		if dir := dirForPath(goos, npm); dir != "" {
			path = prependPathDirs(path, goos, dir)
		}
	}
	setVal("PATH", path)
	if svc.Profile != "" {
		setVal("PROFILES_ACTIVE", svc.Profile)
	}
	for _, line := range strings.Split(svc.Env, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.IndexByte(line, '='); i > 0 {
			k := strings.TrimSpace(line[:i])
			v := strings.TrimSpace(line[i+1:])
			if k != "" {
				setVal(k, v)
			}
		}
	}
	out := make([]string, 0, len(vals))
	for k, v := range vals {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

var startedRe = regexp.MustCompile(`Started .+ in [\d.]+ seconds`)

// Start launches a service: compile (per its mode), resolve classpath, start
// the java process and follow its output.
func (e *Engine) Start(id string) {
	svc, ok := e.Service(id)
	if !ok {
		return
	}
	rt := e.Runtime(id)
	rt.mu.Lock()
	if statusActive(rt.status) {
		rt.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	rt.cancel = cancel
	rt.status = StatusStarting
	rt.detail = ""
	rt.lines = nil
	rt.ports = nil
	rt.sqls = nil
	rt.pendingSQL = nil
	rt.lastSQL = -1
	rt.nacosName = ""
	rt.nacosAddr = ""
	rt.health = HealthState{}
	rt.errSummary = ""
	rt.classpath = ""
	rt.pid = 0
	rt.startToken = ""
	rt.sqlRev++
	rt.rev++
	rt.logEpoch++
	if rt.logFile != nil {
		_ = rt.logFile.Close()
		rt.logFile = nil
	}
	_ = os.MkdirAll(filepath.Join(e.dataDir, "logs"), 0o755)
	if f, err := os.OpenFile(filepath.Join(e.dataDir, "logs", id+".log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_APPEND, 0o644); err == nil {
		rt.logFile = f
	}
	rt.mu.Unlock()
	e.invalidate()
	go e.run(ctx, svc, rt)
}

func (e *Engine) run(ctx context.Context, svc Service, rt *Runtime) {
	defer func() {
		rt.mu.Lock()
		if rt.logFile != nil {
			_ = rt.logFile.Close()
			rt.logFile = nil
		}
		rt.mu.Unlock()
	}()
	env := e.buildEnv(svc)
	if svc.isNPM() {
		e.runNPM(ctx, svc, rt, env)
		return
	}

	// 1. compile, per the service's compile mode
	compile := false
	switch svc.CompileMode {
	case "direct":
		compile = false
	case "compile":
		compile = true
	default: // auto
		compile = svc.LastCompile.IsZero() || e.sourcesChanged(svc)
	}
	if compile {
		rt.setStatus(StatusCompiling, "")
		e.invalidate()
		if err := e.installDependencyModules(ctx, svc, env, rt); err != nil {
			if ctx.Err() != nil {
				e.finishStopped(rt, "已取消编译")
				return
			}
			rt.append(">>> 依赖模块安装失败: " + err.Error())
			rt.setFailed("依赖模块安装失败")
			e.invalidate()
			e.sendNotify("依赖模块安装失败", svc.Name)
			return
		}
		err, lines := e.runCompile(ctx, svc, rt, env)
		if err != nil && ctx.Err() == nil {
			// The missing class may live in a sibling Maven module of the same
			// IDEA project whose jar in ~/.m2 is stale (IDEA compiles it from
			// source). Install that module and compile once more.
			if syms := missingSymbols(lines); len(syms) > 0 && e.repairMissingSymbols(ctx, svc, syms, env, rt) {
				rt.append(">>> 重试编译…")
				e.invalidate()
				err, _ = e.runCompile(ctx, svc, rt, env)
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				e.finishStopped(rt, "已取消编译")
				return
			}
			rt.append(">>> 编译失败: " + err.Error())
			rt.setFailed("编译失败")
			e.invalidate()
			e.sendNotify("编译失败", svc.Name)
			return
		}
		now := time.Now()
		e.setLastCompile(svc.ID, now)
		svc.LastCompile = now
	}
	if ctx.Err() != nil {
		e.finishStopped(rt, "已取消")
		return
	}

	// 2. port check
	rt.setStatus(StatusStarting, "")
	e.invalidate()
	if svc.Port > 0 {
		if h, busy := checkPort(svc.Port); busy {
			rt.append(fmt.Sprintf(">>> 端口 %d 已被占用（%s），启动中止", svc.Port, h.describe()))
			rt.setFailed(fmt.Sprintf("端口 %d 被占用", svc.Port))
			e.invalidate()
			e.sendNotify("端口被占用", svc.Name+" · 端口 "+strconv.Itoa(svc.Port))
			return
		}
	}

	// 3. classpath
	cp, err := e.ensureClasspath(ctx, svc, rt, env)
	if err != nil {
		if ctx.Err() != nil {
			e.finishStopped(rt, "已取消")
			return
		}
		rt.append(">>> 解析依赖失败: " + err.Error())
		rt.setFailed("依赖解析失败")
		e.invalidate()
		e.sendNotify("依赖解析失败", svc.Name)
		return
	}

	// 4. the java process
	javaBin := javaExecutableFor(runtime.GOOS, svc.JDK)
	var args []string
	if runtime.GOOS == "windows" && !strings.Contains(svc.VMOptions, "-Dfile.encoding=") {
		args = append(args, "-Dfile.encoding=UTF-8")
	}
	if strings.TrimSpace(svc.VMOptions) != "" {
		args = append(args, splitArgs(svc.VMOptions)...)
	}
	cpArg := cp
	if runtime.GOOS == "windows" && len(cp) > 8000 {
		cacheDir := filepath.Join(e.dataDir, "cache")
		_ = os.MkdirAll(cacheDir, 0o755)
		jarPath := filepath.Join(cacheDir, fmt.Sprintf("%s-%d.classpath.jar", svc.ID, time.Now().UnixNano()))
		if err := writeClasspathJar(jarPath, cp); err != nil {
			rt.append(">>> 生成 classpath jar 失败: " + err.Error())
			rt.setFailed("无法启动 java")
			e.invalidate()
			e.sendNotify("无法启动 java", svc.Name)
			return
		}
		cpArg = jarPath
		defer os.Remove(jarPath)
	}
	args = append(args, "-cp", cpArg, svc.MainClass)
	cmd := command(javaBin, args...)
	cmd.Dir = svc.ModuleDir
	cmd.Env = env
	setProcessGroup(cmd)
	logFile, logOffset := rt.logTarget()
	if logFile != nil {
		// The child writes straight to the log file so the service keeps
		// running and logging after Ignite exits; Ignite follows the file.
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	} else {
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
	}
	if err := cmd.Start(); err != nil {
		rt.append(">>> 启动 java 进程失败: " + err.Error())
		rt.setFailed("无法启动 java")
		e.invalidate()
		e.sendNotify("无法启动 java", svc.Name)
		return
	}
	pid := cmd.Process.Pid
	token := processToken(pid)
	rt.mu.Lock()
	rt.cmd = cmd
	rt.pid = pid
	rt.startToken = token
	rt.mu.Unlock()
	e.recordRunning(svc.ID, pid, token)
	e.startLogTail(rt, e.LogPath(svc.ID), logOffset, "")
	e.invalidate()
	go e.watchPorts(ctx, rt, svc.ID, pid)
	go e.watchHealth(ctx, rt, svc, pid)

	waitErr := cmd.Wait()
	e.stopLogTail(rt)
	rt.flushPendingSQL()
	e.clearRunning(svc.ID)

	rt.mu.Lock()
	st := rt.status
	cancel := rt.cancel
	rt.cmd = nil
	rt.pid = 0
	rt.startToken = ""
	rt.cancel = nil
	rt.ports = nil
	rt.nacosName = ""
	rt.nacosAddr = ""
	rt.health = HealthState{}
	rt.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if st == StatusStopping {
		e.finishStopped(rt, "")
		return
	}
	detail := "进程已退出"
	if waitErr != nil && !errors.Is(waitErr, exec.ErrWaitDelay) {
		detail = "进程已退出 (" + waitErr.Error() + ")"
	}
	rt.append(">>> " + detail)
	rt.setFailed(detail)
	e.invalidate()
	if st == StatusRunning {
		e.sendNotify("服务已退出", svc.Name)
	} else {
		e.sendNotify("服务启动失败", svc.Name)
	}
}

func (e *Engine) finishStopped(rt *Runtime, detail string) {
	rt.mu.Lock()
	rt.cmd = nil
	rt.pid = 0
	rt.startToken = ""
	rt.cancel = nil
	rt.ports = nil
	rt.nacosName = ""
	rt.nacosAddr = ""
	rt.health = HealthState{}
	rt.mu.Unlock()
	rt.setStatus(StatusStopped, detail)
	e.invalidate()
}

// Stop ends the service's process group, killing it if it does not exit
// within 5 seconds.
func (e *Engine) Stop(id string) {
	rt := e.Runtime(id)
	rt.mu.Lock()
	st := rt.status
	if st == StatusStopped || st == StatusFailed {
		rt.mu.Unlock()
		return
	}
	cancel := rt.cancel
	pid := rt.pid
	if pid == 0 && rt.cmd != nil && rt.cmd.Process != nil {
		pid = rt.cmd.Process.Pid
	}
	if st == StatusCompiling || pid == 0 {
		if cancel != nil {
			cancel()
		}
		rt.mu.Unlock()
		return
	}
	rt.status = StatusStopping
	rt.detail = ""
	rt.mu.Unlock()
	e.invalidate()
	go func() {
		terminateGroup(pid)
		for i := 0; i < 50; i++ {
			time.Sleep(100 * time.Millisecond)
			rt.mu.Lock()
			gone := rt.pid != pid || !pidAlive(pid)
			rt.mu.Unlock()
			if gone {
				return
			}
		}
		killGroup(pid)
	}()
}

// Restart stops the service and starts it again once the old process is gone.
func (e *Engine) Restart(id string) {
	rt := e.Runtime(id)
	rt.mu.Lock()
	active := statusActive(rt.status)
	rt.mu.Unlock()
	if active {
		e.Stop(id)
	}
	go func() {
		for i := 0; i < 120; i++ {
			rt.mu.Lock()
			still := statusActive(rt.status)
			rt.mu.Unlock()
			if !still {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		e.Start(id)
	}()
}

// LogPath is where the service's log is written.
func (e *Engine) LogPath(id string) string {
	return filepath.Join(e.dataDir, "logs", id+".log")
}

// ClearLog empties the in-memory log and SQL buffers and truncates the log
// file; a running process keeps writing to the fresh file.
func (e *Engine) ClearLog(id string) {
	rt := e.Runtime(id)
	rt.mu.Lock()
	rt.lines = nil
	rt.sqls = nil
	rt.pendingSQL = nil
	rt.lastSQL = -1
	rt.rev++
	rt.sqlRev++
	rt.logEpoch++
	path := e.LogPath(id)
	if rt.logFile != nil {
		_ = rt.logFile.Truncate(0)
	} else {
		_ = os.Remove(path)
	}
	rt.mu.Unlock()
	e.invalidate()
}

// StopAllSync ends every running service's process group and waits for them
// to exit (SIGTERM, then SIGKILL after 3 seconds). Called when the app quits
// with "退出时保留服务运行" turned off.
func (e *Engine) StopAllSync() {
	e.mu.RLock()
	rts := make([]*Runtime, 0, len(e.rt))
	for _, r := range e.rt {
		rts = append(rts, r)
	}
	e.mu.RUnlock()
	var pids []int
	for _, rt := range rts {
		rt.mu.Lock()
		if rt.cancel != nil {
			rt.cancel()
		}
		pid := rt.pid
		if pid == 0 && rt.cmd != nil && rt.cmd.Process != nil {
			pid = rt.cmd.Process.Pid
		}
		if pid > 0 {
			pids = append(pids, pid)
			rt.status = StatusStopping
		}
		rt.mu.Unlock()
	}
	if len(pids) > 0 {
		for _, pid := range pids {
			terminateGroup(pid)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			alive := false
			for _, pid := range pids {
				if groupAlive(pid) {
					alive = true
					break
				}
			}
			if !alive {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		for _, pid := range pids {
			killGroup(pid)
		}
	}
	e.clearAllRunning()
}

// ensureClasspath resolves the runtime classpath of svc's Maven module and
// caches it on the Runtime. It joins the runtime and compile scopes, like
// IDEA's run classpath: `runtime` alone leaves out `provided` dependencies
// (e.g. mybatis-plus-extension through a shared starter), which some Spring
// services need at startup even though they are not packaged.
func (e *Engine) ensureClasspath(ctx context.Context, svc Service, rt *Runtime, env []string) (string, error) {
	rt.mu.Lock()
	cp := rt.classpath
	rt.mu.Unlock()
	if cp != "" {
		return cp, nil
	}
	cacheDir := filepath.Join(e.dataDir, "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	runtimeFile := filepath.Join(cacheDir, svc.ID+".cp")
	compileFile := filepath.Join(cacheDir, svc.ID+".compile.cp")
	_ = os.Remove(runtimeFile)
	_ = os.Remove(compileFile)
	if err := e.buildClasspath(ctx, svc, env, rt, "runtime", runtimeFile); err != nil {
		return "", err
	}
	// compile scope adds provided/system dependencies; ignore its failure
	_ = e.buildClasspath(ctx, svc, env, rt, "compile", compileFile)
	runtimeDeps := readClasspathFile(runtimeFile)
	if len(runtimeDeps) == 0 {
		return "", fmt.Errorf("classpath 为空")
	}
	seen := map[string]bool{}
	var deps []string
	for _, d := range runtimeDeps {
		if !seen[d] {
			seen[d] = true
			deps = append(deps, d)
		}
	}
	for _, d := range readClasspathFile(compileFile) {
		if !seen[d] {
			seen[d] = true
			deps = append(deps, d)
		}
	}
	classes := filepath.Join(svc.ModuleDir, "target", "classes")
	full := classes + string(os.PathListSeparator) + strings.Join(deps, string(os.PathListSeparator))
	rt.mu.Lock()
	rt.classpath = full
	rt.mu.Unlock()
	return full, nil
}

// buildClasspath runs `dependency:build-classpath` for one scope into outFile.
func (e *Engine) buildClasspath(ctx context.Context, svc Service, env []string, rt *Runtime, scope, outFile string) error {
	args := []string{"-B", "-f", filepath.Join(svc.MavenRoot, "pom.xml")}
	if svc.MavenModule != "" {
		args = append(args, "-pl", svc.MavenModule)
	}
	args = append(args, "dependency:build-classpath", "-Dmdep.outputFile="+outFile, "-DincludeScope="+scope)
	cmd := commandContext(ctx, e.mvnPath(), args...)
	cmd.Dir = svc.ModuleDir
	cmd.Env = env
	setProcessGroup(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		tail := strings.TrimSpace(string(out))
		if len(tail) > 800 {
			tail = tail[len(tail)-800:]
		}
		if tail != "" {
			rt.append(">>> " + tail)
		}
		return fmt.Errorf("%v", err)
	}
	return nil
}

func readClasspathFile(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range strings.Split(strings.TrimSpace(string(b)), string(os.PathListSeparator)) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// runStream runs a command with output streamed into rt's log.
func runStream(ctx context.Context, bin string, args []string, dir string, env []string, rt *Runtime, capture *[]string) error {
	cmd := command(bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	setProcessGroup(cmd)
	rt.mu.Lock()
	rt.cmd = cmd
	rt.mu.Unlock()
	defer func() {
		rt.mu.Lock()
		rt.cmd = nil
		rt.mu.Unlock()
	}()
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		return err
	}
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			terminateGroup(cmd.Process.Pid)
		case <-stop:
		}
	}()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			rt.append(line)
			if capture != nil {
				*capture = append(*capture, line)
			}
		}
	}()
	err := cmd.Wait()
	_ = pw.Close()
	close(stop)
	wg.Wait()
	return err
}

// sourcesChanged reports whether any source, resource or pom under the
// service's Maven root or one of its local dependency modules (configured or
// auto-detected) is newer than its last successful compile.
func (e *Engine) sourcesChanged(svc Service) bool {
	if svc.LastCompile.IsZero() {
		return true
	}
	roots := append([]string{svc.MavenRoot}, e.serviceDeps(svc)...)
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		if dirSourcesChanged(root, svc.LastCompile) {
			return true
		}
	}
	return false
}

func dirSourcesChanged(root string, since time.Time) bool {
	cleanRoot := filepath.Clean(root)
	changed := false
	_ = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != cleanRoot && skipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".java", ".kt", ".xml", ".yml", ".yaml", ".properties":
		default:
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(since) {
			changed = true
			return fs.SkipAll
		}
		return nil
	})
	return changed
}

// portHolder describes the process listening on port, best effort.
func portHolder(port int) string {
	h := portHolderInfo(port)
	if h.PID <= 0 {
		return ""
	}
	if h.Command == "" {
		return " (pid " + strconv.Itoa(h.PID) + ")"
	}
	return " (pid " + strconv.Itoa(h.PID) + ": " + h.Command + ")"
}

// splitArgs splits a command line into arguments, honouring single and double
// quotes and backslash escapes.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inWord := false
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else {
				cur.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote = c
			inWord = true
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			inWord = true
		case c == ' ' || c == '\t' || c == '\n':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

// installDependencyModules installs the service's configured local Maven
// dependency projects into ~/.m2 before the service is compiled. A dependency
// in a separate Maven project is resolved from ~/.m2 rather than its source
// tree, so editing its classes or mapper XML would otherwise keep using the
// stale jar installed earlier.
func (e *Engine) installDependencyModules(ctx context.Context, svc Service, env []string, rt *Runtime) error {
	for _, dir := range e.serviceDeps(svc) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !fileExists(filepath.Join(dir, "pom.xml")) {
			rt.append(">>> 依赖模块缺少 pom.xml: " + dir)
			return fmt.Errorf("%s 不是 Maven 工程目录（缺少 pom.xml）", dir)
		}
		rt.append(">>> 安装本地依赖模块 " + dir)
		e.invalidate()
		if !e.installModule(ctx, dir, dir, env, rt) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%s 安装失败", dir)
		}
	}
	return nil
}

// runCompile runs the Maven install of svc's module, returning the error and
// the output lines (for diagnosing missing symbols).
func (e *Engine) runCompile(ctx context.Context, svc Service, rt *Runtime, env []string) (error, []string) {
	args := []string{"-B", "-f", filepath.Join(svc.MavenRoot, "pom.xml")}
	if svc.MavenModule != "" {
		args = append(args, "-pl", svc.MavenModule, "-am")
	}
	args = append(args, "-DskipTests", "-Dmaven.test.skip=true", "install")
	rt.append(">>> " + e.mvnPath() + " " + strings.Join(args, " "))
	var lines []string
	err := runStream(ctx, e.mvnPath(), args, svc.ModuleDir, env, rt, &lines)
	return err, lines
}

type missingSymbol struct {
	Class, Package string
}

var (
	reSymZh = regexp.MustCompile(`符号:\s*(?:类|接口|枚举)\s+([A-Za-z_]\w*)`)
	reSymEn = regexp.MustCompile(`symbol:\s+(?:class|interface|enum)\s+([A-Za-z_]\w*)`)
	rePkgZh = regexp.MustCompile(`位置:\s*程序包\s+([A-Za-z_][\w.]*)`)
	rePkgEn = regexp.MustCompile(`location:\s+package\s+([A-Za-z_][\w.]*)`)
)

// missingSymbols extracts "cannot find symbol: class X / package p" pairs from
// Maven compiler output.
func missingSymbols(lines []string) []missingSymbol {
	var out []missingSymbol
	seen := map[missingSymbol]bool{}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		var cls string
		if m := reSymZh.FindStringSubmatch(l); m != nil {
			cls = m[1]
		} else if m := reSymEn.FindStringSubmatch(l); m != nil {
			cls = m[1]
		}
		if cls == "" {
			continue
		}
		for j := i + 1; j < len(lines) && j <= i+3; j++ {
			l2 := lines[j]
			var pkg string
			if m := rePkgZh.FindStringSubmatch(l2); m != nil {
				pkg = m[1]
			} else if m := rePkgEn.FindStringSubmatch(l2); m != nil {
				pkg = m[1]
			}
			if pkg != "" {
				sym := missingSymbol{Class: cls, Package: pkg}
				if !seen[sym] {
					seen[sym] = true
					out = append(out, sym)
				}
				break
			}
			if reSymZh.MatchString(l2) || reSymEn.MatchString(l2) {
				break
			}
		}
	}
	return out
}

// repairMissingSymbols looks for the missing classes' sources in the same IDEA
// project and installs the Maven modules that own them into ~/.m2.
func (e *Engine) repairMissingSymbols(ctx context.Context, svc Service, syms []missingSymbol, env []string, rt *Runtime) bool {
	if svc.ProjectDir == "" {
		return false
	}
	wanted := map[string]bool{}
	for _, s := range syms {
		parts := append(strings.Split(s.Package, "."), s.Class+".java")
		wanted[filepath.ToSlash(filepath.Join(parts...))] = true
	}
	modules := map[string]bool{}
	_ = filepath.WalkDir(svc.ProjectDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != svc.ProjectDir && skipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".java") {
			return nil
		}
		slashed := filepath.ToSlash(path)
		for rel := range wanted {
			if strings.HasSuffix(slashed, "/"+rel) {
				if md := nearestModuleDir(filepath.Dir(path)); md != "" && md != svc.ModuleDir {
					modules[md] = true
				}
				delete(wanted, rel)
			}
		}
		if len(wanted) == 0 {
			return fs.SkipAll
		}
		return nil
	})
	if len(modules) == 0 {
		return false
	}
	ok := false
	for md := range modules {
		rt.append(">>> 缺失类来自同工程模块 " + md + "，自动安装到本地仓库")
		e.invalidate()
		if e.installModule(ctx, md, svc.ProjectDir, env, rt) {
			ok = true
		}
	}
	return ok
}

func nearestModuleDir(dir string) string {
	for {
		if fileExists(filepath.Join(dir, "pom.xml")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// installModule installs one Maven module: first its own pom (unrelated broken
// siblings in the aggregator do not block it), then via its aggregator.
func (e *Engine) installModule(ctx context.Context, moduleDir, projectDir string, env []string, rt *Runtime) bool {
	args := []string{"-B", "-f", filepath.Join(moduleDir, "pom.xml"), "-DskipTests", "-Dmaven.test.skip=true", "install"}
	rt.append(">>> " + e.mvnPath() + " " + strings.Join(args, " "))
	if err := runStream(ctx, e.mvnPath(), args, moduleDir, env, rt, nil); err == nil {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	root, rel := findMavenRoot(moduleDir, projectDir)
	if root == moduleDir || rel == "" {
		return false
	}
	a2 := []string{"-B", "-f", filepath.Join(root, "pom.xml"), "-pl", rel, "-am", "-DskipTests", "-Dmaven.test.skip=true", "install"}
	rt.append(">>> " + e.mvnPath() + " " + strings.Join(a2, " "))
	return runStream(ctx, e.mvnPath(), a2, moduleDir, env, rt, nil) == nil
}

// runNPM installs dependencies when needed and runs the chosen package.json
// script with `npm run <script>`.
func (e *Engine) runNPM(ctx context.Context, svc Service, rt *Runtime, env []string) {
	npm := e.npmPathFor(svc)
	if npmInstallNeeded(svc) {
		rt.setStatus(StatusCompiling, "")
		e.invalidate()
		args := []string{"install"}
		rt.append(">>> " + npm + " " + strings.Join(args, " "))
		if err := runStream(ctx, npm, args, svc.ModuleDir, env, rt, nil); err != nil {
			if ctx.Err() != nil {
				e.finishStopped(rt, "已取消安装")
				return
			}
			rt.append(">>> npm install 失败: " + err.Error())
			rt.setFailed("安装依赖失败")
			e.invalidate()
			e.sendNotify("npm install 失败", svc.Name)
			return
		}
	}
	if ctx.Err() != nil {
		e.finishStopped(rt, "已取消")
		return
	}
	if npmBinsBroken(svc.ModuleDir) {
		rt.append(">>> 检测到 node_modules/.bin 链接失效（零字节文件），自动重建 bin 链接")
		e.invalidate()
		rebuildArgs := []string{"rebuild", "--bin-links", "--ignore-scripts"}
		rt.append(">>> " + npm + " " + strings.Join(rebuildArgs, " "))
		if err := runStream(ctx, npm, rebuildArgs, svc.ModuleDir, env, rt, nil); err != nil {
			rt.append(">>> 重建 node_modules/.bin 失败，继续尝试启动: " + err.Error())
		}
	}
	if svc.Port > 0 {
		if h, busy := checkPort(svc.Port); busy {
			rt.append(fmt.Sprintf(">>> 端口 %d 已被占用（%s），启动中止", svc.Port, h.describe()))
			rt.setFailed(fmt.Sprintf("端口 %d 被占用", svc.Port))
			e.invalidate()
			e.sendNotify("端口被占用", svc.Name+" · 端口 "+strconv.Itoa(svc.Port))
			return
		}
	}
	rt.setStatus(StatusStarting, "")
	e.invalidate()
	args := []string{"run", svc.NpmScript}
	rt.append(">>> " + npm + " " + strings.Join(args, " "))
	cmd := command(npm, args...)
	cmd.Dir = svc.ModuleDir
	cmd.Env = env
	setProcessGroup(cmd)
	logFile, logOffset := rt.logTarget()
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	} else {
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
	}
	if err := cmd.Start(); err != nil {
		rt.append(">>> 启动 npm 失败: " + err.Error())
		rt.setFailed("无法启动 npm")
		e.invalidate()
		e.sendNotify("无法启动 npm", svc.Name)
		return
	}
	pid := cmd.Process.Pid
	token := processToken(pid)
	rt.mu.Lock()
	rt.cmd = cmd
	rt.pid = pid
	rt.startToken = token
	rt.mu.Unlock()
	e.recordRunning(svc.ID, pid, token)
	e.startLogTail(rt, e.LogPath(svc.ID), logOffset, "")
	e.invalidate()
	go e.watchPorts(ctx, rt, svc.ID, pid)
	go e.watchHealth(ctx, rt, svc, pid)
	// npm dev servers have no single "Started" line: alive after a short grace
	// period counts as running (a port tag follows once it listens).
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			if st, _ := rt.Status(); st == StatusStarting {
				rt.setStatus(StatusRunning, "")
				e.invalidate()
			}
		}
	}()
	waitErr := cmd.Wait()
	e.stopLogTail(rt)
	rt.flushPendingSQL()
	e.clearRunning(svc.ID)
	rt.mu.Lock()
	st := rt.status
	cancel := rt.cancel
	rt.cmd = nil
	rt.pid = 0
	rt.startToken = ""
	rt.cancel = nil
	rt.ports = nil
	rt.nacosName = ""
	rt.nacosAddr = ""
	rt.health = HealthState{}
	rt.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if st == StatusStopping {
		e.finishStopped(rt, "")
		return
	}
	detail := "进程已退出"
	if waitErr != nil && !errors.Is(waitErr, exec.ErrWaitDelay) {
		detail = "进程已退出 (" + waitErr.Error() + ")"
	}
	rt.append(">>> " + detail)
	rt.setFailed(detail)
	e.invalidate()
	if st == StatusRunning {
		e.sendNotify("服务已退出", svc.Name)
	} else {
		e.sendNotify("服务启动失败", svc.Name)
	}
}

// watchPorts polls the listening TCP ports of the process group started with
// pid and publishes them on rt while the process runs.
func (e *Engine) watchPorts(ctx context.Context, rt *Runtime, svcID string, pid int) {
	var last []int
	for i := 0; ; i++ {
		// poll often while the service boots, then slow down once ports settled
		wait := 600 * time.Millisecond
		if i > 25 {
			wait = 3 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		rt.mu.Lock()
		active := rt.status != StatusStopping &&
			(rt.pid == pid || (rt.pid == 0 && rt.cmd != nil && rt.cmd.Process != nil && rt.cmd.Process.Pid == pid))
		rt.mu.Unlock()
		if !active {
			return
		}
		ports := listenPorts(pid)
		if !equalInts(ports, last) {
			last = ports
			rt.setPorts(ports)
			e.setLastPorts(svcID, ports)
			e.invalidate()
		}
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
