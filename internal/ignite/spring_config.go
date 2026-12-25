package ignite

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// springConfig is the flattened key/value view of a module's Spring Boot
// config files (application*.yml/properties and bootstrap*), with keys
// lower-cased so relaxed names can be looked up uniformly.
type springConfig map[string]string

func (c springConfig) get(key string) string {
	return strings.TrimSpace(c[strings.ToLower(key)])
}

// readSpringConfig merges a module's Spring config files for profile.
func readSpringConfig(moduleDir, profile string) springConfig {
	out := springConfig{}
	if strings.TrimSpace(moduleDir) == "" {
		return out
	}
	for _, path := range springConfigFiles(moduleDir, profile) {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var parsed map[string]string
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".properties" {
			parsed = flattenProperties(string(raw))
		} else {
			parsed = flattenYAML(string(raw))
		}
		for k, v := range parsed {
			out[k] = v
		}
	}
	return out
}

func springConfigFiles(moduleDir, profile string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(path string) {
		clean := filepath.Clean(path)
		if seen[clean] || !fileExists(clean) {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}
	dirs := []string{
		filepath.Join(moduleDir, "src", "main", "resources"),
		filepath.Join(moduleDir, "src", "main", "resources", "config"),
	}
	for _, dir := range dirs {
		names := []string{
			"application.yml", "application.yaml", "application.properties",
			"bootstrap.yml", "bootstrap.yaml", "bootstrap.properties",
		}
		for _, name := range names {
			add(filepath.Join(dir, name))
		}
		if profile != "" {
			names := []string{
				"application-" + profile + ".yml", "application-" + profile + ".yaml", "application-" + profile + ".properties",
				"bootstrap-" + profile + ".yml", "bootstrap-" + profile + ".yaml", "bootstrap-" + profile + ".properties",
			}
			for _, name := range names {
				add(filepath.Join(dir, name))
			}
		}
	}
	return out
}

func stripYAMLComment(s string) string {
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return strings.TrimSpace(s)
}

func splitYAMLKeyValue(s string) (key, value string, ok bool) {
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case ':':
			if !inSingle && !inDouble && (i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t') {
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return "", "", false
}

func cleanYAMLValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
	}
	return strings.TrimSpace(v)
}

// flattenYAML turns the subset of YAML used by Spring Boot configs into flat
// dotted keys: maps join with '.', sequences add [i].
func flattenYAML(s string) map[string]string {
	out := map[string]string{}
	type frame struct {
		indent int
		path   string
	}
	var stack []frame
	listIdx := map[string]int{}
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for _, raw := range lines {
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			continue
		}
		indent := 0
		for _, ch := range line {
			if ch == ' ' {
				indent++
			} else if ch == '\t' {
				indent += 2
			} else {
				break
			}
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		parent := ""
		if len(stack) > 0 {
			parent = stack[len(stack)-1].path
		}
		if strings.HasPrefix(trimmed, "-") {
			item := stripYAMLComment(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
			idx := listIdx[parent]
			listIdx[parent] = idx + 1
			itemPath := parent + "[" + strconv.Itoa(idx) + "]"
			if item == "" {
				stack = append(stack, frame{indent, itemPath})
				continue
			}
			if k, v, ok := splitYAMLKeyValue(item); ok {
				full := itemPath + "." + strings.ToLower(k)
				if cleanYAMLValue(v) == "" {
					stack = append(stack, frame{indent, full})
				} else {
					out[full] = cleanYAMLValue(v)
					stack = append(stack, frame{indent, itemPath})
				}
			} else {
				out[itemPath] = cleanYAMLValue(item)
				stack = append(stack, frame{indent, itemPath})
			}
			continue
		}
		k, v, ok := splitYAMLKeyValue(trimmed)
		if !ok {
			continue
		}
		full := strings.ToLower(k)
		if parent != "" {
			full = parent + "." + full
		}
		val := cleanYAMLValue(stripYAMLComment(v))
		if val == "" || val == "|" || val == ">" || val == "|-" || val == ">-" {
			stack = append(stack, frame{indent, full})
			continue
		}
		out[full] = val
	}
	return out
}

func flattenProperties(s string) map[string]string {
	out := map[string]string{}
	for _, raw := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		i := strings.IndexByte(line, '=')
		j := strings.IndexByte(line, ':')
		if i < 0 || (j >= 0 && j < i) {
			i = j
		}
		if i <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:i]))
		val := strings.TrimSpace(line[i+1:])
		out[key] = val
	}
	return out
}
