// Package script runs Apifox/Postman-style pre-request and post-response
// JavaScript through the goja engine, exposing a practical subset of the pm API.
package script

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// Scope bridges variable storage between the script runtime and the workbook.
// The scope names are "variables" (temporary), "environment" and "globals".
type Scope interface {
	Get(scope, key string) (string, bool)
	Set(scope, key, value string)
}

// Header is one HTTP header passed to or returned from a script.
type Header struct {
	Key   string
	Value string
}

// PreInput is the request as seen by a pre-request script.
type PreInput struct {
	Method  string
	URL     string
	Headers []Header
}

// PreOutput is the request after the script ran.
type PreOutput struct {
	Method  string
	URL     string
	Headers []Header
	Logs    []string
	Err     error
}

// Response is the response as seen by a post-response script.
type Response struct {
	Code       int
	Status     string
	Headers    []Header
	Body       string
	DurationMs int64
	Cookies    []string
}

// Assertion is one pm.test result.
type Assertion struct {
	Name    string
	Passed  bool
	Message string
}

// PostOutput is what a post-response script produced.
type PostOutput struct {
	Assertions []Assertion
	Logs       []string
	Err        error
}

const scriptTimeout = 5 * time.Second

const prelude = `(function () {
  function fmt(v) {
    if (typeof v === 'string') return JSON.stringify(v);
    try { return JSON.stringify(v); } catch (e) { return String(v); }
  }
  function equal(a, b) {
    if (a === b) return true;
    if (a === null || b === null || typeof a !== typeof b) return false;
    if (typeof a !== 'object') return false;
    try { return JSON.stringify(a) === JSON.stringify(b); } catch (e) { return false; }
  }
  function makeExpect(actual, negated) {
    var prefix = negated ? 'not ' : '';
    function fails(cond) { return negated ? cond : !cond; }
    var c = {};
    function def(name, fn) { c[name] = fn; }
    c.equal = c.eql = function (expected) {
      if (fails(equal(actual, expected))) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to equal ' + fmt(expected));
      return c;
    };
    c.above = function (n) {
      if (fails(Number(actual) > Number(n))) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to be above ' + fmt(n));
      return c;
    };
    c.below = function (n) {
      if (fails(Number(actual) < Number(n))) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to be below ' + fmt(n));
      return c;
    };
    c.include = function (v) {
      var ok = false;
      if (typeof actual === 'string') ok = actual.indexOf(String(v)) !== -1;
      else if (Array.isArray(actual)) ok = actual.some(function (x) { return equal(x, v); });
      else if (actual && typeof actual === 'object') ok = Object.prototype.hasOwnProperty.call(actual, v);
      if (fails(ok)) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to include ' + fmt(v));
      return c;
    };
    c.match = function (re) {
      var rx = new RegExp(re);
      if (fails(rx.test(String(actual)))) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to match ' + re);
      return c;
    };
    c.lengthOf = function (n) {
      var len = actual == null ? undefined : actual.length;
      if (fails(len === n)) throw new Error('expected length ' + fmt(len) + ' ' + prefix + 'to equal ' + n);
      return c;
    };
    c.a = function (t) {
      var ok = t === 'array' ? Array.isArray(actual) : typeof actual === t;
      if (fails(ok)) throw new Error('expected ' + fmt(actual) + ' to be a ' + t);
      return c;
    };
    var props = c;
    ['to', 'be', 'been', 'have', 'that', 'which'].forEach(function (k) {
      Object.defineProperty(props, k, { get: function () { return props; } });
    });
    Object.defineProperty(props, 'not', { get: function () { return makeExpect(actual, !negated); } });
    Object.defineProperty(props, 'true', { get: function () { if (fails(actual === true)) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to be true'); return props; } });
    Object.defineProperty(props, 'false', { get: function () { if (fails(actual === false)) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to be false'); return props; } });
    Object.defineProperty(props, 'null', { get: function () { if (fails(actual === null)) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to be null'); return props; } });
    Object.defineProperty(props, 'undefined', { get: function () { if (fails(actual === undefined)) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to be undefined'); return props; } });
    Object.defineProperty(props, 'ok', { get: function () { if (fails(!!actual)) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to be truthy'); return props; } });
    Object.defineProperty(props, 'empty', { get: function () {
      var empty = actual == null || (typeof actual === 'string' ? actual.length === 0 : (Array.isArray(actual) ? actual.length === 0 : Object.keys(actual).length === 0));
      if (fails(empty)) throw new Error('expected ' + fmt(actual) + ' ' + prefix + 'to be empty'); return props;
    } });
    return props;
  }
  globalThis.expect = function (actual) { return makeExpect(actual, false); };
  if (typeof pm !== 'undefined') {
    pm.expect = globalThis.expect;
    if (pm.response) {
      var r = pm.response;
      r.to = {};
      r.to.have = {
        status: function (s) { if (r.code !== s) throw new Error('expected status ' + s + ' but got ' + r.code); return r; },
        jsonBody: function () { r.json(); return r; },
        header: function (name, value) {
          var got = r.headers.get(name);
          if (got === null || got === undefined) throw new Error('expected response header ' + name);
          if (arguments.length > 1 && got !== value) throw new Error('expected header ' + name + ' to be ' + fmt(value) + ' but got ' + fmt(got));
          return r;
        }
      };
      r.to.be = {
        ok: function () { if (r.code < 200 || r.code >= 300) throw new Error('expected 2xx status but got ' + r.code); return r; },
        success: function () { if (r.code < 200 || r.code >= 300) throw new Error('expected 2xx status but got ' + r.code); return r; }
      };
    }
  }
})();`

func newVM(logs *[]string) *goja.Runtime {
	vm := goja.New()
	console := vm.NewObject()
	_ = console.Set("log", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, arg := range call.Arguments {
			parts = append(parts, valueString(arg))
		}
		*logs = append(*logs, strings.Join(parts, " "))
		return goja.Undefined()
	})
	_ = vm.Set("console", console)
	return vm
}

func valueString(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	if s, ok := v.Export().(string); ok {
		return s
	}
	if _, ok := v.Export().(map[string]interface{}); ok {
		if b, err := json.Marshal(v.Export()); err == nil {
			return string(b)
		}
	}
	return v.String()
}

func argumentString(call goja.FunctionCall, i int) string {
	if i >= len(call.Arguments) {
		return ""
	}
	return valueString(call.Arguments[i])
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "Error: ")
	if idx := strings.Index(msg, "\n\tat "); idx >= 0 {
		msg = msg[:idx]
	}
	return msg
}

func withTimeout(vm *goja.Runtime) func() {
	timer := time.AfterFunc(scriptTimeout, func() {
		vm.Interrupt("脚本执行超时（5 秒）")
	})
	return func() { timer.Stop() }
}

func makeVarScope(vm *goja.Runtime, scope Scope, name string) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("get", func(call goja.FunctionCall) goja.Value {
		key := argumentString(call, 0)
		if v, ok := scope.Get(name, key); ok {
			return vm.ToValue(v)
		}
		if name == "variables" {
			if v, ok := scope.Get("environment", key); ok {
				return vm.ToValue(v)
			}
			if v, ok := scope.Get("globals", key); ok {
				return vm.ToValue(v)
			}
		}
		return goja.Undefined()
	})
	_ = obj.Set("set", func(call goja.FunctionCall) goja.Value {
		key := argumentString(call, 0)
		if key == "" {
			return goja.Undefined()
		}
		scope.Set(name, key, argumentString(call, 1))
		return goja.Undefined()
	})
	if name == "variables" {
		_ = obj.Set("replaceIn", func(call goja.FunctionCall) goja.Value {
			text := argumentString(call, 0)
			return vm.ToValue(replaceTemplates(text, scope))
		})
	}
	return obj
}

func replaceTemplates(text string, scope Scope) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		if i+1 < len(text) && text[i] == '{' && text[i+1] == '{' {
			end := strings.Index(text[i+2:], "}}")
			if end >= 0 {
				name := strings.TrimSpace(text[i+2 : i+2+end])
				if v, ok := scope.Get("variables", name); ok {
					out.WriteString(v)
					i += 2 + end + 2
					continue
				}
				if v, ok := scope.Get("environment", name); ok {
					out.WriteString(v)
					i += 2 + end + 2
					continue
				}
				if v, ok := scope.Get("globals", name); ok {
					out.WriteString(v)
					i += 2 + end + 2
					continue
				}
			}
		}
		out.WriteByte(text[i])
		i++
	}
	return out.String()
}

// RunPre executes a pre-request script and returns the request it changed.
func RunPre(code string, in PreInput, scope Scope) PreOutput {
	out := PreOutput{Method: in.Method, URL: in.URL, Headers: append([]Header{}, in.Headers...)}
	vm := newVM(&out.Logs)
	defer withTimeout(vm)()

	pm := vm.NewObject()
	_ = pm.Set("variables", makeVarScope(vm, scope, "variables"))
	_ = pm.Set("environment", makeVarScope(vm, scope, "environment"))
	_ = pm.Set("globals", makeVarScope(vm, scope, "globals"))
	req := vm.NewObject()
	_ = req.Set("method", in.Method)
	_ = req.Set("url", in.URL)
	headers := vm.NewObject()
	_ = headers.Set("get", func(call goja.FunctionCall) goja.Value {
		name := argumentString(call, 0)
		for _, h := range out.Headers {
			if strings.EqualFold(h.Key, name) {
				return vm.ToValue(h.Value)
			}
		}
		return vm.ToValue(nil)
	})
	_ = headers.Set("has", func(call goja.FunctionCall) goja.Value {
		name := argumentString(call, 0)
		for _, h := range out.Headers {
			if strings.EqualFold(h.Key, name) {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})
	_ = headers.Set("upsert", func(call goja.FunctionCall) goja.Value {
		key, value := argumentString(call, 0), argumentString(call, 1)
		if key == "" {
			return goja.Undefined()
		}
		for i := range out.Headers {
			if strings.EqualFold(out.Headers[i].Key, key) {
				out.Headers[i].Value = value
				return goja.Undefined()
			}
		}
		out.Headers = append(out.Headers, Header{Key: key, Value: value})
		return goja.Undefined()
	})
	_ = headers.Set("add", func(call goja.FunctionCall) goja.Value {
		key, value := argumentString(call, 0), argumentString(call, 1)
		if key != "" {
			out.Headers = append(out.Headers, Header{Key: key, Value: value})
		}
		return goja.Undefined()
	})
	_ = headers.Set("remove", func(call goja.FunctionCall) goja.Value {
		key := argumentString(call, 0)
		kept := out.Headers[:0]
		for _, h := range out.Headers {
			if !strings.EqualFold(h.Key, key) {
				kept = append(kept, h)
			}
		}
		out.Headers = kept
		return goja.Undefined()
	})
	_ = req.Set("headers", headers)
	_ = pm.Set("request", req)
	_ = vm.Set("pm", pm)

	if _, err := vm.RunString(prelude); err != nil {
		out.Err = fmt.Errorf("脚本初始化失败: %v", errorText(err))
		return out
	}
	if _, err := vm.RunString(code); err != nil {
		out.Err = fmt.Errorf("%s", errorText(err))
		return out
	}
	if v := req.Get("method"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		if s := strings.TrimSpace(valueString(v)); s != "" {
			out.Method = strings.ToUpper(s)
		}
	}
	if v := req.Get("url"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		if s := strings.TrimSpace(valueString(v)); s != "" {
			out.URL = s
		}
	}
	return out
}

// RunPost executes a post-response script: pm.test assertions, variable updates
// and console logs.
func RunPost(code string, resp Response, scope Scope) PostOutput {
	out := PostOutput{}
	vm := newVM(&out.Logs)
	defer withTimeout(vm)()

	pm := vm.NewObject()
	_ = pm.Set("variables", makeVarScope(vm, scope, "variables"))
	_ = pm.Set("environment", makeVarScope(vm, scope, "environment"))
	_ = pm.Set("globals", makeVarScope(vm, scope, "globals"))

	response := vm.NewObject()
	_ = response.Set("code", resp.Code)
	_ = response.Set("status", resp.Status)
	_ = response.Set("responseTime", resp.DurationMs)
	_ = response.Set("text", func(goja.FunctionCall) goja.Value { return vm.ToValue(resp.Body) })
	_ = response.Set("json", func(goja.FunctionCall) goja.Value {
		var v interface{}
		if err := json.Unmarshal([]byte(resp.Body), &v); err != nil {
			panic(vm.NewGoError(fmt.Errorf("响应不是有效的 JSON: %v", err)))
		}
		return vm.ToValue(v)
	})
	headers := vm.NewObject()
	_ = headers.Set("get", func(call goja.FunctionCall) goja.Value {
		name := argumentString(call, 0)
		for _, h := range resp.Headers {
			if strings.EqualFold(h.Key, name) {
				return vm.ToValue(h.Value)
			}
		}
		return vm.ToValue(nil)
	})
	_ = headers.Set("all", func(goja.FunctionCall) goja.Value {
		obj := vm.NewObject()
		for _, h := range resp.Headers {
			_ = obj.Set(h.Key, h.Value)
		}
		return obj
	})
	_ = response.Set("headers", headers)
	cookies := vm.NewArray()
	for i, c := range resp.Cookies {
		_ = cookies.Set(strconv.Itoa(i), c)
	}
	_ = response.Set("cookies", cookies)
	_ = pm.Set("response", response)

	_ = pm.Set("test", func(call goja.FunctionCall) goja.Value {
		name := argumentString(call, 0)
		if name == "" {
			name = "未命名断言"
		}
		result := Assertion{Name: name, Passed: true}
		if len(call.Arguments) < 2 {
			out.Assertions = append(out.Assertions, result)
			return goja.Undefined()
		}
		fn, ok := goja.AssertFunction(call.Arguments[1])
		if !ok {
			result.Passed = false
			result.Message = "pm.test 的第二个参数必须是函数"
			out.Assertions = append(out.Assertions, result)
			return goja.Undefined()
		}
		if _, err := fn(goja.Undefined()); err != nil {
			result.Passed = false
			result.Message = errorText(err)
		}
		out.Assertions = append(out.Assertions, result)
		return goja.Undefined()
	})
	_ = vm.Set("pm", pm)

	if _, err := vm.RunString(prelude); err != nil {
		out.Err = fmt.Errorf("脚本初始化失败: %v", errorText(err))
		return out
	}
	if _, err := vm.RunString(code); err != nil {
		out.Err = fmt.Errorf("%s", errorText(err))
		return out
	}
	return out
}
