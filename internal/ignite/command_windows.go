//go:build windows

package ignite

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func platformCommand(ctx context.Context, bin string, args ...string) *exec.Cmd {
	resolved := bin
	if filepath.Base(bin) == bin {
		if p, err := exec.LookPath(bin); err == nil {
			resolved = p
		}
	}
	if isWindowsBatch(resolved) {
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		var cmd *exec.Cmd
		if ctx != nil {
			cmd = exec.CommandContext(ctx, comspec)
		} else {
			cmd = exec.Command(comspec)
		}
		cmd.Args = []string{comspec}
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: windowsBatchCommandLine(comspec, resolved, args)}
		return cmd
	}
	if ctx != nil {
		return exec.CommandContext(ctx, resolved, args...)
	}
	return exec.Command(resolved, args...)
}
