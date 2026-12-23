//go:build windows

package ignite

import (
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

// netstatListeners asks netstat for every TCP LISTENING endpoint. No -p
// filter so IPv6 (TCPv6) listeners are included too.
func netstatListeners() []netstatListener {
	out, err := hideWindow(exec.Command("netstat", "-ano")).Output()
	if err != nil {
		return nil
	}
	return parseNetstatListeners(string(out))
}

// portHolderInfo asks netstat for the PID listening on port and tasklist for
// its image name (best effort).
func portHolderInfo(port int) PortHolder {
	h := PortHolder{Port: port}
	for _, l := range netstatListeners() {
		if l.port == port {
			h.PID = l.pid
			h.Command = processName(l.pid)
			return h
		}
	}
	return h
}

// processName asks tasklist for the image name of pid (best effort, e.g.
// "java.exe").
func processName(pid int) string {
	out, err := hideWindow(exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH")).Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	if !strings.HasPrefix(line, `"`) {
		return ""
	}
	rest := line[1:]
	if i := strings.Index(rest, `","`); i >= 0 {
		return rest[:i]
	}
	return strings.Trim(rest, `"`)
}

// processTreePIDs returns root and every process below it. Windows has no
// process groups like POSIX, so a Toolhelp32 snapshot gives the tree.
func processTreePIDs(root int) []int {
	if root <= 0 {
		return nil
	}
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	children := map[int][]int{}
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = syscall.Process32First(snap, &entry); err == nil; err = syscall.Process32Next(snap, &entry) {
		children[int(entry.ParentProcessID)] = append(children[int(entry.ParentProcessID)], int(entry.ProcessID))
	}
	seen := map[int]bool{root: true}
	out := []int{root}
	for i := 0; i < len(out); i++ {
		for _, c := range children[out[i]] {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// listenPorts returns the TCP ports in LISTEN state owned by root or any of
// its descendants.
func listenPorts(root int) []int {
	pids := map[int]bool{}
	for _, pid := range processTreePIDs(root) {
		pids[pid] = true
	}
	seen := map[int]bool{}
	for _, l := range netstatListeners() {
		if pids[l.pid] {
			seen[l.port] = true
		}
	}
	if len(seen) == 0 {
		return nil
	}
	ports := make([]int, 0, len(seen))
	for p := range seen {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports
}
