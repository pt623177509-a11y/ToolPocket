package ignite

import (
	"path/filepath"
	"strings"
)

func pathListSeparatorFor(goos string) string {
	if goos == "windows" {
		return ";"
	}
	return ":"
}

func joinPathFor(goos string, elems ...string) string {
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	var out string
	for _, e := range elems {
		if e == "" {
			continue
		}
		if out == "" {
			out = e
			continue
		}
		out = strings.TrimRight(out, `/\`) + sep + strings.TrimLeft(e, `/\`)
	}
	return out
}

// dirForPath returns the directory part of a platform-style binary path, or ""
// when the path has no directory component (e.g. "npm").
func dirForPath(goos, p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if goos == "windows" {
		p = strings.ReplaceAll(p, "/", `\`)
		i := strings.LastIndexByte(p, '\\')
		if i < 0 {
			return ""
		}
		if i == 0 {
			return `\`
		}
		return p[:i]
	}
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return ""
	}
	if i == 0 {
		return "/"
	}
	return p[:i]
}

func samePathEntry(goos, a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if goos == "windows" {
		a = strings.ToLower(strings.TrimRight(a, `\/`))
		b = strings.ToLower(strings.TrimRight(b, `\/`))
		return a == b
	}
	return strings.TrimRight(a, "/") == strings.TrimRight(b, "/")
}

func hasPathDir(path, dir, goos string) bool {
	if path == "" || dir == "" {
		return false
	}
	for _, entry := range strings.Split(path, pathListSeparatorFor(goos)) {
		if samePathEntry(goos, entry, dir) {
			return true
		}
	}
	return false
}

func prependPathDirs(path, goos string, dirs ...string) string {
	sep := pathListSeparatorFor(goos)
	for i := len(dirs) - 1; i >= 0; i-- {
		d := strings.TrimSpace(dirs[i])
		if d == "" || hasPathDir(path, d, goos) {
			continue
		}
		if path == "" {
			path = d
		} else {
			path = d + sep + path
		}
	}
	return path
}

func appendPathDirs(path, goos string, dirs ...string) string {
	sep := pathListSeparatorFor(goos)
	for _, d := range dirs {
		d = strings.TrimSpace(d)
		if d == "" || hasPathDir(path, d, goos) {
			continue
		}
		if path == "" {
			path = d
		} else {
			path = path + sep + d
		}
	}
	return path
}

func javaExecutableFor(goos, jdk string) string {
	name := "java"
	if goos == "windows" {
		name = "java.exe"
	}
	if strings.TrimSpace(jdk) == "" {
		return name
	}
	if goos == "windows" {
		return joinPathFor(goos, jdk, "bin", name)
	}
	return filepath.Join(jdk, "bin", name)
}

func jdkDisplayName(home string) string {
	clean := filepath.Clean(home)
	base := filepath.Base(clean)
	if strings.EqualFold(base, "Home") && strings.EqualFold(filepath.Base(filepath.Dir(clean)), "Contents") {
		return strings.TrimSuffix(filepath.Base(filepath.Dir(filepath.Dir(clean))), ".jdk")
	}
	return base
}
