package ignite

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceStoreMigratesAcrossUsers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dataDir := t.TempDir()

	oldProject := "/Users/pangtao1/Documents/IdeaProjects/epur"
	oldModule := oldProject + "/module-a"
	oldMaven := oldProject + "/maven-root"
	oldDep := oldProject + "/dep"
	oldNpm := "/Users/pangtao1/.nvm/versions/node/v20/bin/npm"
	jdk := "/Library/Java/JavaVirtualMachines/zulu-11.jdk/Contents/Home"
	mainClass := "com.demo.App"
	oldID := legacyServiceID(mainClass, oldModule)

	legacy := Service{
		ID:         oldID,
		Name:       "Demo",
		ProjectDir: oldProject,
		ModuleName: "module-a",
		ModuleDir:  oldModule,
		MainClass:  mainClass,
		MavenRoot:  oldMaven,
		JDK:        jdk,
		Deps:       []string{oldDep},
		NpmBin:     oldNpm,
		Port:       8080,
		Group:      "demo",
	}
	raw, err := json.MarshalIndent(serviceFile{Services: []Service{legacy}}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "services.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	uiRaw := fmt.Sprintf(`{"selected":%q,"sidebar_width":330}`, oldID)
	if err := os.WriteFile(filepath.Join(dataDir, "ui.json"), []byte(uiRaw), 0o644); err != nil {
		t.Fatal(err)
	}

	eng := newEngine(dataDir, filepath.Join(home, "IdeaProjects"))
	svcs := eng.Services()
	if len(svcs) != 1 {
		t.Fatalf("services = %d, want 1", len(svcs))
	}
	s := svcs[0]
	wantProject := filepath.Join(home, "Documents", "IdeaProjects", "epur")
	wantModule := filepath.Join(wantProject, "module-a")
	if s.ProjectDir != wantProject || s.ModuleDir != wantModule || s.MavenRoot != filepath.Join(wantProject, "maven-root") {
		t.Fatalf("paths = %q / %q / %q", s.ProjectDir, s.ModuleDir, s.MavenRoot)
	}
	if len(s.Deps) != 1 || s.Deps[0] != filepath.Join(wantProject, "dep") {
		t.Fatalf("deps = %v", s.Deps)
	}
	if s.NpmBin != filepath.Join(home, ".nvm", "versions", "node", "v20", "bin", "npm") {
		t.Fatalf("npm_bin = %q", s.NpmBin)
	}
	if s.JDK != jdk {
		t.Fatalf("jdk outside home changed: %q", s.JDK)
	}
	newID := serviceID(mainClass, wantModule)
	if s.ID != newID || newID == oldID {
		t.Fatalf("id = %q, want migrated %q (old %q)", s.ID, newID, oldID)
	}

	// The file on disk is rewritten to portable form on the first start.
	storedRaw, err := os.ReadFile(filepath.Join(dataDir, "services.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(storedRaw), "/Users/pangtao1") {
		t.Fatalf("services.json still contains old home: %s", storedRaw)
	}
	var stored serviceFile
	if err := json.Unmarshal(storedRaw, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored.Services) != 1 {
		t.Fatalf("stored services = %d", len(stored.Services))
	}
	sd := stored.Services[0]
	if sd.ProjectDir != "~/Documents/IdeaProjects/epur" ||
		sd.ModuleDir != "~/Documents/IdeaProjects/epur/module-a" ||
		sd.MavenRoot != "~/Documents/IdeaProjects/epur/maven-root" ||
		sd.NpmBin != "~/.nvm/versions/node/v20/bin/npm" {
		t.Fatalf("stored paths are not portable: %+v", sd)
	}
	if len(sd.Deps) != 1 || sd.Deps[0] != "~/Documents/IdeaProjects/epur/dep" {
		t.Fatalf("stored deps = %v", sd.Deps)
	}
	if sd.ID != newID {
		t.Fatalf("stored id = %q, want %q", sd.ID, newID)
	}

	// ui.json selection follows the migrated ID.
	m := newModel(eng)
	if m.selected != newID {
		t.Fatalf("selected = %q, want %q", m.selected, newID)
	}
	uiRawAfter, _ := os.ReadFile(filepath.Join(dataDir, "ui.json"))
	if !strings.Contains(string(uiRawAfter), newID) || strings.Contains(string(uiRawAfter), oldID) {
		t.Fatalf("ui.json was not remapped: %s", uiRawAfter)
	}

	// A second start finds nothing to migrate and does not rewrite the files.
	svcStat1, _ := os.Stat(filepath.Join(dataDir, "services.json"))
	uiStat1, _ := os.Stat(filepath.Join(dataDir, "ui.json"))
	eng2 := newEngine(dataDir, filepath.Join(home, "IdeaProjects"))
	_ = newModel(eng2)
	svcStat2, _ := os.Stat(filepath.Join(dataDir, "services.json"))
	uiStat2, _ := os.Stat(filepath.Join(dataDir, "ui.json"))
	if !svcStat1.ModTime().Equal(svcStat2.ModTime()) {
		t.Fatal("services.json was rewritten when nothing changed")
	}
	if !uiStat1.ModTime().Equal(uiStat2.ModTime()) {
		t.Fatal("ui.json was rewritten when nothing changed")
	}
	if got, _ := eng2.Service(newID); got.ModuleDir != wantModule {
		t.Fatalf("second load module dir = %q, want %q", got.ModuleDir, wantModule)
	}
}

func TestServiceStoreKeepsCustomIDWhenMigratingPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dataDir := t.TempDir()

	legacy := Service{
		ID:         "svc-custom",
		Name:       "Custom",
		ProjectDir: "/Users/pangtao1/proj",
		ModuleDir:  "/Users/pangtao1/proj/svc",
		MainClass:  "com.demo.Custom",
		Group:      "demo",
	}
	raw, _ := json.MarshalIndent(serviceFile{Services: []Service{legacy}}, "", "  ")
	if err := os.WriteFile(filepath.Join(dataDir, "services.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	eng := newEngine(dataDir, filepath.Join(home, "IdeaProjects"))
	got, ok := eng.Service("svc-custom")
	if !ok {
		t.Fatal("custom id was renamed")
	}
	if got.ModuleDir != filepath.Join(home, "proj", "svc") {
		t.Fatalf("module dir = %q", got.ModuleDir)
	}
}
