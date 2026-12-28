package importer

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"toolpocket/internal/store"
)

// MaxInputBytes caps one imported document and one generated request set.
const MaxInputBytes = 32 << 20

// Conversion budgets keep hostile or accidentally huge specifications bounded.
const (
	maxJSONDepth = 1024
	maxDepth     = 256
	maxNodes     = 10000
	maxRows      = 100000
)

// Format names one supported import format.
type Format string

// Kind is an alias for Format, matching common importer terminology.
type Kind = Format

const (
	FormatUnknown      Format = "unknown"
	FormatNativeModule Format = NativeFormat
	FormatProject      Format = ProjectFormat
	FormatWorkspace    Format = "vivaapi.workspace"
	FormatPostman      Format = "postman"
	FormatSwagger      Format = "swagger"
	FormatOpenAPI      Format = "openapi"
	FormatHAR          Format = "har"

	KindUnknown      = FormatUnknown
	KindNativeModule = FormatNativeModule
	KindProject      = FormatProject
	KindWorkspace    = FormatWorkspace
	KindPostman      = FormatPostman
	KindSwagger      = FormatSwagger
	KindOpenAPI      = FormatOpenAPI
	KindHAR          = FormatHAR
)

// Warning is a compatibility notice that does not block importing. Code is a
// stable identifier; Path is a structural JSON path that never contains source
// values; Message is a short Chinese explanation for display.
type Warning struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Message string `json:"message,omitempty"`
}

// ParseError is returned when a document cannot be imported. It is safe to
// show or log: Code and Path contain no user-supplied values or credentials.
type ParseError struct {
	Code    string
	Path    string
	Message string
}

func (e *ParseError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Path
}

var warningMessages = map[string]string{
	"openapi_review":                       "接口按请求模板生成，Schema 约束、响应与文档说明未导入，请核对后再发送。",
	"openapi_selection":                    "存在多个可选定义，已选用第一项。",
	"openapi_nonstandard_path":             "路径不是以 / 开头，已按原样保留，请确认目标地址。",
	"openapi_empty_server":                 "第一个 server 地址为空，请求地址保持相对路径。",
	"openapi_schema_incomplete":            "Schema 引用的定义缺失，已用 null 示例占位。",
	"openapi_schema_choice":                "Schema 使用了 oneOf/anyOf，已采用第一个分支生成示例。",
	"openapi_path_variable_requires_value": "路径参数已转为 {{变量}}，导入结果不保存变量默认值，请在环境中补充。",
	"path_variables_unresolved":            "路径中存在未解析的 {变量}，请手动修正。",
	"metadata_omitted":                     "部分元数据未导入。",
	"local_file_references":                "存在本地文件引用，导入不会读取文件，请发送前选择文件。",
	"form_metadata_omitted":                "表单字段的附加元数据未导入。",
	"har_response_omitted":                 "HAR 中的响应、缓存与耗时信息未导入。",
	"har_cookies_omitted":                  "HAR 的 cookies 列表未转换为请求头，请手动补充 Cookie。",
	"scripts_omitted":                      "脚本未导入。",
	"examples_omitted":                     "响应示例未导入。",
	"variables_omitted":                    "集合变量未导入。",
	"dynamic_variables_unsupported":        "动态变量可能无法解析，请检查。",
	"postman_v20_compatibility":            "Postman v2.0 集合按兼容模式导入，字符串请求头和对象形式的认证已转换，建议升级为 v2.1。",
}

var errorMessages = map[string]string{
	"invalid_json":          "不是有效的 JSON 文档",
	"invalid_structure":     "JSON 结构不符合该格式要求",
	"invalid_source_url":    "文档来源 URL 无效",
	"ambiguous_format":      "文档同时符合多种导入格式，无法确定",
	"unsupported_format":    "不支持该导入格式",
	"unknown_format":        "无法识别导入格式",
	"unsupported_version":   "不支持该规范版本",
	"unsupported_reference": "仅支持本地 JSON 引用（#/...），且引用不能缺失或循环",
	"unsupported_auth":      "不支持该认证定义",
	"unsupported_parameter": "不支持该参数写法",
	"unsupported_body":      "不支持该请求体写法",
	"limit_exceeded":        "文档层级、条目数或展开后的内容超出上限",
	"input_too_large":       "文档大小超出上限",
	"invalid_auth":          "认证定义无效",
	"invalid_curl":          "cURL 命令无效",
}

func newParseError(code, path string) *ParseError {
	return &ParseError{Code: code, Path: path, Message: errorMessages[code]}
}

func fail(code, path string) {
	panic(newParseError(code, path))
}

func recoverParse(fn func()) (err error) {
	defer func() {
		if p := recover(); p != nil {
			if pe, ok := p.(*ParseError); ok {
				err = pe
				return
			}
			panic(p)
		}
	}()
	fn()
	return nil
}

// Options controls Swagger/OpenAPI URL construction. Other formats keep their
// recorded URLs. Parsing never accesses the network; DocumentURL is only used
// to resolve relative server URLs, never fetched.
type Options struct {
	// AddHost prefixes requests with the first server's scheme and host.
	AddHost bool
	// AddBasePath prefixes requests with the first server's base path.
	AddBasePath bool
	// DocumentURL is the http(s) URL the document came from. It resolves
	// relative servers and supplies the scheme for Swagger documents.
	DocumentURL string
}

// DefaultOptions returns the same defaults as Parse: include host and base path.
func DefaultOptions() Options {
	return Options{AddHost: true, AddBasePath: true}
}

// Result is the unified output of ParseWithOptions. Modules is always
// populated for module-shaped inputs; project imports also fill Project,
// Environments and Globals. On error Result is zero.
type Result struct {
	Format       Format
	Version      string
	Modules      []store.Module
	Project      *store.Project
	Environments []store.Environment
	Globals      []store.Var
	Warnings     []Warning
}

// Detect identifies the document format. It returns FormatUnknown for invalid
// JSON, ambiguous signatures, unsupported formats or oversized input.
func Detect(data []byte) Format {
	if len(data) > MaxInputBytes {
		return FormatUnknown
	}
	root, err := readObjectDocument(data)
	if err != nil {
		return FormatUnknown
	}
	format, idErr := identifyFormat(root)
	if idErr != nil {
		return FormatUnknown
	}
	return format
}

// Parse imports a document with DefaultOptions.
func Parse(data []byte) (Result, error) {
	return ParseWithOptions(data, DefaultOptions())
}

// ParseWithOptions imports any supported format with bounded, offline parsing.
// It never executes scripts, reads referenced local files or makes requests.
func ParseWithOptions(data []byte, opts Options) (result Result, err error) {
	err = recoverParse(func() {
		trimmed := cleanDocument(data)
		if len(data) > MaxInputBytes || len(trimmed) > MaxInputBytes {
			fail("input_too_large", "$")
		}
		root := parseRootObject(trimmed)
		format, idErr := identifyFormat(root)
		if idErr != nil {
			if pe, ok := idErr.(*ParseError); ok {
				fail(pe.Code, pe.Path)
			}
			fail("unknown_format", "$")
		}
		result.Format = format
		ctx := newParseCtx()
		switch format {
		case FormatSwagger, FormatOpenAPI:
			version := ""
			if format == FormatSwagger {
				version = "2.0"
			} else if s, ok := root["openapi"].(string); ok {
				version = s
			}
			result.Version = version
			mod, warnings := convertOpenAPI(root, format, opts, ctx)
			result.Modules = []store.Module{mod}
			result.Warnings = finalizeWarnings(ctx, warnings)
		case FormatHAR:
			result.Version = "1.2"
			mod, warnings := convertHAR(root, ctx)
			result.Modules = []store.Module{mod}
			result.Warnings = finalizeWarnings(ctx, warnings)
		case FormatPostman:
			mod, warnings := convertPostmanDocument(trimmed, root, ctx)
			result.Version = postmanVersion(root)
			result.Modules = []store.Module{mod}
			result.Warnings = finalizeWarnings(ctx, warnings)
		case FormatNativeModule, FormatWorkspace:
			mods, ierr := ImportNative(trimmed)
			if ierr != nil {
				fail("invalid_structure", "$")
			}
			result.Modules = mods
		case FormatProject:
			proj, envs, globals, ierr := ImportProject(trimmed)
			if ierr != nil {
				fail("invalid_structure", "$")
			}
			result.Version = strconv.Itoa(store.Version)
			result.Project = &proj
			result.Modules = proj.Modules
			result.Environments = envs
			result.Globals = globals
		default:
			fail("unknown_format", "$")
		}
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

// ImportOpenAPI imports an OpenAPI 3.0/3.1 or Swagger 2.0 JSON document.
// Options applies exactly as given (use DefaultOptions for absolute URLs).
func ImportOpenAPI(data []byte, opts Options) (mod store.Module, warnings []Warning, err error) {
	err = recoverParse(func() {
		trimmed := cleanDocument(data)
		if len(data) > MaxInputBytes || len(trimmed) > MaxInputBytes {
			fail("input_too_large", "$")
		}
		root := parseRootObject(trimmed)
		format, idErr := identifyFormat(root)
		if idErr != nil {
			if pe, ok := idErr.(*ParseError); ok {
				fail(pe.Code, pe.Path)
			}
			fail("unknown_format", "$")
		}
		if format != FormatSwagger && format != FormatOpenAPI {
			fail("unknown_format", "$")
		}
		ctx := newParseCtx()
		m, w := convertOpenAPI(root, format, opts, ctx)
		mod, warnings = m, finalizeWarnings(ctx, w)
	})
	if err != nil {
		return store.Module{}, nil, err
	}
	return mod, warnings, nil
}

// ImportHAR imports a HAR 1.2 document into a module of request items.
func ImportHAR(data []byte) (mod store.Module, warnings []Warning, err error) {
	err = recoverParse(func() {
		trimmed := cleanDocument(data)
		if len(data) > MaxInputBytes || len(trimmed) > MaxInputBytes {
			fail("input_too_large", "$")
		}
		root := parseRootObject(trimmed)
		ctx := newParseCtx()
		m, w := convertHAR(root, ctx)
		mod, warnings = m, finalizeWarnings(ctx, w)
	})
	if err != nil {
		return store.Module{}, nil, err
	}
	return mod, warnings, nil
}

// ImportPostmanWithWarnings parses a Postman v2.0/v2.1 collection and returns
// compatibility notices. ImportPostman remains the compatibility entry point
// without warnings.
func ImportPostmanWithWarnings(data []byte) (mod store.Module, warnings []Warning, err error) {
	err = recoverParse(func() {
		trimmed := cleanDocument(data)
		if len(data) > MaxInputBytes || len(trimmed) > MaxInputBytes {
			fail("input_too_large", "$")
		}
		root := parseRootObject(trimmed)
		format, idErr := identifyFormat(root)
		if idErr != nil {
			if pe, ok := idErr.(*ParseError); ok {
				fail(pe.Code, pe.Path)
			}
			fail("unknown_format", "$")
		}
		if format != FormatPostman {
			fail("unknown_format", "$")
		}
		ctx := newParseCtx()
		m, w := convertPostmanDocument(trimmed, root, ctx)
		mod, warnings = m, finalizeWarnings(ctx, w)
	})
	if err != nil {
		return store.Module{}, nil, err
	}
	return mod, warnings, nil
}

func cleanDocument(data []byte) []byte {
	s := bytes.TrimSpace(data)
	s = bytes.TrimPrefix(s, []byte("\xef\xbb\xbf"))
	return bytes.TrimSpace(s)
}

func parseRootObject(data []byte) map[string]any {
	if !utf8.Valid(data) {
		fail("invalid_json", "$")
	}
	v, perr := decodeJSONValue(data)
	if perr != nil {
		panic(perr)
	}
	return obj(v, "$")
}

func readObjectDocument(data []byte) (map[string]any, *ParseError) {
	trimmed := cleanDocument(data)
	if !utf8.Valid(trimmed) {
		return nil, newParseError("invalid_json", "$")
	}
	v, err := decodeJSONValue(trimmed)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, newParseError("invalid_structure", "$")
	}
	return m, nil
}

// decodeJSONValue reads one JSON value with duplicate-key rejection, a depth
// limit and number preservation. Any extra trailing token is rejected.
func decodeJSONValue(data []byte) (any, *ParseError) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var walk func(depth int) (any, *ParseError)
	walk = func(depth int) (any, *ParseError) {
		if depth > maxJSONDepth {
			return nil, newParseError("limit_exceeded", "$")
		}
		tok, err := d.Token()
		if err != nil {
			return nil, newParseError("invalid_json", "$")
		}
		if delim, ok := tok.(json.Delim); ok {
			switch delim {
			case '{':
				m := map[string]any{}
				for d.More() {
					keyTok, err := d.Token()
					if err != nil {
						return nil, newParseError("invalid_json", "$")
					}
					key, ok := keyTok.(string)
					if !ok {
						return nil, newParseError("invalid_json", "$")
					}
					if _, dup := m[key]; dup {
						return nil, newParseError("invalid_json", "$")
					}
					val, perr := walk(depth + 1)
					if perr != nil {
						return nil, perr
					}
					m[key] = val
				}
				end, err := d.Token()
				if err != nil || end != json.Delim('}') {
					return nil, newParseError("invalid_json", "$")
				}
				return m, nil
			case '[':
				items := []any{}
				for d.More() {
					val, perr := walk(depth + 1)
					if perr != nil {
						return nil, perr
					}
					items = append(items, val)
				}
				end, err := d.Token()
				if err != nil || end != json.Delim(']') {
					return nil, newParseError("invalid_json", "$")
				}
				return items, nil
			default:
				return nil, newParseError("invalid_json", "$")
			}
		}
		return tok, nil
	}
	value, perr := walk(0)
	if perr != nil {
		return nil, perr
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, newParseError("invalid_json", "$")
	}
	return value, nil
}

func decodeEmbeddedJSON(text, path string) any {
	if !utf8.ValidString(text) {
		fail("invalid_json", path)
	}
	v, err := decodeJSONValue([]byte(text))
	if err != nil {
		fail(err.Code, path)
	}
	return v
}

type parseCtx struct {
	warnings []Warning
	seen     map[Warning]bool
	nodes    int
	rows     int
}

func newParseCtx() *parseCtx {
	return &parseCtx{seen: map[Warning]bool{}}
}

func (c *parseCtx) warn(code, path string) {
	w := Warning{Code: code, Path: path, Message: warningMessages[code]}
	if c.seen[w] {
		return
	}
	c.seen[w] = true
	c.warnings = append(c.warnings, w)
}

func (c *parseCtx) node(depth int, path string) {
	c.nodes++
	if depth > maxDepth || c.nodes > maxNodes {
		fail("limit_exceeded", path)
	}
}

func (c *parseCtx) row(n int, path string) {
	if n < 0 {
		n = 0
	}
	c.rows += n
	if c.rows > maxRows {
		fail("limit_exceeded", path)
	}
}

func finalizeWarnings(ctx *parseCtx, extra []Warning) []Warning {
	all := ctx.warnings
	all = append(all, extra...)
	sort.Slice(all, func(i, j int) bool {
		if all[i].Path == all[j].Path {
			return all[i].Code < all[j].Code
		}
		return all[i].Path < all[j].Path
	})
	out := make([]Warning, 0, len(all))
	var prev Warning
	for i, w := range all {
		if i > 0 && w == prev {
			continue
		}
		if w.Message == "" {
			w.Message = warningMessages[w.Code]
		}
		out = append(out, w)
		prev = w
	}
	if out == nil {
		out = []Warning{}
	}
	return out
}

// identifyFormat returns an error for ambiguous or known-unsupported shapes.
func identifyFormat(root map[string]any) (Format, error) {
	var candidates []Format
	add := func(f Format) {
		for _, existing := range candidates {
			if existing == f {
				return
			}
		}
		candidates = append(candidates, f)
	}
	_, hasSwagger := root["swagger"]
	_, hasOpenAPI := root["openapi"]
	_, hasLog := root["log"]
	_, hasInfo := root["info"]
	_, hasItem := root["item"]

	if hasSwagger {
		add(FormatSwagger)
	}
	if hasOpenAPI {
		add(FormatOpenAPI)
	}
	if hasLog {
		add(FormatHAR)
	}
	if hasItem || (hasInfo && !hasSwagger && !hasOpenAPI && !hasLog) {
		add(FormatPostman)
	}

	if marker, ok := root["vivaapi"]; ok {
		s, ok := marker.(string)
		if !ok {
			return FormatUnknown, newParseError("invalid_structure", "$.vivaapi")
		}
		switch s {
		case ProjectFormat:
			add(FormatProject)
		case NativeFormat:
			add(FormatNativeModule)
		default:
			// An unknown vivaapi marker is still a native-family file, but not
			// one this parser can import.
			return FormatUnknown, newParseError("unsupported_format", "$.vivaapi")
		}
	}
	if _, ok := root["projects"]; ok {
		add(FormatWorkspace)
	}
	if _, ok := root["modules"]; ok && root["vivaapi"] == nil {
		add(FormatWorkspace)
	}

	nativeCandidate := false
	for _, candidate := range candidates {
		if candidate == FormatProject || candidate == FormatWorkspace || candidate == FormatNativeModule {
			nativeCandidate = true
			break
		}
	}

	unsupported := false
	if !nativeCandidate {
		for _, key := range []string{
			"_type", "__export_format", "resources", "collections", "environments",
			"format", "snapshot", "encrypted", "ciphertext", "backup",
			"_postman_variable_scope", "values",
		} {
			if _, ok := root[key]; ok {
				unsupported = true
				break
			}
		}
		// ApiPost / Apifox / Reqable collections carry "apis"; we only explain
		// that they are unsupported instead of guessing at partial conversion.
		if _, ok := root["apis"]; ok {
			unsupported = true
		}
	}

	if len(candidates) > 1 || (unsupported && len(candidates) > 0) {
		return FormatUnknown, newParseError("ambiguous_format", "$")
	}
	if len(candidates) == 0 {
		if unsupported {
			return FormatUnknown, newParseError("unsupported_format", "$")
		}
		return FormatUnknown, newParseError("unknown_format", "$")
	}
	return candidates[0], nil
}

func postmanVersion(root map[string]any) string {
	info, ok := root["info"].(map[string]any)
	if !ok {
		return ""
	}
	schema, _ := info["schema"].(string)
	switch {
	case strings.Contains(schema, "/v2.0.0/"):
		return "2.0"
	case strings.Contains(schema, "/v2.1.0/"):
		return "2.1"
	}
	return ""
}

// ---------- JSON structural helpers ----------

func obj(v any, path string) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		fail("invalid_structure", path)
	}
	return m
}

func arr(v any, path string) []any {
	a, ok := v.([]any)
	if !ok {
		fail("invalid_structure", path)
	}
	return a
}

func text(v any, path string) string {
	s, ok := v.(string)
	if !ok {
		fail("invalid_structure", path)
	}
	return s
}

func str(m map[string]any, key, path string) string {
	v, ok := m[key]
	if !ok {
		return ""
	}
	return text(v, path+"."+key)
}

func boolean(m map[string]any, key, path string) bool {
	v, ok := m[key]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		fail("invalid_structure", path+"."+key)
	}
	return b
}

func nameValue(m map[string]any, path string) string {
	s := str(m, "name", path)
	if strings.TrimSpace(s) == "" {
		fail("invalid_structure", path+".name")
	}
	return s
}

func hasKey(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}

func pathIndex(path string, i int) string {
	return path + "[" + strconv.Itoa(i) + "]"
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func lexical(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func nonempty(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func validMethod(s string) bool {
	if s == "" {
		return false
	}
	for _, ch := range s {
		if ch > 127 || !strings.ContainsRune("!#$%&'*+-.^_`|~0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", ch) {
			return false
		}
	}
	return true
}

func jsonMedia(media string) bool {
	m := strings.ToLower(strings.TrimSpace(media))
	return m == "application/json" || strings.HasSuffix(m, "+json")
}

func xmlMedia(media string) bool {
	m := strings.ToLower(strings.TrimSpace(media))
	return m == "application/xml" || m == "text/xml" || strings.HasSuffix(m, "+xml")
}

func htmlMedia(media string) bool {
	m := strings.ToLower(strings.TrimSpace(media))
	return m == "text/html" || m == "application/xhtml+xml"
}

func defaultContentType(kind string) string {
	switch kind {
	case store.BodyJSON:
		return "application/json"
	case store.BodyXML:
		return "application/xml"
	case store.BodyHTML:
		return "text/html"
	case store.BodyText:
		return "text/plain"
	}
	return ""
}

func addContentTypeIfNeeded(req *store.Request, media string) {
	media = strings.TrimSpace(media)
	if media == "" {
		return
	}
	for _, h := range req.Headers {
		if strings.EqualFold(h.Key, "Content-Type") {
			return
		}
	}
	req.Headers = append(req.Headers, store.KV{ID: store.NewID("kv"), Key: "Content-Type", Value: media, Enabled: true})
}

// splitURLRaw splits a captured URL into address, raw query and fragment
// without validating template braces.
func splitURLRaw(raw string) (address, query, fragment string) {
	address, fragment, hasFragment := strings.Cut(raw, "#")
	if hasFragment {
		fragment = "#" + fragment
	}
	address, query, _ = strings.Cut(address, "?")
	return address, query, fragment
}

type queryRow struct {
	key, value string
}

func parseQueryPairs(query string) []queryRow {
	if query == "" {
		return nil
	}
	var out []queryRow
	for _, part := range strings.Split(query, "&") {
		if part == "" {
			continue
		}
		k, v, has := strings.Cut(part, "=")
		key, err := url.QueryUnescape(k)
		if err != nil {
			key = k
		}
		value := ""
		if has {
			value, err = url.QueryUnescape(v)
			if err != nil {
				value = v
			}
		}
		out = append(out, queryRow{key: key, value: value})
	}
	return out
}

func sameQueryRows(a []queryRow, b []store.KV) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].key != b[i].Key || a[i].value != b[i].Value {
			return false
		}
	}
	return true
}

func encodeQueryRows(rows []store.KV) string {
	parts := make([]string, 0, len(rows))
	for _, row := range rows {
		if !row.Enabled || row.Key == "" {
			continue
		}
		parts = append(parts, escapePreserveVars(row.Key)+"="+escapePreserveVars(row.Value))
	}
	return strings.Join(parts, "&")
}

func escapePreserveVars(s string) string {
	escaped := url.QueryEscape(s)
	escaped = strings.ReplaceAll(escaped, "%7B%7B", "{{")
	escaped = strings.ReplaceAll(escaped, "%7D%7D", "}}")
	return escaped
}
