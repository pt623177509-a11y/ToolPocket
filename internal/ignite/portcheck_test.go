package ignite

import (
	"fmt"
	"net"
	"testing"
)

func TestCheckPortFreeAndBusy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if h, busy := checkPort(port); !busy {
		t.Fatalf("port %d should be busy, holder=%+v", port, h)
	}
	_ = ln.Close()
	if h, busy := checkPort(port); busy {
		t.Fatalf("port %d should be free after close, holder=%+v", port, h)
	}
}

func TestStartChecksPortAndAsks(t *testing.T) {
	m, _ := setupModel(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	svc, _ := m.eng.Service("svc-aaa")
	svc.Port = port
	m.eng.UpdateService(svc)

	driver := open(t, m)
	click(t, driver, "启动")
	if !m.portConflictOpen {
		t.Fatal("occupied port should open the conflict dialog")
	}
	if !shows(driver, "端口被占用") || !shows(driver, fmt.Sprintf("端口 %d", port)) {
		t.Fatal("conflict dialog should name the port")
	}
	click(t, driver, "取消")
	if m.portConflictOpen || len(m.pendingStarts) != 0 {
		t.Fatal("cancel should close the dialog and drop the pending start")
	}
	if st, _ := m.eng.StatusOf("svc-aaa"); st != StatusStopped {
		t.Fatalf("service must not start after cancel, status=%s", st)
	}
}

func TestCheckPortButtonShowsOccupied(t *testing.T) {
	m, _ := setupModel(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	svc, _ := m.eng.Service("svc-aaa")
	svc.Port = port
	m.eng.UpdateService(svc)

	driver := open(t, m)
	click(t, driver, "检查端口")
	if !shows(driver, fmt.Sprintf("端口 %d 被占用", port)) {
		t.Fatal("port check should report the occupied port")
	}
	if !hasHit(driver, "结束占用进程") {
		t.Fatal("a kill button should be offered for the occupying process")
	}
}
