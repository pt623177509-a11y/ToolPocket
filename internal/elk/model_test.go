package elk

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui/textview"
)

func TestDragReorderGroupsAndViewsPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "elk.json")
	cfg := Config{
		PasswordKey: "0123456789abcdef",
		Connections: []Connection{{Name: "c", URL: "http://example.test"}},
		ViewGroups:  map[string]string{"a-log": "G1", "b-log": "G2", "c-log": "G1"},
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	m := New(path, nil)
	m.views = []DataView{{ID: "1", Title: "a-log"}, {ID: "2", Title: "b-log"}, {ID: "3", Title: "c-log"}, {ID: "4", Title: "u-log"}}

	// Initial groups: G1 (a,c), G2 (b), 未定义 (u).
	keysOf := func(mm *Model) []string {
		var keys []string
		for _, g := range mm.GroupedViews() {
			keys = append(keys, g.Key)
		}
		return keys
	}
	if got := strings.Join(keysOf(m), ","); got != "G1,G2," {
		t.Fatalf("initial groups = %q", got)
	}

	// Drag group G2 onto G1 (upward): G2 goes before G1.
	src, dst := gfx.Item(1), gfx.Item(2)
	m.dragTargets = map[gfx.ID]dragItem{src: {kind: "group", group: "G2"}, dst: {kind: "group", group: "G1"}}
	if !m.canDropDrag(src, dst) {
		t.Fatal("group should drop on group")
	}
	m.dropDrag(src, dst)
	if got := strings.Join(keysOf(m), ","); got != "G2,G1," {
		t.Fatalf("groups after drag = %q, want G2,G1,", got)
	}
	saved, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.GroupOrder) != 3 || saved.GroupOrder[0] != "G2" || saved.GroupOrder[1] != "G1" {
		t.Fatalf("saved groupOrder = %v", saved.GroupOrder)
	}

	// Drag c-log onto a-log (upward inside G1): c moves before a.
	src, dst = gfx.Item(3), gfx.Item(4)
	m.dragTargets = map[gfx.ID]dragItem{
		src: {kind: "view", group: "G1", title: "c-log"},
		dst: {kind: "view", group: "G1", title: "a-log"},
	}
	m.dropDrag(src, dst)
	if got := strings.Join(m.orderedTitlesForGroup("G1"), ","); got != "c-log,a-log" {
		t.Fatalf("G1 after reorder = %q", got)
	}

	// Drag b-log from G2 onto a-log in G1 (downward): b moves into G1 after a.
	src, dst = gfx.Item(5), gfx.Item(6)
	m.dragTargets = map[gfx.ID]dragItem{
		src: {kind: "view", group: "G2", title: "b-log"},
		dst: {kind: "view", group: "G1", title: "a-log"},
	}
	m.dropDrag(src, dst)
	if got := strings.Join(m.orderedTitlesForGroup("G1"), ","); got != "c-log,a-log,b-log" {
		t.Fatalf("G1 after cross-group move = %q", got)
	}
	if got := m.GroupOf("b-log"); got != "G1" {
		t.Fatalf("b-log group = %q, want G1", got)
	}

	// Drag u-log onto group G1 header: it appends to G1.
	src, dst = gfx.Item(7), gfx.Item(8)
	m.dragTargets = map[gfx.ID]dragItem{
		src: {kind: "view", group: "", title: "u-log"},
		dst: {kind: "group", group: "G1"},
	}
	m.dropDrag(src, dst)
	if got := strings.Join(m.orderedTitlesForGroup("G1"), ","); got != "c-log,a-log,b-log,u-log" {
		t.Fatalf("G1 after drop on header = %q", got)
	}

	// Drag a-log onto the 未定义 group header: it becomes explicitly ungrouped.
	src, dst = gfx.Item(9), gfx.Item(10)
	m.dragTargets = map[gfx.ID]dragItem{
		src: {kind: "view", group: "G1", title: "a-log"},
		dst: {kind: "group", group: ""},
	}
	m.dropDrag(src, dst)
	if got := m.GroupOf("a-log"); got != "" {
		t.Fatalf("a-log group = %q, want 未定义", got)
	}
	saved, err = LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ViewGroups["a-log"] != ungroupedName {
		t.Fatalf("saved ungrouped sentinel = %q", saved.ViewGroups["a-log"])
	}

	// Restart: order comes back from elk.json.
	m2 := New(path, nil)
	m2.views = m.views
	if got := strings.Join(m2.orderedTitlesForGroup("G1"), ","); got != "c-log,b-log,u-log" {
		t.Fatalf("restored G1 order = %q", got)
	}
	if got := strings.Join(m2.orderedTitlesForGroup(""), ","); !strings.Contains(got, "a-log") {
		t.Fatalf("restored 未定义 = %q, want a-log", got)
	}
	var names []string
	for _, g := range m2.GroupedViews() {
		names = append(names, g.Key)
	}
	// G2 is now empty; G1 comes first (dragged order), then 未定义.
	if len(names) != 2 || names[0] != "G1" || names[1] != "" {
		t.Fatalf("restored group order = %v", names)
	}
}

func TestDragRejectsInvalidPairs(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "elk.json"), nil)
	a, b := gfx.Item(1), gfx.Item(2)
	m.dragTargets = map[gfx.ID]dragItem{
		a: {kind: "group", group: "G"},
		b: {kind: "view", group: "G", title: "v"},
	}
	if m.canDropDrag(a, a) {
		t.Fatal("self drop must be rejected")
	}
	if m.canDropDrag(a, b) {
		t.Fatal("group must not drop on a view")
	}
	if !m.canDropDrag(b, a) {
		t.Fatal("view should drop on a group header")
	}
}

func TestRenameManualGroupCarriesOrderKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "elk.json")
	cfg := Config{
		PasswordKey: "0123456789abcdef",
		Connections: []Connection{{Name: "c", URL: "http://example.test"}},
		ViewGroups:  map[string]string{"a-log": "G1", "b-log": "G1"},
		GroupOrder:  []string{"G1"},
		ViewOrder:   map[string][]string{"G1": {"b-log", "a-log"}},
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	m := New(path, nil)
	m.views = []DataView{{ID: "1", Title: "a-log"}, {ID: "2", Title: "b-log"}}
	m.OpenRenameGroup("G1")
	m.renameGroupName = "核心"
	m.SaveRenameGroup()
	saved, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.GroupOrder) != 1 || saved.GroupOrder[0] != "核心" {
		t.Fatalf("groupOrder after rename = %v", saved.GroupOrder)
	}
	if got := strings.Join(saved.ViewOrder["核心"], ","); got != "b-log,a-log" {
		t.Fatalf("viewOrder after rename = %v", saved.ViewOrder)
	}
	if m2 := New(path, nil); func() string {
		m2.views = m.views
		return strings.Join(m2.orderedTitlesForGroup("核心"), ",")
	}() != "b-log,a-log" {
		t.Fatalf("order lost after rename")
	}
}

func TestRenameKeepsGroupOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "elk.json")
	cfg := Config{
		PasswordKey: "0123456789abcdef",
		Connections: []Connection{{Name: "c", URL: "http://example.test"}},
		ViewGroups:  map[string]string{"a": "A组", "b": "B组", "c": "C组"},
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	m := New(path, nil)
	m.views = []DataView{{ID: "1", Title: "a"}, {ID: "2", Title: "b"}, {ID: "3", Title: "c"}}
	// Renaming B to 甲 must not move it: order stays A, 甲, C (not alphabetical).
	m.OpenRenameGroup("B组")
	m.renameGroupName = "甲组"
	m.SaveRenameGroup()
	var names []string
	for _, g := range m.GroupedViews() {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "A组,甲组,C组" {
		t.Fatalf("group order after rename = %v, want A组,甲组,C组", names)
	}
	saved, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(saved.GroupOrder, ",") != "A组,甲组,C组" {
		t.Fatalf("saved groupOrder = %v", saved.GroupOrder)
	}
	// Restart keeps the frozen order.
	m2 := New(path, nil)
	m2.views = m.views
	names = nil
	for _, g := range m2.GroupedViews() {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "A组,甲组,C组" {
		t.Fatalf("restored group order = %v", names)
	}
}

func TestAroundCountKeepsClickedDocumentCentered(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body struct {
			Params struct {
				Body struct {
					From int `json:"from"`
					Size int `json:"size"`
				} `json:"body"`
			} `json:"params"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		from, size := body.Params.Body.From, body.Params.Body.Size
		if size <= 0 {
			size = 50
		}
		var hits []map[string]any
		for i := from; i < from+size && i < 30; i++ {
			hits = append(hits, map[string]any{
				"_index": "idx",
				"_id":    "doc-" + strconv.Itoa(i),
				"_source": map[string]any{
					"@timestamp": "2026-12-29T01:00:00.000Z",
					"message":    "m-" + strconv.Itoa(i),
				},
			})
		}
		out := map[string]any{"rawResponse": map[string]any{
			"took": 1,
			"hits": map[string]any{
				"total": map[string]any{"value": 30, "relation": "eq"},
				"hits":  hits,
			},
		}}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	ch := make(chan func(), 16)
	m := New(filepath.Join(t.TempDir(), "elk.json"), func(fn func()) { ch <- fn })
	m.client = NewClient(Connection{URL: srv.URL})
	m.detail = DataViewDetail{Title: "idx", TimeField: "@timestamp"}
	m.resultReq = SearchRequest{Index: "idx", TimeField: "@timestamp", QueryField: "message", Fields: m.detail.ByName}
	m.page, m.resultPage, m.pageSize = 0, 0, 50
	m.hits = make([]Hit, 30)
	m.rowViews = make([]textview.View, 30)
	for i := range m.hits {
		m.hits[i] = Hit{ID: "doc-" + strconv.Itoa(i), Index: "idx", Source: map[string]any{"message": "m-" + strconv.Itoa(i)}}
	}
	drain := func() {
		t.Helper()
		for {
			select {
			case fn := <-ch:
				fn()
			case <-time.After(150 * time.Millisecond):
				return
			}
		}
	}
	centerID := func() string {
		if m.aroundCenter < 0 || m.aroundCenter >= len(m.hits) {
			t.Fatalf("center index %d out of range %d", m.aroundCenter, len(m.hits))
		}
		return m.hits[m.aroundCenter].ID
	}
	m.OpenAround(10) // click doc-10? hits index 10 is doc-10
	drain()
	if !m.AroundMode() || centerID() != "doc-10" {
		t.Fatalf("after open: center=%s hits=%d", centerID(), len(m.hits))
	}
	if len(m.hits) != 11 || m.hits[0].ID != "doc-5" || m.hits[10].ID != "doc-15" {
		t.Fatalf("5 before/after window = %s..%s (%d)", m.hits[0].ID, m.hits[len(m.hits)-1].ID, len(m.hits))
	}
	m.SetAroundCount("3")
	drain()
	if centerID() != "doc-10" || len(m.hits) != 7 || m.hits[0].ID != "doc-7" || m.hits[6].ID != "doc-13" {
		t.Fatalf("after count=3: center=%s len=%d range=%s..%s", centerID(), len(m.hits), m.hits[0].ID, m.hits[len(m.hits)-1].ID)
	}
	m.SetAroundCount("8")
	drain()
	if centerID() != "doc-10" || len(m.hits) != 17 || m.hits[0].ID != "doc-2" || m.hits[16].ID != "doc-18" {
		t.Fatalf("after count=8: center=%s len=%d range=%s..%s", centerID(), len(m.hits), m.hits[0].ID, m.hits[len(m.hits)-1].ID)
	}
	m.CancelAround()
	if m.AroundMode() || len(m.hits) != 30 || m.hits[10].ID != "doc-10" {
		t.Fatalf("cancel restore: mode=%v len=%d", m.AroundMode(), len(m.hits))
	}
}

func TestUnmatchedViewsSitInUndefinedGroup(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "elk.json"), nil)
	m.views = []DataView{{ID: "1", Title: "a-log"}, {ID: "2", Title: "b-log"}}
	groups := m.GroupedViews()
	if len(groups) != 1 || groups[0].Key != "" || groups[0].Name != ungroupedName || len(groups[0].Views) != 2 {
		t.Fatalf("unmatched views groups = %+v, want one %s group with 2 views", groups, ungroupedName)
	}
}
