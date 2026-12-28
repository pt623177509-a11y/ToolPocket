package importer

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"toolpocket/internal/store"
)

const postmanV20Fixture = `{
  "info": {
    "name": "旧版接口",
    "schema": "https://schema.getpostman.com/json/collection/v2.0.0/collection.json"
  },
  "auth": {"type": "basic", "basic": {"username": "{{user}}", "password": "p:a:ss"}},
  "variable": [{"key": "baseUrl", "value": "https://legacy.test"}],
  "event": [{"listen": "test", "script": {"type": "text/javascript", "exec": ["console.log(1)"]}}],
  "item": [
    {
      "name": "字符串头",
      "request": {
        "method": "GET",
        "url": "{{baseUrl}}/headers",
        "header": "Accept: application/json\r\nX-Test: yes"
      }
    },
    {
      "name": "Bearer",
      "request": {
        "method": "GET",
        "url": {
          "protocol": "https",
          "host": ["api", "legacy", "test"],
          "path": ["v1", "token"],
          "query": [{"key": "a", "value": "1"}]
        },
        "auth": {"type": "bearer", "bearer": {"token": "{{token}}"}}
      }
    },
    {
      "name": "Key",
      "request": {
        "method": "POST",
        "url": "{{baseUrl}}/key",
        "auth": {"type": "apikey", "apikey": {"key": "X-Key", "value": "{{key}}", "in": "query"}},
        "body": {
          "mode": "raw",
          "raw": "{\"a\":1}",
          "options": {"raw": {"language": "json"}}
        }
      }
    },
    {
      "name": "Folder",
      "auth": {"type": "noauth"},
      "item": [
        {
          "name": "Child",
          "request": {"method": "DELETE", "url": "{{baseUrl}}/child", "auth": null}
        }
      ]
    }
  ]
}`

func TestPostmanV20CompatibilityImport(t *testing.T) {
	mod, err := ImportPostman([]byte(postmanV20Fixture))
	if err != nil {
		t.Fatal(err)
	}
	if mod.Name != "旧版接口" {
		t.Fatalf("name = %q", mod.Name)
	}
	if mod.Auth.Type != store.AuthBasic || mod.Auth.Username != "{{user}}" || mod.Auth.Password != "p:a:ss" {
		t.Fatalf("collection auth = %+v", mod.Auth)
	}
	top := mod.Children("")
	if len(top) != 4 {
		t.Fatalf("top items = %d: %+v", len(top), mod.Items)
	}
	headersReq := top[0].Request
	if headersReq.URL != "{{baseUrl}}/headers" || len(headersReq.Headers) != 2 ||
		headersReq.Headers[0].Key != "Accept" || headersReq.Headers[0].Value != "application/json" ||
		headersReq.Headers[1].Key != "X-Test" || headersReq.Headers[1].Value != "yes" || !headersReq.Headers[1].Enabled {
		t.Fatalf("string header request = %+v", headersReq)
	}
	if headersReq.Auth.Type != store.AuthInherit {
		t.Fatalf("absent auth should inherit: %+v", headersReq.Auth)
	}

	bearerReq := top[1].Request
	if bearerReq.URL != "https://api.legacy.test/v1/token?a=1" {
		t.Fatalf("object URL = %q", bearerReq.URL)
	}
	if len(bearerReq.Params) != 1 || bearerReq.Params[0].Key != "a" || bearerReq.Params[0].Value != "1" {
		t.Fatalf("object URL query = %+v", bearerReq.Params)
	}
	if bearerReq.Auth.Type != store.AuthBearer || bearerReq.Auth.Token != "{{token}}" {
		t.Fatalf("bearer auth = %+v", bearerReq.Auth)
	}

	keyReq := top[2].Request
	if keyReq.Auth.Type != store.AuthAPIKey || keyReq.Auth.Key != "X-Key" || keyReq.Auth.Value != "{{key}}" || keyReq.Auth.In != "query" {
		t.Fatalf("apikey auth = %+v", keyReq.Auth)
	}
	if keyReq.Body.Type != store.BodyJSON || keyReq.Body.Raw != `{"a":1}` {
		t.Fatalf("json body = %+v", keyReq.Body)
	}

	folder := top[3]
	if folder.Kind != store.KindFolder || folder.Auth == nil || folder.Auth.Type != store.AuthNone {
		t.Fatalf("folder auth = %+v", folder)
	}
	children := mod.Children(folder.ID)
	if len(children) != 1 || children[0].Request.Method != "DELETE" || children[0].Request.Auth.Type != store.AuthInherit {
		t.Fatalf("folder child = %+v", children)
	}
}

func TestPostmanV20UnifiedParseWarnings(t *testing.T) {
	r := mustParseDoc(t, postmanV20Fixture, DefaultOptions())
	if r.Format != FormatPostman || r.Version != "2.0" || len(r.Modules) != 1 {
		t.Fatalf("result = %s %s %d", r.Format, r.Version, len(r.Modules))
	}
	if !hasWarn(r, "postman_v20_compatibility", "$.info") {
		t.Fatalf("missing v2.0 warning: %+v", r.Warnings)
	}
	if !hasWarn(r, "scripts_omitted", "$.event") {
		t.Fatalf("missing script warning: %+v", r.Warnings)
	}
	if !hasWarn(r, "variables_omitted", "$.variable") {
		t.Fatalf("missing variable warning: %+v", r.Warnings)
	}
	// v2.1 stays warning free for a clean collection.
	r21 := mustParseDoc(t, samplePostman, DefaultOptions())
	if r21.Format != FormatPostman || r21.Version != "2.1" || len(r21.Warnings) != 0 {
		t.Fatalf("v2.1 result = %s %s %+v", r21.Format, r21.Version, r21.Warnings)
	}
	// Unsupported schema/version and malformed auth are explained safely.
	mustParseErrCode(t, `{"info":{"name":"X","schema":"v1"},"item":[]}`, "unsupported_version")
	mustParseErrCode(t, `{"info":{"name":"X"},"auth":{"type":"apikey","apikey":{"key":"X-Key","value":"TOPSECRET","in":"cookie"}},"item":[{"name":"R","request":"https://x.test"}]}`, "invalid_auth")
	mustParseErrCode(t, `{"info":{"name":"X"},"auth":{"type":"oauth2"},"item":[{"name":"R","request":"https://x.test"}]}`, "unsupported_auth")
	mustParseErrCode(t, `{"info":"TOPSECRET","item":[]}`, "invalid_structure")
	mustParseErrCode(t, `{"info":{"name":""},"item":[]}`, "invalid_structure")
	mustParseErrCode(t, `{"info":{"name":"X"},"item":[null]}`, "invalid_structure")
	mustParseErrCode(t, `{"info":{"name":"X"},"item":[{"name":"R","request":{"method":"GET\r\nX","url":"https://x.test"}}]}`, "invalid_structure")

	// Empty collections exported by tools are accepted when the schema and
	// name are present; the legacy format notice still applies.
	empty := `{"info":{"name":"空集合","schema":"https://schema.getpostman.com/json/collection/v2.0.0/collection.json"},"item":[],"variable":[],"event":[]}`
	emptyResult := mustParseDoc(t, empty, DefaultOptions())
	if emptyResult.Version != "2.0" || len(emptyResult.Modules) != 1 || len(emptyResult.Modules[0].Items) != 0 || !hasWarn(emptyResult, "postman_v20_compatibility", "$.info") {
		t.Fatalf("empty collection import = %+v", emptyResult)
	}
}

func testProjectExport(t *testing.T) []byte {
	t.Helper()
	proj := store.Project{
		ID: "prj_old", Name: "导出项目",
		Modules: []store.Module{{
			ID: "mod_old", Name: "模块",
			Items: []store.Item{{
				Kind: store.KindRequest, ID: "req_old", Name: "请求",
				Request: &store.Request{Method: "GET", URL: "https://example.test/x", Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthNone}},
			}},
		}},
	}
	data, err := ExportProject(proj, []store.Environment{{ID: "env_old", Name: "环境", Vars: []store.Var{{ID: "v", Key: "k", Value: "v", Enabled: true}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDetectAndUnifiedParseAllFormats(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		format Format
	}{
		{"swagger", swaggerCompatFixture, FormatSwagger},
		{"openapi", openAPIFixture, FormatOpenAPI},
		{"har", harFixture, FormatHAR},
		{"postman v2.1", samplePostman, FormatPostman},
		{"postman v2.0", postmanV20Fixture, FormatPostman},
		{"bom", "\ufeff" + samplePostman, FormatPostman},
		{"project", string(testProjectExport(t)), FormatProject},
	}
	nativeDoc, err := ExportNativeModule(store.Module{ID: "m", Name: "M", Items: []store.Item{{
		Kind: store.KindRequest, ID: "r", Name: "R",
		Request: &store.Request{Method: "GET", URL: "https://x.test", Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthNone}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name   string
		input  string
		format Format
	}{"native module", string(nativeDoc), FormatNativeModule})
	wsData, err := json.Marshal(store.New())
	if err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name   string
		input  string
		format Format
	}{"workspace", string(wsData), FormatWorkspace})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Detect([]byte(tc.input)); got != tc.format {
				t.Fatalf("Detect = %s, want %s", got, tc.format)
			}
			r, err := Parse([]byte(tc.input))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if r.Format != tc.format || len(r.Modules) == 0 {
				t.Fatalf("Parse result = %s %d", r.Format, len(r.Modules))
			}
			if tc.format == FormatProject {
				if r.Project == nil || r.Project.Name != "导出项目" || len(r.Environments) != 1 || r.Environments[0].ID == "env_old" {
					t.Fatalf("project result = %+v envs=%+v", r.Project, r.Environments)
				}
			}
			// Every import mints fresh identities.
			second, err := Parse([]byte(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			if r.Modules[0].ID == second.Modules[0].ID {
				t.Fatal("module ID reused across imports")
			}
		})
	}

	for _, unknown := range []string{"", "   ", "not json", "{}", "[]", `{"hello":"world"}`, `{"swagger":"2.0","openapi":"3.0.0"}`, `{"_postman_variable_scope":"environment","values":[],"log":null}`} {
		if got := Detect([]byte(unknown)); got != FormatUnknown {
			t.Fatalf("Detect(%q) = %s", unknown, got)
		}
	}
	mustParseErrCode(t, `{"hello":"world"}`, "unknown_format")
	mustParseErrCode(t, `{"apis":[],"project_id":"p"}`, "unsupported_format")
	mustParseErrCode(t, `{"format":"x"}`, "unsupported_format")
	mustParseErrCode(t, `{"_postman_variable_scope":"environment","values":[],"log":null}`, "ambiguous_format")
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":"T"},"paths":{},"item":[]}`, "ambiguous_format")
	mustParseErrCode(t, `{"swagger":"2.0","openapi":"3.0.0"}`, "ambiguous_format")
}

func TestImportOpenAPIAndHARFailuresReturnZero(t *testing.T) {
	// Direct entry points also enforce format selection and bounds.
	if _, _, err := ImportOpenAPI([]byte(samplePostman), DefaultOptions()); err == nil {
		t.Fatal("Postman accepted as OpenAPI")
	}
	if _, _, err := ImportHAR([]byte(samplePostman)); err == nil {
		t.Fatal("Postman accepted as HAR")
	}
	if _, _, err := ImportPostmanWithWarnings([]byte(swaggerCompatFixture)); err == nil {
		t.Fatal("Swagger accepted as Postman")
	}
	r, err := Parse([]byte(`{"openapi":"3.0.3","info":{"title":"T"},"paths":{"/x":{"get":{"parameters":[{"$ref":"#/missing/TOPSECRET"}]}}}}`))
	if err == nil {
		t.Fatal("missing reference parsed")
	}
	if r.Format != "" || len(r.Modules) != 0 || r.Project != nil || len(r.Warnings) != 0 {
		t.Fatalf("error returned partial result: %+v", r)
	}
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Code != "unsupported_reference" {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "TOPSECRET") || !strings.HasPrefix(pe.Path, "$") || pe.Message == "" {
		t.Fatalf("unsafe parse error: %+v", pe)
	}
}

func TestWarningsAreStableAndDeduplicated(t *testing.T) {
	first := mustParseDoc(t, openAPIFixture, Options{AddHost: true, AddBasePath: true, DocumentURL: "https://docs.orders.test/spec/openapi.json"})
	for i := 0; i < 5; i++ {
		again := mustParseDoc(t, openAPIFixture, Options{AddHost: true, AddBasePath: true, DocumentURL: "https://docs.orders.test/spec/openapi.json"})
		if !reflect.DeepEqual(first.Warnings, again.Warnings) {
			t.Fatalf("warnings changed:\n%+v\n%+v", first.Warnings, again.Warnings)
		}
	}
	seen := map[Warning]bool{}
	for _, w := range first.Warnings {
		if seen[w] {
			t.Fatalf("duplicate warning: %+v", w)
		}
		seen[w] = true
	}
}
