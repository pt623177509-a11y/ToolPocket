package history

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const searchCacheVersion = 1

// SearchMessage is one user or assistant text message kept for the global
// session search. Entry is the message's entry index in the parsed transcript.
type SearchMessage struct {
	Entry int    `json:"e"`
	Role  string `json:"r"`
	Text  string `json:"t"`
}

type searchCacheEntry struct {
	Size     int64           `json:"size"`
	ModTime  int64           `json:"modTime"`
	Messages []SearchMessage `json:"messages,omitempty"`
}

// searchCache keeps the extracted searchable text of every session beside the
// session index, so searching never re-reads or re-parses session files.
type searchCache struct {
	Version int                         `json:"version"`
	Entries map[string]searchCacheEntry `json:"entries"`
}

// searchCachePath returns the companion file that stores search messages
// beside the session index cache.
func searchCachePath(cachePath string) string {
	if cachePath == "" {
		return ""
	}
	return cachePath + ".search.gz"
}

// loadSearchCache reads the search message cache. The boolean reports whether
// a valid cache file was found on disk.
func loadSearchCache(cachePath string) (*searchCache, bool) {
	c := &searchCache{Version: searchCacheVersion, Entries: map[string]searchCacheEntry{}}
	p := searchCachePath(cachePath)
	if p == "" {
		return c, false
	}
	f, err := os.Open(p)
	if err != nil {
		return c, false
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return c, false
	}
	defer zr.Close()
	var loaded searchCache
	if json.NewDecoder(zr).Decode(&loaded) != nil || loaded.Version != searchCacheVersion || loaded.Entries == nil {
		return c, false
	}
	return &loaded, true
}

// attachSearchCache fills each session's in-memory searchable text from cache,
// extracting messages for files that are new or changed since they were
// cached. It returns true when the cache gained or refreshed entries and
// should be saved. Entries of sessions not listed in projects are kept as is.
func attachSearchCache(projects []Project, cache *searchCache) bool {
	if cache == nil {
		return false
	}
	if cache.Entries == nil {
		cache.Entries = map[string]searchCacheEntry{}
	}
	type pending struct {
		meta    *SessionMeta
		path    string
		size    int64
		modTime int64
	}
	var todo []pending
	for pi := range projects {
		for si := range projects[pi].Sessions {
			meta := &projects[pi].Sessions[si]
			if meta.Path == "" {
				continue
			}
			st, err := os.Stat(meta.Path)
			if err != nil {
				continue
			}
			ent, ok := cache.Entries[meta.Path]
			if ok && ent.Size == st.Size() && ent.ModTime == st.ModTime().UnixNano() {
				meta.search = newSessionSearch(ent.Messages)
				continue
			}
			todo = append(todo, pending{meta: meta, path: meta.Path, size: st.Size(), modTime: st.ModTime().UnixNano()})
		}
	}
	if len(todo) == 0 {
		return false
	}
	results := make([][]SearchMessage, len(todo))
	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	if workers < 1 {
		workers = 1
	}
	var mu sync.Mutex
	next := 0
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if next >= len(todo) {
					mu.Unlock()
					return
				}
				i := next
				next++
				mu.Unlock()
				results[i] = extractSearchMessages(todo[i].meta.Agent, todo[i].path)
			}
		}()
	}
	wg.Wait()
	for i, p := range todo {
		msgs := results[i]
		cache.Entries[p.path] = searchCacheEntry{Size: p.size, ModTime: p.modTime, Messages: msgs}
		p.meta.search = newSessionSearch(msgs)
	}
	return true
}

func saveSearchCache(cachePath string, c *searchCache) {
	p := searchCachePath(cachePath)
	if p == "" || c == nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if json.NewEncoder(zw).Encode(c) != nil {
		return
	}
	if zw.Close() != nil {
		return
	}
	tmp := p + ".tmp"
	if os.WriteFile(tmp, buf.Bytes(), 0o600) == nil {
		_ = os.Rename(tmp, p)
	}
}

// extractSearchMessages parses a session and returns the text of its user and
// assistant messages (thinking and tool blocks excluded).
func extractSearchMessages(agent, path string) []SearchMessage {
	if path == "" {
		return nil
	}
	tr, err := ParseSessionAgent(agent, path)
	if err != nil || tr == nil {
		return nil
	}
	var out []SearchMessage
	for _, e := range tr.Entries {
		if e.Role != "user" && e.Role != "assistant" {
			continue
		}
		var parts []string
		for _, b := range e.Blocks {
			if b.Kind == "text" && strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		}
		if len(parts) == 0 {
			continue
		}
		out = append(out, SearchMessage{Entry: e.Index, Role: e.Role, Text: strings.Join(parts, "\n")})
	}
	return out
}
