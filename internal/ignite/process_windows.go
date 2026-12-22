//go:build windows

package ignite

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"syscall"
)

const createNewProcessGroup = 0x00000200

// setProcessGroup starts the command in a new process group, so its process
// tree can be terminated together with taskkill /T.
func setProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNewProcessGroup
}

// terminateGroup ends the process and every child it started.
func terminateGroup(pid int) {
	_ = exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").Run()
}

func killGroup(pid int)       { terminateGroup(pid) }
func groupAlive(pid int) bool { return pidAlive(pid) }

func taskkill(pid int) error {
	if pid <= 0 {
		return errors.New("无效的进程号")
	}
	out, err := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").CombinedOutput()
	if err != nil && pidAlive(pid) {
		msg := string(out)
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

func terminatePID(pid int) error { return taskkill(pid) }
func killPID(pid int) error      { return taskkill(pid) }

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	const processQueryLimitedInformation = 0x1000
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	const stillActive = 259
	return code == stillActive
}
