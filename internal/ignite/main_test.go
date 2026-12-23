package ignite

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func setupModel(t *testing.T) (*model, string) {
	t.Helper()
	dir := t.TempDir()
	projRoot := filepath.Join(dir, "projects")
	if err := os.MkdirAll(projRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	svcs := []Service{
		{ID: "svc-aaa", Name: "订单服务", ModuleName: "order.server", MainClass: "com.demo.order.OrderApplication", Profile: "dev", CompileMode: "auto", Group: "demo"},
		{ID: "svc-bbb", Name: "库存服务", ModuleName: "stock.server", MainClass: "com.demo.stock.StockApplication", Profile: "dev", CompileMode: "direct", Group: "demo"},
	}
	if err := saveServices(filepath.Join(dir, "services.json"), svcs); err != nil {
		t.Fatal(err)
	}
	eng := newEngine(dir, projRoot)
	eng.notify = func(string, string) {}
	inv := &app.Invalidator{}
	eng.SetInvalidator(inv)
	return newModel(eng), projRoot
}

func open(t *testing.T, m *model) *app.Driver {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: m.page})
	cfg := config()
	cfg.Invalidator = m.eng.inv
	driver, err := app.NewDriver(desktop.Configure(page, cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return driver
}

func click(t *testing.T, driver *app.Driver, name string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel {
			b := hit.Bounds
			if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	var names []string
	for _, hit := range driver.Snapshot().Hits {
		if !hit.IsLabel {
			names = append(names, hit.Label)
		}
	}
	t.Fatalf("no control named %q on screen; have: %v", name, names)
}

func hasHit(driver *app.Driver, name string) bool {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel {
			return true
		}
	}
	return false
}

// waitFor advances the driver until cond is true (Effects run in the background).
func waitFor(t *testing.T, driver *app.Driver, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		_ = driver.Advance(20 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
	}
}

func shows(driver *app.Driver, want string) bool {
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, want) {
			return true
		}
	}
	return false
}

func TestShowsServicesAndSelects(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	if !strings.Contains(driver.Snapshot().Title, "Ignite") {
		t.Fatal("window title missing Ignite")
	}
	var titleCenter, importCenter, npmCenter, buttonsRight, servicesLeft float32
	for _, label := range driver.Snapshot().Labels {
		if label.Value == "Ignite" {
			titleCenter = label.Bounds.Y + label.Bounds.Height/2
			break
		}
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.IsLabel {
			continue
		}
		switch hit.Label {
		case "导入服务":
			importCenter = hit.Bounds.Y + hit.Bounds.Height/2
			buttonsRight = max(buttonsRight, hit.Bounds.Right())
		case "添加 npm 服务":
			npmCenter = hit.Bounds.Y + hit.Bounds.Height/2
			buttonsRight = max(buttonsRight, hit.Bounds.Right())
		case "选择 订单服务":
			servicesLeft = hit.Bounds.X
		}
	}
	if titleCenter == 0 || importCenter == 0 || npmCenter == 0 ||
		max(titleCenter, importCenter, npmCenter)-min(titleCenter, importCenter, npmCenter) > 1 {
		t.Fatalf("Ignite 名称和两个按钮未在同一行：名称 %v、导入 %v、npm %v", titleCenter, importCenter, npmCenter)
	}
	if servicesLeft == 0 || buttonsRight >= servicesLeft {
		t.Fatalf("两个按钮应留在左侧栏：右边界 %v，服务栏起点 %v", buttonsRight, servicesLeft)
	}
	if !hasHit(driver, "选择项目 demo") {
		t.Fatal("project column should list demo")
	}
	if !hasHit(driver, "选择 订单服务") || !hasHit(driver, "选择 库存服务") {
		t.Fatal("service column should list the selected project's services")
	}
	click(t, driver, "选择 库存服务")
	if m.selected != "svc-bbb" {
		t.Fatalf("clicking a row did not select it, selected=%q", m.selected)
	}
	click(t, driver, "编辑")
	if !m.editOpen || !shows(driver, "编辑服务") {
		t.Fatal("edit modal did not open")
	}
	click(t, driver, "取消")
	if m.editOpen {
		t.Fatal("cancel should close the edit modal")
	}
}

func TestEditAndSave(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	click(t, driver, "编辑")
	if m.editSvc.FolderRestart {
		t.Fatal("已有服务默认不参与文件夹批量重启")
	}
	click(t, driver, folderRestartLabel)
	m.editSvc.Name = "订单服务-新"
	m.editPort = "8080"
	click(t, driver, "保存")
	svc, ok := m.eng.Service("svc-aaa")
	if !ok {
		t.Fatal("service lost")
	}
	if svc.Name != "订单服务-新" || svc.Port != 8080 || !svc.FolderRestart {
		t.Fatalf("edit not saved: %+v", svc)
	}
	reloaded, _ := newEngine(m.eng.dataDir, m.eng.projectsRoot).Service(svc.ID)
	if !reloaded.FolderRestart {
		t.Fatal("文件夹批量重启设置应写入服务配置")
	}
	if m.editOpen {
		t.Fatal("save should close the modal")
	}
}

func TestImportMultiSelectWithDisplayName(t *testing.T) {
	m, projRoot := setupModel(t)
	// one IDEA project with a Spring Boot run configuration
	proj := filepath.Join(projRoot, "demo")
	modDir := filepath.Join(proj, "demo.server")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "pom.xml"), []byte(`<project><artifactId>demo.server</artifactId><packaging>jar</packaging></project>`), 0o644); err != nil {
		t.Fatal(err)
	}
	ideaDir := filepath.Join(proj, ".idea")
	if err := os.MkdirAll(ideaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	workspace := `<project><component name="RunManager">
	<configuration name="DemoApplication" type="SpringBootApplicationConfigurationType">
		<module name="demo.server" />
		<option name="SPRING_BOOT_MAIN_CLASS" value="com.demo.DemoApplication" />
	</configuration>
</component></project>`
	if err := os.WriteFile(filepath.Join(ideaDir, "workspace.xml"), []byte(workspace), 0o644); err != nil {
		t.Fatal(err)
	}

	driver := open(t, m)
	click(t, driver, "导入服务")
	if !m.importOpen {
		t.Fatal("import modal did not open")
	}
	if m.importScanning || m.importRoot != "" || len(m.importItems) != 0 {
		t.Fatal("import dialog must not choose or scan a directory on open")
	}
	m.importRoot = projRoot
	click(t, driver, "扫描")
	waitFor(t, driver, func() bool { return !m.importScanning && len(m.importItems) == 1 })
	if len(m.importProjects) != 1 || m.importProjects[0].Orig != "demo" || m.importProjects[0].Name != "demo" {
		t.Fatalf("project names not collected: %+v", m.importProjects)
	}
	m.importProjects[0].Name = "自定义项目"
	click(t, driver, "选择 demo/DemoApplication")
	if !m.importItems[0].Selected {
		t.Fatal("checkbox did not select the item")
	}
	m.importItems[0].Service.Name = "演示服务"
	if !shows(driver, "导入 1 个") {
		t.Fatalf("import button should say 1 selected")
	}
	click(t, driver, fmt.Sprintf("导入 1 个"))
	if m.importOpen {
		t.Fatal("import should close the modal")
	}
	if len(m.eng.Services()) != 3 {
		t.Fatalf("expected 3 services after import, got %d", len(m.eng.Services()))
	}
	found := false
	for _, s := range m.eng.Services() {
		if s.Name == "演示服务" && s.MainClass == "com.demo.DemoApplication" {
			if s.Group != "自定义项目" {
				t.Fatalf("imported group = %q, want 自定义项目", s.Group)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("imported service with custom display name not found")
	}
}

func TestProjectSelectionShowsItsServices(t *testing.T) {
	m, _ := setupModel(t)
	other, _ := m.eng.Service("svc-bbb")
	other.Group = "other"
	m.eng.UpdateService(other)
	driver := open(t, m)
	if !hasHit(driver, "选择项目 demo") || !hasHit(driver, "选择项目 other") {
		t.Fatal("both projects should be listed")
	}
	if !hasHit(driver, "选择 订单服务") || hasHit(driver, "选择 库存服务") {
		t.Fatal("middle column should show only the selected project's services")
	}
	click(t, driver, "选择项目 other")
	if m.selectedProject != "other" {
		t.Fatalf("selectedProject = %q, want other", m.selectedProject)
	}
	if !hasHit(driver, "选择 库存服务") || hasHit(driver, "选择 订单服务") {
		t.Fatal("switching project should show other's services")
	}
}

func TestSelectedProjectPersistsAcrossRestart(t *testing.T) {
	m, _ := setupModel(t)
	other, _ := m.eng.Service("svc-bbb")
	other.Group = "other"
	m.eng.UpdateService(other)
	driver := open(t, m)
	click(t, driver, "选择项目 other")
	m2 := newModel(m.eng)
	driver2 := open(t, m2)
	if m2.selectedProject != "other" {
		t.Fatalf("selectedProject lost: %q", m2.selectedProject)
	}
	if !hasHit(driver2, "选择 库存服务") || hasHit(driver2, "选择 订单服务") {
		t.Fatal("restart should show the persisted project's services")
	}
}
