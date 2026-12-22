//go:build windows

package ignite

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// portHolderInfo asks netstat for the PID listening on port (best effort).
func portHolderInfo(port int) PortHolder {
	h := PortHolder{Port: port}
	out, err := exec.Command("netstat", "-ano", "-p", "tcp").Output()
	if err != nil {
		return h
	}
	suffix := fmt.Sprintf(":%d", port)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || !strings.EqualFold(fields[0], "TCP") {
			continue
		}
		if !strings.HasSuffix(fields[1], suffix) {
			continue
		}
		if !strings.EqualFold(fields[3], "LISTENING") {
			continue
		}
		if pid, err := strconv.Atoi(fields[4]); err == nil {
			h.PID = pid
			return h
		}
	}
	return h
}
