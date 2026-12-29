package elk

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// repoIndex maps a Spring application name (spring.application.name in the
// project's config files) to the name of the project folder two levels below
// the epur directory (for example crcc-purchase-registry-manage belongs to
// epur-supplier-registry).
type repoIndex struct {
	byApp map[string]string
}

// scanRepo reads the epur repository: epur/<group>/<project>/... and collects
// every spring.application.name found in that project's application*/bootstrap*
// yml/yaml/properties files (build output folders such as target are skipped).
func scanRepo(root string) *repoIndex {
	idx := &repoIndex{byApp: map[string]string{}}
	if root == "" {
		return idx
	}
	groups, err := os.ReadDir(root)
	if err != nil {
		return idx
	}
	for _, g := range groups {
		if !g.IsDir() || strings.HasPrefix(g.Name(), ".") {
			continue
		}
		projects, err := os.ReadDir(filepath.Join(root, g.Name()))
		if err != nil {
			continue
		}
		for _, p := range projects {
			if !p.IsDir() || strings.HasPrefix(p.Name(), ".") {
				continue
			}
			project := p.Name()
			dir := filepath.Join(root, g.Name(), project)
			names := projectAppNames(dir)
			sort.Strings(names)
			for _, name := range names {
				if _, exists := idx.byApp[name]; !exists {
					idx.byApp[name] = project
				}
			}
		}
	}
	return idx
}

// projectAppNames walks one project's config files and returns the distinct
// spring.application.name values found.
func projectAppNames(dir string) []string {
	seen := map[string]bool{}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "target", "node_modules", ".git", ".idea", "build", "dist", "out", "logs":
				if path != dir {
					return fs.SkipDir
				}
			}
			return nil
		}
		base := d.Name()
		if !isAppConfigFile(base) {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Size() > 2<<20 {
			return nil
		}
		for _, name := range parseAppNames(path) {
			seen[name] = true
		}
		return nil
	})
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	return names
}

func isAppConfigFile(base string) bool {
	lower := strings.ToLower(base)
	if strings.HasPrefix(lower, "application") || strings.HasPrefix(lower, "bootstrap") {
		return strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".properties")
	}
	return false
}

// parseAppNames extracts spring.application.name from a YAML (nested or
// dotted) or properties file.
func parseAppNames(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	if strings.HasSuffix(strings.ToLower(path), ".properties") {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
				continue
			}
			key, val, ok := strings.Cut(line, "=")
			if !ok {
				key, val, ok = strings.Cut(line, ":")
				if !ok {
					continue
				}
			}
			if strings.TrimSpace(key) == "spring.application.name" {
				if v := cleanYAMLValue(val); v != "" {
					out = append(out, v)
				}
			}
		}
		return out
	}
	// Minimal YAML path tracker: enough for spring:\n  application:\n    name: x
	// and spring.application.name: x, including multiple documents.
	type frame struct {
		indent int
		key    string
	}
	var stack []frame
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		raw := sc.Text()
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if trimmed == "---" || strings.HasPrefix(trimmed, "--- ") {
			stack = stack[:0]
			continue
		}
		indent := 0
		for indent < len(raw) && raw[indent] == ' ' {
			indent++
		}
		if strings.HasPrefix(trimmed, "- ") {
			continue // list item; spring.application.name is never a list key here
		}
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if key == "" {
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		if val == "" {
			stack = append(stack, frame{indent: indent, key: key})
			continue
		}
		parts := make([]string, 0, len(stack)+1)
		for _, fr := range stack {
			parts = append(parts, fr.key)
		}
		parts = append(parts, key)
		pathKey := strings.Join(parts, ".")
		if pathKey == "spring.application.name" || strings.HasSuffix(pathKey, ".spring.application.name") {
			if v := cleanYAMLValue(val); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

func cleanYAMLValue(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	v = strings.Trim(v, `"'`)
	if v == "" || strings.ContainsAny(v, "${}[]{}") {
		return ""
	}
	return v
}

// appNameForTitle derives the Spring application name from a data view
// title: environment prefixes such as "epur-fat_" or "epur-pro_" are removed.
func appNameForTitle(title string) string {
	t := strings.TrimSpace(title)
	if i := strings.Index(t, "_"); i > 0 {
		prefix := t[:i]
		if strings.HasPrefix(prefix, "epur") {
			t = t[i+1:]
		}
	}
	return t
}

// groupFor returns the project folder name for a data view title, or "" when
// no project declares that application name.
func (idx *repoIndex) groupFor(title string) string {
	if idx == nil || len(idx.byApp) == 0 {
		return ""
	}
	candidates := []string{appNameForTitle(title), strings.TrimSpace(title)}
	for _, c := range candidates {
		if c == "" || strings.ContainsAny(c, "*?") {
			continue
		}
		if project, ok := idx.byApp[c]; ok {
			return project
		}
	}
	return ""
}

// projects returns the sorted distinct project names.
func (idx *repoIndex) projects() []string {
	if idx == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, p := range idx.byApp {
		seen[p] = true
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
