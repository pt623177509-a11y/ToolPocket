package script

import (
	"strings"
	"testing"
)

type mapScope struct {
	maps       map[string]map[string]string
	envDirty   bool
	globDirty  bool
	tempWrites int
}

func newScope() *mapScope {
	return &mapScope{maps: map[string]map[string]string{"variables": {}, "environment": {"base": "https://env"}, "globals": {"g": "G"}}}
}

func (s *mapScope) Get(scope, key string) (string, bool) {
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

func (s *mapScope) Set(scope, key, value string) {
	if scope != "variables" && scope != "environment" && scope != "globals" {
		scope = "variables"
	}
	s.maps[scope][key] = value
	if scope == "variables" {
		s.tempWrites++
	}
	if scope == "environment" {
		s.envDirty = true
	}
	if scope == "globals" {
		s.globDirty = true
	}
}

func TestRunPreSetsVariablesHeadersAndLogs(t *testing.T) {
	sc := newScope()
	out := RunPre(`
pm.variables.set("token", "tok-1");
pm.environment.set("envKey", pm.variables.get("base") + "/v1");
pm.globals.set("g", "G2");
pm.request.headers.upsert("X-Trace", "t-1");
pm.request.headers.add("X-Multi", "a");
pm.request.headers.add("X-Multi", "b");
pm.request.headers.remove("X-Drop");
pm.request.method = "post";
pm.request.url = pm.variables.replaceIn("{{base}}/users/{{token}}");
console.log("hello", 42);
`, PreInput{Method: "GET", URL: "https://old", Headers: []Header{{Key: "X-Drop", Value: "1"}}}, sc)
	if out.Err != nil {
		t.Fatalf("pre err: %v", out.Err)
	}
	if out.Method != "POST" || out.URL != "https://env/users/tok-1" {
		t.Fatalf("request = %s %s", out.Method, out.URL)
	}
	if sc.maps["variables"]["token"] != "tok-1" || sc.maps["environment"]["envKey"] != "https://env/v1" || sc.maps["globals"]["g"] != "G2" {
		t.Fatalf("scope = %+v", sc.maps)
	}
	got := map[string]string{}
	for _, h := range out.Headers {
		if h.Key == "X-Multi" {
			if got[h.Key] != "" {
				got[h.Key] += ","
			}
			got[h.Key] += h.Value
		} else {
			got[h.Key] = h.Value
		}
	}
	if len(out.Headers) != 3 || got["X-Trace"] != "t-1" || got["X-Multi"] != "a,b" || got["X-Drop"] != "" {
		t.Fatalf("headers = %+v", out.Headers)
	}
	if len(out.Logs) != 1 || out.Logs[0] != "hello 42" {
		t.Fatalf("logs = %v", out.Logs)
	}
}

func TestRunPreError(t *testing.T) {
	out := RunPre(`throw new Error("boom")`, PreInput{Method: "GET", URL: "https://x"}, newScope())
	if out.Err == nil || !strings.Contains(out.Err.Error(), "boom") {
		t.Fatalf("expected boom error, got %v", out.Err)
	}
	if out.URL != "https://x" {
		t.Fatalf("request changed on error: %+v", out)
	}
}

func TestRunPostAssertionsAndExtraction(t *testing.T) {
	sc := newScope()
	resp := Response{
		Code:       200,
		Status:     "200 OK",
		Headers:    []Header{{Key: "Content-Type", Value: "application/json"}, {Key: "X-Test", Value: "yes"}},
		Body:       `{"ok":true,"data":{"token":"abc123","items":[1,2,3]}}`,
		DurationMs: 35,
		Cookies:    []string{"sid=1"},
	}
	out := RunPost(`
pm.test("status code", function () {
  pm.expect(pm.response.code).to.equal(200);
});
pm.test("to.have.status", function () {
  pm.response.to.have.status(200);
  pm.response.to.be.ok;
});
pm.test("json value", function () {
  var data = pm.response.json();
  pm.expect(data.ok).to.be.true;
  pm.expect(data.data.token).to.eql("abc123");
  pm.expect(data.data.items).to.include(2);
  pm.expect(data.data.items).to.have.lengthOf(3);
});
pm.test("header", function () {
  pm.expect(pm.response.headers.get("X-Test")).to.equal("yes");
  pm.response.to.have.header("Content-Type", "application/json");
});
pm.test("failing", function () {
  pm.expect(pm.response.code).to.equal(201);
});
pm.test("non throwing fail", function () {
  pm.expect("abc").not.to.equal("def");
});
pm.environment.set("token", pm.response.json().data.token);
pm.globals.set("respCode", String(pm.response.code));
console.log("duration ms", pm.response.responseTime);
`, resp, sc)
	if out.Err != nil {
		t.Fatalf("post err: %v", out.Err)
	}
	if len(out.Assertions) != 6 {
		t.Fatalf("assertions = %+v", out.Assertions)
	}
	for i, a := range out.Assertions {
		wantPass := i != 4
		if a.Passed != wantPass {
			t.Errorf("assertion %d %q passed=%v message=%q", i, a.Name, a.Passed, a.Message)
		}
		if !a.Passed && !strings.Contains(a.Message, "201") {
			t.Errorf("failure message = %q", a.Message)
		}
	}
	if sc.maps["environment"]["token"] != "abc123" || sc.maps["globals"]["respCode"] != "200" {
		t.Fatalf("scope after post = %+v", sc.maps)
	}
	if len(out.Logs) != 1 || out.Logs[0] != "duration ms 35" {
		t.Fatalf("logs = %v", out.Logs)
	}
}

func TestRunPostInvalidJSONAndErrors(t *testing.T) {
	out := RunPost(`
pm.test("invalid json", function () {
  pm.expect(pm.response.json()).to.be.ok;
});
`, Response{Code: 200, Status: "200 OK", Body: "not json"}, newScope())
	if out.Err != nil {
		t.Fatalf("unexpected top-level err: %v", out.Err)
	}
	if len(out.Assertions) != 1 || out.Assertions[0].Passed || !strings.Contains(out.Assertions[0].Message, "JSON") {
		t.Fatalf("assertion = %+v", out.Assertions)
	}
	bad := RunPost(`throw new Error("post boom")`, Response{Code: 200}, newScope())
	if bad.Err == nil || !strings.Contains(bad.Err.Error(), "post boom") {
		t.Fatalf("expected top-level error, got %v", bad.Err)
	}
}
