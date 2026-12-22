package ignite

import (
	"strconv"
	"strings"
)

type netstatListener struct {
	port int
	pid  int
}

// parseNetstatListeners parses `netstat -ano` output into TCP LISTENING
// endpoints (IPv4 and IPv6 rows). The header is localized on some Windows
// installs, so only the row shape and the LISTENING state are relied on.
func parseNetstatListeners(out string) []netstatListener {
	var res []netstatListener
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimRight(line, "\r"))
		if len(fields) < 5 || !strings.EqualFold(fields[0], "TCP") {
			continue
		}
		if !strings.EqualFold(fields[3], "LISTENING") {
			continue
		}
		i := strings.LastIndex(fields[1], ":")
		if i < 0 {
			continue
		}
		port, err := strconv.Atoi(fields[1][i+1:])
		if err != nil || port <= 0 {
			continue
		}
		pid, err := strconv.Atoi(fields[4])
		if err != nil {
			continue
		}
		res = append(res, netstatListener{port: port, pid: pid})
	}
	return res
}
