package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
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
