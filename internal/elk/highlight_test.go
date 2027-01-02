package elk

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func TestExtractHighlightTermsFromQuery(t *testing.T) {
	cases := []struct {
		query string
		want  []string
	}{
		{"订单创建失败", []string{"订单创建失败"}},
		{`"order failed"`, []string{"order failed"}},
		{`message:ERROR AND 订单`, []string{"ERROR", "订单"}},
		{`level:ERROR OR level:WARN`, []string{"ERROR", "WARN"}},
		{`err*`, []string{"err"}},
		{`field:(a OR b)`, []string{"a", "b"}},
		{`-excluded +required NOT skipped`, []string{"required"}},
		{`timeout !debug`, []string{"timeout"}},
		{`age:[1 TO 5]`, nil},
		{`http://example.com/a`, []string{"http://example.com/a"}},
		{`12:30:00`, []string{"12:30:00"}},
		{`message:"say \"hi\""`, []string{`say "hi"`}},
		{`a a A`, []string{"a"}},
		{`   `, nil},
	}
	for _, tc := range cases {
		got := extractHighlightTerms(tc.query, nil)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("extractHighlightTerms(%q) = %q, want %q", tc.query, got, tc.want)
		}
	}
}

func TestExtractHighlightTermsIncludesEnabledFilterValues(t *testing.T) {
	filters := []Filter{
		{Field: "level", Op: "=", Value: "ERROR"},
		{Field: "msg", Op: "contains", Value: "*超时*"},
		{Field: "level", Op: "!=", Value: "DEBUG"},
		{Field: "trace", Op: "exists"},
		{Field: "user", Op: "=", Value: "alice", Disabled: true},
	}
	got := extractHighlightTerms("timeout", filters)
	want := []string{"timeout", "ERROR", "超时"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("terms = %q, want %q", got, want)
	}
}

func TestHighlightRangesCaseInsensitiveAndMultibyte(t *testing.T) {
	text := "中文 Error 中文 error ERR"
	ranges := highlightRanges(text, []string{"error", "err"})
	var got []string
	for _, r := range ranges {
		got = append(got, text[r[0]:r[1]])
	}
	want := []string{"Error", "error", "ERR"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("highlighted ranges = %q, want %q", got, want)
	}
}

func TestHighlightRangesMergesOverlappingTerms(t *testing.T) {
	text := "order failed again"
	ranges := highlightRanges(text, []string{"order", "order failed", "failed"})
	if len(ranges) != 1 || text[ranges[0][0]:ranges[0][1]] != "order failed" {
		t.Fatalf("ranges = %v, want one merged range over \"order failed\"", ranges)
	}
	if got := highlightRanges(text, nil); got != nil {
		t.Fatalf("no terms should produce no ranges, got %v", got)
	}
}

func TestHighlightSpansUsesSkinAccentBackground(t *testing.T) {
	for _, theme := range []gfx.Theme{gfx.LightTheme(), gfx.DarkTheme()} {
		text := "发生 ERROR 后重试"
		spans := highlightSpans(theme, []string{"error"}, text, nil)
		if len(spans) != 1 {
			t.Fatalf("spans = %+v, want 1", spans)
		}
		sp := spans[0]
		if got := text[sp.From:sp.To]; got != "ERROR" {
			t.Fatalf("span covers %q, want ERROR", got)
		}
		if sp.Background.Alpha <= 0 || !sp.Bold {
			t.Fatalf("span should have a background and bold: %+v", sp)
		}
		if sp.Color != theme.Foreground {
			t.Fatalf("span text color = %+v, want foreground %+v", sp.Color, theme.Foreground)
		}
		want := theme.Primary.WithAlpha(0.18)
		if theme.Background.Red < 0.5 {
			want = theme.Primary.WithAlpha(0.30)
		}
		if sp.Background != want {
			t.Fatalf("background = %+v, want accent %+v", sp.Background, want)
		}
	}
}

func TestSearchKeepsAppliedHighlightTermsWhileTyping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		out := map[string]any{"rawResponse": map[string]any{
			"took": 1,
			"hits": map[string]any{
				"total": map[string]any{"value": 1, "relation": "eq"},
				"hits": []map[string]any{{
					"_index": "idx",
					"_id":    "doc-1",
					"_source": map[string]any{
						"@timestamp": "2026-12-29T01:00:00.000Z",
						"message":    "订单创建失败 ERROR",
					},
				}},
			},
		}}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	ch := make(chan func(), 4)
	m := New(filepath.Join(t.TempDir(), "elk.json"), func(fn func()) { ch <- fn })
	m.client = NewClient(Connection{URL: srv.URL})
	m.detail = DataViewDetail{Title: "idx", TimeField: "@timestamp"}
	m.pageSize = pageSize
	m.queryText = "ERROR 订单"
	m.filters = []Filter{{Field: "level", Op: "=", Value: "WARN"}}
	m.Search()
	select {
	case fn := <-ch:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("等待搜索请求超时")
	}
	if m.searchErr != "" {
		t.Fatal(m.searchErr)
	}
	want := []string{"ERROR", "订单", "WARN"}
	if !reflect.DeepEqual(m.highlightTerms, want) {
		t.Fatalf("highlight terms after search = %q, want %q", m.highlightTerms, want)
	}
	if len(m.hitMessages) != len(m.hits) || len(m.hitTimes) != len(m.hits) || len(m.hitRanges) != len(m.hits) {
		t.Fatalf("derived row data not prepared: hits=%d messages=%d times=%d ranges=%d", len(m.hits), len(m.hitMessages), len(m.hitTimes), len(m.hitRanges))
	}
	// Editing the search box without submitting keeps the highlights of the
	// results still on screen.
	m.queryText = "别的关键字"
	if !reflect.DeepEqual(m.highlightTerms, want) {
		t.Fatalf("highlight terms changed while typing: %q", m.highlightTerms)
	}
	spans := highlightSpans(gfx.LightTheme(), m.highlightTerms, rowMessage(m.hits[0]), nil)
	if len(spans) != 2 {
		t.Fatalf("row spans = %+v, want 2 (ERROR and 订单)", spans)
	}
}
