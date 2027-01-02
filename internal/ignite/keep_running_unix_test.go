//go:build !windows

package ignite

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func fakeNPMFixture(t *testing.T) (dir, projRoot, script, appDir string, svc Service) {
	t.Helper()
	dir = t.TempDir()
	scriptDir := t.TempDir()
	script = filepath.Join(scriptDir, "fake-npm.sh")
	content := "#!/bin/sh\necho \"fake-npm started $@\"\ni=0\nwhile true; do echo \"tick $i\"; i=$((i+1)); sleep 0.05; done\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	projRoot = filepath.Join(dir, "projects")
	if err := os.MkdirAll(projRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	appDir = filepath.Join(dir, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	svc = Service{
		ID:          "svc-fake-npm",
		Name:        "前端",
		Kind:        "npm",
		CompileMode: "direct",
		NpmBin:      script,
		NpmScript:   "dev",
		ModuleDir:   appDir,
		Group:       "demo",
	}
	return
}

func fakeNPMService(t *testing.T) (*model, Service, string, string) {
	t.Helper()
	dir, projRoot, _, _, svc := fakeNPMFixture(t)
	eng := newEngine(dir, projRoot)
	eng.notify = func(string, string) {}
	eng.SetInvalidator(&app.Invalidator{})
	eng.AddServices([]Service{svc})
	return newModel(eng), svc, dir, projRoot
}

func runtimeLinesContain(rt *Runtime, want string) bool {
	for _, line := range rt.Lines() {
		if strings.Contains(line, want) {
			return true
		}
	}
	return false
}

func runtimePID(rt *Runtime) int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.pid
}

// TestKeepServicesOnExitAdoptsRunningProcess covers: Ignite exits with the
// default setting, the service process keeps running and logging, and a new
// Ignite instance recognises it, loads its console and follows new output.
func TestKeepServicesOnExitAdoptsRunningProcess(t *testing.T) {
	m, svc, dir, projRoot := fakeNPMService(t)
	m.eng.Start(svc.ID)
	rt := m.eng.Runtime(svc.ID)
	waitUntil(t, 5*time.Second, func() bool {
		return runtimeLinesContain(rt, "fake-npm started")
	})
	pid := runtimePID(rt)
	if pid <= 0 {
		t.Fatal("启动后应记录进程 PID")
	}
	t.Cleanup(func() { killGroup(pid) })
	rec := m.eng.loadRunningRecords()[svc.ID]
	if rec.PID != pid || rec.Token == "" {
		t.Fatalf("运行记录不完整：%+v", rec)
	}

	// Default setting: exiting Ignite leaves the process alone.
	if !m.keepServicesOnExit() {
		t.Fatal("默认应保留服务运行")
	}
	m.onExit()
	if !pidAlive(pid) {
		t.Fatal("退出时保留服务开启后，关闭 Ignite 不应结束服务进程")
	}

	// A fresh Ignite instance adopts the still-running service.
	eng2 := newEngine(dir, projRoot)
	eng2.notify = func(string, string) {}
	eng2.SetInvalidator(&app.Invalidator{})
	rt2 := eng2.Runtime(svc.ID)
	if st, _ := rt2.Status(); st != StatusRunning {
		t.Fatalf("重启后应识别为运行中，实际状态 %v", st)
	}
	if got := runtimePID(rt2); got != pid {
		t.Fatalf("重启后接管的 PID = %d，期望 %d", got, pid)
	}
	lines := rt2.Lines()
	if len(lines) == 0 {
		t.Fatal("重启后应加载已有控制台日志")
	}
	foundStart, before := false, 0
	for _, line := range lines {
		if strings.Contains(line, "fake-npm started") {
			foundStart = true
		}
		if strings.Contains(line, "tick ") {
			before++
		}
	}
	if !foundStart || before == 0 {
		t.Fatalf("重启后的控制台缺少启动输出或运行日志：%v", lines)
	}

	// New output written after adoption keeps arriving in the console.
	waitUntil(t, 5*time.Second, func() bool {
		count := 0
		for _, line := range rt2.Lines() {
			if strings.Contains(line, "tick ") {
				count++
			}
		}
		return count > before
	})

	// Clearing the console while the process runs keeps following new output.
	eng2.ClearLog(svc.ID)
	waitUntil(t, 5*time.Second, func() bool {
		for _, line := range rt2.Lines() {
			if strings.Contains(line, "tick ") {
				return true
			}
		}
		return false
	})

	// Stopping an adopted service ends the process and clears its record.
	eng2.Stop(svc.ID)
	waitUntil(t, 5*time.Second, func() bool {
		st, _ := rt2.Status()
		return st == StatusStopped || st == StatusFailed
	})
	waitUntil(t, 3*time.Second, func() bool { return !pidAlive(pid) })
	if recs := eng2.loadRunningRecords(); len(recs) != 0 {
		t.Fatalf("停止后应清除运行记录：%+v", recs)
	}
}

// TestKeepRunningHelperProcess is run as a child process by
// TestProcessSurvivesParentExitAndIsAdopted. It starts a service and exits
// without stopping it, the way Ignite quits with the default setting.
func TestKeepRunningHelperProcess(t *testing.T) {
	if os.Getenv("IGNITE_KEEP_HELPER") != "1" {
		return
	}
	dir, projRoot := os.Getenv("IGNITE_KEEP_DIR"), os.Getenv("IGNITE_KEEP_PROJ")
	eng := newEngine(dir, projRoot)
	eng.notify = func(string, string) {}
	svc := Service{
		ID:          "svc-fake-npm",
		Name:        "前端",
		Kind:        "npm",
		CompileMode: "direct",
		NpmBin:      os.Getenv("IGNITE_KEEP_SCRIPT"),
		NpmScript:   "dev",
		ModuleDir:   os.Getenv("IGNITE_KEEP_APP"),
		Group:       "demo",
	}
	eng.AddServices([]Service{svc})
	eng.Start(svc.ID)
	rt := eng.Runtime(svc.ID)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if runtimeLinesContain(rt, "fake-npm started") {
			os.Exit(0)
		}
		time.Sleep(30 * time.Millisecond)
	}
	os.Exit(2)
}

func TestProcessSurvivesParentExitAndIsAdopted(t *testing.T) {
	dir, projRoot, script, appDir, svc := fakeNPMFixture(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestKeepRunningHelperProcess$")
	cmd.Env = append(os.Environ(),
		"IGNITE_KEEP_HELPER=1",
		"IGNITE_KEEP_DIR="+dir,
		"IGNITE_KEEP_PROJ="+projRoot,
		"IGNITE_KEEP_SCRIPT="+script,
		"IGNITE_KEEP_APP="+appDir,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper process failed: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "running.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rf runningFile
	if err := json.Unmarshal(raw, &rf); err != nil {
		t.Fatal(err)
	}
	rec, ok := rf.Services[svc.ID]
	if !ok || rec.PID <= 0 {
		t.Fatalf("运行记录缺失：%s", raw)
	}
	pid := rec.PID
	t.Cleanup(func() { killGroup(pid) })
	if !pidAlive(pid) {
		t.Fatal("Ignite 进程退出后服务进程不应随之结束")
	}

	eng := newEngine(dir, projRoot)
	eng.notify = func(string, string) {}
	eng.SetInvalidator(&app.Invalidator{})
	rt := eng.Runtime(svc.ID)
	if st, _ := rt.Status(); st != StatusRunning {
		t.Fatalf("新进程应识别服务为运行中，实际状态 %v", st)
	}
	if got := runtimePID(rt); got != pid {
		t.Fatalf("接管 PID = %d，期望 %d", got, pid)
	}
	if !runtimeLinesContain(rt, "fake-npm started") {
		t.Fatalf("新进程应加载已有控制台日志：%v", rt.Lines())
	}
	before := 0
	for _, line := range rt.Lines() {
		if strings.Contains(line, "tick ") {
			before++
		}
	}
	waitUntil(t, 5*time.Second, func() bool {
		count := 0
		for _, line := range rt.Lines() {
			if strings.Contains(line, "tick ") {
				count++
			}
		}
		return count > before
	})
	eng.Stop(svc.ID)
	waitUntil(t, 5*time.Second, func() bool { return !pidAlive(pid) })
}

// TestExitStopsServicesWhenSettingOff verifies the switch turns off keeping
// services alive.
func TestExitStopsServicesWhenSettingOff(t *testing.T) {
	m, svc, _, _ := fakeNPMService(t)
	m.eng.Start(svc.ID)
	rt := m.eng.Runtime(svc.ID)
	waitUntil(t, 5*time.Second, func() bool {
		return runtimeLinesContain(rt, "fake-npm started")
	})
	pid := runtimePID(rt)
	t.Cleanup(func() { syscall.Kill(-pid, syscall.SIGKILL) })
	m.keepServices = false
	m.onExit()
	if pidAlive(pid) {
		t.Fatal("关闭退出时保留服务后，退出应停止正在运行的服务")
	}
	if recs := m.eng.loadRunningRecords(); len(recs) != 0 {
		t.Fatalf("停止后应清除运行记录：%+v", recs)
	}
}
