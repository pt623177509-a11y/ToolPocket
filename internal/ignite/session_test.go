package ignite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestSessionStatePersists(t *testing.T) {
	m, _ := setupModel(t)
	m.split.Pos = 410
	driver := open(t, m)
	click(t, driver, "选择 库存服务")
	click(t, driver, "SQL")
	m.query = "abc"
	m.svcFilter = "库存"
	m.onlyProblems = true
	m.lastFrame = &frameState{X: 12, Y: 34, Width: 1000, Height: 700}
	m.saveUIState()

	m2 := newModel(m.eng)
	if m2.split.Pos != 410 {
		t.Fatalf("sidebar width = %v, want 410", m2.split.Pos)
	}
	if m2.selected != "svc-bbb" {
		t.Fatalf("selected = %q, want svc-bbb", m2.selected)
	}
	if m2.detailTab != "SQL" {
		t.Fatalf("tab = %q, want SQL", m2.detailTab)
	}
	if m2.query != "abc" || m2.svcFilter != "库存" || !m2.onlyProblems {
		t.Fatalf("search/filter state lost: %q %q %v", m2.query, m2.svcFilter, m2.onlyProblems)
	}
	if m2.selectedProject != "demo" {
		t.Fatalf("selected project lost: %q", m2.selectedProject)
	}
	if m2.savedFrame == nil || m2.savedFrame.Width != 1000 || m2.savedFrame.X != 12 {
		t.Fatalf("window frame lost: %+v", m2.savedFrame)
	}
}

func TestSidebarFilterShowsOnlyMatches(t *testing.T) {
	m, _ := setupModel(t)
	m.svcFilter = "库存"
	driver := open(t, m)
	if !hasHit(driver, "选择 库存服务") {
		t.Fatal("matching service should be visible")
	}
	if hasHit(driver, "选择 订单服务") {
		t.Fatal("non-matching service should be hidden")
	}
	if !shows(driver, "匹配 1 个服务") {
		t.Fatal("filter count should be shown")
	}
}

func TestOnlyProblemsAndSearchNavigation(t *testing.T) {
	m, _ := setupModel(t)
	rt := m.eng.Runtime("svc-aaa")
	rt.append("INFO normal line")
	rt.append("WARN warn line")
	rt.append("ERROR error line")
	m.onlyProblems = true
	m.query = "line"
	driver := open(t, m)
	if !shows(driver, "warn line") || !shows(driver, "error line") {
		t.Fatal("filtered log should show WARN and ERROR lines")
	}
	if shows(driver, "normal line") {
		t.Fatal("INFO line should be hidden by 只看错误")
	}
	if len(m.matches) != 2 {
		t.Fatalf("matches = %v, want 2", m.matches)
	}
	if !hasHit(driver, "下一个") || !hasHit(driver, "上一个") {
		t.Fatal("match navigation buttons should be shown")
	}
	click(t, driver, "下一个")
	if m.matchPos != 1 {
		t.Fatalf("matchPos = %d, want 1", m.matchPos)
	}
	click(t, driver, "下一个")
	if m.matchPos != 0 {
		t.Fatalf("match navigation should wrap, matchPos = %d", m.matchPos)
	}
	click(t, driver, "上一个")
	if m.matchPos != 1 {
		t.Fatalf("prev should wrap back, matchPos = %d", m.matchPos)
	}
}

func TestSearchKeepsContextLines(t *testing.T) {
	m, _ := setupModel(t)
	rt := m.eng.Runtime("svc-aaa")
	rt.append("INFO before context")
	rt.append("ERROR the needle")
	rt.append("INFO after context")
	m.query = "needle"
	driver := open(t, m)
	if !shows(driver, "ERROR the needle") || !shows(driver, "before context") || !shows(driver, "after context") {
		t.Fatal("search should highlight matches but keep surrounding log lines")
	}
	if len(m.matches) != 1 || m.matches[0] != 1 {
		t.Fatalf("matches = %v, want [1]", m.matches)
	}
	if !shows(driver, "1/1") {
		t.Fatal("match counter 1/1 should be shown")
	}
}

func TestClearLogEmptiesBuffers(t *testing.T) {
	m, _ := setupModel(t)
	rt := m.eng.Runtime("svc-aaa")
	rt.append("INFO hello")
	rt.append("DEBUG [main] a.B.m - ==>  Preparing: SELECT 1")
	rt.append("DEBUG [main] a.B.m - ==> Parameters: ")
	m.eng.ClearLog("svc-aaa")
	if len(rt.Lines()) != 0 || len(rt.SQLs()) != 0 {
		t.Fatalf("clear did not empty buffers: %d lines, %d sqls", len(rt.Lines()), len(rt.SQLs()))
	}
}

func TestStartCommandText(t *testing.T) {
	e := &Engine{}
	if got := e.startCommandText(Service{Kind: "npm", ModuleDir: "/tmp/web", NpmScript: "dev"}); !strings.Contains(got, "run 'dev'") || !strings.Contains(got, "cd '/tmp/web'") {
		t.Fatalf("npm command text = %q", got)
	}
	got := e.startCommandText(Service{ModuleDir: "/m", MainClass: "a.Main", Profile: "uat", JDK: "/jdk"})
	if !strings.Contains(got, "PROFILES_ACTIVE='uat'") || !strings.Contains(got, "'/jdk/bin/java'") || !strings.Contains(got, "a.Main") {
		t.Fatalf("java command text = %q", got)
	}
}

func TestPortTagIsClickableHit(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	m.eng.Runtime("svc-aaa").setPorts([]int{8080})
	click(t, driver, "选择 库存服务")
	if !hasHit(driver, "打开端口 8080") {
		t.Fatal("port tag should be a clickable hit")
	}
}

func TestActiveServiceHidesHeader(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	if !hasHit(driver, "编辑") {
		t.Fatal("stopped service should show the header actions")
	}
	rt := m.eng.Runtime("svc-aaa")
	rt.setStatus(StatusRunning, "")
	click(t, driver, "日志")
	if hasHit(driver, "编辑") || hasHit(driver, "重启") || hasHit(driver, "检查端口") {
		t.Fatal("running service should hide the name/info/action header")
	}
	if !hasHit(driver, "SQL") {
		t.Fatal("log/SQL tabs should stay available while running")
	}
	rt.setStatus(StatusStopped, "")
	click(t, driver, "日志")
	if !hasHit(driver, "编辑") {
		t.Fatal("header should come back after the service stops")
	}
}

func TestImportChooseDirectory(t *testing.T) {
	m, projRoot := setupModel(t)
	proj := filepath.Join(projRoot, "webproj")
	ui := filepath.Join(proj, "web-ui")
	if err := os.MkdirAll(ui, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ui, "package.json"), []byte(`{"scripts":{"dev":"vite"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// discoverProjects needs an IDEA project marker
	if err := os.MkdirAll(filepath.Join(proj, ".idea"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".idea", "workspace.xml"), []byte(`<project/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	driver := open(t, m)
	click(t, driver, "导入服务")
	if err := driver.QueueOpenDirectory(projRoot, nil); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "选择目录")
	if m.importRoot != projRoot {
		t.Fatalf("importRoot = %q, want %q", m.importRoot, projRoot)
	}
	waitFor(t, driver, func() bool { return !m.importScanning && len(m.importItems) == 1 })
	if m.importItems[0].Service.Kind != "npm" {
		t.Fatalf("rescan after choosing directory failed: %+v", m.importItems)
	}
}

func hitCenter(t *testing.T, driver *app.Driver, label string) (float32, float32) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel {
			b := hit.Bounds
			return b.X + b.Width/2, b.Y + b.Height/2
		}
	}
	t.Fatalf("no hit named %q", label)
	return 0, 0
}

func dragLabel(t *testing.T, driver *app.Driver, source, target string) {
	t.Helper()
	sx, sy := hitCenter(t, driver, source)
	tx, ty := hitCenter(t, driver, target)
	if err := driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 6; i++ {
		f := float32(i) / 6
		if err := driver.Move(sx+(tx-sx)*f, sy+(ty-sy)*f); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Release(tx, ty, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
}

func serviceOrder(e *Engine, group string, npm bool) []string {
	var ids []string
	for _, s := range e.Services() {
		if groupNameOf(s) == group && s.isNPM() == npm {
			ids = append(ids, s.Name)
		}
	}
	return ids
}

func serviceIDs(e *Engine) []string {
	var ids []string
	for _, s := range e.Services() {
		ids = append(ids, s.ID)
	}
	return ids
}

func TestDragReordersServicesAcrossKinds(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddServices([]Service{{ID: "svc-npm", Name: "前端", Kind: "npm", Group: "demo", ModuleDir: "/tmp/web", NpmScript: "dev", CompileMode: "direct"}})
	driver := open(t, m)

	// npm 与 Java 之间也能拖动调整顺序
	dragLabel(t, driver, "选择 库存服务", "选择 前端")
	waitFor(t, driver, func() bool {
		return equalStrings(serviceIDs(m.eng), []string{"svc-aaa", "svc-npm", "svc-bbb"})
	})
	dragLabel(t, driver, "选择 前端", "选择 订单服务")
	waitFor(t, driver, func() bool {
		return equalStrings(serviceIDs(m.eng), []string{"svc-npm", "svc-aaa", "svc-bbb"})
	})
	m2 := newModel(m.eng)
	if got := serviceIDs(m2.eng); !equalStrings(got, []string{"svc-npm", "svc-aaa", "svc-bbb"}) {
		t.Fatalf("order not persisted: %v", got)
	}
}

func TestDragReordersGroupsAndPersists(t *testing.T) {
	m, _ := setupModel(t)
	other, _ := m.eng.Service("svc-bbb")
	other.Group = "other"
	m.eng.UpdateService(other)
	driver := open(t, m)
	waitFor(t, driver, func() bool { return len(m.groupOrder) == 2 })
	if !equalStrings(m.groupOrder, []string{"demo", "other"}) {
		t.Fatalf("initial group order = %v", m.groupOrder)
	}
	// drag the second group onto the first
	demoID, _ := m.groupOrder[0], m.groupOrder[1]
	_ = demoID
	// project rows are labelled 选择项目 <name>
	dragLabel(t, driver, "选择项目 other", "选择项目 demo")
	waitFor(t, driver, func() bool { return equalStrings(m.groupOrder, []string{"other", "demo"}) })
	m2 := newModel(m.eng)
	if !equalStrings(m2.groupOrder, []string{"other", "demo"}) {
		t.Fatalf("group order not persisted: %v", m2.groupOrder)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRenameGroupUpdatesServicesAndState(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	m.openRenameGroup("demo")
	// any click repaints and shows the rename modal
	click(t, driver, "选择 库存服务")
	if !m.renameOpen {
		t.Fatal("rename modal should be open")
	}
	m.renameText = "demo-v2"
	click(t, driver, "保存")
	if m.renameOpen {
		t.Fatal("save should close the rename modal")
	}
	for _, s := range m.eng.Services() {
		if groupNameOf(s) != "demo-v2" {
			t.Fatalf("service %q still in group %q", s.Name, s.Group)
		}
	}
	if m.selectedProject != "demo-v2" {
		t.Fatalf("selected project not renamed: %q", m.selectedProject)
	}
	if indexOfName(m.groupOrder, "demo-v2") < 0 || indexOfName(m.groupOrder, "demo") >= 0 {
		t.Fatalf("group order not renamed: %v", m.groupOrder)
	}
}

func TestStartFromRowSelectsThatService(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	if m.selected != "svc-aaa" {
		t.Fatalf("selected = %q, want svc-aaa", m.selected)
	}
	// find the 启动 button inside the 库存服务 row
	var row gfx.Hit
	for _, h := range driver.Snapshot().Hits {
		if h.Label == "选择 库存服务" {
			row = h
		}
	}
	var clicked bool
	for _, h := range driver.Snapshot().Hits {
		if h.Label == "启动" {
			cx, cy := h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2
			if cx >= row.Bounds.X && cx <= row.Bounds.X+row.Bounds.Width && cy >= row.Bounds.Y && cy <= row.Bounds.Y+row.Bounds.Height {
				if err := driver.Click(cx, cy); err != nil {
					t.Fatal(err)
				}
				clicked = true
				break
			}
		}
	}
	if !clicked {
		t.Fatal("no 启动 button found in the 库存服务 row")
	}
	if m.selected != "svc-bbb" {
		t.Fatalf("clicking 启动 should select the service, selected=%q", m.selected)
	}
}

func TestNacosRegistrationCapturedAndShown(t *testing.T) {
	m, _ := setupModel(t)
	rt := m.eng.Runtime("svc-aaa")
	rt.append("2026-12-18 18:14:18.673 INFO c.a.c.n.r.NacosServiceRegistry [main] nacos registry, DEFAULT_GROUP order-service 127.0.0.1:8080 register finished")
	n, addr, ok := rt.NacosRegistration()
	if !ok || n != "order-service" || addr != "127.0.0.1:8080" {
		t.Fatalf("NacosRegistration = %q %q %v", n, addr, ok)
	}
	driver := open(t, m)
	if !shows(driver, "Nacos 已注册") || !shows(driver, "order-service") {
		t.Fatal("right pane should show the Nacos registration")
	}
	if !shows(driver, "Nacos") {
		t.Fatal("service row should show a Nacos tag")
	}
	rt.clearNacos()
	if _, _, ok := rt.NacosRegistration(); ok {
		t.Fatal("clearNacos should clear the registration")
	}
}

func TestRemoveServiceFromModal(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	m.openRemove(Service{ID: "svc-bbb", Name: "库存服务"})
	click(t, driver, "选择 库存服务") // repaint with the modal open
	if !shows(driver, "移除服务") {
		t.Fatal("remove modal should be visible")
	}
	click(t, driver, "移除")
	if m.removeOpen {
		t.Fatal("remove should close the modal")
	}
	if _, ok := m.eng.Service("svc-bbb"); ok {
		t.Fatal("service should be removed")
	}
	if len(m.eng.Services()) != 1 || m.selected == "svc-bbb" {
		t.Fatalf("selection not updated after remove: selected=%q", m.selected)
	}
}

func TestFailureJumpsToLogAndCopiesSummary(t *testing.T) {
	m, _ := setupModel(t)
	rt := m.eng.Runtime("svc-aaa")
	rt.append("2026-12-18 INFO starting")
	rt.append("2026-12-18 ERROR failed to start: boom")
	rt.append("java.lang.IllegalStateException: boom")
	rt.setFailed("启动失败")
	sum := rt.FailureSummary()
	if !strings.Contains(sum, "ERROR failed to start") || !strings.Contains(sum, "IllegalStateException") {
		t.Fatalf("failure summary = %q", sum)
	}
	driver := open(t, m)
	if m.detailTab != "日志" {
		t.Fatalf("failure should switch to the log tab, tab=%q", m.detailTab)
	}
	if m.follow {
		t.Fatal("failure should stop auto-follow so the error stays in view")
	}
	if !hasHit(driver, "复制错误") {
		t.Fatal("failed service should offer 复制错误")
	}
}

func TestLogWrapTogglePersists(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	if !m.logWrap {
		t.Fatal("log wrap should default to on")
	}
	if !hasHit(driver, "自动换行") {
		t.Fatal("wrap toggle should exist")
	}
	click(t, driver, "自动换行")
	if m.logWrap {
		t.Fatal("clicking 自动换行 should turn wrapping off")
	}
	m2 := newModel(m.eng)
	if m2.logWrap {
		t.Fatal("wrap setting should persist")
	}
}

func TestSwitchServiceScrollsLogToEnd(t *testing.T) {
	m, _ := setupModel(t)
	for i := 0; i < 160; i++ {
		m.eng.Runtime("svc-aaa").append("aaa log line")
	}
	for i := 0; i < 160; i++ {
		m.eng.Runtime("svc-bbb").append("bbb log line")
	}
	m.follow = false // as if the user had scrolled up on the first service
	driver := open(t, m)
	click(t, driver, "选择 库存服务")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.selected != "svc-bbb" {
		t.Fatalf("selected = %q, want svc-bbb", m.selected)
	}
	if !m.follow {
		t.Fatal("switching service should re-enable auto-follow")
	}
	_, last := m.logView.Visible()
	if len(m.logSource) == 0 || last < len(m.logSource) {
		t.Fatalf("log view not at end after switch: visible end=%d of %d", last, len(m.logSource))
	}
}

func TestDragReordersMixedKindsInFolder(t *testing.T) {
	for _, folderView := range []bool{true, false} {
		m, _ := setupModel(t)
		m.eng.AddFolder("demo", "后端")
		m.eng.MoveServiceToFolder("svc-aaa", "后端")
		m.eng.MoveServiceToFolder("svc-bbb", "后端")
		m.eng.AddServices([]Service{{ID: "svc-npm", Name: "前端", Kind: "npm", Group: "demo", Folder: "后端", ModuleDir: "/tmp/web", NpmScript: "dev", CompileMode: "direct"}})
		driver := open(t, m)
		if folderView {
			click(t, driver, "选择文件夹 后端")
		}
		dragLabel(t, driver, "选择 库存服务", "选择 前端")
		waitFor(t, driver, func() bool {
			return equalStrings(serviceIDs(m.eng), []string{"svc-aaa", "svc-npm", "svc-bbb"})
		})
	}
}
