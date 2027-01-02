package elk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const viewCacheVersion = 1

type cachedField struct {
	Name       string `json:"name"`
	Type       string `json:"type,omitempty"`
	HasKeyword bool   `json:"keyword,omitempty"`
}

type cachedDetail struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	TimeField string        `json:"timeField,omitempty"`
	Fields    []cachedField `json:"fields,omitempty"`
}

func (c cachedDetail) toDetail() DataViewDetail {
	detail := DataViewDetail{
		ID:        c.ID,
		Title:     c.Title,
		TimeField: c.TimeField,
		Fields:    make([]Field, 0, len(c.Fields)),
		ByName:    make(map[string]Field, len(c.Fields)),
	}
	for _, f := range c.Fields {
		field := Field{Name: f.Name, Type: f.Type, HasKeyword: f.HasKeyword}
		detail.Fields = append(detail.Fields, field)
		detail.ByName[field.Name] = field
	}
	return detail
}

func detailToCached(d DataViewDetail) cachedDetail {
	out := cachedDetail{ID: d.ID, Title: d.Title, TimeField: d.TimeField, Fields: make([]cachedField, 0, len(d.Fields))}
	for _, f := range d.Fields {
		out.Fields = append(out.Fields, cachedField{Name: f.Name, Type: f.Type, HasKeyword: f.HasKeyword})
	}
	return out
}

// cachedConn is the cached view list and field metadata of one connection.
type cachedConn struct {
	Views   []DataView              `json:"views,omitempty"`
	Details map[string]cachedDetail `json:"details,omitempty"`
}

// viewCacheFile is the local metadata cache beside elk.json. It lets the page
// show the previous view list and search at once with the last known time
// field and field types while Kibana is queried in the background.
type viewCacheFile struct {
	Version     int                   `json:"version"`
	Connections map[string]cachedConn `json:"connections"`
}

func loadViewCache(path string) *viewCacheFile {
	c := &viewCacheFile{Version: viewCacheVersion, Connections: map[string]cachedConn{}}
	if path == "" {
		return c
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var loaded viewCacheFile
	if json.Unmarshal(raw, &loaded) != nil || loaded.Version != viewCacheVersion || loaded.Connections == nil {
		return c
	}
	return &loaded
}

func saveViewCache(path string, c *viewCacheFile) {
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

// cacheKeyForConn identifies one Kibana server and user in the cache file.
func cacheKeyForConn(conn Connection) string {
	return strings.TrimRight(conn.URL, "/") + "|" + conn.Username
}

func equalDataViews(a, b []DataView) bool {
	return slices.Equal(a, b)
}

// cachedViews returns the saved view list of the given connection.
func (m *Model) cachedViews(key string) []DataView {
	if m.viewCache == nil || key == "" {
		return nil
	}
	cc, ok := m.viewCache.Connections[key]
	if !ok {
		return nil
	}
	return slices.Clone(cc.Views)
}

// cachedDetail returns the saved or freshly listed field metadata of one data
// view. Field maps in a fresh data view list are decoded here, only for the
// view being selected.
func (m *Model) cachedDetail(id string) (DataViewDetail, bool) {
	key := m.connCacheKey + "\x00" + id
	if m.detailMemo != nil {
		if d, ok := m.detailMemo[key]; ok {
			return d, true
		}
	}
	if raw, ok := m.rawDetails[id]; ok {
		if detail, ok := raw.detail(""); ok {
			if m.detailMemo == nil {
				m.detailMemo = map[string]DataViewDetail{}
			}
			m.detailMemo[key] = detail
			m.markFreshDetail(id)
			return detail, true
		}
	}
	if m.viewCache == nil || m.connCacheKey == "" {
		return DataViewDetail{}, false
	}
	cc, ok := m.viewCache.Connections[m.connCacheKey]
	if !ok {
		return DataViewDetail{}, false
	}
	ent, ok := cc.Details[id]
	if !ok {
		return DataViewDetail{}, false
	}
	detail := ent.toDetail()
	if m.detailMemo == nil {
		m.detailMemo = map[string]DataViewDetail{}
	}
	m.detailMemo[key] = detail
	return detail, true
}

// cacheViews keeps the view list in memory and on disk when it changed.
func (m *Model) cacheViews(views []DataView) {
	if m.viewCache == nil || m.connCacheKey == "" {
		return
	}
	cc := m.viewCache.Connections[m.connCacheKey]
	if equalDataViews(cc.Views, views) {
		return
	}
	cc.Views = slices.Clone(views)
	if m.viewCache.Connections == nil {
		m.viewCache.Connections = map[string]cachedConn{}
	}
	m.viewCache.Connections[m.connCacheKey] = cc
	saveViewCache(m.cachePath, m.viewCache)
}

func (m *Model) markFreshDetail(id string) {
	if m.freshDetails == nil {
		m.freshDetails = map[string]bool{}
	}
	m.freshDetails[m.connCacheKey+"\x00"+id] = true
}

// hasCachedDetail reports whether the data view's fields are already saved on
// disk, so selecting it needs no cache write.
func (m *Model) hasCachedDetail(id string) bool {
	if m.viewCache == nil || m.connCacheKey == "" {
		return false
	}
	cc, ok := m.viewCache.Connections[m.connCacheKey]
	if !ok {
		return false
	}
	_, ok = cc.Details[id]
	return ok
}

// cacheDetail keeps one data view's fields in memory and on disk.
func (m *Model) cacheDetail(detail DataViewDetail) {
	key := m.connCacheKey + "\x00" + detail.ID
	if m.detailMemo == nil {
		m.detailMemo = map[string]DataViewDetail{}
	}
	m.detailMemo[key] = detail
	if m.viewCache == nil || m.connCacheKey == "" || detail.ID == "" {
		return
	}
	cc := m.viewCache.Connections[m.connCacheKey]
	if cc.Details == nil {
		cc.Details = map[string]cachedDetail{}
	}
	cc.Details[detail.ID] = detailToCached(detail)
	if m.viewCache.Connections == nil {
		m.viewCache.Connections = map[string]cachedConn{}
	}
	m.viewCache.Connections[m.connCacheKey] = cc
	saveViewCache(m.cachePath, m.viewCache)
}
