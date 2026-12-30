package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// CanonicalValue checks a typed parameter value and returns the text to send.
// Strings are returned unchanged; integers, numbers and booleans are validated
// and trimmed; objects and arrays must be valid JSON and are compacted. An
// empty value is always accepted.
func CanonicalValue(kv KV) (string, error) {
	raw := kv.Value
	trimmed := strings.TrimSpace(raw)
	switch kv.TypeName() {
	case ParamInteger:
		if trimmed == "" {
			return "", nil
		}
		if _, err := strconv.ParseInt(trimmed, 10, 64); err != nil {
			return "", fmt.Errorf("值 %q 不是有效的整数", raw)
		}
		return trimmed, nil
	case ParamNumber:
		if trimmed == "" {
			return "", nil
		}
		if _, err := strconv.ParseFloat(trimmed, 64); err != nil {
			return "", fmt.Errorf("值 %q 不是有效的数字", raw)
		}
		return trimmed, nil
	case ParamBoolean:
		if trimmed == "" {
			return "", nil
		}
		switch strings.ToLower(trimmed) {
		case "true":
			return "true", nil
		case "false":
			return "false", nil
		}
		return "", fmt.Errorf("值 %q 不是有效的布尔值（true / false）", raw)
	case ParamObject, ParamArray:
		if trimmed == "" {
			return "", nil
		}
		var buf bytes.Buffer
		if err := json.Compact(&buf, []byte(trimmed)); err != nil {
			return "", fmt.Errorf("值不是有效的 JSON：%v", err)
		}
		compact := buf.String()
		if kv.TypeName() == ParamObject && !strings.HasPrefix(compact, "{") {
			return "", fmt.Errorf("期望 JSON 对象（以 { 开头）")
		}
		if kv.TypeName() == ParamArray && !strings.HasPrefix(compact, "[") {
			return "", fmt.Errorf("期望 JSON 数组（以 [ 开头）")
		}
		return compact, nil
	default:
		return raw, nil
	}
}

// ParseURLIntoParams refreshes the enabled rows of req.Params from the query
// string of req.URL. Disabled rows are kept as the user left them; enabled rows
// that are no longer in the URL are dropped. Existing rows keep their ID and
// flags when the key still matches.
func ParseURLIntoParams(req *Request) {
	if req == nil {
		return
	}
	pairs := parseQuery(req.URL)
	var disabled []KV
	var previous []KV
	for _, kv := range req.Params {
		if !kv.Enabled {
			disabled = append(disabled, kv)
			continue
		}
		if kv.Key == "" {
			continue
		}
		previous = append(previous, kv)
	}
	used := make([]bool, len(previous))
	out := make([]KV, 0, len(disabled)+len(pairs))
	for _, kv := range disabled {
		out = append(out, kv)
	}
	for _, p := range pairs {
		row := KV{ID: NewID("kv"), Key: p.key, Value: p.value, Enabled: true}
		for i := range previous {
			if !used[i] && previous[i].Key == p.key {
				used[i] = true
				row.ID = previous[i].ID
				row.Secret = previous[i].Secret
				row.Type = previous[i].Type
				break
			}
		}
		out = append(out, row)
	}
	req.Params = out
}

type queryPair struct{ key, value string }

func parseQuery(rawURL string) []queryPair {
	s := strings.TrimSpace(rawURL)
	// If the user is still typing a URL with {{var}} braces, net/url handles
	// them as regular characters in the query.
	u, err := url.Parse(s)
	if err != nil {
		// Fall back to splitting manually on '?'.
		if i := strings.IndexByte(s, '?'); i >= 0 {
			return splitQuery(s[i+1:])
		}
		return nil
	}
	return splitQuery(u.RawQuery)
}

func splitQuery(query string) []queryPair {
	if query == "" {
		return nil
	}
	parts := strings.Split(query, "&")
	out := make([]queryPair, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		key, value, has := strings.Cut(part, "=")
		k, err := url.QueryUnescape(key)
		if err != nil {
			k = key
		}
		v := ""
		if has {
			v, err = url.QueryUnescape(value)
			if err != nil {
				v = value
			}
		}
		out = append(out, queryPair{key: k, value: v})
	}
	return out
}

// BuildURLFromParams rewrites the query string of req.URL from the enabled
// rows of req.Params. The fragment is preserved.
func BuildURLFromParams(req *Request) {
	if req == nil {
		return
	}
	var parts []string
	for _, kv := range req.Params {
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		value := kv.Value
		if canonical, err := CanonicalValue(kv); err == nil {
			value = canonical
		}
		parts = append(parts, escapeQuery(kv.Key)+"="+escapeQuery(value))
	}
	query := strings.Join(parts, "&")
	base := req.URL
	fragment := ""
	if i := strings.IndexByte(base, '#'); i >= 0 {
		base, fragment = base[:i], base[i:]
	}
	base = strings.TrimSuffix(base, "?")
	if i := strings.IndexByte(base, '?'); i >= 0 {
		base = base[:i]
	}
	if query != "" {
		base += "?" + query
	}
	req.URL = base + fragment
}

func escapeQuery(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

var pathParamPattern = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// pathRange returns the byte range of the path part of rawURL: after the
// scheme and host when there is one, and before the query and fragment.
func pathRange(rawURL string) (int, int) {
	end := len(rawURL)
	if i := strings.IndexAny(rawURL, "?#"); i >= 0 {
		end = i
	}
	if i := strings.Index(rawURL[:end], "://"); i >= 0 {
		after := i + 3
		j := strings.IndexByte(rawURL[after:end], '/')
		if j < 0 {
			return end, end
		}
		return after + j, end
	}
	j := strings.IndexByte(rawURL[:end], '/')
	if j < 0 {
		return end, end
	}
	return j, end
}

// PathParameterNames returns the distinct path parameter names written as
// {{name}} in the path part of rawURL, in order of appearance. The scheme,
// host, query and fragment are not part of the path, and dynamic variables
// ({{$timestamp}} and the like) are not path parameters.
func PathParameterNames(rawURL string) []string {
	start, end := pathRange(rawURL)
	if start >= end {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	for _, m := range pathParamPattern.FindAllStringSubmatch(rawURL[start:end], -1) {
		name := strings.TrimSpace(m[1])
		if name == "" || strings.HasPrefix(name, "$") || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

// ParseURLIntoPathParams refreshes req.PathParams from the {{name}}
// placeholders in the path of req.URL. Existing rows keep their value and
// flags by name; disabled rows are kept, and enabled rows whose placeholder
// left the path are dropped.
func ParseURLIntoPathParams(req *Request) {
	if req == nil {
		return
	}
	names := PathParameterNames(req.URL)
	inURL := make(map[string]bool, len(names))
	for _, n := range names {
		inURL[n] = true
	}
	existing := map[string]KV{}
	var leftovers []KV
	for _, kv := range req.PathParams {
		key := strings.TrimSpace(kv.Key)
		if key == "" {
			continue
		}
		if _, dup := existing[key]; dup {
			continue
		}
		kv.Key = key
		existing[key] = kv
		if !kv.Enabled && !inURL[key] {
			leftovers = append(leftovers, kv)
		}
	}
	out := make([]KV, 0, len(names)+len(leftovers))
	for _, name := range names {
		if row, ok := existing[name]; ok {
			out = append(out, row)
			continue
		}
		out = append(out, KV{ID: NewID("kv"), Key: name, Enabled: true})
	}
	out = append(out, leftovers...)
	req.PathParams = out
}

// ApplyPathParams replaces {{name}} placeholders in the path part of rawURL
// with the values of the enabled rows whose value is not empty. Placeholders
// without a value and the query, fragment and host of the URL are left alone.
func ApplyPathParams(rawURL string, kvs []KV) string {
	if len(kvs) == 0 || !strings.Contains(rawURL, "{{") {
		return rawURL
	}
	start, end := pathRange(rawURL)
	if start >= end {
		return rawURL
	}
	values := map[string]string{}
	for _, kv := range kvs {
		if !kv.Enabled {
			continue
		}
		key := strings.TrimSpace(kv.Key)
		if key == "" || strings.TrimSpace(kv.Value) == "" {
			continue
		}
		if _, ok := values[key]; !ok {
			values[key] = kv.Value
		}
	}
	if len(values) == 0 {
		return rawURL
	}
	path := rawURL[start:end]
	replaced := pathParamPattern.ReplaceAllStringFunc(path, func(match string) string {
		name := strings.TrimSpace(pathParamPattern.FindStringSubmatch(match)[1])
		if v, ok := values[name]; ok {
			return v
		}
		return match
	})
	if replaced == path {
		return rawURL
	}
	return rawURL[:start] + replaced + rawURL[end:]
}

// RemovePathParam removes the {{name}} placeholders of name from the path part
// of rawURL, collapsing the double slashes a removed segment leaves behind.
func RemovePathParam(rawURL, name string) string {
	start, end := pathRange(rawURL)
	if start >= end {
		return rawURL
	}
	path := rawURL[start:end]
	var b strings.Builder
	last := 0
	changed := false
	for _, loc := range pathParamPattern.FindAllStringSubmatchIndex(path, -1) {
		if strings.TrimSpace(path[loc[2]:loc[3]]) != name {
			continue
		}
		b.WriteString(path[last:loc[0]])
		last = loc[1]
		changed = true
	}
	if !changed {
		return rawURL
	}
	b.WriteString(path[last:])
	cleaned := strings.ReplaceAll(b.String(), "//", "/")
	if len(cleaned) > 1 && strings.HasSuffix(cleaned, "/") {
		cleaned = strings.TrimSuffix(cleaned, "/")
	}
	return rawURL[:start] + cleaned + rawURL[end:]
}
