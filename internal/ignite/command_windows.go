//go:build windows

package ignite

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const createNoWindow = 0x08000000

// hideWindow configures cmd so Windows does not flash a console window when
// ToolPocket is built with -H=windowsgui.
func hideWindow(cmd *exec.Cmd) *exec.Cmd {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
	return cmd
}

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
		return hideWindow(cmd)
	}
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = exec.CommandContext(ctx, resolved, args...)
	} else {
		cmd = exec.Command(resolved, args...)
	}
	return hideWindow(cmd)
}
