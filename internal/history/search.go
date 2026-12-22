package history

import (
	"sort"
	"strings"
	"sync"
)

// SearchHit is one match in the global session search.
type SearchHit struct {
	Agent      string
	ProjectDir string
	SessionID  string
	Title      string
	Project    string
	EntryIndex int // -1 for a title match
	Role       string
	Field      string // 标题 / 消息 / 工具
	Snippet    string
}

// FindMatch is one match inside the current transcript.
type FindMatch struct {
	EntryIndex int
	BlockIndex int
	Snippet    string
}

func snippetAround(text, lowerQuery string, radius int) string {
	idx := strings.Index(strings.ToLower(text), lowerQuery)
	if idx < 0 {
		return ""
	}
	start := idx - radius
	if start < 0 {
		start = 0
	}
	end := idx + len(lowerQuery) + radius
	if end > len(text) {
		end = len(text)
	}
	// Do not split UTF-8 runes at the edges.
	for start > 0 && start < len(text) && text[start]&0xC0 == 0x80 {
		start--
	}
	for end < len(text) && text[end]&0xC0 == 0x80 {
		end++
	}
	s := strings.ReplaceAll(text[start:end], "\n", " ")
	s = strings.Join(strings.Fields(s), " ")
	if start > 0 {
		s = "…" + s
	}
	if end < len(text) {
		s = s + "…"
	}
	return s
}

// SearchAll scans every session for query (case-insensitive) across titles,
// message text and tool inputs/results.
func SearchAll(projects []Project, query string, limit int) []SearchHit {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	if limit <= 0 {
		limit = 80
	}
	type sess struct {
		project Project
		meta    SessionMeta
	}
	var all []sess
	for _, p := range projects {
		for _, s := range p.Sessions {
			all = append(all, sess{project: p, meta: s})
		}
	}
	hits := make([][]SearchHit, len(all))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	var mu sync.Mutex
	remaining := limit
	for i := range all {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			mu.Lock()
			enough := remaining <= 0
			mu.Unlock()
			if enough {
				return
			}
			s := all[idx]
			var out []SearchHit
			if strings.Contains(strings.ToLower(s.meta.DisplayTitle()), q) {
				out = append(out, SearchHit{Agent: s.meta.Agent, ProjectDir: s.meta.ProjectDir, SessionID: s.meta.ID, Title: s.meta.DisplayTitle(), Project: s.project.Name, EntryIndex: -1, Role: "标题", Field: "标题", Snippet: s.meta.DisplayTitle()})
			}
			tr, err := ParseSessionAgent(s.meta.Agent, s.meta.Path)
			if err == nil {
				perSession := 0
				for _, e := range tr.Entries {
					if perSession >= 3 {
						break
					}
					lower := strings.ToLower(e.Search)
					if !strings.Contains(lower, q) {
						continue
					}
					role := e.Role
					field := "消息"
					for _, b := range e.Blocks {
						if strings.Contains(strings.ToLower(b.Text+"\n"+b.ToolName+"\n"+b.Summary+"\n"+b.Input+"\n"+b.Result), q) {
							if b.Kind == "tool_use" || b.Kind == "tool_result" {
								field = "工具: " + b.ToolName
							}
							break
						}
					}
					out = append(out, SearchHit{
						Agent: s.meta.Agent, ProjectDir: s.meta.ProjectDir, SessionID: s.meta.ID, Title: s.meta.DisplayTitle(),
						Project: s.project.Name, EntryIndex: e.Index, Role: role, Field: field,
						Snippet: snippetAround(e.Search, q, 60),
					})
					perSession++
				}
			}
			if len(out) > 0 {
				mu.Lock()
				if remaining > 0 {
					if len(out) > remaining {
						out = out[:remaining]
					}
					remaining -= len(out)
					hits[idx] = out
				}
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	var result []SearchHit
	for _, h := range hits {
		result = append(result, h...)
	}
	return result
}

// FindInTranscript finds every block in tr that contains query.
func FindInTranscript(tr *Transcript, query string) []FindMatch {
	q := strings.ToLower(strings.TrimSpace(query))
	if tr == nil || q == "" {
		return nil
	}
	var out []FindMatch
	for _, e := range tr.Entries {
		for bi, b := range e.Blocks {
			text := b.Text
			switch b.Kind {
			case "tool_use":
				text = b.ToolName + " " + b.Summary + "\n" + b.Input + "\n" + b.Result
			case "tool_result":
				text = b.Result
			}
			if strings.Contains(strings.ToLower(text), q) {
				out = append(out, FindMatch{EntryIndex: e.Index, BlockIndex: bi, Snippet: snippetAround(text, q, 50)})
			}
		}
		if e.Role == "meta" && len(e.Blocks) == 0 && strings.Contains(strings.ToLower(e.Search), q) {
			out = append(out, FindMatch{EntryIndex: e.Index, BlockIndex: -1, Snippet: snippetAround(e.Search, q, 50)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].EntryIndex < out[j].EntryIndex })
	return out
}
