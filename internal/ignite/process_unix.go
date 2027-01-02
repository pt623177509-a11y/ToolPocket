//go:build !windows

package ignite

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// setProcessGroup starts the command in its own process group so the whole
// tree it spawns can be stopped together.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateGroup(pid int)  { _ = syscall.Kill(-pid, syscall.SIGTERM) }
func killGroup(pid int)       { _ = syscall.Kill(-pid, syscall.SIGKILL) }
func groupAlive(pid int) bool { return syscall.Kill(-pid, 0) == nil }

func terminatePID(pid int) error {
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func killPID(pid int) error {
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// processToken identifies one process instance by its start time so a reused
// PID is not mistaken for the service process recorded earlier.
func processToken(pid int) string {
	if pid <= 0 {
		return ""
	}
	out, err := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return ""
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

func processMatches(pid int, token string) bool {
	if pid <= 0 || token == "" || !pidAlive(pid) {
		return false
	}
	return processToken(pid) == token
}
