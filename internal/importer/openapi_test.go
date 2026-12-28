package importer

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"toolpocket/internal/store"
)

func mustParseDoc(t *testing.T, input string, opts Options) Result {
	t.Helper()
	r, err := ParseWithOptions([]byte(input), opts)
	if err != nil {
		t.Fatalf("ParseWithOptions: %v", err)
	}
	return r
}

func mustParseErrCode(t *testing.T, input, code string) *ParseError {
	t.Helper()
	r, err := Parse([]byte(input))
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	if len(r.Modules) != 0 || r.Project != nil || len(r.Warnings) != 0 {
		t.Fatalf("failure returned data: %#v", r)
	}
	if !strings.HasPrefix(pe.Path, "$") {
		t.Fatalf("unsafe path: %q", pe.Path)
	}
	return pe
}

func hasWarn(r Result, code, path string) bool {
	for _, w := range r.Warnings {
		if w.Code == code && (path == "" || w.Path == path) {
			return true
		}
	}
	return false
}

func findItemByURL(r Result, contains string) *store.Item {
	for mi := range r.Modules {
		for i := range r.Modules[mi].Items {
			it := &r.Modules[mi].Items[i]
			if it.Kind == store.KindRequest && it.Request != nil && strings.Contains(it.Request.URL, contains) {
				return it
			}
		}
	}
	return nil
}

func findItemByMethodURL(r Result, method, url string) *store.Item {
	for mi := range r.Modules {
		for i := range r.Modules[mi].Items {
			it := &r.Modules[mi].Items[i]
			if it.Kind == store.KindRequest && it.Request != nil && it.Request.Method == method && it.Request.URL == url {
				return it
			}
		}
	}
	return nil
}

func findTagFolder(r Result, name string) *store.Item {
	for mi := range r.Modules {
		for i := range r.Modules[mi].Items {
			it := &r.Modules[mi].Items[i]
			if it.Kind == store.KindFolder && it.Name == name {
				return it
			}
		}
	}
	return nil
}

const swaggerCompatFixture = `{
  "swagger": "2.0",
  "info": {"title": "图书服务", "version": "1.0"},
  "host": "books.local.test:9443",
  "basePath": "/api/",
  "schemes": ["https"],
  "securityDefinitions": {
    "keyAuth": {"type": "apiKey", "name": "X-Book-Key", "in": "header"},
    "basicAuth": {"type": "basic"}
  },
  "security": [{"keyAuth": []}],
  "parameters": {
    "bookId": {"name": "id", "in": "path", "required": true, "type": "integer", "default": 7}
  },
  "definitions": {
    "Book": {"type": "object", "properties": {
      "id": {"type": "integer", "readOnly": true},
      "title": {"type": "string", "example": "三体"},
      "tags": {"type": "array", "items": {"type": "string"}}
    }}
  },
  "paths": {
    "/books/{id}": {
      "parameters": [
        {"$ref": "#/parameters/bookId"},
        {"name": "verbose", "in": "query", "type": "boolean", "default": false}
      ],
      "get": {
        "summary": "读取图书",
        "operationId": "getBook",
        "tags": ["图书", "忽略的第二标签"],
        "parameters": [
          {"name": "verbose", "in": "query", "type": "boolean", "default": true},
          {"name": "X-Trace", "in": "header", "type": "string", "example": "t-1"}
        ],
        "security": [{"basicAuth": []}]
      },
      "put": {
        "tags": ["图书", "写入"],
        "parameters": [{"name": "payload", "in": "body", "schema": {"$ref": "#/definitions/Book"}}]
      }
    },
    "/books/search": {
      "post": {
        "operationId": "searchBooks",
        "consumes": ["application/x-www-form-urlencoded"],
        "parameters": [
          {"name": "q", "in": "formData", "type": "string", "required": true, "default": "科幻"}
        ]
      }
    },
    "https://fixed.local.test/health": {"get": {"tags": ["系统"]}}
  }
}`

func TestSwaggerTemplatesGroupingAndURLOptions(t *testing.T) {
	wantSuffix := "/books/{{id}}"
	for _, host := range []bool{false, true} {
		for _, base := range []bool{false, true} {
			opts := Options{AddHost: host, AddBasePath: base}
			r := mustParseDoc(t, swaggerCompatFixture, opts)
			if r.Format != FormatSwagger || r.Version != "2.0" || len(r.Modules) != 1 {
				t.Fatalf("format/version/modules = %s %s %d", r.Format, r.Version, len(r.Modules))
			}
			mod := r.Modules[0]
			if mod.Name != "图书服务" || mod.Auth.Type != store.AuthAPIKey || mod.Auth.Key != "X-Book-Key" || mod.Auth.In != "header" {
				t.Fatalf("module = %+v", mod)
			}
			prefix := ""
			if host {
				prefix = "https://books.local.test:9443"
			}
			if base {
				prefix += "/api"
			}
			get := findItemByURL(r, prefix+wantSuffix)
			if get == nil {
				t.Fatalf("GET URL not found for host=%v base=%v in %+v", host, base, mod.Items)
			}
			if get.Name != "读取图书" || get.Request.Method != "GET" {
				t.Fatalf("get = %+v", get)
			}
			if get.Request.Auth.Type != store.AuthBasic || get.Request.Auth.Username != "{{username}}" || get.Request.Auth.Password != "{{password}}" {
				t.Fatalf("auth = %+v", get.Request.Auth)
			}
			if len(get.Request.Params) != 1 || get.Request.Params[0].Key != "verbose" || get.Request.Params[0].Value != "true" || !get.Request.Params[0].Enabled {
				t.Fatalf("params = %+v", get.Request.Params)
			}
			if len(get.Request.Headers) != 1 || get.Request.Headers[0].Key != "X-Trace" || get.Request.Headers[0].Value != "t-1" {
				t.Fatalf("headers = %+v", get.Request.Headers)
			}
			if !hasWarn(r, "openapi_review", "$") || !hasWarn(r, "openapi_path_variable_requires_value", "") {
				t.Fatalf("warnings = %+v", r.Warnings)
			}

			put := findItemByMethodURL(r, "PUT", prefix+wantSuffix)
			if put == nil || put.Request.Body.Type != store.BodyJSON {
				t.Fatalf("put request = %+v", put)
			}
			var body map[string]any
			if err := json.Unmarshal([]byte(put.Request.Body.Raw), &body); err != nil {
				t.Fatalf("put body: %v %s", err, put.Request.Body.Raw)
			}
			if _, hasID := body["id"]; hasID {
				t.Fatalf("readOnly field was sampled: %s", put.Request.Body.Raw)
			}
			if body["title"] != "三体" {
				t.Fatalf("title example lost: %v", body["title"])
			}
			if put.Request.Auth.Type != store.AuthAPIKey || put.Request.Auth.Key != "X-Book-Key" || put.Request.Auth.Value != "{{apiKey}}" {
				t.Fatalf("inherited auth = %+v", put.Request.Auth)
			}
			search := findItemByURL(r, prefix+"/books/search")
			if search == nil || search.Request.Body.Type != store.BodyForm || len(search.Request.Body.Form) != 1 || search.Request.Body.Form[0].Value != "科幻" {
				t.Fatalf("search = %+v", search)
			}
			if search.Request.Auth.Type != store.AuthAPIKey {
				t.Fatalf("search auth = %+v", search.Request.Auth)
			}
			health := findItemByURL(r, "https://fixed.local.test/health")
			if health == nil || health.Request.Auth.Type != store.AuthAPIKey {
				t.Fatalf("health = %+v", health)
			}
			if !hasWarn(r, "openapi_nonstandard_path", "") {
				t.Fatalf("missing nonstandard path warning: %+v", r.Warnings)
			}
			// Grouping uses the first tag only.
			if findTagFolder(r, "图书") == nil || findTagFolder(r, "写入") != nil || findTagFolder(r, "忽略的第二标签") != nil {
				t.Fatalf("tag folders = %+v", mod.Items)
			}
			if findTagFolder(r, "系统") == nil {
				t.Fatalf("system tag folder missing")
			}
		}
	}
}

const openAPIFixture = `{
  "openapi": "3.1.0",
  "info": {"title": "订单 API", "version": "1.0"},
  "servers": [
    {"url": "https://{region}.orders.test/{stage}", "variables": {
      "region": {"default": "cn"},
      "stage": {"default": "v2"}
    }},
    {"url": "https://other.orders.test"}
  ],
  "components": {
    "securitySchemes": {
      "bearerAuth": {"type": "http", "scheme": "bearer"},
      "queryKey": {"type": "apiKey", "name": "api_key", "in": "query"}
    },
    "parameters": {
      "TagFilter": {
        "name": "tag", "in": "query",
        "schema": {"type": ["array", "null"], "items": {"type": "string"}},
        "example": ["a", "b"]
      }
    },
    "requestBodies": {
      "OrderBody": {"content": {"application/vnd.order+json": {
        "schema": {"$ref": "#/components/schemas/Order"},
        "example": "{\"items\":[\"x\"],\"paid\":true}"
      }}}
    },
    "schemas": {
      "Order": {"type": "object", "properties": {
        "items": {"type": "array", "items": {"type": "string"}},
        "paid": {"type": ["boolean", "null"], "default": false},
        "note": {"type": "string"}
      }},
      "Choice": {"oneOf": [
        {"$ref": "#/components/schemas/Missing"},
        {"type": "string"}
      ]},
      "Upload": {"type": "object", "properties": {
        "file": {"type": "string", "format": "binary", "example": "/never/read/upload.csv"},
        "label": {"type": "string", "example": "demo"}
      }}
    }
  },
  "security": [{"bearerAuth": []}],
  "paths": {
    "/orders": {
      "get": {
        "summary": "查询订单",
        "tags": ["订单", "列表"],
        "parameters": [{"$ref": "#/components/parameters/TagFilter"}]
      },
      "post": {
        "operationId": "createOrder",
        "tags": ["订单", "写入"],
        "requestBody": {"$ref": "#/components/requestBodies/OrderBody"}
      }
    },
    "/orders/{id}": {
      "get": {
        "tags": ["订单"],
        "security": [{"queryKey": []}],
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}]
      }
    },
    "/open": {"get": {"tags": ["订单"], "security": []}},
    "/upload": {
      "post": {
        "tags": ["上传"],
        "requestBody": {"content": {"multipart/form-data": {"schema": {"$ref": "#/components/schemas/Upload"}}}}
      }
    },
    "/choice": {
      "put": {
        "requestBody": {"content": {"application/json": {
          "schema": {"$ref": "#/components/schemas/Choice"}, "example": ""
        }}}
      }
    },
    "/xml": {
      "post": {
        "requestBody": {"content": {"application/xml": {
          "schema": {"type": "object", "properties": {"name": {"type": "string", "default": "n"}}}
        }}}
      }
    },
    "/serverless": {
      "servers": [{"url": "/v3"}],
      "get": {"servers": [{"url": "/override"}], "tags": ["订单"]}
    }
  }
}`

func TestOpenAPI31ReferencesBodiesAuthAndServers(t *testing.T) {
	opts := DefaultOptions()
	opts.DocumentURL = "https://docs.orders.test/spec/openapi.json"
	r := mustParseDoc(t, openAPIFixture, opts)
	if r.Format != FormatOpenAPI || r.Version != "3.1.0" || len(r.Modules) != 1 {
		t.Fatalf("result = %s %s %d", r.Format, r.Version, len(r.Modules))
	}
	mod := r.Modules[0]
	if mod.Name != "订单 API" || mod.Auth.Type != store.AuthBearer || mod.Auth.Token != "{{token}}" {
		t.Fatalf("module = %+v", mod)
	}
	get := findItemByMethodURL(r, "GET", "https://cn.orders.test/v2/orders")
	if get == nil {
		t.Fatalf("GET /orders missing: %+v", mod.Items)
	}
	if get.Name != "查询订单" || get.Request.Auth.Type != store.AuthBearer || get.Request.Auth.Token != "{{token}}" {
		t.Fatalf("get = %+v", get)
	}
	if len(get.Request.Params) != 2 || get.Request.Params[0].Key != "tag" || get.Request.Params[0].Value != "a" || get.Request.Params[1].Value != "b" {
		t.Fatalf("repeated query params = %+v", get.Request.Params)
	}
	for _, row := range append(append([]store.KV{}, get.Request.Params...), get.Request.Headers...) {
		if _, err := store.CanonicalValue(row); err != nil {
			t.Fatalf("imported row fails store validation: %+v (%v)", row, err)
		}
	}

	postItem := findItemByMethodURL(r, "POST", "https://cn.orders.test/v2/orders")
	if postItem == nil || postItem.Name != "createOrder" {
		t.Fatalf("POST /orders missing: %+v", mod.Items)
	}
	if postItem.Request.Body.Type != store.BodyJSON {
		t.Fatalf("post body = %+v", postItem.Request.Body)
	}
	var order map[string]any
	if err := json.Unmarshal([]byte(postItem.Request.Body.Raw), &order); err != nil || order["items"] == nil || order["paid"] != true {
		t.Fatalf("order body = %s (%v)", postItem.Request.Body.Raw, err)
	}
	foundCT := false
	for _, h := range postItem.Request.Headers {
		if strings.EqualFold(h.Key, "Content-Type") && h.Value == "application/vnd.order+json" {
			foundCT = true
		}
	}
	if !foundCT {
		t.Fatalf("content type header missing: %+v", postItem.Request.Headers)
	}

	withID := findItemByURL(r, "https://cn.orders.test/v2/orders/{{id}}")
	if withID == nil || withID.Request.Auth.Type != store.AuthAPIKey || withID.Request.Auth.Key != "api_key" || withID.Request.Auth.Value != "{{apiKey}}" || withID.Request.Auth.In != "query" {
		t.Fatalf("path request = %+v", withID)
	}
	openItem := findItemByURL(r, "https://cn.orders.test/v2/open")
	if openItem == nil || openItem.Request.Auth.Type != store.AuthNone {
		t.Fatalf("empty security = %+v", openItem)
	}
	upload := findItemByURL(r, "https://cn.orders.test/v2/upload")
	if upload == nil || upload.Request.Body.Type != store.BodyMultipart || len(upload.Request.Body.Form) != 2 {
		t.Fatalf("upload = %+v", upload)
	}
	if !upload.Request.Body.Form[0].IsFile || upload.Request.Body.Form[0].Enabled || upload.Request.Body.Form[0].Value != "/never/read/upload.csv" {
		t.Fatalf("file row = %+v", upload.Request.Body.Form[0])
	}
	if upload.Request.Body.Form[1].IsFile || !upload.Request.Body.Form[1].Enabled || upload.Request.Body.Form[1].Value != "demo" {
		t.Fatalf("text row = %+v", upload.Request.Body.Form[1])
	}
	choice := findItemByURL(r, "https://cn.orders.test/v2/choice")
	if choice == nil || choice.Request.Body.Type != store.BodyJSON || choice.Request.Body.Raw != "null" {
		t.Fatalf("choice = %+v", choice)
	}
	xmlItem := findItemByURL(r, "https://cn.orders.test/v2/xml")
	if xmlItem == nil || xmlItem.Request.Body.Type != store.BodyXML || !strings.Contains(xmlItem.Request.Body.Raw, `"name":"n"`) {
		t.Fatalf("xml = %+v", xmlItem)
	}
	override := findItemByURL(r, "https://docs.orders.test/override/serverless")
	if override == nil {
		t.Fatalf("operation server override lost: %+v", mod.Items)
	}
	if !hasWarn(r, "openapi_selection", "$.servers") ||
		!hasWarn(r, "openapi_schema_choice", "") ||
		!hasWarn(r, "openapi_schema_incomplete", "") ||
		!hasWarn(r, "local_file_references", "") ||
		!hasWarn(r, "openapi_path_variable_requires_value", "") {
		t.Fatalf("warnings = %+v", r.Warnings)
	}
	if findTagFolder(r, "订单") == nil || findTagFolder(r, "上传") == nil || findTagFolder(r, "写入") != nil {
		t.Fatalf("tag folders wrong")
	}
}

func TestOpenAPIVersionAcceptanceAndDocumentURL(t *testing.T) {
	base := `{"openapi":"%s","info":{"title":"V"},"paths":{"/x":{"get":{"summary":"X"}}}}`
	for _, version := range []string{"3.0.0", "3.0.3", "3.1.0", "3.1.1"} {
		r := mustParseDoc(t, strings.Replace(base, "%s", version, 1), DefaultOptions())
		if r.Format != FormatOpenAPI || r.Version != version {
			t.Fatalf("version %s => %s %s", version, r.Format, r.Version)
		}
		it := findItemByURL(r, "/x")
		if it == nil || it.Request.URL != "/x" {
			t.Fatalf("relative server URL = %+v", it)
		}
	}
	for _, input := range []string{
		`{"openapi":"3.2.0","info":{"title":"V"},"paths":{}}`,
		`{"openapi":"3.0.bad","info":{"title":"V"},"paths":{}}`,
		`{"openapi":"3.0","info":{"title":"V"},"paths":{}}`,
		`{"swagger":"3.0","info":{"title":"V"},"paths":{}}`,
	} {
		mustParseErrCode(t, input, "unsupported_version")
	}
	for _, bad := range []string{"file:///tmp/spec.json", "ftp://host/spec.json", "https://user:pass@host/spec.json", "https://host/spec.json#frag"} {
		_, _, err := ImportOpenAPI([]byte(strings.Replace(base, "%s", "3.0.3", 1)), Options{AddHost: true, AddBasePath: true, DocumentURL: bad})
		var pe *ParseError
		if !errors.As(err, &pe) || pe.Code != "invalid_source_url" {
			t.Fatalf("DocumentURL %q err = %v", bad, err)
		}
	}
	// A relative server resolves against DocumentURL without fetching it.
	r := mustParseDoc(t, `{"openapi":"3.0.3","info":{"title":"V"},"servers":[{"url":"/svc"}],"paths":{"/x":{"get":{"summary":"X"}}}}`,
		Options{AddHost: true, AddBasePath: true, DocumentURL: "https://docs.test/a/spec.json"})
	if it := findItemByURL(r, "https://docs.test/svc/x"); it == nil {
		t.Fatalf("relative server not resolved: %+v", r.Modules[0].Items)
	}
}

func TestOpenAPINoNetworkAccess(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer srv.Close()

	input := `{"openapi":"3.0.3","info":{"title":"Offline"},"servers":[{"url":"/api"}],"paths":{"/x":{"get":{"summary":"X"}}}}`
	r := mustParseDoc(t, input, Options{AddHost: true, AddBasePath: true, DocumentURL: srv.URL + "/openapi.json"})
	if it := findItemByURL(r, srv.URL+"/api/x"); it == nil {
		t.Fatalf("DocumentURL host not used for relative server: %+v", r.Modules[0].Items)
	}
	if hits.Load() != 0 {
		t.Fatalf("parser fetched DocumentURL %d times", hits.Load())
	}
	external := `{"openapi":"3.0.3","info":{"title":"Offline"},"paths":{"/x":{"get":{"parameters":[{"$ref":"` + srv.URL + `/ref.json"}]}}}}`
	pe := mustParseErrCode(t, external, "unsupported_reference")
	if strings.Contains(pe.Error(), srv.URL) {
		t.Fatalf("error leaked source URL: %v", pe)
	}
	if hits.Load() != 0 {
		t.Fatalf("parser fetched external reference")
	}
}

func TestOpenAPIRejectsUnsupportedAndMalformed(t *testing.T) {
	wrap := func(fragment string) string {
		return `{"openapi":"3.0.3","info":{"title":"T"},"components":{"securitySchemes":{"oauth":{"type":"oauth2"},"other":{"type":"http","scheme":"bearer"}},"schemas":{"Node":{"type":"object","properties":{"next":{"$ref":"#/components/schemas/Node"}}}}},"paths":{"/x":{` + fragment + `}}}`
	}
	cases := []struct{ name, fragment, code string }{
		{"external ref", `"get":{"parameters":[{"$ref":"https://TOPSECRET.test/spec.json"}]}`, "unsupported_reference"},
		{"missing ref", `"get":{"parameters":[{"$ref":"#/components/missing/TOPSECRET"}]}`, "unsupported_reference"},
		{"cycle", `"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Node"}}}}}`, "unsupported_reference"},
		{"oauth", `"get":{"security":[{"oauth":[]}]}`, "unsupported_auth"},
		{"combined security", `"get":{"security":[{"oauth":[],"other":[]}]}`, "unsupported_auth"},
		{"cookie", `"get":{"parameters":[{"name":"x","in":"cookie","schema":{"type":"string"}}]}`, "unsupported_parameter"},
		{"deep object", `"get":{"parameters":[{"name":"x","in":"query","style":"deepObject","schema":{"type":"object"}}]}`, "unsupported_parameter"},
		{"binary stream", `"post":{"requestBody":{"content":{"application/octet-stream":{"schema":{"type":"string","format":"binary"}}}}}`, "unsupported_body"},
		{"composition", `"post":{"requestBody":{"content":{"application/json":{"schema":{"allOf":[{"type":"string"}]}}}}}`, "unsupported_body"},
		{"encoding", `"post":{"requestBody":{"content":{"multipart/form-data":{"schema":{"type":"object"},"encoding":{"f":{"contentType":"image/png"}}}}}}`, "unsupported_body"},
		{"null operation", `"get":null`, "invalid_structure"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := wrap(tc.fragment)
			pe := mustParseErrCode(t, input, tc.code)
			if strings.Contains(pe.Error(), "TOPSECRET") {
				t.Fatalf("diagnostic leaked source value: %v", pe)
			}
		})
	}
	for _, input := range []string{
		`{"swagger":"2.0","openapi":"3.0.0"}`,
		`{"openapi":"3.0.0","info":{"title":"T"},"paths":{},"item":[]}`,
		`{"swagger":"2.0","info":{"title":"T"},"paths":{},"log":{}}`,
	} {
		mustParseErrCode(t, input, "ambiguous_format")
	}
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":" "},"paths":{}}`, "invalid_structure")
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":"T"},"paths":null}`, "invalid_structure")
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":"T"},"paths":{"no-slash":{"get":{"summary":"X"}}}}`, "invalid_structure")
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":"T"},"paths":{"/bad?query":{"get":{"summary":"X"}}}}`, "invalid_structure")

	// An unused root security scheme is not resolved, so an operation that
	// replaces it still imports; using it reports unsupported_auth.
	oauthOverride := `{"openapi":"3.0.3","info":{"title":"T"},"components":{"securitySchemes":{"oauth":{"type":"oauth2"}}},"security":[{"oauth":[]}],"paths":{"/x":{"get":{"summary":"X","security":[]}}}}`
	r := mustParseDoc(t, oauthOverride, DefaultOptions())
	if it := findItemByURL(r, "/x"); it == nil || it.Request.Auth.Type != store.AuthNone {
		t.Fatalf("security override failed: %+v", it)
	}
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":"T"},"components":{"securitySchemes":{"oauth":{"type":"oauth2"}}},"security":[{"oauth":[]}],"paths":{"/x":{"get":{"summary":"X"}}}}`, "unsupported_auth")
}

func TestOpenAPIExpansionDepthAndInputAreBounded(t *testing.T) {
	// Repetition of one large request body example is bounded by generated
	// bytes, not just by input size: the input stays small through a shared ref.
	large := strings.Repeat("x", 4<<20)
	var paths []string
	for i := 0; i < 9; i++ {
		paths = append(paths, `"/p`+strconvItoa(i)+`":{"post":{"requestBody":{"$ref":"#/components/requestBodies/Large"}}}`)
	}
	input := `{"openapi":"3.0.3","info":{"title":"Bounded"},"components":{"requestBodies":{"Large":{"content":{"text/plain":{"example":"` + large + `"}}}}},"paths":{` + strings.Join(paths, ",") + `}}`
	mustParseErrCode(t, input, "limit_exceeded")

	// Nested schema sampling depth.
	schema := `{"type":"string"}`
	for i := 0; i < 300; i++ {
		schema = `{"type":"array","items":` + schema + `}`
	}
	deepSchema := `{"openapi":"3.0.3","info":{"title":"Deep"},"paths":{"/x":{"post":{"requestBody":{"content":{"application/json":{"schema":` + schema + `}}}}}}}`
	mustParseErrCode(t, deepSchema, "limit_exceeded")

	// JSON token depth is bounded even before conversion.
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":"Deep"},"metadata":`+strings.Repeat(`[`, 1025)+`null`+strings.Repeat(`]`, 1025)+`}`, "limit_exceeded")
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":"Dup"},"info":{"title":"Again"},"paths":{}}`, "invalid_json")
	mustParseErrCode(t, `{"openapi":"3.0.3","info":{"title":"T"},"paths":{}} {"extra":1}`, "invalid_json")
	mustParseErrCode(t, `["not","object"]`, "invalid_structure")
	mustParseErrCode(t, `{"openapi":"3.0.3","bad":"`+"\xff"+`"}`, "invalid_json")
	mustParseErrCode(t, strings.Repeat(" ", MaxInputBytes+1), "input_too_large")
	mustParseErrCode(t, strings.Repeat("x", MaxInputBytes+1), "input_too_large")
}

func TestOpenAPIFreshIDsAndMetadataWarnings(t *testing.T) {
	first := mustParseDoc(t, swaggerCompatFixture, DefaultOptions())
	second := mustParseDoc(t, swaggerCompatFixture, DefaultOptions())
	if first.Modules[0].ID == second.Modules[0].ID {
		t.Fatal("module ID reused")
	}
	seen := map[string]bool{}
	for _, it := range first.Modules[0].Items {
		if it.ID == "" || seen[it.ID] {
			t.Fatalf("missing or duplicate item ID: %+v", it)
		}
		seen[it.ID] = true
		if it.Request != nil {
			kvSeen := map[string]bool{}
			for _, row := range append(append([]store.KV{}, it.Request.Params...), it.Request.Headers...) {
				if row.ID == "" || kvSeen[row.ID] {
					t.Fatalf("missing or duplicate row ID: %+v", row)
				}
				kvSeen[row.ID] = true
			}
		}
	}
	if len(first.Warnings) == 0 {
		t.Fatal("expected review warnings")
	}
	lastPath := ""
	for _, w := range first.Warnings {
		if w.Path == "" || w.Code == "" || w.Message == "" {
			t.Fatalf("incomplete warning: %+v", w)
		}
		if w.Path < lastPath {
			t.Fatalf("warnings not sorted: %+v", first.Warnings)
		}
		lastPath = w.Path
	}
	if strings.Contains(first.Warnings[0].Path+first.Warnings[0].Message, "secret") {
		t.Fatal("unexpected warning content")
	}
}

func strconvItoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
