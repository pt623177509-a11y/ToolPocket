package ignite

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadPackageScripts(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"x","scripts":{"dev":"vite","build":"vite build"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	names, cmds, err := readPackageScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "build" || names[1] != "dev" {
		t.Fatalf("scripts = %v", names)
	}
	if cmds["dev"] != "vite" {
		t.Fatalf("dev command = %q", cmds["dev"])
	}
}

func TestNpmInstallNeeded(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "package.json")
	if err := os.WriteFile(pkg, []byte(`{"scripts":{"dev":"vite"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := Service{Kind: "npm", ModuleDir: dir, CompileMode: "auto"}
	if !npmInstallNeeded(s) {
		t.Fatal("auto without node_modules must install")
	}
	s.CompileMode = "direct"
	if npmInstallNeeded(s) {
		t.Fatal("direct must never install")
	}
	s.CompileMode = "compile"
	if !npmInstallNeeded(s) {
		t.Fatal("compile must always install")
	}
	// node_modules newer than package.json: auto skips install
	s.CompileMode = "auto"
	nm := filepath.Join(dir, "node_modules")
	if err := os.MkdirAll(nm, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(nm, ".package-lock.json")
	if err := os.WriteFile(marker, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(pkg, old, old); err != nil {
		t.Fatal(err)
	}
	if npmInstallNeeded(s) {
		t.Fatal("auto with fresh node_modules should skip install")
	}
	// package.json touched after install: auto installs again
	now := time.Now().Add(time.Minute)
	if err := os.Chtimes(pkg, now, now); err != nil {
		t.Fatal(err)
	}
	if !npmInstallNeeded(s) {
		t.Fatal("auto with newer package.json must install")
	}
}

func TestAddNpmServiceThroughDialog(t *testing.T) {
	m, _ := setupModel(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"dev":"vite --port 5173","build":"vite build"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	driver := open(t, m)
	click(t, driver, "添加 npm 服务")
	if !m.editOpen || !m.editIsNew || m.editSvc.Kind != "npm" {
		t.Fatal("npm add dialog did not open")
	}
	m.editSvc.ModuleDir = dir
	m.editSvc.Name = "前端 dev"
	click(t, driver, "读取脚本")
	if len(m.npmScripts) != 2 {
		t.Fatalf("scripts not loaded: %v", m.npmScripts)
	}
	m.editSvc.NpmScript = "dev"
	click(t, driver, "保存")
	if m.editOpen {
		t.Fatal("save should close the modal")
	}
	found := false
	for _, s := range m.eng.Services() {
		if s.Kind == "npm" && s.Name == "前端 dev" && s.NpmScript == "dev" && s.ModuleDir == dir {
			found = true
		}
	}
	if !found {
		t.Fatalf("npm service not saved: %+v", m.eng.Services())
	}
}

func TestNpmInstallOptionsInNarrowDialog(t *testing.T) {
	m, _ := setupModel(t)
	m.openAddNpm()
	driver := open(t, m)
	if err := driver.Resize(420, 490); err != nil {
		t.Fatal(err)
	}
	if !hasHit(driver, "保存") || !hasHit(driver, "取消") {
		t.Fatal("较矮的弹框应保留保存和取消按钮")
	}
	for _, mode := range []string{"compile", "direct", "auto"} {
		click(t, driver, "依赖安装")
		for _, option := range compileModes {
			if !hasHit(driver, npmModeLabel(option)) {
				t.Fatalf("下拉列表缺少选项 %q", npmModeLabel(option))
			}
		}
		click(t, driver, npmModeLabel(mode))
		if m.editSvc.CompileMode != mode {
			t.Fatalf("安装模式 = %q，预期 %q", m.editSvc.CompileMode, mode)
		}
	}
}

func TestPortTagShownInList(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	m.eng.Runtime("svc-aaa").setPorts([]int{8080})
	click(t, driver, "选择 库存服务") // any click repaints
	if !hasHit(driver, "选择 订单服务") {
		t.Fatal("services should be visible")
	}
	for _, lbl := range driver.Snapshot().Labels {
		if lbl.Value == "8080" && lbl.Bounds.X < 640 {
			return
		}
	}
	t.Fatal("port tag 8080 not shown in the left list after the service name")
}

func TestSyncAutoNpmName(t *testing.T) {
	dir := "/x/web-ui"
	if got := syncAutoNpmName(autoNpmName(dir, "dev"), dir, "dev", "dev:h5"); got != "web-ui · dev:h5" {
		t.Fatalf("auto name should follow the script, got %q", got)
	}
	if got := syncAutoNpmName("", dir, "dev", "serve"); got != "web-ui · serve" {
		t.Fatalf("empty name should become auto name, got %q", got)
	}
	if got := syncAutoNpmName("我的前端", dir, "dev", "serve"); got != "我的前端" {
		t.Fatalf("custom name must be kept, got %q", got)
	}
}

func TestGroupPreservesServiceOrder(t *testing.T) {
	svcs := []Service{
		{ID: "a", Name: "Java服务", Group: "demo"},
		{ID: "b", Name: "前端1", Group: "demo", Kind: "npm"},
		{ID: "c", Name: "Java服务2", Group: "demo"},
		{ID: "d", Name: "前端2", Group: "demo", Kind: "npm"},
	}
	groups := groupServices(svcs)
	if len(groups) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	got := groups[0].svcs
	for i, want := range []string{"a", "b", "c", "d"} {
		if got[i].ID != want {
			t.Fatalf("manual order changed: %+v", got)
		}
	}
}

func TestNpmVersionSelection(t *testing.T) {
	opts := discoverNpms()
	if len(opts) == 0 {
		t.Skip("no npm binary installed")
	}
	e := &Engine{}
	svc := Service{Kind: "npm", NpmBin: opts[0].Path}
	if got := e.npmPathFor(svc); got != opts[0].Path {
		t.Fatalf("npmPathFor = %q, want %q", got, opts[0].Path)
	}
	bad := Service{Kind: "npm", NpmBin: "/nope/npm"}
	if got := e.npmPathFor(bad); got == bad.NpmBin {
		t.Fatalf("invalid npm bin should fall back, got %q", got)
	}
}

func TestNpmEditDialogShowsNpmVersion(t *testing.T) {
	m, _ := setupModel(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"dev":"vite"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m.eng.AddServices([]Service{{ID: "svc-npm", Name: "前端", Kind: "npm", Group: "demo", ModuleDir: dir, NpmScript: "dev", CompileMode: "auto"}})
	driver := open(t, m)
	click(t, driver, "选择 前端")
	click(t, driver, "编辑")
	if !hasHit(driver, "npm 版本") {
		t.Fatal("npm edit dialog should offer an npm 版本 selector")
	}
	if m.editSvc.FolderRestart {
		t.Fatal("npm 服务默认不参与文件夹批量重启")
	}
	click(t, driver, folderRestartLabel)
	if !m.editSvc.FolderRestart {
		t.Fatal("npm 服务应可勾选参与文件夹批量重启")
	}
	m.editSvc.NpmBin = "/usr/bin/true"
	click(t, driver, "取消")
	if m.editOpen {
		t.Fatal("cancel should close the dialog")
	}
	svc, _ := m.eng.Service("svc-npm")
	if svc.FolderRestart {
		t.Fatal("取消编辑不应保存重启设置")
	}
}

func TestNpmBinsBroken(t *testing.T) {
	dir := t.TempDir()
	if npmBinsBroken(dir) {
		t.Fatal("no node_modules should not count as broken")
	}
	bins := filepath.Join(dir, "node_modules", ".bin")
	if err := os.MkdirAll(bins, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bins, "vue-cli-service"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if !npmBinsBroken(dir) {
		t.Fatal("zero-byte bin file should be reported as broken")
	}
	if err := os.Remove(filepath.Join(bins, "vue-cli-service")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../@vue/cli-service/bin/vue-cli-service.js", filepath.Join(bins, "vue-cli-service")); err != nil {
		t.Fatal(err)
	}
	if npmBinsBroken(dir) {
		t.Fatal("symlinked bin should be fine")
	}
}
