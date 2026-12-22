package ignite

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
)

// command starts bin with args, wrapping .cmd/.bat files through cmd.exe on
// Windows (CreateProcess cannot run batch files directly).
func command(bin string, args ...string) *exec.Cmd {
	return platformCommand(nil, bin, args...)
}

// commandContext is command with a context for cancellation.
func commandContext(ctx context.Context, bin string, args ...string) *exec.Cmd {
	return platformCommand(ctx, bin, args...)
}

// isWindowsBatch reports whether path is a Windows batch script.
func isWindowsBatch(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cmd", ".bat":
		return true
	}
	return false
}

// windowsBatchCommandLine builds the raw command line for cmd.exe /d /s /c.
// /s makes cmd strip the outer quote pair, so a quoted executable path with
// spaces is parsed as the program followed by its arguments.
func windowsBatchCommandLine(comspec, bin string, args []string) string {
	inner := make([]string, 0, len(args)+1)
	inner = append(inner, quoteCmdToken(bin))
	for _, a := range args {
		inner = append(inner, quoteCmdToken(a))
	}
	return quoteCmdToken(comspec) + ` /d /s /c "` + strings.Join(inner, " ") + `"`
}

// quoteCmdToken quotes one argument for cmd.exe when needed.
func quoteCmdToken(s string) string {
	if s == "" {
		return `""`
	}
	if strings.ContainsAny(s, " \t\"&|<>^()!") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}
