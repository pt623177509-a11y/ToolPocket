package history

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const indexCacheVersion = 4

type cacheEntry struct {
	Size    int64       `json:"size"`
	ModTime int64       `json:"modTime"`
	Meta    SessionMeta `json:"meta"`
}

type indexCache struct {
	Version int                   `json:"version"`
	Entries map[string]cacheEntry `json:"entries"`
}

func loadIndexCache(path string) *indexCache {
	c := &indexCache{Version: indexCacheVersion, Entries: map[string]cacheEntry{}}
	if path == "" {
		return c
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var loaded indexCache
	if json.Unmarshal(raw, &loaded) != nil || loaded.Version != indexCacheVersion || loaded.Entries == nil {
		return c
	}
	return &loaded
}

func saveIndexCache(path string, c *indexCache) {
	if path == "" || c == nil {
		return
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

type scanJob struct {
	agent       string
	project     string
	projectPath string
	path        string
}

type scanOut struct {
	meta SessionMeta
	ce   cacheEntry
}

// Scan reads every project directory under a Claude Code root and returns the
// session list. Files whose size and modification time match the cache are not
// re-read.
func Scan(root, cachePath string) ([]Project, *indexCache, error) {
	return ScanSources([]Source{{Agent: AgentClaude, Root: root}}, cachePath)
}

// ScanSources reads every configured tool's history folder and returns the
// merged, per-project session list. Sessions carry their Agent so the UI can
// tag and filter them. Only session metadata is read here; the searchable
// message text is built lazily when the user searches (see attachSearchCache).
func ScanSources(sources []Source, cachePath string) ([]Project, *indexCache, error) {
	cache := loadIndexCache(cachePath)
	jobs, firstErr := collectJobs(sources)
	threadNames := map[string]map[string]string{}
	for _, src := range sources {
		if src.Agent != AgentCodex || src.IndexPath == "" {
			continue
		}
		if names := loadCodexThreadNames(src.IndexPath); len(names) > 0 {
			threadNames[src.Agent] = names
		}
	}
	results := make([]scanOut, len(jobs))
	var mu sync.Mutex
	next := 0
	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	if workers < 1 {
		workers = 1
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if next >= len(jobs) {
					mu.Unlock()
					return
				}
				i := next
				next++
				mu.Unlock()
				j := jobs[i]
				if out, ok := scanOne(j, cache, threadNames[j.agent]); ok {
					results[i] = out
				}
			}
		}()
	}
	wg.Wait()

	newCache := &indexCache{Version: indexCacheVersion, Entries: make(map[string]cacheEntry, len(jobs))}
	for i, j := range jobs {
		if results[i].meta.Path == "" {
			continue
		}
		newCache.Entries[j.path] = results[i].ce
	}
	saveIndexCache(cachePath, newCache)
	return buildProjects(jobs, results), newCache, firstErr
}

// ScanCached builds the project list from the saved index cache alone,
// without parsing any session file, so the page can show the previous list at
// once while ScanSources refreshes it in the background. Sessions whose file
// changed since the cache was written are left out until the refresh finishes.
func ScanCached(sources []Source, cachePath string) []Project {
	cache := loadIndexCache(cachePath)
	if len(cache.Entries) == 0 {
		return nil
	}
	jobs, _ := collectJobs(sources)
	results := make([]scanOut, len(jobs))
	for i, j := range jobs {
		ce, ok := cache.Entries[j.path]
		if !ok || ce.Meta.Path == "" || ce.Meta.Agent != j.agent {
			continue
		}
		st, err := os.Stat(j.path)
		if err != nil || ce.Size != st.Size() || ce.ModTime != st.ModTime().UnixNano() {
			continue
		}
		meta := ce.Meta
		meta.Path = j.path
		results[i] = scanOut{meta: meta, ce: ce}
	}
	return buildProjects(jobs, results)
}

// collectJobs lists every session file of the configured sources.
func collectJobs(sources []Source) ([]scanJob, error) {
	var jobs []scanJob
	var firstErr error
	for _, src := range sources {
		if src.Root == "" {
			continue
		}
		switch src.Agent {
		case AgentClaude:
			dirs, err := os.ReadDir(src.Root)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			for _, d := range dirs {
				if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
					continue
				}
				pdir := filepath.Join(src.Root, d.Name())
				files, err := os.ReadDir(pdir)
				if err != nil {
					continue
				}
				for _, f := range files {
					if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") || strings.HasPrefix(f.Name(), ".") {
						continue
					}
					jobs = append(jobs, scanJob{agent: src.Agent, project: d.Name(), path: filepath.Join(pdir, f.Name())})
				}
			}
		case AgentCodex:
			_ = filepath.WalkDir(src.Root, func(path string, d os.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() {
					if path != src.Root && strings.HasPrefix(d.Name(), ".") {
						return filepath.SkipDir
					}
					return nil
				}
				if !strings.HasSuffix(d.Name(), ".jsonl") || strings.HasPrefix(d.Name(), ".") {
					return nil
				}
				jobs = append(jobs, scanJob{agent: src.Agent, path: path})
				return nil
			})
		case AgentGemini, AgentQwen:
			dirs, err := os.ReadDir(src.Root)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			for _, d := range dirs {
				if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
					continue
				}
				projDir := filepath.Join(src.Root, d.Name())
				chats := filepath.Join(projDir, "chats")
				files, err := os.ReadDir(chats)
				if err != nil {
					continue
				}
				projPath := readProjectRoot(filepath.Join(projDir, ".project_root"))
				for _, f := range files {
					if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") || strings.HasPrefix(f.Name(), ".") {
						continue
					}
					jobs = append(jobs, scanJob{
						agent:       src.Agent,
						project:     d.Name(),
						projectPath: projPath,
						path:        filepath.Join(chats, f.Name()),
					})
				}
			}
		}
	}
	return jobs, firstErr
}

// buildProjects groups parsed session metadata into projects by working
// directory, dropping stale duplicate Codex copies.
func buildProjects(jobs []scanJob, results []scanOut) []Project {
	// 同一个 Codex 会话可能有多个日志，保留内容更新的副本。
	codexSessions := make(map[string]int)
	for i, out := range results {
		if out.meta.Agent != AgentCodex || out.meta.Path == "" {
			continue
		}
		prev, exists := codexSessions[out.meta.ID]
		if !exists || newerCodexSession(out.meta, results[prev].meta) {
			codexSessions[out.meta.ID] = i
		}
	}
	// Group sessions by their real working directory, so one project holds
	// Claude Code, Codex, Gemini, ... sessions from that same folder.
	byProject := map[string][]SessionMeta{}
	for i, j := range jobs {
		out := results[i]
		if out.meta.Path == "" {
			continue
		}
		if out.meta.Agent == AgentCodex && codexSessions[out.meta.ID] != i {
			continue
		}
		key := projectKey(&out.meta, j.project)
		byProject[key] = append(byProject[key], out.meta)
	}

	var projects []Project
	for dir, sessions := range byProject {
		sort.Slice(sessions, func(i, j int) bool {
			ti, tj := sessions[i].Ended, sessions[j].Ended
			if ti.IsZero() {
				ti = sessions[i].ModTime
			}
			if tj.IsZero() {
				tj = sessions[j].ModTime
			}
			if ti.Equal(tj) {
				return sessions[i].ID > sessions[j].ID
			}
			return ti.After(tj)
		})
		for i := range sessions {
			sessions[i].ProjectDir = dir
		}
		path := dir
		if !filepath.IsAbs(path) {
			for _, s := range sessions {
				if s.CWD != "" {
					path = s.CWD
					break
				}
			}
		}
		name := ""
		if path != "" {
			name = filepath.Base(path)
		}
		if name == "." || name == "/" || name == "" {
			name = dir
		}
		projects = append(projects, Project{Dir: dir, Path: path, Name: name, Agents: projectAgents(sessions), Sessions: sessions})
	}
	sort.Slice(projects, func(i, j int) bool {
		return latestOf(projects[i]).After(latestOf(projects[j]))
	})
	return projects
}

func newerCodexSession(a, b SessionMeta) bool {
	if !a.Ended.Equal(b.Ended) {
		return a.Ended.After(b.Ended)
	}
	if a.Size != b.Size {
		return a.Size > b.Size
	}
	if !a.ModTime.Equal(b.ModTime) {
		return a.ModTime.After(b.ModTime)
	}
	return a.Path < b.Path
}

// projectKey returns the canonical project identity of a session: its working
// directory when known, else a decoded/fallback key scoped to the tool.
func projectKey(meta *SessionMeta, jobProject string) string {
	if cwd := strings.TrimSpace(meta.CWD); cwd != "" {
		return filepath.Clean(cwd)
	}
	switch meta.Agent {
	case AgentClaude:
		if meta.ProjectDir != "" {
			return filepath.Clean(decodeProjectDir(meta.ProjectDir))
		}
		return filepath.Clean(decodeProjectDir(jobProject))
	default:
		if meta.ProjectDir != "" {
			return meta.ProjectDir
		}
		return jobProject
	}
}

// projectAgents lists the distinct tools that contributed sessions to a
// project, in the canonical agent order.
func projectAgents(sessions []SessionMeta) []string {
	seen := map[string]bool{}
	for _, s := range sessions {
		if s.Agent != "" {
			seen[s.Agent] = true
		}
	}
	var out []string
	for _, a := range agentOrder {
		if seen[a] {
			out = append(out, a)
			delete(seen, a)
		}
	}
	for a := range seen {
		out = append(out, a)
	}
	return out
}

func latestOf(p Project) time.Time {
	if len(p.Sessions) == 0 {
		return time.Time{}
	}
	s := p.Sessions[0]
	if !s.Ended.IsZero() {
		return s.Ended
	}
	return s.ModTime
}

func decodeProjectDir(dir string) string {
	if strings.HasPrefix(dir, "-") {
		return strings.ReplaceAll(dir, "-", "/")
	}
	return dir
}

func scanOne(j scanJob, cache *indexCache, threadNames map[string]string) (scanOut, bool) {
	st, err := os.Stat(j.path)
	if err != nil {
		return scanOut{}, false
	}
	var meta SessionMeta
	ce, cached := cache.Entries[j.path]
	cached = cached && ce.Size == st.Size() && ce.ModTime == st.ModTime().UnixNano() && ce.Meta.Agent == j.agent
	if cached {
		ce.Meta.Path = j.path
		meta = ce.Meta
	}
	if !cached {
		switch j.agent {
		case AgentClaude:
			meta = parseIndex(j.project, j.path, st)
			meta.Agent = AgentClaude
		case AgentCodex:
			meta = parseCodexIndex(j.path, st, threadNames)
		case AgentGemini, AgentQwen:
			meta = parseGeminiIndex(j.agent, j.path, st, j.project, j.projectPath)
		default:
			return scanOut{}, false
		}
		if meta.Agent == "" {
			meta.Agent = j.agent
		}
		if meta.Path == "" {
			return scanOut{}, false
		}
		if meta.ProjectDir == "" {
			meta.ProjectDir = j.project
		}
		ce = cacheEntry{Size: st.Size(), ModTime: st.ModTime().UnixNano(), Meta: meta}
	}
	return scanOut{meta: meta, ce: ce}, true
}

type indexMessage struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"`
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
	Usage   *rawUsage       `json:"usage"`
}

type indexLine struct {
	Type        string        `json:"type"`
	Subtype     string        `json:"subtype"`
	UUID        string        `json:"uuid"`
	Timestamp   string        `json:"timestamp"`
	CWD         string        `json:"cwd"`
	IsMeta      bool          `json:"isMeta"`
	IsSidechain bool          `json:"isSidechain"`
	AITitle     string        `json:"aiTitle"`
	Summary     string        `json:"summary"`
	Message     *indexMessage `json:"message"`
}

// promptText reports the user prompt text of a content field, and false when
// the content only carries tool results.
func promptText(raw json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return "", false
	}
	if t[0] == '"' {
		var s string
		if json.Unmarshal(t, &s) == nil && strings.TrimSpace(s) != "" {
			return s, true
		}
		return "", false
	}
	if t[0] != '[' {
		return "", false
	}
	// Tool results dominate large user lines; skip decoding those.
	if len(t) > 128*1024 && bytes.HasPrefix(t, []byte(`[{"type":"tool_result"`)) && !bytes.Contains(t[:512], []byte(`"type":"text"`)) {
		return "", false
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(t, &blocks) != nil {
		return "", false
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "\n"), true
}

func parseIndex(projectDir, path string, st os.FileInfo) SessionMeta {
	meta := SessionMeta{
		ID:         strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		Agent:      AgentClaude,
		ProjectDir: projectDir,
		Path:       path,
		ModTime:    st.ModTime(),
		Size:       st.Size(),
	}
	assistantIDs := map[string]bool{}
	models := map[string]bool{}
	firstPrompt := ""
	err := readLines(path, func(line []byte) error {
		var l indexLine
		if json.Unmarshal(line, &l) != nil {
			return nil
		}
		if t := decodeTime(l.Timestamp); !t.IsZero() {
			if meta.Started.IsZero() || t.Before(meta.Started) {
				meta.Started = t
			}
			if t.After(meta.Ended) {
				meta.Ended = t
			}
		}
		switch l.Type {
		case "ai-title":
			if s := strings.TrimSpace(l.AITitle); s != "" {
				meta.Title = s
			}
		case "summary":
			if meta.Title == "" {
				meta.Title = strings.TrimSpace(l.Summary)
			}
		case "user":
			if l.IsMeta || l.IsSidechain || l.Message == nil {
				return nil
			}
			if meta.CWD == "" && l.CWD != "" {
				meta.CWD = l.CWD
			}
			if text, ok := promptText(l.Message.Content); ok {
				meta.UserCount++
				if firstPrompt == "" {
					firstPrompt = text
				}
			}
		case "assistant":
			if l.IsSidechain || l.Message == nil {
				return nil
			}
			if meta.CWD == "" && l.CWD != "" {
				meta.CWD = l.CWD
			}
			key := l.Message.ID
			if key == "" {
				key = l.UUID
			}
			if key == "" || assistantIDs[key] {
				return nil
			}
			assistantIDs[key] = true
			meta.AssistantCount++
			if u := l.Message.Usage.tokenUsage(); u.Total() > 0 {
				meta.Usage.Add(u)
			}
			if m := l.Message.Model; m != "" && m != "<synthetic>" && !models[m] {
				models[m] = true
				meta.Models = append(meta.Models, m)
			}
		}
		return nil
	})
	if err != nil && meta.AssistantCount == 0 && meta.UserCount == 0 {
		return SessionMeta{}
	}
	sort.Strings(meta.Models)
	if firstPrompt != "" {
		meta.Prompt = firstLine(firstPrompt, 200)
	}
	if meta.Title == "" {
		meta.Title = meta.DisplayTitle()
	}
	scanSubagentUsage(&meta, path)
	return meta
}

func scanSubagentUsage(meta *SessionMeta, sessionPath string) {
	dir := subagentsDir(sessionPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		meta.Subagents++
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil {
			sub := parseIndex("", p, st)
			meta.SubagentUsage.Add(sub.Usage)
		}
	}
}
