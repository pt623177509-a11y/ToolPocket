package vivaapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/script"
	"toolpocket/internal/store"
)

// execVars is the variable state of one send: temporary variables live for
// this run, while environment and global updates are written to the workspace.
type execVars struct {
	m             *model
	temp          map[string]string
	envDirty      bool
	globDirty     bool
	vault         map[string]string
	visualization string
}

func newExecVars(m *model) *execVars {
	return &execVars{m: m, temp: map[string]string{}, vault: map[string]string{}}
}

// Unset implements script.ScopeExt.
func (v *execVars) Unset(scope, key string) {
	switch scope {
	case "environment":
		if env := v.m.ws.ActiveEnvironment(); env != nil {
			kept := env.Vars[:0]
			for _, item := range env.Vars {
				if item.Key != key {
					kept = append(kept, item)
				}
			}
			env.Vars = kept
			v.envDirty = true
		}
	case "globals":
		kept := v.m.ws.Globals[:0]
		for _, item := range v.m.ws.Globals {
			if item.Key != key {
				kept = append(kept, item)
			}
		}
		v.m.ws.Globals = kept
		v.globDirty = true
	default:
		delete(v.temp, key)
	}
}

// Keys implements script.ScopeExt.
func (v *execVars) Keys(scope string) map[string]string {
	out := map[string]string{}
	switch scope {
	case "environment":
		if env := v.m.ws.ActiveEnvironment(); env != nil {
			for _, item := range env.Vars {
				if item.Enabled {
					out[item.Key] = item.Value
				}
			}
		}
	case "globals":
		for _, item := range v.m.ws.Globals {
			if item.Enabled {
				out[item.Key] = item.Value
			}
		}
	default:
		for k, val := range v.temp {
			out[k] = val
		}
	}
	return out
}

// Get implements script.Scope.
func (v *execVars) Get(scope, key string) (string, bool) {
	if key == "" {
		return "", false
	}
	switch scope {
	case "variables", "temporary":
		val, ok := v.temp[key]
		return val, ok
	case "environment":
		if env := v.m.ws.ActiveEnvironment(); env != nil {
			for i := range env.Vars {
				if env.Vars[i].Enabled && env.Vars[i].Key == key {
					return env.Vars[i].Value, true
				}
			}
		}
	case "globals":
		for i := range v.m.ws.Globals {
			if v.m.ws.Globals[i].Enabled && v.m.ws.Globals[i].Key == key {
				return v.m.ws.Globals[i].Value, true
			}
		}
	}
	return "", false
}

// Set implements script.Scope.
func (v *execVars) Set(scope, key, value string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	switch scope {
	case "environment":
		env := v.m.ws.ActiveEnvironment()
		if env == nil {
			v.m.ws.Environments = append(v.m.ws.Environments, store.Environment{ID: store.NewID("env"), Name: "默认环境"})
			env = &v.m.ws.Environments[len(v.m.ws.Environments)-1]
			v.m.ws.ActiveEnvID = env.ID
		}
		upsertVar(&env.Vars, key, value)
		v.envDirty = true
	case "globals":
		upsertVar(&v.m.ws.Globals, key, value)
		v.globDirty = true
	default:
		v.temp[key] = value
	}
}

func upsertVar(vars *[]store.Var, key, value string) {
	for i := range *vars {
		if (*vars)[i].Key == key {
			(*vars)[i].Value = value
			(*vars)[i].Enabled = true
			return
		}
	}
	*vars = append(*vars, store.Var{ID: store.NewID("var"), Key: key, Value: value, Enabled: true})
}

func (m *model) resolverWithVars(vars *execVars) *httpclient.Resolver {
	var envVars []store.Var
	if env := m.ws.ActiveEnvironment(); env != nil {
		envVars = env.Vars
	}
	r := httpclient.NewResolver(envVars, m.ws.Globals)
	if vars != nil && len(vars.temp) > 0 {
		r.Temp = make(map[string]string, len(vars.temp))
		for k, val := range vars.temp {
			r.Temp[k] = val
		}
	}
	return r
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func opDisplayName(name, fallback string) string {
	if strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return fallback
}

// runPreOps executes the enabled pre-operations in order. setVar steps evaluate
// their values against the variables known so far; scripts get a copy of the
// request (method, url, headers) and may change it.
func (m *model) runPreOps(req store.Request, vars *execVars) (store.Request, []string, error) {
	var logs []string
	for i := range req.PreOps {
		op := &req.PreOps[i]
		if !op.Enabled {
			continue
		}
		switch op.Kind {
		case store.PreOpSetVar:
			r := m.resolverWithVars(vars)
			for _, kv := range op.Vars {
				key := strings.TrimSpace(kv.Key)
				if !kv.Enabled || key == "" {
					continue
				}
				val := r.Resolve(kv.Value)
				vars.Set("variables", key, val)
				r = m.resolverWithVars(vars)
			}
		case store.PreOpScript:
			headers := make([]script.Header, 0, len(req.Headers))
			for _, kv := range req.Headers {
				if kv.Enabled && kv.Key != "" {
					headers = append(headers, script.Header{Key: kv.Key, Value: kv.Value})
				}
			}
			out := script.RunPre(op.Script, script.PreInput{Method: req.Method, URL: req.URL, Headers: headers, Vault: vars.vault}, vars)
			logs = append(logs, out.Logs...)
			if out.Err != nil {
				return req, logs, fmt.Errorf("%s: %v", opDisplayName(op.Name, "前置脚本"), out.Err)
			}
			req.Method = out.Method
			req.URL = out.URL
			req.Headers = make([]store.KV, 0, len(out.Headers))
			for _, h := range out.Headers {
				req.Headers = append(req.Headers, store.KV{ID: store.NewID("kv"), Key: h.Key, Value: h.Value, Enabled: true})
			}
		}
	}
	return req, logs, nil
}

// assertionResult is one assertion's outcome shown in the response "测试" tab.
type assertionResult struct {
	Name     string
	Passed   bool
	Message  string
	Expected string
	Actual   string
}

// extractResult is one extraction step's outcome.
type extractResult struct {
	Source     string
	Expression string
	VarName    string
	Scope      string
	Value      string
	OK         bool
	Message    string
}

// runPostOps executes the enabled post-operations in order against resp.
func (m *model) runPostOps(ops []store.PostOperation, resp *httpclient.Response, vars *execVars) ([]assertionResult, []extractResult, []string, []string) {
	var assertions []assertionResult
	var extracts []extractResult
	var logs []string
	var scriptErrors []string
	for i := range ops {
		op := ops[i]
		if !op.Enabled {
			continue
		}
		switch op.Kind {
		case store.PostOpAssert:
			assertions = append(assertions, evaluateAssertion(op, resp))
		case store.PostOpExtract:
			extracts = append(extracts, m.evaluateExtract(op, resp, vars))
		case store.PostOpScript:
			out := script.RunPostWithVault(op.Script, responseForScript(resp), vars, vars.vault)
			logs = append(logs, out.Logs...)
			for _, a := range out.Assertions {
				assertions = append(assertions, assertionResult{Name: a.Name, Passed: a.Passed, Message: a.Message})
			}
			if out.Visualization != "" {
				vars.visualization = out.Visualization
			}
			if out.Err != nil {
				scriptErrors = append(scriptErrors, fmt.Sprintf("%s: %v", opDisplayName(op.Name, "后置脚本"), out.Err))
			}
		}
	}
	return assertions, extracts, logs, scriptErrors
}

func responseForScript(resp *httpclient.Response) script.Response {
	headers := make([]script.Header, 0, len(resp.Headers))
	for _, h := range resp.Headers {
		headers = append(headers, script.Header{Key: h[0], Value: h[1]})
	}
	cookies := make([]string, 0, len(resp.Cookies))
	for _, c := range resp.Cookies {
		cookies = append(cookies, c.Name+"="+c.Value)
	}
	return script.Response{
		Code:       resp.StatusCode,
		Status:     resp.Status,
		Headers:    headers,
		Body:       string(resp.Body),
		DurationMs: resp.Duration.Milliseconds(),
		Cookies:    cookies,
	}
}

func operatorLabel(op string) string {
	switch op {
	case "notEquals":
		return "不等于"
	case "contains":
		return "包含"
	case "notContains":
		return "不包含"
	case "exists":
		return "存在"
	case "notExists":
		return "不存在"
	case "lessThan":
		return "小于"
	case "greaterThan":
		return "大于"
	default:
		return "等于"
	}
}

func evaluateAssertion(op store.PostOperation, resp *httpclient.Response) assertionResult {
	subject := op.Subject
	if subject == "" {
		subject = "status"
	}
	operator := op.Operator
	if operator == "" {
		operator = "equals"
	}
	var actual string
	exists := true
	var subjectDesc string
	missingMessage := ""
	switch subject {
	case "status":
		actual = strconv.Itoa(resp.StatusCode)
		subjectDesc = "状态码"
	case "json":
		path := strings.TrimSpace(op.Expression)
		subjectDesc = "JSON " + path
		val, ok := jsonPathGet(resp.Body, path)
		exists = ok
		if ok {
			actual = stringifyJSONValue(val)
		} else {
			missingMessage = fmt.Sprintf("未找到 JSON 路径 %q", path)
		}
	case "header":
		name := strings.TrimSpace(op.Expression)
		subjectDesc = "响应头 " + name
		found := false
		for _, h := range resp.Headers {
			if strings.EqualFold(h[0], name) {
				actual = h[1]
				found = true
				break
			}
		}
		exists = found
		if !found {
			missingMessage = fmt.Sprintf("未找到响应头 %q", name)
		}
	case "body":
		actual = string(resp.Body)
		subjectDesc = "响应文本"
	case "responseTime":
		actual = strconv.FormatInt(resp.Duration.Milliseconds(), 10)
		subjectDesc = "响应耗时"
	default:
		exists = false
		subjectDesc = subject
		missingMessage = "未知断言对象"
	}
	expected := op.Expected
	passed := false
	message := ""
	switch operator {
	case "exists":
		passed = exists
	case "notExists":
		passed = !exists
	case "equals":
		passed = exists && actual == expected
	case "notEquals":
		passed = exists && actual != expected
	case "contains":
		passed = exists && strings.Contains(actual, expected)
	case "notContains":
		passed = exists && !strings.Contains(actual, expected)
	case "lessThan", "greaterThan":
		a, errA := strconv.ParseFloat(strings.TrimSpace(actual), 64)
		e, errE := strconv.ParseFloat(strings.TrimSpace(expected), 64)
		if !exists {
			passed = false
		} else if errA != nil || errE != nil {
			passed = false
			message = fmt.Sprintf("无法按数字比较：实际 %q，期望 %q", actual, expected)
		} else if operator == "lessThan" {
			passed = a < e
		} else {
			passed = a > e
		}
	default:
		passed = false
		message = "未知比较方式：" + operator
	}
	name := strings.TrimSpace(op.Name)
	if name == "" {
		if operator == "exists" || operator == "notExists" {
			name = subjectDesc + " " + operatorLabel(operator)
		} else {
			name = subjectDesc + " " + operatorLabel(operator) + " " + expected
		}
	}
	if !passed && message == "" {
		if !exists && missingMessage != "" {
			message = missingMessage
		} else {
			message = fmt.Sprintf("期望%s，实际为 %q", operatorLabel(operator)+" "+expected, actual)
		}
	}
	return assertionResult{Name: name, Passed: passed, Message: message, Expected: expected, Actual: actual}
}

func scopeLabel(scope string) string {
	switch scope {
	case "globals":
		return "全局变量"
	case "temporary":
		return "临时变量"
	default:
		return "环境变量"
	}
}

func (m *model) evaluateExtract(op store.PostOperation, resp *httpclient.Response, vars *execVars) extractResult {
	source := op.Source
	if source == "" {
		source = "json"
	}
	scope := op.Scope
	if scope == "" {
		scope = "environment"
	}
	expr := strings.TrimSpace(op.Expression)
	name := strings.TrimSpace(op.VarName)
	res := extractResult{Source: source, Expression: expr, VarName: name, Scope: scope}
	if name == "" {
		res.Message = "未填写变量名"
		return res
	}
	var value string
	ok := true
	msg := ""
	switch source {
	case "json":
		v, found := jsonPathGet(resp.Body, expr)
		if !found {
			ok = false
			msg = fmt.Sprintf("JSON 路径 %q 不存在", expr)
		} else {
			value = stringifyJSONValue(v)
		}
	case "header":
		found := false
		for _, h := range resp.Headers {
			if strings.EqualFold(h[0], expr) {
				value = h[1]
				found = true
				break
			}
		}
		if !found {
			ok = false
			msg = fmt.Sprintf("未找到响应头 %q", expr)
		}
	case "status":
		value = strconv.Itoa(resp.StatusCode)
	case "regex":
		re, err := regexp.Compile(expr)
		if err != nil {
			ok = false
			msg = "正则表达式无效：" + err.Error()
		} else if match := re.FindStringSubmatch(string(resp.Body)); match == nil {
			ok = false
			msg = "正则没有匹配到内容"
		} else if len(match) > 1 {
			value = match[1]
		} else {
			value = match[0]
		}
	default:
		ok = false
		msg = "未知提取来源"
	}
	if !ok {
		res.Message = msg
		return res
	}
	scopeName := "variables"
	switch scope {
	case "environment":
		scopeName = "environment"
	case "globals":
		scopeName = "globals"
	}
	vars.Set(scopeName, name, value)
	res.Value = value
	res.OK = true
	return res
}

func stringifyJSONValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return "null"
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

// jsonPathGet reads a value from JSON with a simple path such as "data.token",
// "$.data.items[0].id" or "items.0.id".
func jsonPathGet(body []byte, path string) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, false
	}
	tokens, ok := parseJSONPath(path)
	if !ok {
		return nil, false
	}
	cur := root
	for _, tok := range tokens {
		switch t := tok.(type) {
		case string:
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			v, exists := m[t]
			if !exists {
				return nil, false
			}
			cur = v
		case int:
			arr, ok := cur.([]any)
			if !ok || t < 0 || t >= len(arr) {
				return nil, false
			}
			cur = arr[t]
		}
	}
	return cur, true
}

func parseJSONPath(path string) ([]any, bool) {
	p := strings.TrimSpace(path)
	p = strings.TrimPrefix(p, "$")
	p = strings.TrimPrefix(p, ".")
	var tokens []any
	for len(p) > 0 {
		if p[0] == '[' {
			end := strings.IndexByte(p, ']')
			if end < 0 {
				return nil, false
			}
			inner := strings.TrimSpace(p[1:end])
			if len(inner) >= 2 && (inner[0] == '"' || inner[0] == '\'') && inner[len(inner)-1] == inner[0] {
				tokens = append(tokens, inner[1:len(inner)-1])
			} else {
				idx, err := strconv.Atoi(inner)
				if err != nil {
					return nil, false
				}
				tokens = append(tokens, idx)
			}
			p = p[end+1:]
			p = strings.TrimPrefix(p, ".")
			continue
		}
		end := len(p)
		if dot := strings.IndexByte(p, '.'); dot >= 0 && dot < end {
			end = dot
		}
		if bracket := strings.IndexByte(p, '['); bracket >= 0 && bracket < end {
			end = bracket
		}
		seg := p[:end]
		if seg != "" {
			if idx, err := strconv.Atoi(seg); err == nil {
				tokens = append(tokens, idx)
			} else {
				tokens = append(tokens, seg)
			}
		}
		p = p[end:]
		p = strings.TrimPrefix(p, ".")
	}
	return tokens, true
}
