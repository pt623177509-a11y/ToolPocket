//go:build windows

package ignite

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

const createNewProcessGroup = 0x00000200

// setProcessGroup starts the command in a new process group, so its process
// tree can be terminated together with taskkill /T.
func setProcessGroup(cmd *exec.Cmd) {
	hideWindow(cmd)
	cmd.SysProcAttr.CreationFlags |= createNewProcessGroup
}

// terminateGroup ends the process and every child it started.
func terminateGroup(pid int) {
	_ = hideWindow(exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")).Run()
}

func killGroup(pid int)       { terminateGroup(pid) }
func groupAlive(pid int) bool { return pidAlive(pid) }

func taskkill(pid int) error {
	if pid <= 0 {
		return errors.New("无效的进程号")
	}
	out, err := hideWindow(exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")).CombinedOutput()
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

// processToken identifies one process instance by its creation time so a
// reused PID is not mistaken for the service process recorded earlier.
func processToken(pid int) string {
	if pid <= 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return ""
	}
	return strconv.FormatInt(created.Nanoseconds(), 10)
}

func processMatches(pid int, token string) bool {
	if pid <= 0 || token == "" || !pidAlive(pid) {
		return false
	}
	return processToken(pid) == token
}
