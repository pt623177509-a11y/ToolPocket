package elk

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeKibana stands in for Kibana 8: it checks basic auth, serves two data
// views, and records the last search body.
func fakeKibana(t *testing.T) (*httptest.Server, *map[string]any, *[]string) {
	t.Helper()
	var lastBody map[string]any
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		user, pass, ok := r.BasicAuth()
		if !ok || user != "reader" || pass != "pass-123" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"statusCode":401,"error":"Unauthorized","message":"[security_exception] unable to authenticate"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/status":
			_, _ = io.WriteString(w, `{"version":{"number":"8.16.6"},"status":{"overall":{"level":"available"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/data_views":
			_, _ = io.WriteString(w, `{"data_view":[
				{"id":"v-all","title":"*log","name":"*log"},
				{"id":"v-order","title":"epur-fat_order-api","name":""}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/data_views/data_view/v-order":
			_, _ = io.WriteString(w, `{"data_view":{"id":"v-order","title":"epur-fat_order-api","timeFieldName":"@timestamp","fields":{
				"@timestamp":{"name":"@timestamp","type":"date","esTypes":["date"],"searchable":true,"aggregatable":true},
				"_id":{"name":"_id","type":"string","esTypes":["_id"]},
				"message":{"name":"message","type":"string","esTypes":["text"],"searchable":true,"aggregatable":false},
				"level":{"name":"level","type":"string","esTypes":["keyword"],"searchable":true,"aggregatable":true},
				"service.name":{"name":"service.name","type":"string","esTypes":["text"],"searchable":true,"aggregatable":false},
				"service.name.keyword":{"name":"service.name.keyword","type":"string","esTypes":["keyword"],"searchable":true,"aggregatable":true},
				"statusCode":{"name":"statusCode","type":"number","esTypes":["long"],"searchable":true,"aggregatable":true}
			}}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/internal/search/es":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &lastBody)
			if r.Header.Get("kbn-xsrf") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"rawResponse":{"took":17,"timed_out":false,"_shards":{"total":1,"successful":1,"failed":0},
				"hits":{"total":{"value":123,"relation":"eq"},"hits":[
					{"_index":"epur-fat_order-api-2026.12.28","_id":"doc-1","_source":{"@timestamp":"2026-12-29T01:00:04.682Z","message":"订单创建失败 ERROR","level":"ERROR"}},
					{"_index":"epur-fat_order-api-2026.12.28","_id":"doc-2","_source":{"@timestamp":"2026-12-29T01:00:03.000Z","message":"ok","level":"INFO"}}
				]}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"statusCode":404,"error":"Not Found","message":"Not Found"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &lastBody, &paths
}

func testClient(url string) *Client {
	return NewClient(Connection{URL: url, Username: "reader", Password: "pass-123"})
}

func TestClientDataViewsAndFields(t *testing.T) {
	srv, _, _ := fakeKibana(t)
	c := testClient(srv.URL)
	ctx := context.Background()

	ver, err := c.Status(ctx)
	if err != nil || ver != "8.16.6" {
		t.Fatalf("Status() = %q, %v", ver, err)
	}
	views, err := c.DataViews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 2 || views[0].Title != "*log" || views[1].Title != "epur-fat_order-api" {
		t.Fatalf("DataViews() = %+v", views)
	}
	detail, err := c.DataViewFields(ctx, "v-order")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Title != "epur-fat_order-api" || detail.TimeField != "@timestamp" {
		t.Fatalf("detail = %+v", detail)
	}
	if _, ok := detail.ByName["_id"]; ok {
		t.Fatal("meta field _id should be skipped")
	}
	if got := detail.ByName["message"].Type; got != "text" {
		t.Fatalf("message type = %q", got)
	}
	if got := detail.ByName["level"].Type; got != "keyword" {
		t.Fatalf("level type = %q", got)
	}
	if got := detail.ByName["service.name"].Type; got != "text" || !detail.ByName["service.name"].HasKeyword {
		t.Fatalf("service.name = %+v, want text with keyword subfield", detail.ByName["service.name"])
	}
	if got := detail.ByName["statusCode"].Type; got != "long" {
		t.Fatalf("statusCode type = %q", got)
	}
}

func TestClientSearchBuildsQueryAndParsesHits(t *testing.T) {
	srv, lastBody, _ := fakeKibana(t)
	c := testClient(srv.URL)
	detail, err := c.DataViewFields(context.Background(), "v-order")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Search(context.Background(), SearchRequest{
		Index:      detail.Title,
		TimeField:  detail.TimeField,
		TimeFrom:   "now-24h",
		TimeTo:     "now",
		QueryField: "message",
		QueryText:  "ERROR",
		Filters: []Filter{
			{Field: "level", Op: "=", Value: "ERROR"},
			{Field: "message", Op: "=", Value: "boom"},
			{Field: "service.name", Op: "=", Value: "order-api"},
			{Field: "service.name", Op: "contains", Value: "order"},
			{Field: "statusCode", Op: "=", Value: "500"},
			{Field: "message", Op: "!=", Value: "debug"},
			{Field: "service.name", Op: "exists"},
			{Field: "level", Op: "!=", Value: "INFO", Disabled: true},
		},
		From:   50,
		Size:   50,
		Fields: detail.ByName,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 123 || res.Took != 17 || len(res.Hits) != 2 {
		t.Fatalf("result = %+v", res)
	}
	if res.Hits[0].ID != "doc-1" || res.Hits[0].Timestamp != "2026-12-29T01:00:04.682Z" || hitMessage(res.Hits[0]) != "订单创建失败 ERROR" {
		t.Fatalf("hit = %+v", res.Hits[0])
	}

	params := (*lastBody)["params"].(map[string]any)
	if params["index"] != "epur-fat_order-api" {
		t.Fatalf("index = %v", params["index"])
	}
	body := params["body"].(map[string]any)
	if body["from"].(float64) != 50 || body["size"].(float64) != 50 || body["track_total_hits"].(float64) != 10000 {
		t.Fatalf("body = %v", body)
	}
	sort := body["sort"].([]any)[0].(map[string]any)["@timestamp"].(map[string]any)
	if sort["order"] != "desc" || sort["unmapped_type"] != "date" {
		t.Fatalf("sort = %v", sort)
	}
	boolq := body["query"].(map[string]any)["bool"].(map[string]any)
	must := boolq["must"].([]any)
	qs := must[0].(map[string]any)["query_string"].(map[string]any)
	if qs["query"] != "ERROR" || qs["default_field"] != "message" || qs["lenient"] != true {
		t.Fatalf("query_string = %v", qs)
	}
	filter := boolq["filter"].([]any)
	if len(filter) != 7 {
		t.Fatalf("filter count = %d, want 7: %v", len(filter), filter)
	}
	rng := filter[0].(map[string]any)["range"].(map[string]any)["@timestamp"].(map[string]any)
	if rng["gte"] != "now-24h" || rng["lte"] != "now" {
		t.Fatalf("range = %v", rng)
	}
	if got := filter[1].(map[string]any)["term"].(map[string]any)["level"]; got != "ERROR" {
		t.Fatalf("keyword term = %v", got)
	}
	if got := filter[2].(map[string]any)["match_phrase"].(map[string]any)["message"]; got != "boom" {
		t.Fatalf("text match_phrase = %v", got)
	}
	if got := filter[3].(map[string]any)["match_phrase"].(map[string]any)["service.name"]; got != "order-api" {
		t.Fatalf("text field match_phrase = %v", got)
	}
	wild := filter[4].(map[string]any)["wildcard"].(map[string]any)["service.name.keyword"].(map[string]any)
	if wild["value"] != "*order*" || wild["case_insensitive"] != true {
		t.Fatalf("wildcard = %v", wild)
	}
	if got := filter[5].(map[string]any)["term"].(map[string]any)["statusCode"]; got != float64(500) {
		t.Fatalf("numeric term = %#v", got)
	}
	if got := filter[6].(map[string]any)["exists"].(map[string]any)["field"]; got != "service.name" {
		t.Fatalf("exists = %v", got)
	}
	mustNot := boolq["must_not"].([]any)
	if len(mustNot) != 1 {
		t.Fatalf("停用的排除条件不应发送：%v", mustNot)
	}
	if got := mustNot[0].(map[string]any)["match_phrase"].(map[string]any)["message"]; got != "debug" {
		t.Fatalf("must_not = %v", mustNot)
	}
}

func TestClientAuthErrorIsReadable(t *testing.T) {
	srv, _, _ := fakeKibana(t)
	c := NewClient(Connection{URL: srv.URL, Username: "reader", Password: "wrong"})
	_, err := c.DataViews(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("err = %v", err)
	}
}

func TestSearchResponseErrorsAndTimeRanges(t *testing.T) {
	// 全部时间不加范围过滤；没有时间字段时保留用于定位周围文档的排序值。
	body := BuildSearchBody(SearchRequest{Index: "x", QueryField: "message", QueryText: "a"})
	if got := len(body["sort"].([]any)); got != 2 {
		t.Fatalf("没有时间字段时应只按索引、文档排序：%v", body["sort"])
	}
	boolq := body["query"].(map[string]any)["bool"].(map[string]any)
	if len(boolq["filter"].([]any)) != 0 {
		t.Fatalf("no time range must send no range filter: %v", boolq)
	}
	// total as a plain number (Elasticsearch 6 style) and a gte relation.
	res, err := parseSearchResponse([]byte(`{"took":3,"hits":{"total":{"value":10000,"relation":"gte"},"hits":[]}}`))
	if err != nil || res.Total != 10000 || res.Relation != "gte" {
		t.Fatalf("parse = %+v, %v", res, err)
	}
	res, err = parseSearchResponse([]byte(`{"took":1,"hits":{"total":42,"hits":[{"_index":"i","_id":"1","_source":{"message":"m"}}]}}`))
	if err != nil || res.Total != 42 || res.Relation != "eq" || len(res.Hits) != 1 {
		t.Fatalf("parse = %+v, %v", res, err)
	}
	// A Kibana error body without rawResponse becomes an error.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"statusCode":403,"error":"Forbidden","message":"unauthorized for index"}`)
	}))
	defer srv.Close()
	c := NewClient(Connection{URL: srv.URL, Username: "u", Password: "p"})
	_, err = c.Search(context.Background(), SearchRequest{Index: "x"})
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "unauthorized for index") {
		t.Fatalf("err = %v", err)
	}
}

func TestClientKibana717UsesLegacyDataViewsAndFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/status":
			_, _ = io.WriteString(w, `{"version":{"number":"7.17.25"}}`)
		case r.URL.Path == "/api/data_views":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"statusCode":404,"error":"Not Found","message":"Not Found"}`)
		case r.URL.Path == "/api/saved_objects/_find":
			if r.URL.Query().Get("type") != "index-pattern" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"total":2,"saved_objects":[
				{"type":"index-pattern","id":"v-pro","attributes":{"title":"epur-pro_order-api"}},
				{"type":"index-pattern","id":"v-metrics","attributes":{"title":"metrics-*"}}]}`)
		case r.URL.Path == "/api/index_patterns/index_pattern/v-pro":
			_, _ = io.WriteString(w, `{"index_pattern":{"id":"v-pro","title":"epur-pro_order-api","timeFieldName":"@timestamp","fields":{
				"@timestamp":{"name":"@timestamp","type":"date","esTypes":["date"]},
				"message":{"name":"message","type":"string","esTypes":["text"]},
				"level":{"name":"level","type":"string","esTypes":["keyword"]}}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"statusCode":404,"error":"Not Found","message":"Not Found"}`)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	// Without Status the client still falls back to the 7.x endpoint on 404.
	c := testClient(srv.URL)
	views, err := c.DataViews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 2 || views[0].ID != "v-pro" || views[0].Title != "epur-pro_order-api" {
		t.Fatalf("legacy DataViews() = %+v", views)
	}
	detail, err := c.DataViewFields(ctx, "v-pro")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Title != "epur-pro_order-api" || detail.TimeField != "@timestamp" {
		t.Fatalf("legacy detail = %+v", detail)
	}
	if detail.ByName["message"].Type != "text" || detail.ByName["level"].Type != "keyword" {
		t.Fatalf("legacy fields = %+v", detail.ByName)
	}

	// After Status reports 7.x the client goes straight to the legacy API.
	ver, err := c.Status(ctx)
	if err != nil || ver != "7.17.25" || c.major != 7 {
		t.Fatalf("Status() = %q major=%d err=%v", ver, c.major, err)
	}
	if views, err := c.DataViews(ctx); err != nil || len(views) != 2 {
		t.Fatalf("legacy DataViews after Status = %+v, %v", views, err)
	}
}
