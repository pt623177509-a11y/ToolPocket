package elk

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func writeCacheTestConfig(t *testing.T, url string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "elk.json")
	cfg := `{"passwordKey":"0123456789abcdef","url":"` + url + `","username":"reader","password":"secret","defaultField":"message","defaultDataView":"*log","defaultTimeRange":"15m"}`
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestDataViewsFieldsReuseListResponse checks that fields served in the
// /api/data_views list open and switch views without a per-view fields call.
func TestDataViewsFieldsReuseListResponse(t *testing.T) {
	var detailRequests atomic.Int32
	var searches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/status":
			_, _ = io.WriteString(w, `{"version":{"number":"8.16.6"}}`)
		case r.URL.Path == "/api/data_views":
			_, _ = io.WriteString(w, `{"data_view":[
				{"id":"v-log","title":"*log","name":"*log","timeFieldName":"@timestamp","fields":{
					"@timestamp":{"name":"@timestamp","type":"date","esTypes":["date"]},
					"message":{"name":"message","type":"string","esTypes":["text"]},
					"level":{"name":"level","type":"string","esTypes":["keyword"]}}},
				{"id":"v-order","title":"epur-fat_order-api","name":"","timeFieldName":"@timestamp","fields":{
					"@timestamp":{"name":"@timestamp","type":"date","esTypes":["date"]},
					"message":{"name":"message","type":"string","esTypes":["text"]}}}]}`)
		case r.URL.Path == "/api/data_views/data_view/v-log" || r.URL.Path == "/api/data_views/data_view/v-order":
			detailRequests.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/internal/search/es":
			searches.Add(1)
			_, _ = io.WriteString(w, `{"rawResponse":{"took":3,"hits":{"total":{"value":1,"relation":"eq"},"hits":[
				{"_index":"idx","_id":"doc-1","sort":[1,"idx",1],"_source":{"@timestamp":"2026-12-29T01:00:04.682Z","message":"订单创建失败 ERROR","level":"ERROR"}}]}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfgPath := writeCacheTestConfig(t, srv.URL)
	ch := make(chan func(), 16)
	m := New(cfgPath, func(fn func()) { ch <- fn })
	m.Reload()
	pump := func(cond func() bool) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for !cond() {
			select {
			case fn := <-ch:
				fn()
			case <-deadline:
				t.Fatal("等待超时")
			}
		}
	}
	pump(func() bool { return m.searched && len(m.hits) == 1 && m.detail.ID == "v-log" && m.version != "" })
	if detailRequests.Load() != 0 {
		t.Fatalf("fields endpoint called %d times despite list fields", detailRequests.Load())
	}
	if m.detail.ByName["level"].Type != "keyword" || m.detail.TimeField != "@timestamp" {
		t.Fatalf("detail not built from list response: %+v", m.detail)
	}
	// Switching to the other listed view also uses its list fields.
	m.SelectView("v-order")
	pump(func() bool { return m.detail.ID == "v-order" && m.searched && !m.loading && m.hits != nil })
	if detailRequests.Load() != 0 {
		t.Fatalf("switching view called fields endpoint %d times", detailRequests.Load())
	}
	if m.detail.Title != "epur-fat_order-api" || m.detail.ByName["message"].Type != "text" {
		t.Fatalf("switched detail = %+v", m.detail)
	}
}

// TestViewCacheLetsPageStartSearchingBeforeKibanaAnswers covers the fast open:
// the second run paints the saved view list and starts the search with saved
// field metadata while the metadata endpoints are still blocked.
func TestViewCacheLetsPageStartSearchingBeforeKibanaAnswers(t *testing.T) {
	var slow atomic.Bool
	release := make(chan struct{})
	searchBodies := make(chan map[string]any, 8)
	var searches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if slow.Load() && r.URL.Path != "/internal/search/es" {
			<-release
		}
		switch {
		case r.URL.Path == "/api/status":
			_, _ = io.WriteString(w, `{"version":{"number":"8.16.6"}}`)
		case r.URL.Path == "/api/data_views":
			_, _ = io.WriteString(w, `{"data_view":[{"id":"v-log","title":"*log","name":"*log"},{"id":"v-order","title":"epur-fat_order-api","name":""}]}`)
		case r.URL.Path == "/api/data_views/data_view/v-log":
			_, _ = io.WriteString(w, `{"data_view":{"id":"v-log","title":"*log","timeFieldName":"@timestamp","fields":{
				"@timestamp":{"name":"@timestamp","type":"date","esTypes":["date"]},
				"message":{"name":"message","type":"string","esTypes":["text"]},
				"level":{"name":"level","type":"string","esTypes":["keyword"]}}}}`)
		case r.URL.Path == "/internal/search/es":
			searches.Add(1)
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			select {
			case searchBodies <- body:
			default:
			}
			_, _ = io.WriteString(w, `{"rawResponse":{"took":9,"hits":{"total":{"value":1,"relation":"eq"},"hits":[
				{"_index":"*log-2026.12.28","_id":"doc-1","sort":[1798506004682,"*log-2026.12.28",42],"_source":{"@timestamp":"2026-12-29T01:00:04.682Z","message":"订单创建失败 ERROR","level":"ERROR"}}]}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfgPath := writeCacheTestConfig(t, srv.URL)
	cachePath := filepath.Join(t.TempDir(), "elk-cache.json")
	ch := make(chan func(), 32)
	pumpUntil := func(cond func() bool, wait time.Duration) {
		t.Helper()
		deadline := time.After(wait)
		for !cond() {
			select {
			case fn := <-ch:
				fn()
			case <-deadline:
				t.Fatal("等待超时")
			}
		}
	}

	// First run fills the cache from Kibana.
	m1 := NewWithCache(cfgPath, cachePath, func(fn func()) { ch <- fn })
	m1.Reload()
	pumpUntil(func() bool {
		return m1.searched && len(m1.hits) == 1 && m1.version != "" && !m1.loading && !m1.fieldsLoad
	}, 3*time.Second)
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("cache file not written: %v", err)
	}
	cache := loadViewCache(cachePath)
	cc := cache.Connections[cacheKeyForConn(Connection{URL: srv.URL, Username: "reader"})]
	if len(cc.Views) != 2 || cc.Details["v-log"].TimeField != "@timestamp" || len(cc.Details["v-log"].Fields) != 3 {
		t.Fatalf("cache contents = %+v", cc)
	}

	// Second run: Kibana metadata is blocked, yet the saved view is selected
	// and the search request goes out with the cached time field.
	for len(searchBodies) > 0 {
		<-searchBodies
	}
	searches.Store(0)
	slow.Store(true)
	m2 := NewWithCache(cfgPath, cachePath, func(fn func()) { ch <- fn })
	m2.Reload()
	if len(m2.views) != 2 || m2.detail.Title != "*log" || m2.detail.TimeField != "@timestamp" {
		t.Fatalf("cached view not restored immediately: views=%d detail=%+v", len(m2.views), m2.detail)
	}
	select {
	case body := <-searchBodies:
		params := body["params"].(map[string]any)
		if params["index"] != "*log" {
			t.Fatalf("search index = %v", params["index"])
		}
		sort := params["body"].(map[string]any)["sort"].([]any)[0].(map[string]any)
		if _, ok := sort["@timestamp"]; !ok {
			t.Fatalf("search did not use cached time field: %v", sort)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("search did not start while metadata was blocked")
	}
	close(release)
	pumpUntil(func() bool { return !m2.viewsLoad && m2.version != "" && m2.hits != nil }, 3*time.Second)
	time.Sleep(80 * time.Millisecond)
	if got := searches.Load(); got != 1 {
		t.Fatalf("search count after background refresh = %d, want 1", got)
	}
	if m2.connErr != "" || m2.viewsErr != "" {
		t.Fatalf("refresh errors: conn=%q views=%q", m2.connErr, m2.viewsErr)
	}
}
