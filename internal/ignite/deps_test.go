package ignite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestNormalizeDeps(t *testing.T) {
	dir := t.TempDir()
	dep := filepath.Join(dir, "common")
	got := normalizeDeps([]string{"  " + dep + "  ", "", filepath.Join(dep, "."), dep})
	if !reflect.DeepEqual(got, []string{dep}) {
		t.Fatalf("normalizeDeps = %v, want [%s]", got, dep)
	}
}

func TestInstallDependencyModulesMissingPom(t *testing.T) {
	e := &Engine{dataDir: t.TempDir()}
	rt := newRuntime()
	err := e.installDependencyModules(context.Background(), Service{Deps: []string{filepath.Join(t.TempDir(), "no-pom")}}, nil, rt)
	if err == nil {
		t.Fatal("a dependency module without pom.xml must fail before starting")
	}
}

func TestEditDependencyModulesSavesAndResetsCompile(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	dep := filepath.Join(t.TempDir(), "crcc-supplier-purchase-common")
	if err := os.MkdirAll(dep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dep, "pom.xml"), []byte("<project/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "编辑")
	if !shows(driver, "依赖模块") {
		t.Fatal("edit dialog should show the dependency modules field")
	}
	m.editSvc.LastCompile = time.Now()
	m.editDeps = []string{"  " + dep + "  ", "", filepath.Join(dep, "."), dep}
	click(t, driver, "保存")
	svc, ok := m.eng.Service("svc-aaa")
	if !ok {
		t.Fatal("service lost")
	}
	if !reflect.DeepEqual(svc.Deps, []string{dep}) {
		t.Fatalf("Deps = %v, want [%s]", svc.Deps, dep)
	}
	if !svc.LastCompile.IsZero() {
		t.Fatal("changing dependency modules should force a compile on the next start")
	}
	reloaded, _ := newEngine(m.eng.dataDir, m.eng.projectsRoot).Service(svc.ID)
	if !reflect.DeepEqual(reloaded.Deps, []string{dep}) {
		t.Fatalf("Deps after reload = %v, want [%s]", reloaded.Deps, dep)
	}
}

func TestEditDependencyModulesRejectsInvalidDir(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	click(t, driver, "编辑")
	m.editDeps = []string{filepath.Join(t.TempDir(), "not-a-maven-project")}
	click(t, driver, "保存")
	if !m.editOpen {
		t.Fatal("an invalid dependency directory should keep the edit dialog open")
	}
	svc, _ := m.eng.Service("svc-aaa")
	if len(svc.Deps) != 0 {
		t.Fatalf("invalid directory saved as Deps: %v", svc.Deps)
	}
}

func TestAppendDepDeduplicates(t *testing.T) {
	m := &model{editDeps: []string{"/a", "/b"}}
	m.appendDep("/b")
	m.appendDep("/c")
	if !reflect.DeepEqual(m.editDeps, []string{"/a", "/b", "/c"}) {
		t.Fatalf("editDeps = %v", m.editDeps)
	}
}

func TestRemoveEditDepRestoresAutoRow(t *testing.T) {
	root, manageRoot, serverDir, starterDir := autoDepsFixture(t, "1.0.0")
	m := &model{eng: &Engine{projectsRoot: root}}
	m.editSvc = Service{ProjectDir: manageRoot, ModuleDir: serverDir, MavenRoot: manageRoot}
	m.editDeps = []string{starterDir}
	m.editAutoDeps = m.autoDepsForEdit()
	if len(m.editAutoDeps) != 0 {
		t.Fatalf("manual path should hide its auto row: %v", m.editAutoDeps)
	}
	m.removeEditDep(0)
	if !reflect.DeepEqual(m.editAutoDeps, []string{starterDir}) {
		t.Fatalf("removing the manual path should show it as auto: %v", m.editAutoDeps)
	}
}

func TestUpdateServiceResetsCompileOnlyWhenDepsChange(t *testing.T) {
	dir := t.TempDir()
	eng := &Engine{dataDir: dir, rt: map[string]*Runtime{}, notify: func(string, string) {}}
	dep := filepath.Join(dir, "common")
	svc := Service{ID: "svc-1", Name: "订单服务", CompileMode: "auto"}
	eng.services = []Service{svc}
	compiled := time.Now()
	eng.services[0].LastCompile = compiled
	svc.LastCompile = compiled
	svc.Name = "订单服务-改"
	eng.UpdateService(svc)
	got, _ := eng.Service("svc-1")
	if !got.LastCompile.Equal(compiled) {
		t.Fatal("editing unrelated fields must keep LastCompile")
	}
	svc.Deps = []string{dep}
	eng.UpdateService(svc)
	got, _ = eng.Service("svc-1")
	if !got.LastCompile.IsZero() {
		t.Fatal("adding a dependency module must force a compile on the next start")
	}
}

func writeTestPom(t *testing.T, dir, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "pom.xml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// autoDepsFixture builds a service project whose server module depends on a
// starter from a separate sibling Maven project, mirroring purchase-manage and
// its purchase-common project.
func autoDepsFixture(t *testing.T, commonVersion string) (root, manageRoot, serverDir, starterDir string) {
	t.Helper()
	root = t.TempDir()
	manageRoot = filepath.Join(root, "crcc-purchase-manage")
	writeTestPom(t, manageRoot, `<project>
  <groupId>com.crcc</groupId>
  <artifactId>crcc-purchase-manage</artifactId>
  <version>1.0.0</version>
  <modules><module>crcc-purchase-manage.server</module></modules>
  <properties><common.version>1.0.0</common.version></properties>
  <dependencyManagement><dependencies>
    <dependency>
      <groupId>com.crcc</groupId>
      <artifactId>crcc-supplier-purchase-common-starter</artifactId>
      <version>${common.version}</version>
    </dependency>
  </dependencies></dependencyManagement>
</project>`)
	serverDir = filepath.Join(manageRoot, "crcc-purchase-manage.server")
	writeTestPom(t, serverDir, `<project>
  <parent>
    <groupId>com.crcc</groupId>
    <artifactId>crcc-purchase-manage</artifactId>
    <version>1.0.0</version>
  </parent>
  <artifactId>crcc-purchase-manage.server</artifactId>
  <dependencies>
    <dependency>
      <groupId>com.crcc</groupId>
      <artifactId>crcc-supplier-purchase-common-starter</artifactId>
    </dependency>
  </dependencies>
</project>`)
	commonRoot := filepath.Join(root, "crcc-supplier-purchase-common")
	writeTestPom(t, commonRoot, fmt.Sprintf(`<project>
  <groupId>com.crcc</groupId>
  <artifactId>crcc-supplier-purchase-common</artifactId>
  <version>%s</version>
  <modules><module>crcc-supplier-purchase-common-starter</module></modules>
</project>`, commonVersion))
	starterDir = filepath.Join(commonRoot, "crcc-supplier-purchase-common-starter")
	writeTestPom(t, starterDir, fmt.Sprintf(`<project>
  <parent>
    <groupId>com.crcc</groupId>
    <artifactId>crcc-supplier-purchase-common</artifactId>
    <version>%s</version>
  </parent>
  <artifactId>crcc-supplier-purchase-common-starter</artifactId>
</project>`, commonVersion))
	return root, manageRoot, serverDir, starterDir
}

func TestAutoDetectsLocalDependencyModule(t *testing.T) {
	root, manageRoot, serverDir, starterDir := autoDepsFixture(t, "1.0.0")
	e := &Engine{projectsRoot: root}
	svc := Service{ProjectDir: manageRoot, ModuleDir: serverDir, MavenRoot: manageRoot}
	got := e.autoDependencyModules(svc)
	if !reflect.DeepEqual(got, []string{starterDir}) {
		t.Fatalf("autoDependencyModules = %v, want [%s]", got, starterDir)
	}
	// Reactor modules (the service itself) are not treated as external deps.
	if got := e.serviceDeps(svc); !reflect.DeepEqual(got, []string{starterDir}) {
		t.Fatalf("serviceDeps = %v, want [%s]", got, starterDir)
	}
}

func TestAutoDetectSkipsVersionMismatch(t *testing.T) {
	root, manageRoot, serverDir, _ := autoDepsFixture(t, "2.0.0")
	e := &Engine{projectsRoot: root}
	svc := Service{ProjectDir: manageRoot, ModuleDir: serverDir, MavenRoot: manageRoot}
	if got := e.autoDependencyModules(svc); len(got) != 0 {
		t.Fatalf("version mismatch must not auto-install %v", got)
	}
}

func TestServiceDepsMergesManualAndAuto(t *testing.T) {
	root, manageRoot, serverDir, starterDir := autoDepsFixture(t, "1.0.0")
	manual := filepath.Join(root, "manual-dep")
	writeTestPom(t, manual, `<project><groupId>com.crcc</groupId><artifactId>manual-dep</artifactId><version>1.0.0</version></project>`)
	e := &Engine{projectsRoot: root}
	svc := Service{ProjectDir: manageRoot, ModuleDir: serverDir, MavenRoot: manageRoot, Deps: []string{manual, starterDir}}
	want := []string{manual, starterDir}
	if got := e.serviceDeps(svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("serviceDeps = %v, want %v", got, want)
	}
	svc.Deps = []string{manual}
	if got := e.serviceDeps(svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("serviceDeps = %v, want %v", got, want)
	}
}

func TestSourcesChangedCoversAutoDetectedDependency(t *testing.T) {
	root, manageRoot, serverDir, starterDir := autoDepsFixture(t, "1.0.0")
	e := &Engine{projectsRoot: root}
	svc := Service{ProjectDir: manageRoot, ModuleDir: serverDir, MavenRoot: manageRoot}
	old := time.Now().Add(-time.Hour)
	for _, dir := range []string{manageRoot, serverDir, filepath.Dir(starterDir), starterDir} {
		pom := filepath.Join(dir, "pom.xml")
		if err := os.Chtimes(pom, old, old); err != nil {
			t.Fatal(err)
		}
	}
	svc.LastCompile = time.Now().Add(-time.Minute)
	if e.sourcesChanged(svc) {
		t.Fatal("unchanged auto-detected dependency must not trigger a compile")
	}
	starterPom := filepath.Join(starterDir, "pom.xml")
	now := time.Now()
	if err := os.Chtimes(starterPom, now, now); err != nil {
		t.Fatal(err)
	}
	if !e.sourcesChanged(svc) {
		t.Fatal("editing an auto-detected dependency must trigger a compile")
	}
}

func TestEditDialogListsAutoDetectedDeps(t *testing.T) {
	m, _ := setupModel(t)
	root, manageRoot, serverDir, starterDir := autoDepsFixture(t, "1.0.0")
	m.eng.projectsRoot = root
	m.eng.AddServices([]Service{{ID: "svc-auto-deps", Name: "采购服务", ProjectDir: manageRoot, ModuleDir: serverDir, MavenRoot: manageRoot, CompileMode: "auto", Group: "demo"}})
	driver := open(t, m)
	click(t, driver, "选择 采购服务")
	click(t, driver, "编辑")
	if !reflect.DeepEqual(m.editAutoDeps, []string{starterDir}) {
		t.Fatalf("editAutoDeps = %v, want [%s]", m.editAutoDeps, starterDir)
	}
	if !shows(driver, "自动识别") {
		t.Fatal("edit dialog should show the auto-detected dependency module")
	}
}

func TestEditDependencyListShowsSourceTagsAndRemove(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	dep := filepath.Join(t.TempDir(), "a-very-long-manual-dependency-module-directory-name-for-list-check")
	writeTestPom(t, dep, `<project><groupId>com.crcc</groupId><artifactId>manual-dep</artifactId><version>1.0.0</version></project>`)
	click(t, driver, "编辑")
	m.appendDep(dep)
	m.eng.invalidate()
	_ = driver.Advance(20 * time.Millisecond)
	if !shows(driver, "手动添加") {
		t.Fatal("manual dependency should carry the 手动添加 tag")
	}
	var text strings.Builder
	for _, l := range driver.Snapshot().Labels {
		text.WriteString(l.Value)
	}
	if !strings.Contains(text.String(), dep) {
		t.Fatalf("dependency list should show the full path, labels=%q", text.String())
	}
	click(t, driver, "移除")
	_ = driver.Advance(20 * time.Millisecond)
	if shows(driver, "手动添加") || len(m.editDeps) != 0 {
		t.Fatalf("removing the dependency row failed: editDeps=%v", m.editDeps)
	}
}
