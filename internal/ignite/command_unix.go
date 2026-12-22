//go:build !windows

package ignite

import (
	"context"
	"os/exec"
)

func platformCommand(ctx context.Context, bin string, args ...string) *exec.Cmd {
	if ctx != nil {
		return exec.CommandContext(ctx, bin, args...)
	}
	return exec.Command(bin, args...)
}
