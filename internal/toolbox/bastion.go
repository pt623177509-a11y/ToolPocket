package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	clientDBX           = "dbx"
	clientDataGrip      = "datagrip"
	clientLabelDBX      = "DBX"
	clientLabelDataGrip = "DataGrip"
)

// bastionPaths are the files and apps the bastion status tool inspects. They
// are macOS paths, matching ~/bin/bastion-shim and the usmsso session files.
type bastionPaths struct {
	sessionsDir string
	tnsFile     string
	clientFile  string
	opsConfig   string
	dbeaverJSON string
	shimLog     string
	shimScript  string
	dbeaverBin  string
	dbeaverOrig string
	dbxApp      string
	datagripApp string
	dbeaverApp  string
}

func defaultBastionPaths() bastionPaths {
	home, _ := os.UserHomeDir()
	return bastionPaths{
		sessionsDir: filepath.Join(home, ".bastion_tns", "sessions"),
		tnsFile:     filepath.Join(home, ".bastion_tns", "tnsnames.ora"),
		clientFile:  filepath.Join(home, ".bastion_tns", "client"),
		opsConfig:   filepath.Join(home, "Library", "Application Support", "OperationsClient", "store-conf.json"),
		dbeaverJSON: filepath.Join(home, "Library", "DBeaverData", "workspace6", "General", ".dbeaver", "data-sources-tns-127.0.0.1.json"),
		shimLog:     filepath.Join(home, "Library", "Logs", "bastion-shim.log"),
		shimScript:  filepath.Join(home, "bin", "bastion-shim"),
		dbeaverBin:  "/Applications/DBeaver.app/Contents/MacOS/dbeaver",
		dbeaverOrig: "/Applications/DBeaver.app/Contents/MacOS/dbeaver.orig",
		dbxApp:      "/Applications/DBX.app",
		datagripApp: "/Applications/DataGrip.app",
		dbeaverApp:  "/Applications/DBeaver.app",
	}
}

// bastionProcess is one running process from the process table.
type bastionProcess struct {
	PID  int
	Comm string
}

// bastionProbe gathers live process information. Zero functions fall back to
// the system tools (ps / lsof); tests replace them.
type bastionProbe struct {
	Now       func() time.Time
	Processes func() []bastionProcess
	Listeners func() map[int]int // port -> listening pid
}

type bastionSession struct {
	Account    string
	Port       int
	PID        int
	RecordedAt time.Time
	Malformed  bool

	PIDAlive     bool
	IsUSMSSo     bool
	Listening    bool
	PortOwner    int
	TNSAlias     bool
	TNSMatched   bool
	TNSAliasPort int
}

// Issues lists the failed checks of one recorded session.
func (s bastionSession) Issues() []string {
	if s.Malformed {
		return []string{"会话记录格式错误"}
	}
	var issues []string
	if !s.PIDAlive {
		issues = append(issues, fmt.Sprintf("PID %d 已退出", s.PID))
	} else if !s.IsUSMSSo {
		issues = append(issues, fmt.Sprintf("PID %d 不是 usmsso 进程", s.PID))
	}
	if s.Listening {
		// The port is listened on by this session's usmsso.
	} else if s.PortOwner > 0 {
		issues = append(issues, fmt.Sprintf("端口 %d 被其他进程占用", s.Port))
	} else {
		issues = append(issues, fmt.Sprintf("端口 %d 未监听", s.Port))
	}
	if !s.TNSAlias {
		issues = append(issues, "tnsnames.ora 缺少该账号")
	} else if !s.TNSMatched {
		issues = append(issues, fmt.Sprintf("tnsnames.ora 端口不一致（%d）", s.TNSAliasPort))
	}
	return issues
}

// Healthy reports whether every check of the session passed.
func (s bastionSession) Healthy() bool { return len(s.Issues()) == 0 }

type tnsEntry struct {
	Alias    string
	Port     int
	Service  string
	Listener int // listening pid on Port, 0 when none
	Live     bool
}

type injectedSession struct {
	Present  bool
	Provider string
	User     string
	Port     int
	Service  string
	ModTime  time.Time
	Age      time.Duration
	Fresh    bool
}

type opsAccount struct {
	Username string
	Host     string
	Port     string
}

type opsState struct {
	Running      bool
	GMCliRunning bool
	Accounts     []opsAccount
}

type bastionClientConfig struct {
	FileExists bool
	Raw        string
	Value      string // effective client: dbx or datagrip
	Invalid    bool
	Source     string
}

type bastionShim struct {
	DBeaverInstalled  bool
	DBXInstalled      bool
	DataGripInstalled bool
	ScriptPresent     bool
	StubInstalled     bool
	OrigPresent       bool
	Running           []string
	LastDecision      []string
}

// bastionStatus is one snapshot of the bastion/OperationsClient state.
type bastionStatus struct {
	CollectedAt time.Time
	Ops         opsState
	Client      bastionClientConfig
	Shim        bastionShim
	Sessions    []bastionSession
	TNS         []tnsEntry
	Injected    injectedSession
}

func collectBastion(paths bastionPaths, probe bastionProbe) bastionStatus {
	now := time.Now
	if probe.Now != nil {
		now = probe.Now
	}
	at := now()
	st := bastionStatus{CollectedAt: at}

	procs := probe.Processes()
	listeners := probe.Listeners()
	if listeners == nil {
		listeners = map[int]int{}
	}

	byPID := make(map[int]string, len(procs))
	var opsRunning, gmcliRunning, dbxRunning, datagripRunning, dbeaverRunning bool
	for _, p := range procs {
		byPID[p.PID] = p.Comm
		switch {
		case strings.Contains(p.Comm, "OperationsClient.app/Contents/MacOS/OperationsClient") && !strings.Contains(p.Comm, "Helper"):
			opsRunning = true
		case strings.Contains(p.Comm, "gmcli"):
			gmcliRunning = true
		case strings.Contains(p.Comm, "DBX.app/Contents/MacOS/dbx"):
			dbxRunning = true
		case strings.Contains(p.Comm, "DataGrip.app/Contents/MacOS/datagrip"):
			datagripRunning = true
		case strings.Contains(p.Comm, "DBeaver.app/Contents/MacOS/dbeaver"):
			dbeaverRunning = true
		}
	}

	st.Ops = opsState{Running: opsRunning, GMCliRunning: gmcliRunning, Accounts: parseOpsAccounts(paths.opsConfig)}

	rawClient, hasClient := readSmallFile(paths.clientFile)
	st.Client = parseClientConfig(rawClient, hasClient)

	st.Shim = bastionShim{
		DBeaverInstalled:  dirExists(paths.dbeaverApp),
		DBXInstalled:      dirExists(paths.dbxApp),
		DataGripInstalled: dirExists(paths.datagripApp),
		ScriptPresent:     fileExists(paths.shimScript),
		StubInstalled:     isShimStub(paths.dbeaverBin),
		OrigPresent:       fileExists(paths.dbeaverOrig),
		LastDecision:      readShimDecision(paths.shimLog),
	}
	if dbxRunning {
		st.Shim.Running = append(st.Shim.Running, clientLabelDBX)
	}
	if datagripRunning {
		st.Shim.Running = append(st.Shim.Running, clientLabelDataGrip)
	}
	if dbeaverRunning {
		st.Shim.Running = append(st.Shim.Running, "DBeaver")
	}

	if raw, err := os.ReadFile(paths.tnsFile); err == nil {
		st.TNS = parseTNSEntries(string(raw))
	}
	for i := range st.TNS {
		e := &st.TNS[i]
		if pid, ok := listeners[e.Port]; ok {
			e.Listener = pid
			if comm, ok := byPID[pid]; ok && isUSMSSoText(comm) {
				e.Live = true
			}
		}
	}
	tnsByAlias := make(map[string]tnsEntry, len(st.TNS))
	for _, e := range st.TNS {
		if _, dup := tnsByAlias[e.Alias]; !dup {
			tnsByAlias[e.Alias] = e
		}
	}

	st.Sessions = readSessions(paths.sessionsDir, byPID, listeners, tnsByAlias)

	if raw, err := os.ReadFile(paths.dbeaverJSON); err == nil {
		var mtime time.Time
		if info, serr := os.Stat(paths.dbeaverJSON); serr == nil {
			mtime = info.ModTime()
		}
		st.Injected = parseInjected(raw, mtime, at)
	}
	return st
}

func isUSMSSoText(text string) bool {
	return strings.Contains(text, "usmsso")
}

func readSessions(dir string, byPID map[int]string, listeners map[int]int, tnsByAlias map[string]tnsEntry) []bastionSession {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	sessions := make([]bastionSession, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		s := bastionSession{Account: entry.Name()}
		path := filepath.Join(dir, entry.Name())
		if info, err := entry.Info(); err == nil {
			s.RecordedAt = info.ModTime()
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			s.Malformed = true
			sessions = append(sessions, s)
			continue
		}
		port, pid, ok := parseSessionRecord(string(raw))
		if !ok {
			s.Malformed = true
			sessions = append(sessions, s)
			continue
		}
		s.Port, s.PID = port, pid
		if comm, ok := byPID[pid]; ok {
			s.PIDAlive = true
			s.IsUSMSSo = isUSMSSoText(comm)
		}
		if owner, ok := listeners[port]; ok {
			s.PortOwner = owner
			s.Listening = owner == pid && pid > 0
		}
		if e, ok := tnsByAlias[s.Account]; ok {
			s.TNSAlias = true
			s.TNSAliasPort = e.Port
			s.TNSMatched = e.Port == port
		}
		sessions = append(sessions, s)
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].Account < sessions[j].Account })
	return sessions
}

func parseSessionRecord(content string) (port, pid int, ok bool) {
	fields := strings.Fields(content)
	if len(fields) < 2 {
		return 0, 0, false
	}
	p, err1 := strconv.Atoi(fields[0])
	q, err2 := strconv.Atoi(fields[1])
	if err1 != nil || err2 != nil || p <= 0 || q <= 0 {
		return 0, 0, false
	}
	return p, q, true
}

func parseClientConfig(raw string, exists bool) bastionClientConfig {
	cfg := bastionClientConfig{FileExists: exists, Raw: raw, Value: clientDBX, Source: "默认"}
	if !exists || strings.TrimSpace(raw) == "" {
		return cfg
	}
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case clientDBX, clientDataGrip:
		cfg.Value = v
		cfg.Source = "文件"
	default:
		cfg.Invalid = true
		cfg.Source = "文件（无效值，已回退 DBX）"
	}
	return cfg
}

var (
	tnsAliasRe   = regexp.MustCompile(`^([A-Za-z0-9_.-]+)\s*=`)
	tnsPortRe    = regexp.MustCompile(`PORT\s*=\s*(\d+)`)
	tnsServiceRe = regexp.MustCompile(`SERVICE_NAME\s*=\s*([^)]*)`)
)

func parseTNSEntries(text string) []tnsEntry {
	var entries []tnsEntry
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		m := tnsAliasRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		alias := m[1]
		if seen[alias] {
			continue
		}
		port := 0
		if pm := tnsPortRe.FindStringSubmatch(line); pm != nil {
			port, _ = strconv.Atoi(pm[1])
		}
		service := ""
		if sm := tnsServiceRe.FindStringSubmatch(line); sm != nil {
			service = strings.TrimSpace(sm[1])
		}
		seen[alias] = true
		entries = append(entries, tnsEntry{Alias: alias, Port: port, Service: service})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Alias < entries[j].Alias })
	return entries
}

func parseInjected(raw []byte, mtime, now time.Time) injectedSession {
	var doc struct {
		Connections map[string]struct {
			Provider      string `json:"provider"`
			Configuration struct {
				User     string `json:"user"`
				Port     string `json:"port"`
				Database string `json:"database"`
			} `json:"configuration"`
		} `json:"connections"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Connections) == 0 {
		return injectedSession{}
	}
	keys := make([]string, 0, len(doc.Connections))
	for k := range doc.Connections {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	c := doc.Connections[keys[0]]
	out := injectedSession{
		Present:  true,
		Provider: c.Provider,
		User:     c.Configuration.User,
		Service:  c.Configuration.Database,
		ModTime:  mtime,
	}
	out.Port, _ = strconv.Atoi(strings.TrimSpace(c.Configuration.Port))
	if !mtime.IsZero() {
		out.Age = now.Sub(mtime)
		if out.Age < 0 {
			out.Age = 0
		}
		out.Fresh = out.Age <= 30*time.Second
	}
	return out
}

func parseOpsAccounts(path string) []opsAccount {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var conf struct {
		LoginAccounts json.RawMessage `json:"loginAccounts"`
	}
	if json.Unmarshal(raw, &conf) != nil || len(conf.LoginAccounts) == 0 {
		return nil
	}
	var list []struct {
		Username string `json:"username"`
		Host     string `json:"host"`
		Port     string `json:"port"`
	}
	payload := bytes.TrimSpace(conf.LoginAccounts)
	if len(payload) > 0 && payload[0] == '"' {
		var encoded string
		if json.Unmarshal(payload, &encoded) != nil {
			return nil
		}
		payload = []byte(encoded)
	}
	if json.Unmarshal(payload, &list) != nil {
		return nil
	}
	out := make([]opsAccount, 0, len(list))
	for _, a := range list {
		if a.Username == "" && a.Host == "" {
			continue
		}
		out = append(out, opsAccount{Username: a.Username, Host: a.Host, Port: a.Port})
	}
	return out
}

// readShimDecision returns the lines of the most recent shim start block in
// the log, so the panel can show what the shim decided last time.
func readShimDecision(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\r\n"), "\n")
	start := 0
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], "==== shim start") {
			start = i
			break
		}
	}
	if len(lines)-start > 12 {
		start = len(lines) - 12
	}
	out := make([]string, 0, len(lines)-start)
	for _, line := range lines[start:] {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// isShimStub reports whether the DBeaver launcher is the small bash stub that
// hands off to ~/bin/bastion-shim rather than the original Mach-O binary.
func isShimStub(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > 4096 {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return bytes.Contains(data, []byte("bastion-shim"))
}

func readSmallFile(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(data), true
}

func writeBastionClient(path, value string) error {
	if value != clientDBX && value != clientDataGrip {
		return fmt.Errorf("未知客户端: %s", value)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(value+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func clientValueFromLabel(label string) string {
	if strings.EqualFold(strings.TrimSpace(label), clientLabelDataGrip) {
		return clientDataGrip
	}
	return clientDBX
}

func clientLabel(value string) string {
	if value == clientDataGrip {
		return clientLabelDataGrip
	}
	return clientLabelDBX
}

func relativeAge(now, t time.Time) string {
	if t.IsZero() {
		return "未知时间"
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d 秒前", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	default:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	}
}

func defaultBastionProbe() bastionProbe {
	return bastionProbe{
		Now:       time.Now,
		Processes: systemProcesses,
		Listeners: systemListeners,
	}
}

func runProbeCommand(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func systemProcesses() []bastionProcess {
	out := runProbeCommand("ps", "-axo", "pid=,comm=")
	var procs []bastionProcess
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		idx := strings.IndexAny(line, " \t")
		if idx <= 0 {
			continue
		}
		pid, err := strconv.Atoi(line[:idx])
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(line[idx+1:])
		if comm == "" || comm == "ps" {
			continue
		}
		procs = append(procs, bastionProcess{PID: pid, Comm: comm})
	}
	return procs
}

func systemListeners() map[int]int {
	out := runProbeCommand("lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpcn")
	listeners := map[int]int{}
	pid := 0
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
		case 'n':
			idx := strings.LastIndex(line, ":")
			if idx < 0 {
				continue
			}
			port, err := strconv.Atoi(line[idx+1:])
			if err != nil || port <= 0 || pid <= 0 {
				continue
			}
			if _, exists := listeners[port]; !exists {
				listeners[port] = pid
			}
		}
	}
	return listeners
}
