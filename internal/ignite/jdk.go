package ignite

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// JDK is one installed Java runtime the launcher can start a service with.
type JDK struct {
	Name string // short name, e.g. "zulu-11"
	Home string // JAVA_HOME, e.g. /Library/Java/JavaVirtualMachines/zulu-11.jdk/Contents/Home
}

func (j JDK) Label() string { return j.Name }

func jdkRootsFor(goos string, getenv func(string) string, home string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/Library/Java/JavaVirtualMachines",
			filepath.Join(home, "Library", "Java", "JavaVirtualMachines"),
		}
	case "windows":
		var roots []string
		add := func(base string, subs ...string) {
			if strings.TrimSpace(base) == "" {
				return
			}
			for _, sub := range subs {
				roots = append(roots, filepath.Join(base, sub))
			}
		}
		add(getenv("ProgramFiles"),
			"Java", "Eclipse Adoptium", "Eclipse Foundation", "AdoptOpenJDK",
			"Microsoft", "Zulu", "Amazon Corretto", "BellSoft")
		add(getenv("ProgramFiles(x86)"),
			"Java", "Eclipse Adoptium", "AdoptOpenJDK", "Zulu", "Amazon Corretto")
		local := getenv("LocalAppData")
		add(local,
			filepath.Join("Programs", "Eclipse Adoptium"),
			filepath.Join("Programs", "Java"),
			filepath.Join("Programs", "Microsoft"),
			filepath.Join("Programs", "Zulu"),
			filepath.Join("Programs", "Amazon Corretto"),
			filepath.Join("Programs", "BellSoft"))
		if strings.TrimSpace(home) != "" {
			roots = append(roots, filepath.Join(home, ".jdks"))
		}
		if jh := strings.TrimSpace(getenv("JAVA_HOME")); jh != "" {
			if parent := filepath.Dir(filepath.Clean(jh)); parent != "" && parent != filepath.Clean(jh) {
				roots = append(roots, parent)
			}
		}
		for _, p := range filepath.SplitList(getenv("PATH")) {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if fileExists(filepath.Join(p, "java.exe")) && strings.EqualFold(filepath.Base(p), "bin") {
				jdkHome := filepath.Dir(filepath.Clean(p))
				if parent := filepath.Dir(jdkHome); parent != "" && parent != jdkHome {
					roots = append(roots, parent)
				}
			}
		}
		return roots
	default:
		return []string{"/usr/lib/jvm", "/usr/java", "/opt/java"}
	}
}

func discoverJDKs() []JDK {
	goos := runtime.GOOS
	return discoverJDKsIn(goos, jdkRootsFor(goos, os.Getenv, homeDir()), os.Getenv("JAVA_HOME"))
}

// discoverJDKsIn scans roots for JDK homes: macOS ".jdk/Contents/Home"
// bundles and Windows/Linux "bin/java(.exe)" roots. JAVA_HOME is included too.
func discoverJDKsIn(goos string, roots []string, javaHome string) []JDK {
	seen := map[string]bool{}
	var out []JDK
	javaName := "java"
	if goos == "windows" {
		javaName = "java.exe"
	}
	add := func(home, name string) {
		home = filepath.Clean(home)
		if home == "" || home == "." {
			return
		}
		if !fileExists(filepath.Join(home, "bin", javaName)) {
			return
		}
		key := home
		if goos == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		if name == "" {
			name = jdkDisplayName(home)
		}
		out = append(out, JDK{Name: name, Home: home})
	}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			child := filepath.Join(root, e.Name())
			if strings.HasSuffix(e.Name(), ".jdk") {
				contentsHome := filepath.Join(child, "Contents", "Home")
				if fileExists(filepath.Join(contentsHome, "bin", "java")) {
					add(contentsHome, strings.TrimSuffix(e.Name(), ".jdk"))
					continue
				}
			}
			add(child, e.Name())
		}
	}
	if strings.TrimSpace(javaHome) != "" {
		add(javaHome, "")
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Home < out[j].Home
	})
	return out
}

// resolveJDKName maps an IDEA SDK name ("11", "zulu-21", ...) to a JAVA_HOME.
func resolveJDKName(name string, jdks []JDK) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	for _, j := range jdks {
		if j.Name == name {
			return j.Home
		}
	}
	for _, j := range jdks {
		if strings.HasSuffix(j.Name, "-"+name) || strings.HasSuffix(j.Name, "_"+name) {
			return j.Home
		}
	}
	if target := versionTokens(name); len(target) > 0 {
		for _, j := range jdks {
			if versionPrefixMatch(target, versionTokens(j.Name)) {
				return j.Home
			}
		}
	}
	for _, j := range jdks {
		if strings.Contains(j.Name, name) {
			return j.Home
		}
	}
	return ""
}

func versionTokens(s string) []string {
	var b strings.Builder
	started := false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
			started = true
		case started && (r == '.' || r == '_' || r == '-' || r == '+'):
			b.WriteRune('.')
		case started:
			goto done
		}
	}
done:
	var out []string
	for _, part := range strings.Split(b.String(), ".") {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func versionPrefixMatch(target, installed []string) bool {
	if len(target) == 0 || len(installed) == 0 {
		return false
	}
	hasPrefix := func(a, b []string) bool {
		if len(a) > len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	if hasPrefix(target, installed) {
		return true
	}
	// Java 8 is called both "8" and "1.8".
	if len(target) == 1 && target[0] == "8" {
		return len(installed) >= 2 && installed[0] == "1" && installed[1] == "8"
	}
	if len(target) >= 2 && target[0] == "1" && target[1] == "8" {
		return installed[0] == "8"
	}
	return false
}

var jdkNameRe = regexp.MustCompile(`project-jdk-name="([^"]+)"`)

// detectProjectJDK reads the nearest .idea/misc.xml above moduleDir (up to
// projectDir) and resolves its project SDK name to an installed JAVA_HOME.
func detectProjectJDK(moduleDir, projectDir string, jdks []JDK) string {
	dir := moduleDir
	for {
		if p := filepath.Join(dir, ".idea", "misc.xml"); fileExists(p) {
			if b, err := os.ReadFile(p); err == nil {
				if m := jdkNameRe.FindSubmatch(b); m != nil {
					if home := resolveJDKName(string(m[1]), jdks); home != "" {
						return home
					}
				}
			}
		}
		if dir == projectDir || dir == filepath.Dir(dir) {
			break
		}
		dir = filepath.Dir(dir)
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
