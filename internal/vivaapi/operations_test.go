package vivaapi

import (
	"path/filepath"
	"testing"
	"time"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/store"
)

func newTestModel(t *testing.T) *model {
	t.Helper()
	return newModel(filepath.Join(t.TempDir(), "workspace.json"), store.NewMemorySecrets())
}

func TestJSONPathGet(t *testing.T) {
	body := []byte(`{"data":{"token":"abc","items":[{"id":1},{"id":2}],"n":3,"ok":true,"nil":null}}`)
	cases := []struct {
		path string
		want string
		ok   bool
	}{
		{"data.token", "abc", true},
		{"$.data.token", "abc", true},
		{"data.items[1].id", "2", true},
		{"data.items.0.id", "1", true},
		{`data["token"]`, "abc", true},
		{"data.n", "3", true},
		{"data.ok", "true", true},
		{"data.nil", "null", true},
		{"data.missing", "", false},
		{"data.items[9]", "", false},
		{"data.token.deeper", "", false},
	}
	for _, c := range cases {
		v, ok := jsonPathGet(body, c.path)
		if ok != c.ok {
			t.Errorf("%q ok=%v want %v", c.path, ok, c.ok)
			continue
		}
		if ok && stringifyJSONValue(v) != c.want {
			t.Errorf("%q = %q want %q", c.path, stringifyJSONValue(v), c.want)
		}
	}
	if _, ok := jsonPathGet([]byte("not json"), "a"); ok {
		t.Error("invalid JSON should not resolve")
	}
}

func TestRunPreOpsSetVarAndScript(t *testing.T) {
	m := newTestModel(t)
	env := m.ws.ActiveEnvironment()
	env.Vars = append(env.Vars, store.Var{ID: "v1", Key: "hover", Value: "ok", Enabled: true})
	req := store.Request{
		Method: "GET",
		URL:    "{{baseUrl}}/{{who}}",
		PreOps: []store.PreOperation{
			{ID: "p1", Kind: store.PreOpSetVar, Enabled: true, Vars: []store.KV{
				{ID: "k1", Key: "who", Value: "{{hover}}-alice", Enabled: true},
			}},
			{ID: "p2", Kind: store.PreOpScript, Enabled: true, Script: `
pm.request.headers.upsert("X-Token", pm.variables.get("who"));
pm.request.url = pm.request.url + "?q=1";
console.log("pre", pm.variables.get("who"));
`},
			{ID: "p3", Kind: store.PreOpSetVar, Enabled: false, Vars: []store.KV{{ID: "k2", Key: "off", Value: "x", Enabled: true}}},
		},
	}
	vars := newExecVars(m)
	out, logs, err := m.runPreOps(req, vars)
	if err != nil {
		t.Fatal(err)
	}
	if out.URL != "{{baseUrl}}/{{who}}?q=1" || out.Method != "GET" {
		t.Fatalf("url/method = %q %q", out.URL, out.Method)
	}
	foundHeader := false
	for _, h := range out.Headers {
		if h.Key == "X-Token" && h.Value == "ok-alice" {
			foundHeader = true
		}
	}
	if !foundHeader {
		t.Fatalf("headers = %+v", out.Headers)
	}
	if _, ok := vars.temp["off"]; ok {
		t.Fatal("disabled setVar ran")
	}
	resolved := m.resolverWithVars(vars).ResolveRequest(out)
	if resolved.URL != "https://httpbin.org/ok-alice?q=1" {
		t.Fatalf("resolved URL = %q", resolved.URL)
	}
	if len(logs) != 1 || logs[0] != "pre ok-alice" {
		t.Fatalf("logs = %v", logs)
	}
}

func TestEvaluateAssertionOperators(t *testing.T) {
	resp := &httpclient.Response{
		StatusCode: 200,
		Duration:   120 * time.Millisecond,
		Headers:    [][2]string{{"Content-Type", "application/json"}, {"X-Test", "yes"}},
		Body:       []byte(`{"data":{"token":"abc","count":3,"ok":true,"list":[1,2]}}`),
	}
	cases := []struct {
		op   store.PostOperation
		pass bool
	}{
		{store.PostOperation{Subject: "status", Operator: "equals", Expected: "200"}, true},
		{store.PostOperation{Subject: "status", Operator: "notEquals", Expected: "500"}, true},
		{store.PostOperation{Subject: "status", Operator: "lessThan", Expected: "201"}, true},
		{store.PostOperation{Subject: "status", Operator: "greaterThan", Expected: "200"}, false},
		{store.PostOperation{Subject: "json", Expression: "data.token", Operator: "equals", Expected: "abc"}, true},
		{store.PostOperation{Subject: "json", Expression: "data.count", Operator: "greaterThan", Expected: "2"}, true},
		{store.PostOperation{Subject: "json", Expression: "data.list", Operator: "contains", Expected: "2"}, true},
		{store.PostOperation{Subject: "json", Expression: "data.ok", Operator: "notExists"}, false},
		{store.PostOperation{Subject: "json", Expression: "data.missing", Operator: "notExists"}, true},
		{store.PostOperation{Subject: "json", Expression: "data.missing", Operator: "exists"}, false},
		{store.PostOperation{Subject: "header", Expression: "content-type", Operator: "equals", Expected: "application/json"}, true},
		{store.PostOperation{Subject: "header", Expression: "X-Missing", Operator: "exists"}, false},
		{store.PostOperation{Subject: "body", Operator: "contains", Expected: "token"}, true},
		{store.PostOperation{Subject: "body", Operator: "notContains", Expected: "forbidden"}, true},
		{store.PostOperation{Subject: "responseTime", Operator: "lessThan", Expected: "200"}, true},
		{store.PostOperation{Subject: "status", Operator: "lessThan", Expected: "abc"}, false},
	}
	for i, c := range cases {
		got := evaluateAssertion(c.op, resp)
		if got.Passed != c.pass {
			t.Errorf("case %d %+v: passed=%v want %v (message=%q)", i, c.op, got.Passed, c.pass, got.Message)
		}
		if !got.Passed && got.Message == "" {
			t.Errorf("case %d: failure has no message", i)
		}
		if got.Name == "" {
			t.Errorf("case %d: empty assertion name", i)
		}
	}
}

func TestEvaluateExtractScopes(t *testing.T) {
	m := newTestModel(t)
	resp := &httpclient.Response{
		StatusCode: 201,
		Headers:    [][2]string{{"X-Request-Id", "req-9"}},
		Body:       []byte(`{"data":{"token":"abc123"},"raw":"id=77"}`),
	}
	vars := newExecVars(m)
	steps := []store.PostOperation{
		{Kind: store.PostOpExtract, Enabled: true, Source: "json", Expression: "data.token", VarName: "token", Scope: "environment"},
		{Kind: store.PostOpExtract, Enabled: true, Source: "header", Expression: "x-request-id", VarName: "rid", Scope: "globals"},
		{Kind: store.PostOpExtract, Enabled: true, Source: "regex", Expression: `id=(\d+)`, VarName: "id", Scope: "temporary"},
		{Kind: store.PostOpExtract, Enabled: true, Source: "status", VarName: "code", Scope: "environment"},
		{Kind: store.PostOpExtract, Enabled: true, Source: "json", Expression: "data.missing", VarName: "nope", Scope: "environment"},
	}
	_, extracts, _, _ := m.runPostOps(steps, resp, vars)
	if len(extracts) != 5 {
		t.Fatalf("extracts = %d", len(extracts))
	}
	if !extracts[0].OK || extracts[0].Value != "abc123" || !extracts[1].OK || extracts[1].Value != "req-9" || !extracts[2].OK || extracts[2].Value != "77" || !extracts[3].OK || extracts[3].Value != "201" {
		t.Fatalf("extracts = %+v", extracts)
	}
	if extracts[4].OK || extracts[4].Message == "" {
		t.Fatalf("missing path should fail: %+v", extracts[4])
	}
	if vars.temp["id"] != "77" {
		t.Fatalf("temporary var = %v", vars.temp)
	}
	if got := envVarValue(m, "token"); got != "abc123" {
		t.Fatalf("env token = %q", got)
	}
	if got := envVarValue(m, "code"); got != "201" {
		t.Fatalf("env code = %q", got)
	}
	globalFound := false
	for _, v := range m.ws.Globals {
		if v.Key == "rid" && v.Value == "req-9" {
			globalFound = true
		}
	}
	if !globalFound {
		t.Fatalf("globals = %+v", m.ws.Globals)
	}
}

func envVarValue(m *model, key string) string {
	env := m.ws.ActiveEnvironment()
	if env == nil {
		return ""
	}
	for _, v := range env.Vars {
		if v.Key == key {
			return v.Value
		}
	}
	return ""
}

func TestResolverTempPriority(t *testing.T) {
	m := newTestModel(t)
	vars := newExecVars(m)
	vars.Set("variables", "baseUrl", "https://temp")
	vars.Set("environment", "x", "env")
	r := m.resolverWithVars(vars)
	if got := r.Resolve("{{baseUrl}}/{{x}}"); got != "https://temp/env" {
		t.Fatalf("resolved = %q", got)
	}
}
