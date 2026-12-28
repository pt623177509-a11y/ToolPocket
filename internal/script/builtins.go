package script

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
)

//go:embed builtins/dist/*.js
var builtinFS embed.FS

// moduleFiles maps require() names to their embedded UMD bundle.
var moduleFiles = map[string]string{
	"lodash":        "dist/lodash.js",
	"_":             "dist/lodash.js",
	"uuid":          "dist/uuid.js",
	"crypto-js":     "dist/crypto-js.js",
	"CryptoJS":      "dist/crypto-js.js",
	"json5":         "dist/json5.js",
	"JSON5":         "dist/json5.js",
	"jsonpath":      "dist/jsonpath.js",
	"jsonpath-plus": "dist/jsonpath.js",
	"chai":          "dist/chai.js",
	"moment":        "dist/moment.js",
	"dayjs":         "dist/dayjs.js",
	"jsencrypt":     "dist/jsencrypt.js",
	"JSEncrypt":     "dist/jsencrypt.js",
	"handlebars":    "dist/handlebars.js",
	"Handlebars":    "dist/handlebars.js",
}

// nodeShims provides browser-compatible subsets of common Node modules.
var nodeShims = map[string]string{
	"path":           `({sep:"/",delimiter:":",join:function(){var p=[];for(var i=0;i<arguments.length;i++){if(arguments[i])p.push(String(arguments[i]));}return p.join("/").replace(/\/+/g,"/");},normalize:function(p){return String(p).replace(/\/+/g,"/");},dirname:function(p){p=String(p);var i=p.lastIndexOf("/");return i<=0?".":p.slice(0,i);},basename:function(p){p=String(p);var i=p.lastIndexOf("/");return i<0?p:p.slice(i+1);},extname:function(p){p=String(p);var b=this.basename(p);var i=b.lastIndexOf(".");return i<=0?"":b.slice(i);},resolve:function(){return this.join.apply(this,arguments);}})`,
	"assert":         `(function(){function assert(v,m){if(!v)throw new Error(m||"Assertion failed");}assert.ok=assert;assert.equal=function(a,b,m){if(a!=b)throw new Error(m||("expected "+a+" == "+b));};assert.strictEqual=function(a,b,m){if(a!==b)throw new Error(m||("expected "+a+" === "+b));};assert.deepEqual=assert.deepStrictEqual=function(a,b,m){if(JSON.stringify(a)!==JSON.stringify(b))throw new Error(m||"expected deep equal");};assert.notEqual=function(a,b){if(a==b)throw new Error("expected not equal");};return assert;})()`,
	"util":           `({format:function(){var a=[];for(var i=0;i<arguments.length;i++){var v=arguments[i];a.push(typeof v==="string"?v:(function(){try{return JSON.stringify(v);}catch(e){return String(v);}})());}return a.join(" ");},inspect:function(v){try{return JSON.stringify(v);}catch(e){return String(v);}},isArray:Array.isArray,isDate:function(v){return v instanceof Date;},types:{isDate:function(v){return v instanceof Date;}}})`,
	"querystring":    `({stringify:function(o){var p=[];for(var k in o){if(Object.prototype.hasOwnProperty.call(o,k))p.push(encodeURIComponent(k)+"="+encodeURIComponent(o[k]==null?"":o[k]));}return p.join("&");},parse:function(s){var o={};String(s||"").split("&").forEach(function(kv){if(!kv)return;var i=kv.indexOf("=");var k=i<0?kv:kv.slice(0,i);var v=i<0?"":kv.slice(i+1);o[decodeURIComponent(k.replace(/\+/g," "))]=decodeURIComponent(v.replace(/\+/g," "));});return o;},encode:function(o){return this.stringify(o);},decode:function(s){return this.parse(s);}})`,
	"punycode":       `({toASCII:function(s){return String(s);},toUnicode:function(s){return String(s);}})`,
	"events":         `(function(){function E(){}E.prototype.on=E.prototype.addListener=function(ev,fn){this._e=this._e||{};(this._e[ev]=this._e[ev]||[]).push(fn);return this;};E.prototype.once=function(ev,fn){var self=this;function w(){self.off(ev,w);fn.apply(self,arguments);}return this.on(ev,w);};E.prototype.off=E.prototype.removeListener=function(ev,fn){if(this._e&&this._e[ev]){this._e[ev]=this._e[ev].filter(function(f){return f!==fn;});}return this;};E.prototype.emit=function(ev){var args=Array.prototype.slice.call(arguments,1);if(this._e&&this._e[ev]){this._e[ev].slice().forEach(function(f){f.apply(this,args);},this);}return !!(this._e&&this._e[ev]&&this._e[ev].length);};E.prototype.removeAllListeners=function(){this._e={};return this;};return {EventEmitter:E,default:E};})()`,
	"url":            `({parse:function(s){s=String(s);var m=s.match(/^([a-zA-Z][a-zA-Z0-9+.-]*):\/\/([^\/?#]*)([^?#]*)(\?[^#]*)?(#.*)?$/);if(!m)return {href:s,protocol:"",host:"",hostname:"",port:"",pathname:s,search:"",query:"",hash:""};var auth=m[2].split("@");var hostport=auth[auth.length-1].split(":");var q=m[4]?m[4].slice(1):"";return {href:s,protocol:m[1]+":",host:m[2],hostname:hostport[0],port:hostport[1]||"",auth:auth.length>1?auth[0]:"",pathname:m[3]||"/",search:m[4]||"",query:q,hash:m[5]||""};},format:function(o){if(typeof o==="string")return o;var s=(o.protocol||"")+"//"+(o.host||o.hostname||"");if(o.port&&o.hostname&&(o.host||"").indexOf(":")<0)s+=":"+o.port;return s+(o.pathname||"")+(o.search||(o.query?"?"+o.query:""))+(o.hash||"");},resolve:function(base,rel){return String(rel);}})`,
	"string_decoder": `(function(){function StringDecoder(){this.write=function(buf){return buf==null?"":String(buf);};this.end=function(){return "";};}return {StringDecoder:StringDecoder};})()`,
	"timers":         `({setTimeout:function(){return 0;},clearTimeout:function(){},setInterval:function(){return 0;},clearInterval:function(){},setImmediate:function(fn){if(typeof fn==="function")fn();return 0;},clearImmediate:function(){}})`,
	"stream":         `(function(){var ev=require("events");function S(){}S.prototype=Object.create(ev.EventEmitter.prototype);S.prototype.push=function(d){this.emit("data",d);return true;};S.prototype.end=function(d){if(d!==undefined)this.push(d);this.emit("end");};S.prototype.pipe=function(dst){this.on("data",function(d){dst.write(d);});this.on("end",function(){dst.end();});return dst;};function W(){}W.prototype=Object.create(ev.EventEmitter.prototype);W.prototype.write=function(d){this.emit("data",d);return true;};W.prototype.end=function(d){if(d!==undefined)this.write(d);this.emit("finish");};return {Readable:S,Writable:W,PassThrough:S,Stream:S};})()`,
	"buffer":         `({Buffer:{from:function(v,enc){if(typeof v==="string"){var bytes;if(enc==="base64")bytes=__base64DecodeBytes(v);else if(enc==="hex"){bytes=[];for(var i=0;i<v.length;i+=2)bytes.push(parseInt(v.substr(i,2),16));}else{bytes=[];for(var i=0;i<v.length;i++)bytes.push(v.charCodeAt(i)&255);}return new __BufferLike(bytes);}return new __BufferLike(Array.prototype.slice.call(v||[]));},alloc:function(n){var a=[];for(var i=0;i<n;i++)a.push(0);return new __BufferLike(a);},isBuffer:function(b){return b instanceof __BufferLike;},concat:function(list){var a=[];list.forEach(function(b){a=a.concat(b._b);});return new __BufferLike(a);}}})`,
	"x2js":           `({X2JS:function(){return {xml2js:xml2Json,js2xml:json2Xml};},xml2js:xml2Json,js2xml:json2Xml})`,
}

const bufferSupportPrelude = `(function(){
  function BufferLike(bytes){
    this._b = bytes || [];
    this.length = this._b.length;
    this.toString = function(enc){
      if(enc === 'base64') return __base64EncodeBytes(this._b);
      if(enc === 'hex'){ var s=''; for(var i=0;i<this._b.length;i++){ var h=(this._b[i]&255).toString(16); s += h.length<2?'0'+h:h; } return s; }
      var out=''; for(var i=0;i<this._b.length;i++) out += String.fromCharCode(this._b[i]); return out;
    };
    this.equals = function(other){ return JSON.stringify(this._b) === JSON.stringify(other._b); };
  }
  globalThis.__BufferLike = BufferLike;
})();`

func (r *scriptRuntime) loadModule(name string) (goja.Value, error) {
	if cached, ok := r.modules[name]; ok {
		return cached, nil
	}
	if name == "sm-crypto" {
		obj := r.vm.NewObject()
		for _, part := range []string{"sm2", "sm3", "sm4"} {
			val, err := r.loadRawModule("sm-"+part, "dist/"+part+".js")
			if err != nil {
				return nil, err
			}
			_ = obj.Set(part, val)
		}
		r.modules[name] = obj
		return obj, nil
	}
	if name == "buffer" {
		if _, err := r.vm.RunString(bufferSupportPrelude); err != nil {
			return nil, err
		}
	}
	if shim, ok := nodeShims[name]; ok {
		v, err := r.vm.RunString(shim)
		if err != nil {
			return nil, fmt.Errorf("加载模块 %s 失败: %v", name, err)
		}
		r.modules[name] = v
		return v, nil
	}
	file, ok := moduleFiles[name]
	if !ok {
		return nil, fmt.Errorf("未找到内置模块 %q（可用：lodash、uuid、crypto-js、json5、jsonpath、chai、moment、dayjs、jsencrypt、sm-crypto、handlebars、x2js 及常用 Node 子集）", name)
	}
	val, err := r.loadRawModule(name, file)
	if err != nil {
		return nil, err
	}
	if name == "jsonpath" || name == "jsonpath-plus" {
		if wrapped, err := r.wrapJSONPath(val); err == nil {
			val = wrapped
		}
	}
	r.modules[name] = val
	if name == "lodash" {
		r.modules["_"] = val
		if global := r.vm.GlobalObject(); global != nil {
			_ = global.Set("_", val)
		}
	}
	return val, nil
}

func (r *scriptRuntime) wrapJSONPath(mod goja.Value) (goja.Value, error) {
	fn, err := r.vm.RunString(`(function(JP){ function run(path, json, extra){ var p = Object.assign({path:path, json:json}, extra||{}); return JP(p); } return { JSONPath: JP, query: function(path, json){ return run(path, json, {resultType:"value", wrap:false}); }, value: function(json, path){ return run(path, json, {resultType:"value", wrap:false}); }, paths: function(path, json){ return run(path, json, {resultType:"path"}); }, nodes: function(path, json){ return run(path, json, {resultType:"value"}); }, parent: function(path, json){ return run(path, json, {resultType:"parent", wrap:false}); } }; })`)
	if err != nil {
		return mod, err
	}
	call, ok := goja.AssertFunction(fn)
	if !ok {
		return mod, nil
	}
	obj, ok := mod.(*goja.Object)
	if !ok {
		return mod, nil
	}
	jp := obj.Get("JSONPath")
	if jp == nil || goja.IsUndefined(jp) {
		return mod, nil
	}
	res, err := call(goja.Undefined(), jp)
	if err != nil {
		return mod, err
	}
	return res, nil
}

func (r *scriptRuntime) loadRawModule(name, file string) (goja.Value, error) {
	data, err := builtinFS.ReadFile("builtins/" + file)
	if err != nil {
		return nil, fmt.Errorf("内置模块 %s 缺失", name)
	}
	global := r.vm.GlobalObject()
	if global != nil {
		_ = global.Set("self", global)
		_ = global.Set("window", global)
		_ = global.Set("global", global)
	}
	wrapper, err := r.vm.RunString("(function(module, exports, define, require) {\n" + string(data) + "\n})")
	if err != nil {
		return nil, fmt.Errorf("加载模块 %s 失败: %v", name, err)
	}
	call, ok := goja.AssertFunction(wrapper)
	if !ok {
		return nil, fmt.Errorf("加载模块 %s 失败", name)
	}
	module := r.vm.NewObject()
	exports := r.vm.NewObject()
	_ = module.Set("exports", exports)
	reqFn := func(call goja.FunctionCall) goja.Value {
		dep := valueString(call.Argument(0))
		v, err := r.loadModule(dep)
		if err != nil {
			panic(r.vm.NewGoError(err))
		}
		return v
	}
	if _, err := call(goja.Undefined(), module, exports, goja.Undefined(), r.vm.ToValue(reqFn)); err != nil {
		return nil, fmt.Errorf("加载模块 %s 失败: %v", name, err)
	}
	return module.Get("exports"), nil
}

func (r *scriptRuntime) renderVisualizer(template string, data goja.Value) (string, error) {
	hb, err := r.loadModule("handlebars")
	if err != nil {
		return "", err
	}
	obj, ok := hb.(*goja.Object)
	if !ok {
		return "", fmt.Errorf("handlebars 模块不可用")
	}
	compile, ok := goja.AssertFunction(obj.Get("compile"))
	if !ok {
		return "", fmt.Errorf("handlebars 模块缺少 compile")
	}
	fn, err := compile(obj, r.vm.ToValue(template))
	if err != nil {
		return "", err
	}
	render, ok := goja.AssertFunction(fn)
	if !ok {
		return "", fmt.Errorf("模板编译失败")
	}
	if data == nil {
		data = goja.Undefined()
	}
	out, err := render(goja.Undefined(), data)
	if err != nil {
		return "", err
	}
	return valueString(out), nil
}

// sendRequest performs pm.sendRequest synchronously and returns a resolved
// Promise carrying the response object.
func (r *scriptRuntime) sendRequest(call goja.FunctionCall) goja.Value {
	input := call.Argument(0)
	method, target := "GET", ""
	headers := http.Header{}
	body := ""
	parseInput := func(v goja.Value) {
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return
		}
		if s, ok := v.Export().(string); ok {
			target = s
			return
		}
		obj, ok := v.(*goja.Object)
		if !ok {
			return
		}
		if u := obj.Get("url"); u != nil && !goja.IsUndefined(u) {
			target = valueString(u)
		}
		if m := obj.Get("method"); m != nil && !goja.IsUndefined(m) {
			method = strings.ToUpper(strings.TrimSpace(valueString(m)))
		}
		for _, key := range []string{"header", "headers"} {
			if h := obj.Get(key); h != nil && !goja.IsUndefined(h) && !goja.IsNull(h) {
				if ho, ok := h.(*goja.Object); ok {
					for _, k := range ho.Keys() {
						headers.Set(k, valueString(ho.Get(k)))
					}
				}
			}
		}
		if b := obj.Get("body"); b != nil && !goja.IsUndefined(b) && !goja.IsNull(b) {
			if s, ok := b.Export().(string); ok {
				body = s
			} else if bo, ok := b.(*goja.Object); ok {
				if raw := bo.Get("raw"); raw != nil && !goja.IsUndefined(raw) {
					body = valueString(raw)
				}
				if m := bo.Get("mode"); m != nil && !goja.IsUndefined(m) && strings.EqualFold(valueString(m), "urlencoded") {
					if form := bo.Get("urlencoded"); form != nil && !goja.IsUndefined(form) {
						values := url.Values{}
						if arr, ok := form.Export().([]interface{}); ok {
							for _, item := range arr {
								if mm, ok := item.(map[string]interface{}); ok {
									k, _ := mm["key"].(string)
									v, _ := mm["value"].(string)
									if k != "" {
										values.Add(k, v)
									}
								}
							}
						}
						body = values.Encode()
						if headers.Get("Content-Type") == "" {
							headers.Set("Content-Type", "application/x-www-form-urlencoded")
						}
					}
				}
			}
		}
	}
	parseInput(input)
	fail := func(msg string) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(1)); ok {
			_, _ = cb(goja.Undefined(), r.vm.ToValue(msg), goja.Null())
		}
		promise, _, reject := r.vm.NewPromise()
		_ = reject(msg)
		return r.vm.ToValue(promise)
	}
	if strings.TrimSpace(target) == "" {
		return fail("pm.sendRequest 需要 URL")
	}
	if strings.HasPrefix(target, "/") || !strings.Contains(target, "://") {
		target = "http://" + strings.TrimPrefix(target, "//")
	}
	httpReq, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		return fail(err.Error())
	}
	for k, vals := range headers {
		for _, v := range vals {
			httpReq.Header.Add(k, v)
		}
	}
	start := time.Now()
	client := &http.Client{Timeout: 10 * time.Second}
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return fail(err.Error())
	}
	defer httpResp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(httpResp.Body, 5<<20))
	if readErr != nil {
		return fail(readErr.Error())
	}
	respObj := r.vm.NewObject()
	_ = respObj.Set("code", httpResp.StatusCode)
	_ = respObj.Set("status", httpResp.Status)
	_ = respObj.Set("responseTime", time.Since(start).Milliseconds())
	headerObj := r.vm.NewObject()
	_ = headerObj.Set("get", func(c goja.FunctionCall) goja.Value {
		name := argumentString(c, 0)
		if v := httpResp.Header.Get(name); v != "" {
			return r.vm.ToValue(v)
		}
		return goja.Null()
	})
	_ = headerObj.Set("all", func(goja.FunctionCall) goja.Value {
		obj := r.vm.NewObject()
		for k, vals := range httpResp.Header {
			_ = obj.Set(k, strings.Join(vals, ", "))
		}
		return obj
	})
	_ = respObj.Set("headers", headerObj)
	_ = respObj.Set("text", func(goja.FunctionCall) goja.Value { return r.vm.ToValue(string(data)) })
	_ = respObj.Set("json", func(goja.FunctionCall) goja.Value {
		var v interface{}
		if err := json.Unmarshal(data, &v); err != nil {
			panic(r.vm.NewGoError(fmt.Errorf("子请求响应不是有效的 JSON: %v", err)))
		}
		return r.vm.ToValue(v)
	})
	if cb, ok := goja.AssertFunction(call.Argument(1)); ok {
		_, _ = cb(goja.Undefined(), goja.Null(), respObj)
	}
	promise, resolve, _ := r.vm.NewPromise()
	_ = resolve(respObj)
	return r.vm.ToValue(promise)
}

// xmlToAny converts XML into nested maps/slices ("_attr" for attributes,
// "#text" for text on elements with children).
func xmlToAny(raw string) (any, error) {
	type frame struct {
		name string
		node map[string]any
		text strings.Builder
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	var stack []*frame
	var root any
	attach := func(parent *frame, name string, value any) {
		if existing, ok := parent.node[name]; ok {
			if arr, ok := existing.([]any); ok {
				parent.node[name] = append(arr, value)
			} else {
				parent.node[name] = []any{existing, value}
			}
			return
		}
		parent.node[name] = value
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			node := map[string]any{}
			for _, a := range t.Attr {
				node["_"+a.Name.Local] = a.Value
			}
			stack = append(stack, &frame{name: t.Name.Local, node: node})
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			text := strings.TrimSpace(top.text.String())
			var value any
			if len(top.node) == 0 {
				value = text
			} else {
				if text != "" {
					top.node["#text"] = text
				}
				value = top.node
			}
			if len(stack) == 0 {
				root = map[string]any{top.name: value}
			} else {
				attach(stack[len(stack)-1], top.name, value)
			}
		}
	}
	return root, nil
}

// jsonToXML renders a nested map/slice back to XML text.
func jsonToXML(v any) string {
	var b strings.Builder
	var write func(name string, val any)
	escape := func(s string) string {
		var buf bytes.Buffer
		_ = xml.EscapeText(&buf, []byte(s))
		return buf.String()
	}
	write = func(name string, val any) {
		switch t := val.(type) {
		case []any:
			for _, item := range t {
				write(name, item)
			}
		case map[string]any:
			b.WriteString("<" + name)
			var childKeys []string
			for k := range t {
				if strings.HasPrefix(k, "_") {
					b.WriteString(" " + k[1:] + `="` + escape(fmt.Sprint(t[k])) + `"`)
				} else if k != "#text" {
					childKeys = append(childKeys, k)
				}
			}
			if len(childKeys) == 0 && t["#text"] == nil {
				b.WriteString("/>")
				return
			}
			b.WriteString(">")
			if text, ok := t["#text"]; ok {
				b.WriteString(escape(fmt.Sprint(text)))
			}
			for _, k := range childKeys {
				write(k, t[k])
			}
			b.WriteString("</" + name + ">")
		default:
			b.WriteString("<" + name + ">" + escape(fmt.Sprint(val)) + "</" + name + ">")
		}
	}
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			write(k, child)
		}
	}
	return b.String()
}

// Global helper functions exposed to scripts.
func (r *scriptRuntime) installHelpers() {
	global := r.vm.GlobalObject()
	if global == nil {
		return
	}
	_ = global.Set("__base64EncodeBytes", func(call goja.FunctionCall) goja.Value {
		if arr, ok := call.Argument(0).Export().([]interface{}); ok {
			buf := make([]byte, 0, len(arr))
			for _, item := range arr {
				if n, ok := item.(int64); ok {
					buf = append(buf, byte(n))
				}
			}
			return r.vm.ToValue(base64.StdEncoding.EncodeToString(buf))
		}
		return r.vm.ToValue("")
	})
	_ = global.Set("__base64DecodeBytes", func(call goja.FunctionCall) goja.Value {
		data, _ := base64.StdEncoding.DecodeString(argumentString(call, 0))
		out := make([]any, len(data))
		for i, b := range data {
			out[i] = int64(b)
		}
		return r.vm.ToValue(out)
	})
	_ = global.Set("base64", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(base64.StdEncoding.EncodeToString([]byte(argumentString(call, 0))))
	})
	_ = global.Set("unbase64", func(call goja.FunctionCall) goja.Value {
		data, err := base64.StdEncoding.DecodeString(argumentString(call, 0))
		if err != nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(string(data))
	})
	_ = global.Set("md5", func(call goja.FunctionCall) goja.Value {
		sum := md5.Sum([]byte(argumentString(call, 0)))
		return r.vm.ToValue(hex.EncodeToString(sum[:]))
	})
	_ = global.Set("lower", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(strings.ToLower(argumentString(call, 0)))
	})
	_ = global.Set("length", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(int64(len([]rune(argumentString(call, 0)))))
	})
	_ = global.Set("substr", func(call goja.FunctionCall) goja.Value {
		runes := []rune(argumentString(call, 0))
		start := 0
		if n, ok := call.Argument(1).Export().(int64); ok {
			start = int(n)
		}
		if start < 0 {
			start = 0
		}
		if start > len(runes) {
			start = len(runes)
		}
		end := len(runes)
		if n, ok := call.Argument(2).Export().(int64); ok && start+int(n) < end {
			end = start + int(n)
		}
		return r.vm.ToValue(string(runes[start:end]))
	})
	_ = global.Set("concat", func(call goja.FunctionCall) goja.Value {
		var b strings.Builder
		for _, arg := range call.Arguments {
			b.WriteString(valueString(arg))
		}
		return r.vm.ToValue(b.String())
	})
	cryptoObj := r.vm.NewObject()
	_ = cryptoObj.Set("getRandomValues", func(call goja.FunctionCall) goja.Value {
		val := call.Argument(0)
		obj := val.ToObject(r.vm)
		n := int(obj.Get("length").ToInteger())
		buf := make([]byte, n)
		_, _ = rand.Read(buf)
		for i := 0; i < n; i++ {
			_ = obj.Set(strconv.Itoa(i), int64(buf[i]))
		}
		return val
	})
	_ = global.Set("crypto", cryptoObj)
	_ = global.Set("xml2Json", func(call goja.FunctionCall) goja.Value {
		raw := argumentString(call, 0)
		val, err := xmlToAny(raw)
		if err != nil {
			panic(r.vm.NewGoError(err))
		}
		return r.vm.ToValue(val)
	})
	_ = global.Set("json2Xml", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(jsonToXML(call.Argument(0).Export()))
	})
}
