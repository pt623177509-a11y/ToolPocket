// Package pathportable converts user-home paths in data synced through iCloud
// (services, recent files, history preferences) to a portable "~/" form and
// resolves them back for the current user, so the same records work on another
// computer whose user name differs.
package pathportable

import (
	"os"
	"path/filepath"
	"strings"
)

// homeDir returns the current user's home directory, or "" when it cannot be
// determined (or is the filesystem root).
func homeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	h = filepath.Clean(h)
	if h == "" || h == "." || h == string(filepath.Separator) {
		return ""
	}
	return h
}

// Portable converts an absolute path under the current home directory into
// "~/..." with "/" separators. Paths outside the home directory and paths
// already in portable form are returned unchanged.
func Portable(p string) string {
	return portableFor(p, homeDir())
}

func portableFor(p, home string) string {
	if p == "" {
		return p
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		return p
	}
	if strings.HasPrefix(p, `~\`) {
		return "~/" + strings.ReplaceAll(p[2:], `\`, "/")
	}
	if home == "" {
		return p
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return p
	}
	rel, ok := relUnderHome(clean, home)
	if !ok {
		return p
	}
	if rel == "" {
		return "~"
	}
	return "~/" + filepath.ToSlash(rel)
}

// Expand resolves a portable path ("~" or "~/...") against the current home
// directory. Any other path is returned unchanged.
func Expand(p string) string {
	return expandFor(p, homeDir())
}

func expandFor(p, home string) string {
	if p == "" || home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	var rest string
	switch {
	case strings.HasPrefix(p, "~/"):
		rest = p[2:]
	case strings.HasPrefix(p, `~\`):
		rest = p[2:]
	default:
		return p
	}
	out := home
	for _, seg := range strings.Split(strings.ReplaceAll(rest, `\`, "/"), "/") {
		if seg == "" || seg == "." {
			continue
		}
		out = filepath.Join(out, filepath.FromSlash(seg))
	}
	return out
}

// Normalize resolves a stored path for the current machine and reports whether
// its on-disk form should be rewritten to the portable form.
//
//   - A portable path is expanded and needs no rewrite.
//   - An absolute path under the current home is kept and marked for rewriting
//     to "~/" so the synced record becomes portable.
//   - An absolute path under another user's home shape (/Users/x, /home/x,
//     /root, C:\Users\x) is kept when it exists on this machine; otherwise it
//     is rewritten to the current home and marked for rewriting.
//   - Any other path is returned unchanged.
func Normalize(p string) (string, bool) {
	return normalizeWith(p, homeDir(), pathExists)
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func normalizeWith(p, home string, exists func(string) bool) (string, bool) {
	if p == "" {
		return p, false
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return expandFor(p, home), false
	}
	if home == "" {
		return p, false
	}
	clean := filepath.Clean(p)
	if filepath.IsAbs(clean) {
		if _, ok := relUnderHome(clean, home); ok {
			// Absolute path of this machine: resolve as is, but migrate the
			// stored form to "~/".
			return clean, true
		}
	}
	rel, ok := foreignHomeRel(p)
	if !ok {
		return p, false
	}
	if exists != nil && exists(p) {
		// A real path on this machine, e.g. another local user's home.
		return p, false
	}
	out := home
	for _, seg := range rel {
		out = filepath.Join(out, filepath.FromSlash(seg))
	}
	return out, true
}

// relUnderHome reports whether p is home itself or inside it.
func relUnderHome(p, home string) (string, bool) {
	if p == home {
		return "", true
	}
	sep := string(filepath.Separator)
	prefix := home
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	if len(p) >= len(prefix) {
		head := p[:len(prefix)]
		if head == prefix || (strings.Contains(prefix, ":") && strings.EqualFold(head, prefix)) {
			return p[len(prefix):], true
		}
	}
	return "", false
}

// foreignHomeRel returns the path segments after the user name when p looks
// like a home directory of some user: /Users/<name>, /home/<name>, /root or
// C:\Users\<name>. The boolean is false for any other path.
func foreignHomeRel(p string) ([]string, bool) {
	q := strings.ReplaceAll(p, `\`, "/")
	if q == "" {
		return nil, false
	}
	splitRest := func(rest string) []string {
		var out []string
		for _, seg := range strings.Split(rest, "/") {
			if seg == "" {
				continue
			}
			out = append(out, seg)
		}
		return out
	}
	for _, root := range []string{"/Users/", "/home/"} {
		if strings.HasPrefix(q, root) {
			rest := q[len(root):]
			if rest == "" {
				return nil, false
			}
			segs := splitRest(rest)
			if len(segs) == 0 {
				return nil, false
			}
			return segs[1:], true
		}
	}
	if q == "/root" {
		return nil, true
	}
	if strings.HasPrefix(q, "/root/") {
		return splitRest(q[len("/root/"):]), true
	}
	if len(q) >= 3 && isASCIILetter(q[0]) && q[1] == ':' && q[2] == '/' {
		rest := q[3:]
		if strings.EqualFold(rest, "Users") {
			return nil, false
		}
		if len(rest) > len("Users/") && strings.EqualFold(rest[:len("Users/")], "Users/") {
			segs := splitRest(rest[len("Users/"):])
			if len(segs) == 0 {
				return nil, false
			}
			return segs[1:], true
		}
	}
	return nil, false
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// NormalizeAll normalizes every path in place and reports whether any stored
// value needs rewriting.
func NormalizeAll(paths []string) bool {
	changed := false
	for i, p := range paths {
		resolved, c := Normalize(p)
		paths[i] = resolved
		if c {
			changed = true
		}
	}
	return changed
}

// PortableAll returns a copy of paths in portable form.
func PortableAll(paths []string) []string {
	if len(paths) == 0 {
		return paths
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = Portable(p)
	}
	return out
}
