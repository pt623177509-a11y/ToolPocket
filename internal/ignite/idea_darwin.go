//go:build darwin

package ignite

import "path/filepath"

func ideaExecutablePatterns() []string {
	return []string{
		"/Applications/IntelliJ IDEA*.app",
		filepath.Join(homeDir(), "Applications", "IntelliJ IDEA*.app"),
	}
}
