package importer

import (
	"errors"
	"strings"
	"testing"

	"toolpocket/internal/store"
)

const harFixture = `{
  "log": {
    "version": "1.2",
    "creator": {"name": "unit-test"},
    "entries": [
      {
        "startedDateTime": "2026-01-01T00:00:00Z",
        "request": {
          "method": "POST",
          "url": "https://api.har.test/text?q=a&q=b%20c#frag",
          "headers": [
            {"name": "Cookie", "value": "sid=abc"},
            {"name": "Authorization", "value": "Bearer raw"},
            {"name": "X-Note", "value": "1"}
          ],
          "cookies": [{"name": "sid", "value": "abc"}],
          "queryString": [{"name": "q", "value": "a"}, {"name": "q", "value": "b c"}],
          "postData": {
            "mimeType": "application/problem+json; charset=utf-8",
            "text": "{\"值\":1}"
          },
          "httpVersion": "HTTP/1.1",
          "headersSize": -1,
          "bodySize": 10
        },
        "response": {"status": 500, "content": {"text": "not imported"}},
        "timings": {"send": 1}
      },
      {
        "request": {
          "method": "post",
          "url": "https://api.har.test/form",
          "headers": [],
          "cookies": [{"name": "sid", "value": "xyz"}],
          "postData": {
            "mimeType": "application/x-www-form-urlencoded",
            "params": [
              {"name": "q", "value": "a b"},
              {"name": "q", "value": "+"}
            ],
            "text": "q=a+b&q=%2B"
          }
        }
      },
      {
        "request": {
          "method": "PUT",
          "url": "https://api.har.test/upload",
          "headers": [],
          "postData": {
            "mimeType": "multipart/form-data",
            "params": [
              {"name": "tag", "value": "one"},
              {"name": "tag", "value": "two"},
              {"name": "名字", "value": "中文", "comment": "ignored", "contentType": "text/plain"}
            ]
          }
        }
      },
      {
        "request": {
          "method": "GET",
          "url": "https://api.har.test/query?x=1&x=2&y=hello%20world",
          "headers": [{"name": "Accept", "value": "application/json"}]
        }
      }
    ]
  }
}`

func TestHAR12Import(t *testing.T) {
	mod, warnings, err := ImportHAR([]byte(harFixture))
	if err != nil {
		t.Fatal(err)
	}
	if mod.Name != "HAR" || mod.Auth.Type != store.AuthNone || len(mod.Items) != 4 {
		t.Fatalf("module = %+v", mod)
	}
	if len(warnings) == 0 {
		t.Fatal("expected compatibility warnings")
	}
	warns := Result{Warnings: warnings}
	if !hasWarn(warns, "har_response_omitted", "$.log") {
		t.Fatalf("missing HAR response warning: %+v", warnings)
	}
	if !hasWarn(warns, "har_cookies_omitted", "$.log.entries[1].request.cookies") {
		t.Fatalf("missing cookies warning: %+v", warnings)
	}
	if hasWarn(warns, "har_cookies_omitted", "$.log.entries[0].request.cookies") {
		t.Fatal("Cookie header should make cookies list unnecessary")
	}
	if !hasWarn(warns, "form_metadata_omitted", "$.log.entries[2].request.postData.params[2]") {
		t.Fatalf("missing multipart metadata warning: %+v", warnings)
	}

	first := mod.Items[0]
	if first.Name != "POST https://api.har.test/text?q=a&q=b%20c#frag" || first.Request.Method != "POST" {
		t.Fatalf("first = %+v", first)
	}
	if first.Request.URL != "https://api.har.test/text?q=a&q=b%20c#frag" {
		t.Fatalf("URL changed: %q", first.Request.URL)
	}
	if len(first.Request.Params) != 2 || first.Request.Params[0].Value != "a" || first.Request.Params[1].Key != "q" || first.Request.Params[1].Value != "b c" {
		t.Fatalf("params = %+v", first.Request.Params)
	}
	if len(first.Request.Headers) != 4 {
		t.Fatalf("headers = %+v", first.Request.Headers)
	}
	if first.Request.Headers[0].Key != "Cookie" || first.Request.Headers[1].Key != "Authorization" {
		t.Fatalf("captured headers order changed: %+v", first.Request.Headers)
	}
	if ct := first.Request.Headers[3]; !strings.EqualFold(ct.Key, "Content-Type") || ct.Value != "application/problem+json; charset=utf-8" || !ct.Enabled {
		t.Fatalf("content type header = %+v", ct)
	}
	if first.Request.Body.Type != store.BodyJSON || first.Request.Body.Raw != `{"值":1}` {
		t.Fatalf("body = %+v", first.Request.Body)
	}
	if first.Request.Auth.Type != store.AuthNone {
		t.Fatalf("captured auth should stay a plain header: %+v", first.Request.Auth)
	}

	second := mod.Items[1]
	if second.Request.Method != "POST" || second.Name != "POST https://api.har.test/form" {
		t.Fatalf("second = %+v", second)
	}
	if second.Request.Body.Type != store.BodyForm || len(second.Request.Body.Form) != 2 ||
		second.Request.Body.Form[0].Value != "a b" || second.Request.Body.Form[1].Value != "+" {
		t.Fatalf("form body = %+v", second.Request.Body)
	}
	if second.Request.Auth.Type != store.AuthNone {
		t.Fatalf("cookies must not become auth: %+v", second.Request.Auth)
	}

	third := mod.Items[2]
	if third.Request.Body.Type != store.BodyMultipart || len(third.Request.Body.Form) != 3 {
		t.Fatalf("multipart body = %+v", third.Request.Body)
	}
	if third.Request.Body.Form[2].Key != "名字" || third.Request.Body.Form[2].Value != "中文" {
		t.Fatalf("multipart unicode row = %+v", third.Request.Body.Form[2])
	}

	fourth := mod.Items[3]
	if fourth.Request.URL != "https://api.har.test/query?x=1&x=2&y=hello%20world" {
		t.Fatalf("query URL changed: %q", fourth.Request.URL)
	}
	if len(fourth.Request.Params) != 3 || fourth.Request.Params[0].Key != "x" || fourth.Request.Params[1].Value != "2" || fourth.Request.Params[2].Value != "hello world" {
		t.Fatalf("URL query params = %+v", fourth.Request.Params)
	}
	if fourth.Request.Body.Type != store.BodyNone {
		t.Fatalf("GET body = %+v", fourth.Request.Body)
	}
}

func TestHARQueryStringRebuildsURLForSending(t *testing.T) {
	input := `{"log":{"version":"1.2","entries":[{"request":{
		"method":"GET",
		"url":"https://api.har.test/path?old=1",
		"headers":[],
		"queryString":[{"name":"q","value":"中文"},{"name":"q","value":"{{token}}"}]
	}}]}}`
	mod, _, err := ImportHAR([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	req := mod.Items[0].Request
	if req.Params[0].Value != "中文" || req.Params[1].Value != "{{token}}" {
		t.Fatalf("params = %+v", req.Params)
	}
	if !strings.Contains(req.URL, "q=%E4%B8%AD%E6%96%87") || !strings.Contains(req.URL, "q={{token}}") {
		t.Fatalf("URL not rebuilt from queryString: %q", req.URL)
	}
	if strings.Contains(req.URL, "old=1") {
		t.Fatalf("stale query kept: %q", req.URL)
	}
}

func TestHARRejectsInvalidAndUnsupported(t *testing.T) {
	entry := func(fragment string) string {
		return `{"log":{"version":"1.2","entries":[` + fragment + `]}}`
	}
	cases := []struct{ name, input, code string }{
		{"version", `{"log":{"version":"1.1","entries":[]}}`, "unsupported_version"},
		{"missing log", `{"log":null}`, "invalid_structure"},
		{"entries null", `{"log":{"version":"1.2","entries":null}}`, "invalid_structure"},
		{"null entry", entry(`null`), "invalid_structure"},
		{"missing headers", entry(`{"request":{"method":"GET","url":"https://x.test"}}`), "invalid_structure"},
		{"missing url", entry(`{"request":{"method":"GET","url":"  ","headers":[]}}`), "invalid_structure"},
		{"bad method", entry(`{"request":{"method":"GET\r\nX","url":"https://x.test","headers":[]}}`), "invalid_structure"},
		{"bad mime", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"mimeType":"bad type","text":"a"}}}`), "unsupported_body"},
		{"no mime", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"text":"a"}}}`), "invalid_structure"},
		{"nul body", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"mimeType":"text/plain","text":"a\u0000b"}}}`), "unsupported_body"},
		{"unknown post field", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"mimeType":"text/plain","text":"a","encoding":"gzip"}}}`), "unsupported_body"},
		{"params mismatch", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"mimeType":"application/x-www-form-urlencoded","text":"a=1","params":[{"name":"a","value":"2"}]}}}`), "unsupported_body"},
		{"fileName", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"mimeType":"multipart/form-data","params":[{"name":"f","value":"x","fileName":"a.txt"}]}}}`), "unsupported_body"},
		{"urlencoded contentType", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"mimeType":"application/x-www-form-urlencoded","params":[{"name":"f","value":"x","contentType":"text/plain"}]}}}`), "unsupported_body"},
		{"binary text", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"mimeType":"application/octet-stream","text":"abcd"}}}`), "unsupported_body"},
		{"non form params", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"postData":{"mimeType":"application/json","params":[{"name":"a","value":"1"}]}}}`), "unsupported_body"},
		{"request encoding", entry(`{"request":{"method":"POST","url":"https://x.test","headers":[],"encoding":"gzip"}}`), "unsupported_body"},
		{"bad cookie", entry(`{"request":{"method":"GET","url":"https://x.test","headers":[],"cookies":[null]}}`), "invalid_structure"},
		{"bad header", entry(`{"request":{"method":"GET","url":"https://x.test","headers":[{"name":"A"}]}}`), "invalid_structure"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mustParseErrCode(t, tc.input, tc.code)
		})
	}
}

func TestHARRowBudget(t *testing.T) {
	cookies := strings.Repeat(`{"name":"c","value":"v"},`, maxRows-1) + `{"name":"c","value":"v"}`
	okInput := `{"log":{"version":"1.2","entries":[{"request":{"method":"GET","url":"https://example.test","headers":[],"cookies":[` + cookies + `]}}]}}`
	if _, _, err := ImportHAR([]byte(okInput)); err != nil {
		t.Fatalf("exact row budget rejected: %v", err)
	}
	overInput := strings.Replace(okInput, `"headers":[]`, `"headers":[{"name":"extra","value":"row"}]`, 1)
	_, _, err := ImportHAR([]byte(overInput))
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Code != "limit_exceeded" {
		t.Fatalf("over row budget error = %v", err)
	}
}
