package script

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type richScope struct {
	maps map[string]map[string]string
}

func newRichScope() *richScope {
	return &richScope{maps: map[string]map[string]string{
		"variables": {}, "environment": {"base": "https://env", "gone": "x"}, "globals": {"g": "G"},
	}}
}

func (s *richScope) Get(scope, key string) (string, bool) {
	if scope == "variables" {
		if v, ok := s.maps["variables"][key]; ok {
			return v, true
		}
		if v, ok := s.maps["environment"][key]; ok {
			return v, true
		}
		v, ok := s.maps["globals"][key]
		return v, ok
	}
	v, ok := s.maps[scope][key]
	return v, ok
}

func (s *richScope) Set(scope, key, value string) {
	if s.maps[scope] == nil {
		s.maps[scope] = map[string]string{}
	}
	s.maps[scope][key] = value
}

func (s *richScope) Unset(scope, key string) {
	delete(s.maps[scope], key)
}

func (s *richScope) Keys(scope string) map[string]string {
	out := map[string]string{}
	for k, v := range s.maps[scope] {
		out[k] = v
	}
	return out
}

func TestScopeAPIHasUnsetClearToObjectReplaceIn(t *testing.T) {
	sc := newRichScope()
	out := RunPost(`
pm.environment.has("base");
pm.variables.set("tmp", "T");
pm.collectionVariables.set("cv", "C");
pm.iterationData.set("it", "I");
var envObj = pm.environment.toObject();
pm.environment.set("has", String(pm.environment.has("base")));
pm.environment.set("objKeys", Object.keys(envObj).sort().join(","));
pm.environment.unset("gone");
pm.environment.set("replaced", pm.variables.replaceIn("{{base}}/x/{{tmp}}/{{cv}}"));
pm.environment.set("ownScope", pm.environment.replaceIn("{{base}}/x/{{tmp}}"));
pm.variables.set("cvSeen", pm.variables.get("cv"));
pm.variables.set("itSeen", pm.variables.get("it"));
pm.collectionVariables.clear();
pm.environment.set("cvAfterClear", String(pm.collectionVariables.has("cv")));
`, Response{Code: 200}, sc)
	if out.Err != nil {
		t.Fatalf("post err: %v", out.Err)
	}
	if sc.maps["environment"]["has"] != "true" {
		t.Fatalf("has = %q", sc.maps["environment"]["has"])
	}
	if got := sc.maps["environment"]["objKeys"]; got != "base,gone" {
		t.Fatalf("toObject keys = %q", got)
	}
	if _, ok := sc.maps["environment"]["gone"]; ok {
		t.Fatal("unset did not remove environment variable")
	}
	if got := sc.maps["environment"]["replaced"]; got != "https://env/x/T/C" {
		t.Fatalf("variables replaceIn = %q", got)
	}
	if got := sc.maps["environment"]["ownScope"]; got != "https://env/x/{{tmp}}" {
		t.Fatalf("environment replaceIn should read its own scope only: %q", got)
	}
	if sc.maps["variables"]["cvSeen"] != "C" || sc.maps["variables"]["itSeen"] != "I" {
		t.Fatalf("scoped vars = %+v", sc.maps["variables"])
	}
	if sc.maps["environment"]["cvAfterClear"] != "false" {
		t.Fatalf("clear failed: %q", sc.maps["environment"]["cvAfterClear"])
	}
}

func TestRequireBuiltinLibrariesAndHelpers(t *testing.T) {
	sc := newRichScope()
	out := RunPost(`
var _ = require("lodash");
var uuid = require("uuid");
var CryptoJS = require("crypto-js");
var JSON5 = require("json5");
var jsonpath = require("jsonpath");
var dayjs = require("dayjs");
var chai = require("chai");
pm.environment.set("lodash", _.map([1,2,3], function(n){ return n * 2; }).join(","));
pm.environment.set("u", String(uuid.v4()).length === 36 ? "ok" : "bad");
pm.environment.set("md5js", CryptoJS.MD5("hello").toString());
pm.environment.set("md5go", md5("hello"));
pm.environment.set("json5", String(JSON5.parse("{a: 1, /* c */ b: [2,],}").b[0]));
pm.environment.set("jp", jsonpath.value({a:{b:[{id:10},{id:20}]}}, "$.a.b[*].id").join(","));
pm.environment.set("day", dayjs("2024-01-02").format("YYYY-MM-DD"));
pm.environment.set("chai", typeof chai.expect === "function" ? "ok" : "bad");
pm.environment.set("b64", unbase64(base64("hello")));
var path = require("path");
pm.environment.set("path", path.join("a", "b.txt"));
var assert = require("assert");
assert.strictEqual(1, 1);
var xml = xml2Json("<root id='1'><item>a</item><item>b</item></root>");
pm.environment.set("xmlItem", xml.root.item[1]);
`, Response{Code: 200}, sc)
	if out.Err != nil {
		t.Fatalf("post err: %v", out.Err)
	}
	want := map[string]string{
		"lodash":  "2,4,6",
		"u":       "ok",
		"md5js":   "5d41402abc4b2a76b9719d911017c592",
		"md5go":   "5d41402abc4b2a76b9719d911017c592",
		"json5":   "2",
		"jp":      "10,20",
		"day":     "2024-01-02",
		"chai":    "ok",
		"b64":     "hello",
		"path":    "a/b.txt",
		"xmlItem": "b",
	}
	for k, v := range want {
		if got := sc.maps["environment"][k]; got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestSendRequestCallbackPromiseVaultAndVisualizer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reply":"pong","count":2}`))
	}))
	defer srv.Close()
	sc := newRichScope()
	out := RunPostWithVault(`
pm.sendRequest("`+srv.URL+`/ping", function (err, res) {
  if (err) { pm.environment.set("cb", "err:" + err); return; }
  pm.environment.set("cb", res.json().reply + ":" + res.code);
});
pm.sendRequest({ url: "`+srv.URL+`/ping", method: "GET" }).then(function (res) {
  pm.environment.set("then", res.json().reply);
});
(async function () {
  var res = await pm.sendRequest("`+srv.URL+`/ping");
  pm.environment.set("awaited", String(res.json().count));
})();
pm.vault.set("secret", "s-1").then(function () {
  return pm.vault.get("secret");
}).then(function (v) {
  pm.environment.set("vault", v);
});
pm.visualizer.set("<h1>{{title}}</h1><ul>{{#each items}}<li>{{this}}</li>{{/each}}</ul>", {title: "Orders", items: ["a", "b"]});
`, Response{Code: 200}, sc, map[string]string{})
	if out.Err != nil {
		t.Fatalf("post err: %v", out.Err)
	}
	if sc.maps["environment"]["cb"] != "pong:200" {
		t.Fatalf("callback = %q", sc.maps["environment"]["cb"])
	}
	if sc.maps["environment"]["then"] != "pong" {
		t.Fatalf("then = %q", sc.maps["environment"]["then"])
	}
	if sc.maps["environment"]["awaited"] != "2" {
		t.Fatalf("await = %q", sc.maps["environment"]["awaited"])
	}
	if sc.maps["environment"]["vault"] != "s-1" {
		t.Fatalf("vault = %q", sc.maps["environment"]["vault"])
	}
	if !strings.Contains(out.Visualization, "<h1>Orders</h1>") || !strings.Contains(out.Visualization, "<li>a</li>") {
		t.Fatalf("visualization = %q", out.Visualization)
	}
}
