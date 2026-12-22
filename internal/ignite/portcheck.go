package ignite

import (
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// PortHolder describes the process listening on a port.
type PortHolder struct {
	Port    int
	PID     int
	Command string
}

func (h PortHolder) describe() string {
	if h.PID <= 0 {
		return "未知进程"
	}
	if h.Command != "" {
		return fmt.Sprintf("pid %d · %s", h.PID, h.Command)
	}
	return fmt.Sprintf("pid %d", h.PID)
}

// checkPort reports whether TCP port is occupied and, when it is, which
// process listens on it.
func checkPort(port int) (PortHolder, bool) {
	if port <= 0 {
		return PortHolder{}, false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return portHolderInfo(port), true
	}
	if h := portHolderInfo(port); h.PID > 0 {
		return h, true
	}
	return PortHolder{}, false
}

// killPortHolder ends the process listening on the port: a graceful terminate
// (SIGTERM on unix, taskkill on Windows), then a forced kill if it is still
// alive after 3 seconds.
func killPortHolder(h PortHolder) error {
	if h.PID <= 0 {
		return errors.New("未找到占用端口的进程")
	}
	if h.PID == os.Getpid() {
		return errors.New("不能结束启动器自身")
	}
	if err := terminatePID(h.PID); err != nil {
		return err
	}
	for i := 0; i < 30; i++ {
		time.Sleep(100 * time.Millisecond)
		if !pidAlive(h.PID) {
			return nil
		}
	}
	if err := killPID(h.PID); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	if pidAlive(h.PID) {
		return fmt.Errorf("进程 %d 仍在运行", h.PID)
	}
	return nil
}
