// Package script runs Apifox/Postman-style pre-request and post-response
// JavaScript through the goja engine, exposing the pm API with offline
// built-in libraries.
package script

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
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

// ScopeExt is implemented by stores that can delete variables and enumerate a
// scope (used by pm.*.unset/clear/toObject).
type ScopeExt interface {
	Unset(scope, key string)
	Keys(scope string) map[string]string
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
	Vault   map[string]string
}

// PreOutput is the request after the script ran.
type PreOutput struct {
	Method  string
	URL     string
	Headers []Header
	Logs    []string
	Err     error
	Vault   map[string]string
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
	Assertions    []Assertion
	Logs          []string
	Err           error
	Visualization string
}

const scriptTimeout = 2 * time.Second

type scriptRuntime struct {
	vm            *goja.Runtime
	logs          *[]string
	scope         Scope
	modules       map[string]goja.Value
	local         map[string]map[string]string
	vault         map[string]string
	visualization *string
}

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

func newRuntime(logs *[]string, scope Scope, vault map[string]string) *scriptRuntime {
	vm := goja.New()
	rt := &scriptRuntime{
		vm:      vm,
		logs:    logs,
		scope:   scope,
		modules: map[string]goja.Value{},
		local: map[string]map[string]string{
			"collectionVariables": {},
			"iterationData":       {},
		},
		vault: vault,
	}
	if rt.vault == nil {
		rt.vault = map[string]string{}
	}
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
	rt.installHelpers()
	requireFn := func(call goja.FunctionCall) goja.Value {
		name := valueString(call.Argument(0))
		v, err := rt.loadModule(name)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return v
	}
	_ = vm.Set("require", requireFn)
	return rt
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
		vm.Interrupt("脚本执行超时（2 秒）")
	})
	return func() { timer.Stop() }
}

func (rt *scriptRuntime) getVar(scopeName, key string) (string, bool) {
	if key == "" {
		return "", false
	}
	switch scopeName {
	case "variables":
		if v, ok := rt.scope.Get("variables", key); ok {
			return v, true
		}
		if m := rt.local["iterationData"]; m != nil {
			if v, ok := m[key]; ok {
				return v, true
			}
		}
		if v, ok := rt.scope.Get("environment", key); ok {
			return v, true
		}
		if m := rt.local["collectionVariables"]; m != nil {
			if v, ok := m[key]; ok {
				return v, true
			}
		}
		return rt.scope.Get("globals", key)
	case "environment", "globals":
		return rt.scope.Get(scopeName, key)
	default:
		if m := rt.local[scopeName]; m != nil {
			v, ok := m[key]
			return v, ok
		}
		return rt.scope.Get(scopeName, key)
	}
}

func (rt *scriptRuntime) setVar(scopeName, key, value string) {
	if m := rt.local[scopeName]; m != nil {
		m[key] = value
		return
	}
	rt.scope.Set(scopeName, key, value)
}

func (rt *scriptRuntime) unsetVar(scopeName, key string) {
	if m := rt.local[scopeName]; m != nil {
		delete(m, key)
		return
	}
	if ext, ok := rt.scope.(ScopeExt); ok {
		ext.Unset(scopeName, key)
	}
}

func (rt *scriptRuntime) scopeKeys(scopeName string) map[string]string {
	if m := rt.local[scopeName]; m != nil {
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	if ext, ok := rt.scope.(ScopeExt); ok {
		return ext.Keys(scopeName)
	}
	return map[string]string{}
}

func dynamicVariable(name string) (string, bool) {
	switch name {
	case "$timestamp":
		return strconv.FormatInt(time.Now().Unix(), 10), true
	case "$uuid":
		return randomUUID(), true
	case "$randomInt":
		n, err := rand.Int(rand.Reader, big.NewInt(1000))
		if err != nil {
			return "0", true
		}
		return n.String(), true
	}
	return "", false
}

func randomUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (rt *scriptRuntime) replaceIn(scopeName, text string) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		if i+1 < len(text) && text[i] == '{' && text[i+1] == '{' {
			end := strings.Index(text[i+2:], "}}")
			if end >= 0 {
				name := strings.TrimSpace(text[i+2 : i+2+end])
				if v, ok := rt.getVar(scopeName, name); ok {
					out.WriteString(v)
					i += 2 + end + 2
					continue
				}
				if v, ok := dynamicVariable(name); ok {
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

func (rt *scriptRuntime) makeVarScope(name string) *goja.Object {
	vm := rt.vm
	obj := vm.NewObject()
	_ = obj.Set("get", func(call goja.FunctionCall) goja.Value {
		key := argumentString(call, 0)
		if v, ok := rt.getVar(name, key); ok {
			return vm.ToValue(v)
		}
		return goja.Undefined()
	})
	_ = obj.Set("set", func(call goja.FunctionCall) goja.Value {
		key := argumentString(call, 0)
		if key == "" {
			return goja.Undefined()
		}
		rt.setVar(name, key, argumentString(call, 1))
		return goja.Undefined()
	})
	_ = obj.Set("has", func(call goja.FunctionCall) goja.Value {
		_, ok := rt.getVar(name, argumentString(call, 0))
		return vm.ToValue(ok)
	})
	_ = obj.Set("unset", func(call goja.FunctionCall) goja.Value {
		rt.unsetVar(name, argumentString(call, 0))
		return goja.Undefined()
	})
	_ = obj.Set("clear", func(call goja.FunctionCall) goja.Value {
		if m := rt.local[name]; m != nil {
			for k := range m {
				delete(m, k)
			}
			return goja.Undefined()
		}
		for k := range rt.scopeKeys(name) {
			rt.unsetVar(name, k)
		}
		return goja.Undefined()
	})
	_ = obj.Set("toObject", func(call goja.FunctionCall) goja.Value {
		o := vm.NewObject()
		for k, v := range rt.scopeKeys(name) {
			_ = o.Set(k, v)
		}
		return o
	})
	_ = obj.Set("replaceIn", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(rt.replaceIn(name, argumentString(call, 0)))
	})
	return obj
}

func (rt *scriptRuntime) makeVault() *goja.Object {
	vm := rt.vm
	obj := vm.NewObject()
	resolved := func(v goja.Value) goja.Value {
		p, resolve, _ := vm.NewPromise()
		_ = resolve(v)
		return vm.ToValue(p)
	}
	_ = obj.Set("get", func(call goja.FunctionCall) goja.Value {
		key := argumentString(call, 0)
		if v, ok := rt.vault[key]; ok {
			return resolved(vm.ToValue(v))
		}
		return resolved(goja.Undefined())
	})
	_ = obj.Set("set", func(call goja.FunctionCall) goja.Value {
		key := argumentString(call, 0)
		if key != "" {
			rt.vault[key] = argumentString(call, 1)
		}
		return resolved(goja.Undefined())
	})
	_ = obj.Set("unset", func(call goja.FunctionCall) goja.Value {
		delete(rt.vault, argumentString(call, 0))
		return resolved(goja.Undefined())
	})
	return obj
}

func (rt *scriptRuntime) addCommonPM(pm *goja.Object) {
	_ = pm.Set("variables", rt.makeVarScope("variables"))
	_ = pm.Set("environment", rt.makeVarScope("environment"))
	_ = pm.Set("globals", rt.makeVarScope("globals"))
	_ = pm.Set("collectionVariables", rt.makeVarScope("collectionVariables"))
	_ = pm.Set("iterationData", rt.makeVarScope("iterationData"))
	_ = pm.Set("vault", rt.makeVault())
	_ = pm.Set("sendRequest", func(call goja.FunctionCall) goja.Value {
		return rt.sendRequest(call)
	})
}

// RunPre executes a pre-request script and returns the request it changed.
func RunPre(code string, in PreInput, scope Scope) PreOutput {
	vault := in.Vault
	if vault == nil {
		vault = map[string]string{}
	}
	out := PreOutput{Method: in.Method, URL: in.URL, Headers: append([]Header{}, in.Headers...), Vault: vault}
	rt := newRuntime(&out.Logs, scope, vault)
	defer withTimeout(rt.vm)()
	vm := rt.vm

	pm := vm.NewObject()
	rt.addCommonPM(pm)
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
	return RunPostWithVault(code, resp, scope, nil)
}

// RunPostWithVault runs a post-response script sharing vault with the earlier
// pre-request stage of the same send.
func RunPostWithVault(code string, resp Response, scope Scope, vault map[string]string) PostOutput {
	if vault == nil {
		vault = map[string]string{}
	}
	out := PostOutput{}
	rt := newRuntime(&out.Logs, scope, vault)
	rt.visualization = &out.Visualization
	defer withTimeout(rt.vm)()
	vm := rt.vm

	pm := vm.NewObject()
	rt.addCommonPM(pm)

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

	visualizer := vm.NewObject()
	_ = visualizer.Set("set", func(call goja.FunctionCall) goja.Value {
		template := argumentString(call, 0)
		rendered, err := rt.renderVisualizer(template, call.Argument(1))
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if rt.visualization != nil {
			*rt.visualization = rendered
		}
		return goja.Undefined()
	})
	_ = pm.Set("visualizer", visualizer)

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
