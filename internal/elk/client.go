package elk

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client talks to Kibana's HTTP API with basic authentication.
type Client struct {
	baseURL string
	user    string
	pass    string
	http    *http.Client
	majorMu sync.RWMutex
	major   int // Kibana major version reported by /api/status (7 or 8)
}

func (c *Client) setMajor(v int) {
	c.majorMu.Lock()
	c.major = v
	c.majorMu.Unlock()
}

func (c *Client) majorVersion() int {
	c.majorMu.RLock()
	defer c.majorMu.RUnlock()
	return c.major
}

// NewClient builds a client from one connection.
func NewClient(conn Connection) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if conn.InsecureTLS {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in for self-signed ELK
	}
	return &Client{
		baseURL: strings.TrimRight(conn.URL, "/"),
		user:    conn.Username,
		pass:    conn.Password,
		http:    &http.Client{Timeout: 30 * time.Second, Transport: transport},
	}
}

// DataView is one Kibana data view (index pattern).
type DataView struct {
	ID    string
	Title string
	Name  string
}

// Field is one field of a data view.
type Field struct {
	Name       string
	Type       string // text, keyword, number, date, boolean, ip, ...
	HasKeyword bool   // field.keyword exists in the data view
}

// DataViewDetail is a data view with its fields.
type DataViewDetail struct {
	ID        string
	Title     string
	TimeField string
	Fields    []Field
	ByName    map[string]Field
}

// Status is the Kibana version reported by /api/status.
func (c *Client) Status(ctx context.Context) (string, error) {
	var out struct {
		Version struct {
			Number string `json:"number"`
		} `json:"version"`
	}
	if err := c.getJSON(ctx, "/api/status", &out); err != nil {
		return "", err
	}
	if n := strings.SplitN(out.Version.Number, ".", 2)[0]; n != "" {
		if v, err := strconv.Atoi(n); err == nil {
			c.setMajor(v)
		}
	}
	return out.Version.Number, nil
}

// DataViews lists every data view in the default space. Kibana 8 serves
// them from /api/data_views; Kibana 7.17 keeps them as index-pattern saved
// objects.
func (c *Client) DataViews(ctx context.Context) ([]DataView, error) {
	views, _, err := c.dataViewsWithDetails(ctx)
	return views, err
}

// rawViewDetail is the field metadata carried by a data view list entry. The
// field map is decoded only when that view is selected, so a list of hundreds
// of views costs no field parsing up front.
type rawViewDetail struct {
	id        string
	title     string
	timeField string
	fields    json.RawMessage
}

func (r rawViewDetail) detail(fallbackTitle string) (DataViewDetail, bool) {
	fields := parseRawFields(r.fields)
	if len(fields) == 0 {
		return DataViewDetail{}, false
	}
	title := r.title
	if title == "" {
		title = fallbackTitle
	}
	return buildDetail(r.id, title, r.timeField, fields), true
}

func (c *Client) dataViewsWithDetails(ctx context.Context) ([]DataView, map[string]rawViewDetail, error) {
	if c.majorVersion() == 7 {
		return c.dataViewsLegacyWithDetails(ctx)
	}
	var out struct {
		DataViews []struct {
			ID            string          `json:"id"`
			Title         string          `json:"title"`
			Name          string          `json:"name"`
			TimeFieldName string          `json:"timeFieldName"`
			Fields        json.RawMessage `json:"fields"`
		} `json:"data_view"`
	}
	err := c.getJSON(ctx, "/api/data_views", &out)
	if err != nil && isNotFound(err) {
		return c.dataViewsLegacyWithDetails(ctx)
	}
	if err != nil {
		return nil, nil, err
	}
	views := make([]DataView, 0, len(out.DataViews))
	details := map[string]rawViewDetail{}
	for _, v := range out.DataViews {
		title := v.Title
		if title == "" {
			title = v.Name
		}
		views = append(views, DataView{ID: v.ID, Title: title, Name: v.Name})
		if len(bytes.TrimSpace(v.Fields)) > 0 && !bytes.Equal(bytes.TrimSpace(v.Fields), []byte("null")) {
			details[v.ID] = rawViewDetail{id: v.ID, title: title, timeField: v.TimeFieldName, fields: v.Fields}
		}
	}
	return views, details, nil
}

func (c *Client) dataViewsLegacy(ctx context.Context) ([]DataView, error) {
	views, _, err := c.dataViewsLegacyWithDetails(ctx)
	return views, err
}

func (c *Client) dataViewsLegacyWithDetails(ctx context.Context) ([]DataView, map[string]rawViewDetail, error) {
	var out struct {
		SavedObjects []struct {
			ID         string `json:"id"`
			Attributes struct {
				Title         string          `json:"title"`
				TimeFieldName string          `json:"timeFieldName"`
				Fields        json.RawMessage `json:"fields"`
			} `json:"attributes"`
		} `json:"saved_objects"`
	}
	if err := c.getJSON(ctx, "/api/saved_objects/_find?type=index-pattern&per_page=10000", &out); err != nil {
		return nil, nil, err
	}
	views := make([]DataView, 0, len(out.SavedObjects))
	details := map[string]rawViewDetail{}
	for _, v := range out.SavedObjects {
		title := v.Attributes.Title
		if title == "" {
			title = v.ID
		}
		views = append(views, DataView{ID: v.ID, Title: title})
		if len(bytes.TrimSpace(v.Attributes.Fields)) > 0 && !bytes.Equal(bytes.TrimSpace(v.Attributes.Fields), []byte("null")) {
			details[v.ID] = rawViewDetail{id: v.ID, title: title, timeField: v.Attributes.TimeFieldName, fields: v.Attributes.Fields}
		}
	}
	return views, details, nil
}

// parseRawFields decodes a field map that Kibana sends either as an object or
// as a JSON-encoded string (the stored index-pattern attribute).
func parseRawFields(raw json.RawMessage) map[string]rawField {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	if t[0] == '"' {
		var s string
		if json.Unmarshal(t, &s) != nil {
			return nil
		}
		t = bytes.TrimSpace([]byte(s))
	}
	var fields map[string]rawField
	if json.Unmarshal(t, &fields) != nil {
		return nil
	}
	return fields
}

func buildDetail(id, title, timeField string, fields map[string]rawField) DataViewDetail {
	detail := DataViewDetail{
		ID:        id,
		Title:     title,
		TimeField: timeField,
		ByName:    make(map[string]Field, len(fields)),
	}
	for name, rf := range fields {
		if strings.HasPrefix(name, "_") {
			continue // _id, _index, _source, _score...
		}
		detail.Fields = append(detail.Fields, Field{Name: name, Type: fieldType(rf)})
	}
	for i := range detail.Fields {
		if _, ok := fields[detail.Fields[i].Name+".keyword"]; ok {
			detail.Fields[i].HasKeyword = true
		}
		detail.ByName[detail.Fields[i].Name] = detail.Fields[i]
	}
	sort.Slice(detail.Fields, func(i, j int) bool { return detail.Fields[i].Name < detail.Fields[j].Name })
	return detail
}

func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Kibana 404") || strings.Contains(msg, "Not Found")
}

type rawField struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	ES           []string `json:"esTypes"`
	Searchable   bool     `json:"searchable"`
	Aggregatable bool     `json:"aggregatable"`
}

// DataViewFields loads one data view with its field definitions. Kibana 8
// serves it from /api/data_views/data_view/<id>; Kibana 7.17 from
// /api/index_patterns/index_pattern/<id>.
func (c *Client) DataViewFields(ctx context.Context, id string) (DataViewDetail, error) {
	type viewPayload struct {
		ID            string              `json:"id"`
		Title         string              `json:"title"`
		TimeFieldName string              `json:"timeFieldName"`
		Fields        map[string]rawField `json:"fields"`
	}
	var out struct {
		DataView     *viewPayload `json:"data_view"`
		IndexPattern *viewPayload `json:"index_pattern"`
	}
	path := "/api/data_views/data_view/" + url.PathEscape(id)
	err := c.getJSON(ctx, path, &out)
	if err != nil && isNotFound(err) {
		out = struct {
			DataView     *viewPayload `json:"data_view"`
			IndexPattern *viewPayload `json:"index_pattern"`
		}{}
		path = "/api/index_patterns/index_pattern/" + url.PathEscape(id)
		err = c.getJSON(ctx, path, &out)
	}
	if err != nil {
		return DataViewDetail{}, err
	}
	payload := out.DataView
	if payload == nil {
		payload = out.IndexPattern
	}
	if payload == nil {
		return DataViewDetail{}, fmt.Errorf("数据视图 %s 返回为空", id)
	}
	detailID := payload.ID
	if detailID == "" {
		detailID = id
	}
	return buildDetail(detailID, payload.Title, payload.TimeFieldName, payload.Fields), nil
}

func fieldType(f rawField) string {
	for _, t := range f.ES {
		if t == "keyword" {
			return "keyword"
		}
	}
	for _, t := range f.ES {
		if t == "text" {
			return "text"
		}
	}
	if len(f.ES) > 0 {
		return f.ES[0]
	}
	return f.Type
}

// SearchRequest describes one query against a data view.
type SearchRequest struct {
	Index      string
	TimeField  string
	TimeFrom   string // Elasticsearch 日期表达式或时间戳；留空则不限时间。
	TimeTo     string
	QueryField string
	QueryText  string
	Filters    []Filter
	From       int
	Size       int
	Fields     map[string]Field

	searchAfter []json.RawMessage
	ascending   bool
}

// Hit is one log document.
type Hit struct {
	ID        string
	Index     string
	Source    map[string]any
	Timestamp string
	sort      []json.RawMessage
}

// SearchResult is a page of hits with the total match count.
type SearchResult struct {
	Total    int64
	Relation string // "eq" or "gte"
	Took     int
	Hits     []Hit
}

// BuildSearchBody builds the Elasticsearch request body for a search. It is
// exported for tests: the translation from filters and the query text into
// the query DSL is the part that has to stay predictable.
func BuildSearchBody(req SearchRequest) map[string]any {
	filter := make([]any, 0, len(req.Filters)+1)
	if req.TimeField != "" && req.TimeFrom != "" {
		to := req.TimeTo
		if to == "" {
			to = "now"
		}
		filter = append(filter, map[string]any{"range": map[string]any{
			req.TimeField: map[string]any{"gte": req.TimeFrom, "lte": to},
		}})
	}
	mustNot := make([]any, 0)
	for _, f := range req.Filters {
		if f.Disabled || f.Field == "" {
			continue
		}
		switch normalizeOp(f.Op) {
		case "!=":
			mustNot = append(mustNot, textClause(f.Field, f.Value, req.Fields))
		case "contains":
			target := f.Field
			if fld, ok := req.Fields[f.Field]; ok && fld.HasKeyword {
				target += ".keyword"
			}
			filter = append(filter, map[string]any{"wildcard": map[string]any{
				target: map[string]any{"value": "*" + f.Value + "*", "case_insensitive": true},
			}})
		case "exists":
			filter = append(filter, map[string]any{"exists": map[string]any{"field": f.Field}})
		default:
			filter = append(filter, textClause(f.Field, f.Value, req.Fields))
		}
	}
	must := make([]any, 0, 1)
	if q := strings.TrimSpace(req.QueryText); q != "" {
		qs := map[string]any{"query": q, "lenient": true}
		if req.QueryField != "" {
			qs["default_field"] = req.QueryField
		}
		must = append(must, map[string]any{"query_string": qs})
	}
	boolQuery := map[string]any{"filter": filter}
	if len(must) > 0 {
		boolQuery["must"] = must
	}
	if len(mustNot) > 0 {
		boolQuery["must_not"] = mustNot
	}
	size := req.Size
	if size <= 0 {
		size = 50
	}
	order, missing := "desc", "_last"
	if req.ascending {
		order, missing = "asc", "_first"
	}
	sortSpec := make([]any, 0, 3)
	if req.TimeField != "" {
		sortSpec = append(sortSpec, map[string]any{req.TimeField: map[string]any{
			"order": order, "unmapped_type": "date", "missing": missing,
		}})
	}
	// 普通搜索与周围文档必须使用相同的排序字段，才能复用锚点的 sort 值。
	sortSpec = append(sortSpec,
		map[string]any{"_index": map[string]any{"order": order}},
		map[string]any{"_doc": order},
	)
	// Only the first 10000 hits can be paged through, so counting stops there:
	// an exact total over a huge index costs Elasticsearch a full count pass.
	trackTotalHits := any(10000)
	if len(req.searchAfter) > 0 {
		trackTotalHits = false
	}
	body := map[string]any{
		"size":             size,
		"from":             req.From,
		"track_total_hits": trackTotalHits,
		"query":            map[string]any{"bool": boolQuery},
		"sort":             sortSpec,
	}
	if len(req.searchAfter) > 0 {
		body["search_after"] = req.searchAfter
	}
	return body
}

// textClause matches a field's value: keyword, date and ip fields use term,
// text fields use match_phrase (the whole value as a phrase, so "ERROR"
// matches a long log message), numbers and booleans are sent with their own
// JSON type. A text field's .keyword subfield is deliberately not used here:
// it holds the whole untruncated value, which an exact filter almost never
// equals.
func textClause(field, value string, fields map[string]Field) any {
	fld, known := fields[field]
	if known {
		switch fld.Type {
		case "text":
			return map[string]any{"match_phrase": map[string]any{field: value}}
		case "number", "long", "integer", "short", "byte", "double", "float", "half_float", "scaled_float", "unsigned_long":
			if f, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				return map[string]any{"term": map[string]any{field: f}}
			}
			return map[string]any{"match_phrase": map[string]any{field: value}}
		case "boolean":
			if b, err := strconv.ParseBool(strings.TrimSpace(value)); err == nil {
				return map[string]any{"term": map[string]any{field: b}}
			}
			return map[string]any{"match_phrase": map[string]any{field: value}}
		case "keyword", "date", "ip", "version", "constant_keyword", "wildcard":
			return map[string]any{"term": map[string]any{field: value}}
		}
		if fld.HasKeyword {
			return map[string]any{"term": map[string]any{field + ".keyword": value}}
		}
	}
	return map[string]any{"match_phrase": map[string]any{field: value}}
}

// Search runs a query through Kibana's Elasticsearch search proxy.
func (c *Client) Search(ctx context.Context, req SearchRequest) (SearchResult, error) {
	payload := map[string]any{"params": map[string]any{
		"index": req.Index,
		"body":  BuildSearchBody(req),
	}}
	raw, err := c.do(ctx, http.MethodPost, "/internal/search/es", payload)
	if err != nil {
		return SearchResult{}, err
	}
	var out struct {
		RawResponse json.RawMessage `json:"rawResponse"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return SearchResult{}, fmt.Errorf("解析搜索结果失败: %w", err)
	}
	if len(out.RawResponse) == 0 {
		return SearchResult{}, apiError(raw)
	}
	return parseSearchResponse(out.RawResponse)
}

// searchAround 按锚点两侧分别查询，不使用原查询的过滤条件或分页偏移。
func (c *Client) searchAround(ctx context.Context, index, timeField string, anchor Hit, count int) (SearchResult, int, error) {
	if len(anchor.sort) == 0 {
		return SearchResult{}, 0, fmt.Errorf("当前日志缺少排序信息，无法定位周围文档")
	}
	req := SearchRequest{Index: index, TimeField: timeField, Size: count, searchAfter: anchor.sort}
	after, err := c.Search(ctx, req)
	if err != nil {
		return SearchResult{}, 0, err
	}
	req.ascending = true
	before, err := c.Search(ctx, req)
	if err != nil {
		return SearchResult{}, 0, err
	}
	slices.Reverse(before.Hits)
	hits := append(before.Hits, anchor)
	hits = append(hits, after.Hits...)
	return SearchResult{Hits: hits, Took: before.Took + after.Took}, len(before.Hits), nil
}

func parseSearchResponse(raw []byte) (SearchResult, error) {
	var resp struct {
		Took   int `json:"took"`
		Shards struct {
			Failed int `json:"failed"`
		} `json:"_shards"`
		Hits struct {
			Total json.RawMessage `json:"total"`
			Hits  []struct {
				Index  string            `json:"_index"`
				ID     string            `json:"_id"`
				Source map[string]any    `json:"_source"`
				Sort   []json.RawMessage `json:"sort"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return SearchResult{}, fmt.Errorf("解析搜索结果失败: %w", err)
	}
	res := SearchResult{Took: resp.Took, Relation: "eq"}
	// total is {"value":N,"relation":"eq"} in Elasticsearch 7+, a plain number before.
	var totalObj struct {
		Value    int64  `json:"value"`
		Relation string `json:"relation"`
	}
	if err := json.Unmarshal(resp.Hits.Total, &totalObj); err == nil {
		res.Total = totalObj.Value
		if totalObj.Relation != "" {
			res.Relation = totalObj.Relation
		}
	} else {
		_ = json.Unmarshal(resp.Hits.Total, &res.Total)
	}
	res.Hits = make([]Hit, 0, len(resp.Hits.Hits))
	for _, h := range resp.Hits.Hits {
		src := h.Source
		if src == nil {
			src = map[string]any{}
		}
		res.Hits = append(res.Hits, Hit{ID: h.ID, Index: h.Index, Source: src, Timestamp: timestampOf(src), sort: h.Sort})
	}
	return res, nil
}

func timestampOf(src map[string]any) string {
	for _, key := range []string{"@timestamp", "timestamp", "time", "@time"} {
		if v, ok := src[key]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	raw, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解析响应失败: %w", err)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, payload any) ([]byte, error) {
	if c == nil || c.baseURL == "" {
		return nil, fmt.Errorf("未配置 Kibana 地址")
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.user, c.pass)
	req.Header.Set("kbn-xsrf", "toolpocket")
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("elastic-api-version", "1")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 Kibana: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if msg := apiMessage(raw); msg != "" {
			return nil, fmt.Errorf("Kibana %d: %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("Kibana 返回 %s", resp.Status)
	}
	return raw, nil
}

// apiError extracts the message from a Kibana error body.
func apiError(raw []byte) error {
	var e struct {
		StatusCode int    `json:"statusCode"`
		Message    string `json:"message"`
	}
	_ = json.Unmarshal(raw, &e)
	if msg := apiMessage(raw); msg != "" {
		if e.StatusCode != 0 {
			return fmt.Errorf("Kibana %d: %s", e.StatusCode, msg)
		}
		return fmt.Errorf("Kibana: %s", msg)
	}
	return fmt.Errorf("Kibana: %s", strings.TrimSpace(string(raw)))
}

func apiMessage(raw []byte) string {
	var e struct {
		Message    string          `json:"message"`
		Error      json.RawMessage `json:"error"`
		StatusCode int             `json:"statusCode"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if len(e.Error) > 0 {
		var s string
		if json.Unmarshal(e.Error, &s) == nil && s != "" {
			return s
		}
		var obj struct {
			Reason string `json:"reason"`
			Type   string `json:"type"`
		}
		if json.Unmarshal(e.Error, &obj) == nil {
			if obj.Reason != "" {
				return obj.Reason
			}
			return obj.Type
		}
	}
	return ""
}
