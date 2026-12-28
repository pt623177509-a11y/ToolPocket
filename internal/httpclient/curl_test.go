package httpclient

import (
	"runtime"
	"strings"
	"testing"

	"toolpocket/internal/store"
)

func TestParseCurlJSONPost(t *testing.T) {
	cmd := `curl -X POST 'https://api.example.com/v1/items?page=2' \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer abc" \
  -H 'X-Empty;' \
  -d '{"name":"测试","lines":"a\nb"}'`
	req, err := ParseCurl(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "POST" {
		t.Fatalf("method=%q", req.Method)
	}
	if req.URL != "https://api.example.com/v1/items?page=2" {
		t.Fatalf("url=%q", req.URL)
	}
	if len(req.Params) != 1 || req.Params[0].Key != "page" || req.Params[0].Value != "2" {
		t.Fatalf("params=%+v", req.Params)
	}
	if len(req.Headers) != 3 {
		t.Fatalf("headers=%+v", req.Headers)
	}
	if req.Headers[0].Value != "application/json" || req.Headers[1].Key != "Authorization" || req.Headers[2].Key != "X-Empty" || req.Headers[2].Value != "" {
		t.Fatalf("headers=%+v", req.Headers)
	}
	if req.Body.Type != store.BodyJSON || req.Body.Raw != `{"name":"测试","lines":"a\nb"}` {
		t.Fatalf("body=%+v", req.Body)
	}
}

func TestParseCurlFormAndBasicAndGet(t *testing.T) {
	req, err := ParseCurl(`curl https://x.test/upload -u user:pass -F 'file=@/tmp/a.png' -F 'title=hello'`)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "POST" {
		t.Fatalf("method=%q", req.Method)
	}
	if req.Auth.Type != store.AuthBasic || req.Auth.Username != "user" || req.Auth.Password != "pass" {
		t.Fatalf("auth=%+v", req.Auth)
	}
	if req.Body.Type != store.BodyMultipart || len(req.Body.Form) != 2 {
		t.Fatalf("body=%+v", req.Body)
	}
	if !req.Body.Form[0].IsFile || req.Body.Form[0].Value != "/tmp/a.png" || req.Body.Form[1].Value != "hello" {
		t.Fatalf("form=%+v", req.Body.Form)
	}

	req, err = ParseCurl(`curl -sSL -G 'https://x.test/search' --data-urlencode 'q=a b' -d 'lang=zh'`)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "GET" {
		t.Fatalf("method=%q", req.Method)
	}
	if !strings.Contains(req.URL, "q=a+b") || !strings.Contains(req.URL, "lang=zh") {
		t.Fatalf("url=%q", req.URL)
	}
	if len(req.Params) != 2 {
		t.Fatalf("params=%+v", req.Params)
	}

	req, err = ParseCurl(`curl --json '{"a":1}' https://x.test/j`)
	if err != nil {
		t.Fatal(err)
	}
	if req.Body.Type != store.BodyJSON || req.Method != "POST" {
		t.Fatalf("json flag: %+v", req)
	}
	hasCT := false
	for _, h := range req.Headers {
		if h.Key == "Content-Type" && h.Value == "application/json" {
			hasCT = true
		}
	}
	if !hasCT {
		t.Fatalf("--json should add Content-Type: %+v", req.Headers)
	}
}

func TestParseCurlErrors(t *testing.T) {
	if _, err := ParseCurl("wget https://x"); err == nil {
		t.Fatal("non-curl should fail")
	}
	if _, err := ParseCurl("curl -X GET"); err == nil {
		t.Fatal("missing URL should fail")
	}
	if _, err := ParseCurl(`curl 'https://x'` + ` "`); err == nil {
		t.Fatal("unclosed quote should fail")
	}
}

func TestExportCurl(t *testing.T) {
	r := NewResolver([]store.Var{{ID: "1", Key: "host", Value: "https://api.test", Enabled: true}}, nil)
	req := store.Request{
		Method:  "POST",
		URL:     "{{host}}/v1/x?a=1",
		Headers: []store.KV{{ID: "1", Key: "X-Test", Value: "it's", Enabled: true}},
		Body:    store.Body{Type: store.BodyJSON, Raw: `{"a":1}`},
		Auth:    store.Auth{Type: store.AuthBearer, Token: "t0k"},
	}
	cmd := ExportCurl(req, r)
	wants := []string{
		"curl -X POST", "'https://api.test/v1/x?a=1'",
		`-H 'X-Test: it'"'"'s'`, `-H 'Authorization: Bearer t0k'`,
		`-H 'Content-Type: application/json'`, `--data-raw '{"a":1}'`,
	}
	if runtime.GOOS == "windows" {
		wants[0], wants[2] = "curl.exe -X POST", "-H 'X-Test: it''s'"
	}
	for _, want := range wants {
		if !strings.Contains(cmd, want) {
			t.Fatalf("export missing %q:\n%s", want, cmd)
		}
	}
	parsed, err := ParseCurl(cmd)
	if err != nil {
		t.Fatalf("reparse exported curl: %v\n%s", err, cmd)
	}
	if parsed.URL != "https://api.test/v1/x?a=1" || parsed.Body.Type != store.BodyJSON || parsed.Body.Raw != `{"a":1}` {
		t.Fatalf("round trip mismatch: %+v", parsed)
	}
	if !strings.Contains(strings.Join(headerValues(parsed.Headers), "|"), "Bearer t0k") {
		t.Fatalf("auth lost: %+v", parsed.Headers)
	}
}

func headerValues(hs []store.KV) []string {
	out := make([]string, 0, len(hs))
	for _, h := range hs {
		out = append(out, h.Key+": "+h.Value)
	}
	return out
}

func TestPowerShellCurlRoundTrip(t *testing.T) {
	body := `{"name":"O'Reilly"}`
	cmd := formatCurl("windows", "POST", "https://api.test/items", [][2]string{{"Content-Type", "application/json"}}, [][2]string{{"-d", body}})
	if !strings.HasPrefix(cmd, "curl.exe -X POST") || !strings.Contains(cmd, " `\n  -H ") || !strings.Contains(cmd, "O''Reilly") {
		t.Fatalf("PowerShell 格式不正确: %q", cmd)
	}
	parsed, err := ParseCurl(strings.ReplaceAll(cmd, "\n", "\r\n"))
	if err != nil || parsed.Method != "POST" || parsed.Body.Raw != body {
		t.Fatalf("PowerShell 命令导入失败: %v, 请求体 %q", err, parsed.Body.Raw)
	}
}
