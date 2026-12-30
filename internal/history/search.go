package history

import (
	"context"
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
	Field      string // 标题 / 用户 / 助手
	Snippet    string
}

// FindMatch is one match inside the current transcript.
type FindMatch struct {
	EntryIndex int
	BlockIndex int
	Snippet    string
}

// maxHitsPerSession caps how many message hits one session contributes to a
// global search, so a single long conversation does not flood the results.
const maxHitsPerSession = 3

// sessionSearch is the in-memory searchable text of one session: the original
// message texts and their lowercased copies, built once and shared by every
// search.
type sessionSearch struct {
	messages []SearchMessage
	lower    []string
	once     sync.Once
}

func newSessionSearch(messages []SearchMessage) *sessionSearch {
	return &sessionSearch{messages: messages}
}

func (s *sessionSearch) lowerTexts() []string {
	s.once.Do(func() {
		s.lower = make([]string, len(s.messages))
		for i, m := range s.messages {
			s.lower[i] = strings.ToLower(m.Text)
		}
	})
	return s.lower
}

// searchTerms splits a query into lowercase words. Every word must appear in
// the matched text, so "登录 bug" matches "请帮我修复登录 bug".
func searchTerms(query string) []string {
	return strings.Fields(strings.ToLower(strings.TrimSpace(query)))
}

func containsAllTerms(lower string, terms []string) bool {
	if len(terms) == 1 {
		return strings.Contains(lower, terms[0])
	}
	for _, term := range terms {
		if !strings.Contains(lower, term) {
			return false
		}
	}
	return true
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

// SearchAll scans every session for query (case-insensitive, all
// whitespace-separated words) across titles and user/assistant messages.
func SearchAll(projects []Project, query string, limit int) []SearchHit {
	return SearchAllContext(context.Background(), projects, query, limit)
}

// SearchAllContext is SearchAll with cancellation. It scans the cached message
// text in memory and never touches session files on disk.
func SearchAllContext(ctx context.Context, projects []Project, query string, limit int) []SearchHit {
	terms := searchTerms(query)
	if len(terms) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 80
	}
	var result []SearchHit
	for pi := range projects {
		p := &projects[pi]
		for si := range p.Sessions {
			if ctx != nil && ctx.Err() != nil {
				return nil
			}
			meta := &p.Sessions[si]
			if meta.search == nil {
				meta.search = newSessionSearch(extractSearchMessages(meta.Agent, meta.Path))
			}
			search := meta.search
			lower := search.lowerTexts()
			title := meta.DisplayTitle()
			var out []SearchHit
			if containsAllTerms(strings.ToLower(title), terms) {
				out = append(out, SearchHit{
					Agent: meta.Agent, ProjectDir: meta.ProjectDir, SessionID: meta.ID,
					Title: title, Project: p.Name, EntryIndex: -1, Role: "标题", Field: "标题",
					Snippet: title,
				})
			}
			perSession := 0
			for i, m := range search.messages {
				if perSession >= maxHitsPerSession {
					break
				}
				if !containsAllTerms(lower[i], terms) {
					continue
				}
				snippet := snippetAround(m.Text, terms[0], 60)
				if snippet == "" {
					snippet = firstLine(m.Text, 120)
				}
				field := "助手"
				if m.Role == "user" {
					field = "用户"
				}
				out = append(out, SearchHit{
					Agent: meta.Agent, ProjectDir: meta.ProjectDir, SessionID: meta.ID,
					Title: title, Project: p.Name, EntryIndex: m.Entry, Role: m.Role,
					Field: field, Snippet: snippet,
				})
				perSession++
			}
			if len(out) == 0 {
				continue
			}
			if remaining := limit - len(result); len(out) > remaining {
				out = out[:remaining]
			}
			result = append(result, out...)
			if len(result) >= limit {
				return result
			}
		}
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
