package ignite

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vivaui/viva/app"
)

// findIDEA is a variable so tests can replace the installed IDEA lookup.
var findIDEA = findIDEAExecutable

func findIDEAExecutable() string {
	return findIDEAFrom(ideaExecutablePatterns())
}

func findIDEAFrom(patterns []string) string {
	for _, pattern := range patterns {
		if strings.TrimSpace(pattern) == "" {
			continue
		}
		matches, _ := filepath.Glob(pattern)
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		for _, m := range matches {
			if _, err := os.Stat(m); err == nil {
				return m
			}
		}
	}
	return ""
}

// openInIDEA opens the IDEA project in the installed IntelliJ IDEA. Callers
// may wait on the returned channel to observe the launch request.
func openInIDEA(projectDir string) <-chan struct{} {
	done := make(chan struct{})
	projectDir = strings.TrimSpace(projectDir)
	if projectDir == "" {
		close(done)
		return done
	}
	exe := findIDEA()
	if exe == "" {
		close(done)
		return done
	}
	return launchIDEA(exe, projectDir)
}

func launchIDEA(exe, projectDir string) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = app.OpenWith(exe, projectDir)
	}()
	return done
}
