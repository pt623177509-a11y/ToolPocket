package httpclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"toolpocket/internal/store"
)

func TestResolverPriorityAndDynamic(t *testing.T) {
	r := NewResolver(
		[]store.Var{{ID: "1", Key: "base", Value: "https://env", Enabled: true}, {ID: "2", Key: "off", Value: "x", Enabled: false}},
		[]store.Var{{ID: "3", Key: "base", Value: "https://global", Enabled: true}, {ID: "4", Key: "g", Value: "G", Enabled: true}},
	)
	r.Now = func() time.Time { return time.Unix(1700000000, 0) }
	got := r.Resolve("{{base}}/x?g={{g}}&off={{off}}&t={{$timestamp}}")
	if got != "https://env/x?g=G&off={{off}}&t=1700000000" {
		t.Fatalf("got %q", got)
	}
	if m := r.Missing("{{base}} {{off}} {{missing1}} {{missing1}}"); len(m) != 2 || m[0] != "off" || m[1] != "missing1" {
		t.Fatalf("missing = %v", m)
	}
	r2 := NewResolver(nil, nil)
	if u := r2.Resolve("{{$uuid}}"); len(u) != 36 || u == "{{$uuid}}" {
		t.Fatalf("uuid = %q", u)
	}
	if n := r2.Resolve("{{$randomInt}}"); n == "" || n == "{{$randomInt}}" {
		t.Fatalf("randomInt = %q", n)
	}
}

func TestSendJSONWithAuthHeadersAndQuery(t *testing.T) {
	type seenReq struct {
		path, method, auth, ua, body, contentType, trace, cookie string
	}
	seenCh := make(chan seenReq, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seenCh <- seenReq{
			path: r.URL.RequestURI(), method: r.Method, auth: r.Header.Get("Authorization"),
			ua: r.Header.Get("User-Agent"), body: string(b), contentType: r.Header.Get("Content-Type"),
			trace: r.Header.Get("X-Trace"), cookie: r.Header.Get("Cookie"),
		}
		if strings.HasPrefix(r.URL.Path, "/users/") {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc"})
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()

	r := NewResolver([]store.Var{{ID: "1", Key: "id", Value: "42", Enabled: true}}, nil)
	req := store.Request{
		Method:  "POST",
		URL:     srv.URL + "/users/{{id}}?a=1",
		Headers: []store.KV{{ID: "h1", Key: "X-Trace", Value: "t-{{id}}", Enabled: true}, {ID: "h2", Key: "X-Off", Value: "no", Enabled: false}},
		Body:    store.Body{Type: store.BodyJSON, Raw: `{"name":"{{id}}"}`},
		Auth:    store.Auth{Type: store.AuthBearer, Token: "tok"},
	}
	resolved := r.ResolveRequest(req)
	resolved.Settings = &store.RequestSettings{CookieSession: true}
	c := NewClient()
	resp := c.Send(context.Background(), resolved, store.DefaultSettings())
	if resp.Error != "" {
		t.Fatalf("send error: %s", resp.Error)
	}
	got := <-seenCh
	if got.method != "POST" || got.path != "/users/42?a=1" {
		t.Fatalf("method=%s path=%s", got.method, got.path)
	}
	if got.auth != "Bearer tok" || got.ua != "VivaAPI/1.0" || got.trace != "t-42" {
		t.Fatalf("auth=%q ua=%q x=%q", got.auth, got.ua, got.trace)
	}
	if got.contentType != "application/json" || got.body != `{"name":"42"}` {
		t.Fatalf("ct=%q body=%q", got.contentType, got.body)
	}
	if resp.StatusCode != 201 || resp.Status != "201 Created" || string(resp.Body) != `{"ok":true}` {
		t.Fatalf("resp=%+v", resp)
	}
	if resp.Size != len(`{"ok":true}`) || resp.Duration <= 0 {
		t.Fatalf("size/duration wrong: %+v", resp)
	}
	if len(resp.Cookies) != 1 || resp.Cookies[0].Name != "sid" || resp.Cookies[0].Value != "abc" {
		t.Fatalf("cookies=%+v", resp.Cookies)
	}
	// Without the temporary cookie session toggle no cookie is replayed.
	resp = c.Send(context.Background(), store.Request{Method: "GET", URL: srv.URL + "/users/again"}, store.DefaultSettings())
	if resp.Error != "" {
		t.Fatalf("second send: %s", resp.Error)
	}
	got = <-seenCh
	if strings.Contains(got.cookie, "sid=abc") {
		t.Fatalf("cookie replayed without 使用临时 Cookie 会话: %q", got.cookie)
	}
	// With the toggle the jar replays the cookie on the next request.
	session := store.Request{Method: "GET", URL: srv.URL + "/users/again", Settings: &store.RequestSettings{CookieSession: true}}
	resp = c.Send(context.Background(), session, store.DefaultSettings())
	if resp.Error != "" {
		t.Fatalf("third send: %s", resp.Error)
	}
	got = <-seenCh
	if !strings.Contains(got.cookie, "sid=abc") {
		t.Fatalf("cookie jar did not replay cookie, saw %q", got.cookie)
	}
}

func TestSendFollowRedirectToggle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("arrived"))
	}))
	defer srv.Close()
	c := NewClient()
	req := store.Request{Method: "GET", URL: srv.URL + "/start"}
	s := store.DefaultSettings()
	resp := c.Send(context.Background(), req, s)
	if resp.StatusCode != 200 || string(resp.Body) != "arrived" {
		t.Fatalf("follow redirect expected 200 arrived, got %d %q %s", resp.StatusCode, resp.Body, resp.Error)
	}
	s.FollowRedirects = false
	resp = c.Send(context.Background(), req, s)
	if resp.StatusCode != 302 {
		t.Fatalf("no-follow expected 302, got %d %s", resp.StatusCode, resp.Error)
	}
}

func TestSendFormURLEncodedAndMultipart(t *testing.T) {
	type capture struct {
		contentType string
		body        string
	}
	ch := make(chan capture, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ch <- capture{r.Header.Get("Content-Type"), string(b)}
	}))
	defer srv.Close()
	c := NewClient()
	form := store.Request{Method: "POST", URL: srv.URL, Body: store.Body{Type: store.BodyForm, Form: []store.KV{
		{ID: "1", Key: "a", Value: "1", Enabled: true},
		{ID: "2", Key: "b", Value: "x y", Enabled: true},
		{ID: "3", Key: "c", Value: "off", Enabled: false},
	}}}
	resp := c.Send(context.Background(), form, store.DefaultSettings())
	if resp.Error != "" {
		t.Fatalf("form send: %s", resp.Error)
	}
	got := <-ch
	if !strings.Contains(got.contentType, "application/x-www-form-urlencoded") || got.body != "a=1&b=x+y" {
		t.Fatalf("form ct=%q body=%q", got.contentType, got.body)
	}

	file := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(file, []byte("hello file"), 0o600); err != nil {
		t.Fatal(err)
	}
	multi := store.Request{Method: "POST", URL: srv.URL, Body: store.Body{Type: store.BodyMultipart, Form: []store.KV{
		{ID: "1", Key: "field", Value: "v", Enabled: true},
		{ID: "2", Key: "upload", Value: file, Enabled: true, IsFile: true},
	}}}
	resp = c.Send(context.Background(), multi, store.DefaultSettings())
	if resp.Error != "" {
		t.Fatalf("multipart send: %s", resp.Error)
	}
	got = <-ch
	if !strings.Contains(got.contentType, "multipart/form-data") || !strings.Contains(got.body, "hello file") || !strings.Contains(got.body, `name="field"`) {
		t.Fatalf("multipart ct=%q body=%q", got.contentType, got.body)
	}
}

func TestSendAPIKeyInQueryAndHeaderAndBasic(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
	}))
	defer srv.Close()
	c := NewClient()
	req := store.Request{Method: "GET", URL: srv.URL + "/a", Auth: store.Auth{Type: store.AuthAPIKey, Key: "api_key", Value: "secret", In: "query"}}
	if resp := c.Send(context.Background(), req, store.DefaultSettings()); resp.Error != "" {
		t.Fatal(resp.Error)
	}
	if got.URL.Query().Get("api_key") != "secret" {
		t.Fatalf("query=%q", got.URL.RawQuery)
	}
	req.Auth.In = "header"
	if resp := c.Send(context.Background(), req, store.DefaultSettings()); resp.Error != "" {
		t.Fatal(resp.Error)
	}
	if got.Header.Get("api_key") != "secret" {
		t.Fatalf("header=%q", got.Header.Get("api_key"))
	}
	req.Auth = store.Auth{Type: store.AuthBasic, Username: "u", Password: "p"}
	if resp := c.Send(context.Background(), req, store.DefaultSettings()); resp.Error != "" {
		t.Fatal(resp.Error)
	}
	u, p, ok := got.BasicAuth()
	if !ok || u != "u" || p != "p" {
		t.Fatalf("basic auth=%q %q %v", u, p, ok)
	}
}

func TestSendCancelAndTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(block)
	c := NewClient()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	resp := c.Send(ctx, store.Request{Method: "GET", URL: srv.URL}, store.DefaultSettings())
	if resp.Error != "请求已取消" {
		t.Fatalf("cancel error = %q", resp.Error)
	}
	s := store.DefaultSettings()
	s.TimeoutSeconds = 1
	start := time.Now()
	resp = c.Send(context.Background(), store.Request{Method: "GET", URL: srv.URL}, s)
	if resp.Error != "请求超时" {
		t.Fatalf("timeout error = %q", resp.Error)
	}
	if time.Since(start) < 900*time.Millisecond {
		t.Fatalf("returned too early: %v", time.Since(start))
	}
}

func TestSendInvalidURL(t *testing.T) {
	c := NewClient()
	resp := c.Send(context.Background(), store.Request{Method: "GET", URL: ""}, store.DefaultSettings())
	if resp.Error == "" {
		t.Fatal("expected error for empty URL")
	}
	resp = c.Send(context.Background(), store.Request{Method: "GET", URL: "ftp://example.com"}, store.DefaultSettings())
	if resp.Error == "" {
		t.Fatal("expected error for ftp scheme")
	}
	resp = c.Send(context.Background(), store.Request{Method: "GET", URL: "http://127.0.0.1:1"}, store.DefaultSettings())
	if resp.Error == "" || resp.StatusCode != 0 {
		t.Fatalf("expected connection error, got %+v", resp)
	}
}

func TestPrettyJSON(t *testing.T) {
	out, ok := PrettyJSON([]byte(`{"a":1,"b":[1,2]}`))
	if !ok || string(out) != "{\n  \"a\": 1,\n  \"b\": [\n    1,\n    2\n  ]\n}" {
		t.Fatalf("pretty = %q ok=%v", out, ok)
	}
	if _, ok := PrettyJSON([]byte("not json")); ok {
		t.Fatal("invalid json should fail")
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
}

func TestBuildRequestValidatesTypedParamsAndHeaders(t *testing.T) {
	bad := store.Request{Method: "GET", URL: "https://example.com/x", Params: []store.KV{
		{ID: "1", Key: "age", Type: store.ParamInteger, Value: "abc", Enabled: true},
	}}
	if _, _, err := BuildRequest(context.Background(), bad, store.DefaultSettings()); err == nil || !strings.Contains(err.Error(), "参数 age") {
		t.Fatalf("expected param error, got %v", err)
	}
	good := store.Request{
		Method: "GET", URL: "https://example.com/x",
		Params:  []store.KV{{ID: "1", Key: "age", Type: store.ParamInteger, Value: " 42 ", Enabled: true}},
		Headers: []store.KV{{ID: "h", Key: "X-Bool", Type: store.ParamBoolean, Value: "TRUE", Enabled: true}},
	}
	httpReq, _, err := BuildRequest(context.Background(), good, store.DefaultSettings())
	if err != nil {
		t.Fatalf("good request: %v", err)
	}
	if httpReq.Header.Get("X-Bool") != "true" {
		t.Fatalf("header not canonicalized: %q", httpReq.Header.Get("X-Bool"))
	}
	badHeader := good
	badHeader.Headers = []store.KV{{ID: "h", Key: "X-Bool", Type: store.ParamBoolean, Value: "yes", Enabled: true}}
	if _, _, err := BuildRequest(context.Background(), badHeader, store.DefaultSettings()); err == nil || !strings.Contains(err.Error(), "请求头 X-Bool") {
		t.Fatalf("expected header error, got %v", err)
	}
}

func TestSendCapturesActualRequestAndCurl(t *testing.T) {
	var gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	settings := store.DefaultSettings()
	settings.UserAgent = "VivaAPI-Test"
	req := store.Request{
		Method: "POST",
		URL:    srv.URL + "/items?a=1",
		Headers: []store.KV{
			{ID: "h1", Key: "X-Custom", Value: "yes", Enabled: true},
		},
		Auth: store.Auth{Type: store.AuthBearer, Token: "tok-9"},
		Body: store.Body{Type: store.BodyJSON, Raw: `{"name":"x"}`},
	}
	resp := NewClient().Send(context.Background(), req, settings)
	if resp.Error != "" {
		t.Fatalf("send error: %s", resp.Error)
	}
	a := resp.Actual
	if a == nil {
		t.Fatal("actual request missing")
	}
	if a.Method != "POST" || a.URL != srv.URL+"/items?a=1" || a.Body != `{"name":"x"}` {
		t.Fatalf("actual = %+v", a)
	}
	headers := map[string]string{}
	for _, h := range a.Headers {
		headers[h[0]] = h[1]
	}
	if headers["Authorization"] != "Bearer tok-9" || headers["X-Custom"] != "yes" ||
		headers["Content-Type"] != "application/json" || headers["User-Agent"] != "VivaAPI-Test" {
		t.Fatalf("actual headers = %v", headers)
	}
	if gotAuth != "Bearer tok-9" || gotBody != `{"name":"x"}` {
		t.Fatalf("server saw auth=%q body=%q", gotAuth, gotBody)
	}
	program := "curl"
	if runtime.GOOS == "windows" {
		program = "curl.exe"
	}
	for _, want := range []string{
		program + " -X POST '" + srv.URL + "/items?a=1'",
		"-H 'Authorization: Bearer tok-9'",
		"-H 'User-Agent: VivaAPI-Test'",
		`--data-raw '{"name":"x"}'`,
	} {
		if !strings.Contains(a.Curl, want) {
			t.Fatalf("curl missing %q:\n%s", want, a.Curl)
		}
	}
}

func TestSendCapturesActualMultipartCurl(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart parse: %v", err)
		}
		if got := r.FormValue("field"); got != "hello" {
			t.Errorf("field = %q", got)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	req := store.Request{
		Method: "POST", URL: srv.URL + "/upload",
		Body: store.Body{Type: store.BodyMultipart, Form: []store.KV{
			{ID: "f1", Key: "field", Value: "hello", Enabled: true},
		}},
	}
	resp := NewClient().Send(context.Background(), req, store.DefaultSettings())
	if resp.Error != "" || resp.Actual == nil {
		t.Fatalf("send error=%q actual=%+v", resp.Error, resp.Actual)
	}
	if !strings.Contains(resp.Actual.Curl, "--form-string 'field=hello'") {
		t.Fatalf("multipart curl = %s", resp.Actual.Curl)
	}
	if strings.Contains(resp.Actual.Curl, "Content-Type") {
		t.Fatalf("multipart curl should let -F set Content-Type: %s", resp.Actual.Curl)
	}
}

func TestBuildRequestOmitsDisabledJSONFields(t *testing.T) {
	req := store.Request{
		Method: "POST",
		URL:    "https://example.com/api",
		Body: store.Body{
			Type:         store.BodyJSON,
			Raw:          `{"keep":1,"drop":{"inner":2},"list":[1,2]}`,
			DisabledJSON: []string{"/drop", "/list/1"},
		},
	}
	httpReq, _, err := BuildRequest(context.Background(), req, store.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(httpReq.Body)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if strings.Contains(got, "drop") || strings.Contains(got, "2") {
		t.Fatalf("disabled fields were sent: %s", got)
	}
	if !strings.Contains(got, `"keep": 1`) || !strings.Contains(got, "1") {
		t.Fatalf("kept fields missing: %s", got)
	}
	curl := ExportCurl(req, nil)
	if strings.Contains(curl, "drop") || !strings.Contains(curl, "keep") {
		t.Fatalf("cURL export kept the disabled field: %s", curl)
	}
}

func TestResolveRequestUsesPathParams(t *testing.T) {
	r := NewResolver(nil, nil)
	req := store.Request{
		URL: "https://api.example.test/api/supInfo/info/{{supId}}?q={{envOnly}}",
		PathParams: []store.KV{
			{ID: "p1", Key: "supId", Value: "{{tenant}}-42", Enabled: true},
		},
		Params: []store.KV{{ID: "q1", Key: "q", Value: "{{envOnly}}", Enabled: true}},
	}
	r.Env["tenant"] = "T"
	r.Env["envOnly"] = "v"
	if missing := r.MissingInRequest(req); len(missing) != 0 {
		t.Fatalf("missing = %v", missing)
	}
	got := r.ResolveRequest(req).URL
	want := "https://api.example.test/api/supInfo/info/T-42?q=v"
	if got != want {
		t.Fatalf("resolved URL = %q, want %q", got, want)
	}
	// Path parameter value wins over an environment variable of the same name.
	r.Env["supId"] = "env-id"
	if got := r.ResolveRequest(req).URL; !strings.Contains(got, "/info/T-42?") {
		t.Fatalf("path param did not win: %q", got)
	}
	// Without a path param value the environment variable is the fallback.
	req.PathParams[0].Value = ""
	if got := r.ResolveRequest(req).URL; !strings.Contains(got, "/info/env-id?") {
		t.Fatalf("env fallback failed: %q", got)
	}
	// A missing variable inside the value is still reported.
	req.PathParams[0].Value = "{{nope}}"
	if missing := r.MissingInRequest(req); len(missing) != 1 || missing[0] != "nope" {
		t.Fatalf("missing in path param value = %v", missing)
	}
}
