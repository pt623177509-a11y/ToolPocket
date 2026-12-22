package ignite

import (
	"path/filepath"
	"sort"
	"strings"
)

// mvnCandidates lists likely Maven executables for goos in priority order.
// Entries containing glob characters are expanded by mvnPathResolve.
func mvnCandidates(goos string, getenv func(string) string, home string) []string {
	var out []string
	switch goos {
	case "windows":
		for _, env := range []string{"MAVEN_HOME", "M2_HOME"} {
			if v := strings.TrimSpace(getenv(env)); v != "" {
				out = append(out,
					filepath.Join(v, "bin", "mvn.cmd"),
					filepath.Join(v, "bin", "mvn.bat"))
			}
		}
		if pf := strings.TrimSpace(getenv("ProgramFiles")); pf != "" {
			out = append(out, filepath.Join(pf, "apache-maven-*", "bin", "mvn.cmd"))
		}
		if pd := strings.TrimSpace(getenv("ProgramData")); pd != "" {
			out = append(out, filepath.Join(pd, "chocolatey", "bin", "mvn.cmd"))
		}
		if home != "" {
			out = append(out, filepath.Join(home, "scoop", "shims", "mvn.cmd"))
		}
	case "darwin":
		out = append(out, "/opt/homebrew/bin/mvn", "/usr/local/bin/mvn")
	default:
		out = append(out, "/usr/share/maven/bin/mvn", "/usr/local/bin/mvn", "/usr/bin/mvn")
	}
	return out
}

func mvnPathResolve(goos string, getenv func(string) string, home string, isFile func(string) bool, glob func(string) []string, lookPath func(string) (string, error)) string {
	for _, candidate := range mvnCandidates(goos, getenv, home) {
		if strings.ContainsAny(candidate, "*?[") {
			matches := glob(candidate)
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, m := range matches {
				if isFile(m) {
					return m
				}
			}
			continue
		}
		if isFile(candidate) {
			return candidate
		}
	}
	if p, err := lookPath("mvn"); err == nil {
		return p
	}
	return "mvn"
}
