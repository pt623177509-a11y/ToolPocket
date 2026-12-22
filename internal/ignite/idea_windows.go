//go:build windows

package ignite

import (
	"os"
	"path/filepath"
)

func ideaExecutablePatterns() []string {
	var out []string
	add := func(base, pattern string) {
		if base == "" {
			return
		}
		out = append(out, filepath.Join(base, pattern))
	}
	if ideaHome := os.Getenv("IDEA_HOME"); ideaHome != "" {
		add(ideaHome, filepath.Join("bin", "idea64.exe"))
		add(ideaHome, filepath.Join("bin", "idea.exe"))
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		add(local, filepath.Join("JetBrains", "Toolbox", "apps", "IDEA-*", "ch-*", "bin", "idea64.exe"))
		add(local, filepath.Join("JetBrains", "IntelliJ IDEA*", "bin", "idea64.exe"))
		add(local, filepath.Join("JetBrains", "IntelliJ IDEA*", "bin", "idea.exe"))
		add(local, filepath.Join("Programs", "IntelliJ IDEA*", "bin", "idea64.exe"))
		add(local, filepath.Join("Programs", "IntelliJ IDEA*", "bin", "idea.exe"))
	}
	if roaming := os.Getenv("APPDATA"); roaming != "" {
		add(roaming, filepath.Join("JetBrains", "Toolbox", "apps", "IDEA-*", "ch-*", "bin", "idea64.exe"))
		add(roaming, filepath.Join("JetBrains", "IntelliJ IDEA*", "bin", "idea64.exe"))
	}
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if pf := os.Getenv(key); pf != "" {
			add(pf, filepath.Join("JetBrains", "IntelliJ IDEA*", "bin", "idea64.exe"))
			add(pf, filepath.Join("JetBrains", "IntelliJ IDEA*", "bin", "idea.exe"))
		}
	}
	return out
}
