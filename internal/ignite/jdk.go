package ignite

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// JDK is one installed Java runtime the launcher can start a service with.
type JDK struct {
	Name string // short name, e.g. "zulu-11"
	Home string // JAVA_HOME, e.g. /Library/Java/JavaVirtualMachines/zulu-11.jdk/Contents/Home
}

func (j JDK) Label() string { return j.Name }

var jdkRoots = []string{
	"/Library/Java/JavaVirtualMachines",
	filepath.Join(homeDir(), "Library", "Java", "JavaVirtualMachines"),
}

func discoverJDKs() []JDK {
	seen := map[string]bool{}
	var out []JDK
	for _, root := range jdkRoots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".jdk") {
				continue
			}
			home := filepath.Join(root, e.Name(), "Contents", "Home")
			if _, err := os.Stat(filepath.Join(home, "bin", "java")); err != nil {
				continue
			}
			name := strings.TrimSuffix(e.Name(), ".jdk")
			if seen[home] {
				continue
			}
			seen[home] = true
			out = append(out, JDK{Name: name, Home: home})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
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
	for _, j := range jdks {
		if strings.Contains(j.Name, name) {
			return j.Home
		}
	}
	return ""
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
