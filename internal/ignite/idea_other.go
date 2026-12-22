//go:build !darwin && !windows

package ignite

import (
	"os"
	"path/filepath"
)

func ideaExecutablePatterns() []string {
	var out []string
	if ideaHome := os.Getenv("IDEA_HOME"); ideaHome != "" {
		out = append(out, filepath.Join(ideaHome, "bin", "idea.sh"))
	}
	out = append(out,
		"/opt/idea*/bin/idea.sh",
		"/usr/local/idea*/bin/idea.sh",
		"/snap/intellij-idea-*/current/bin/idea.sh",
	)
	return out
}
