//go:build !windows

package ignite

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// findLsof locates the lsof binary: PATH first (Linux), then the macOS path.
func findLsof() string {
	if p, err := exec.LookPath("lsof"); err == nil {
		return p
	}
	return "/usr/sbin/lsof"
}

// portHolderInfo asks lsof for the listener on port (best effort).
func portHolderInfo(port int) PortHolder {
	h := PortHolder{Port: port}
	cmd := exec.Command(findLsof(), "-nP", fmt.Sprintf("-iTCP:%d", port), "-sTCP:LISTEN", "-Fpc")
	out, err := cmd.Output()
	if err != nil {
		return h
	}
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			if pid, err := strconv.Atoi(strings.TrimSpace(line[1:])); err == nil && h.PID == 0 {
				h.PID = pid
			}
		case 'c':
			if h.Command == "" {
				h.Command = strings.TrimSpace(line[1:])
			}
		}
		if h.PID != 0 && h.Command != "" {
			break
		}
	}
	return h
}
