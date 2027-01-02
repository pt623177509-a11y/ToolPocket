package ignite

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func TestKeepServicesOnExitSettingDefaultsOnAndPersists(t *testing.T) {
	m, _ := setupModel(t)
	if !m.keepServicesOnExit() {
		t.Fatal("退出时保留服务运行应默认开启")
	}
	page := ui.NewPage(ui.PageConfig{View: func() { m.SettingsView(*ui.PageTheme()) }})
	driver, err := app.NewDriver(desktop.Configure(page, config()), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	click(t, driver, "退出时保留服务运行")
	if m.keepServicesOnExit() {
		t.Fatal("切换开关后应关闭退出时保留服务")
	}
	m2 := newModel(m.eng)
	if m2.keepServicesOnExit() {
		t.Fatal("关闭后的设置应写入 ui.json 并在重启后保留")
	}

	page2 := ui.NewPage(ui.PageConfig{View: func() { m2.SettingsView(*ui.PageTheme()) }})
	driver2, err := app.NewDriver(desktop.Configure(page2, config()), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver2.Close)
	click(t, driver2, "退出时保留服务运行")
	if !m2.keepServicesOnExit() {
		t.Fatal("再次切换后应重新开启退出时保留服务")
	}
	if !newModel(m.eng).keepServicesOnExit() {
		t.Fatal("重新开启的设置应持久化")
	}
}

func TestStaleRunningRecordIsDroppedOnLoad(t *testing.T) {
	dir := t.TempDir()
	eng := newEngine(dir, filepath.Join(dir, "projects"))
	eng.AddServices([]Service{{ID: "svc-stale", Name: "旧服务", Group: "demo"}})
	dead := runningRecord{ID: "svc-stale", PID: 2147483646, Token: "dead-token"}
	if err := os.WriteFile(filepath.Join(dir, "running.json"), []byte(`{"services":{"svc-stale":{"id":"svc-stale","pid":2147483646,"token":"dead-token"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	eng2 := newEngine(dir, filepath.Join(dir, "projects"))
	if recs := eng2.loadRunningRecords(); len(recs) != 0 {
		t.Fatalf("失效的运行记录应被丢弃：%+v", recs)
	}
	if st, _ := eng2.Runtime("svc-stale").Status(); statusActive(st) {
		t.Fatalf("失效记录不应被识别为运行中，实际状态 %v", st)
	}
	_ = dead
}
