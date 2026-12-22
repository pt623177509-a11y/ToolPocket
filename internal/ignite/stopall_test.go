//go:build !windows

package ignite

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestStopAllSyncKillsProcessGroups(t *testing.T) {
	e := &Engine{rt: map[string]*Runtime{}}
	cmd := exec.Command("/bin/sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	rt := e.Runtime("svc-x")
	rt.mu.Lock()
	rt.cmd = cmd
	rt.status = StatusRunning
	rt.mu.Unlock()

	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	e.StopAllSync()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		t.Fatal("process group was not ended by StopAllSync")
	}
	// the whole group must be gone, not only the leader
	if err := syscall.Kill(-pid, 0); err == nil {
		t.Fatal("process group still alive after StopAllSync")
	}
}
