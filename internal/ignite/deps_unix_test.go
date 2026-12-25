//go:build !windows

package ignite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFakeMvn writes a shell script that records each invocation and fails
// from call failFrom on (0 = never).
func writeFakeMvn(t *testing.T, dir string, failFrom int) (bin, logPath string) {
	t.Helper()
	logPath = filepath.Join(dir, "mvn.log")
	countPath := filepath.Join(dir, "mvn.count")
	bin = filepath.Join(dir, "mvn")
	script := fmt.Sprintf(`#!/bin/sh
echo "$@" >> '%s'
n=0
if [ -f '%s' ]; then n=$(cat '%s'); fi
n=$((n + 1))
echo "$n" > '%s'
if [ %d -gt 0 ] && [ "$n" -ge %d ]; then exit 1; fi
exit 0
`, logPath, countPath, countPath, countPath, failFrom, failFrom)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, logPath
}

func TestInstallDependencyModulesRunsInOrder(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "common-first")
	second := filepath.Join(dir, "common-second")
	for _, dep := range []string{first, second} {
		if err := os.MkdirAll(dep, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dep, "pom.xml"), []byte("<project/>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mvn, logPath := writeFakeMvn(t, dir, 0)
	e := &Engine{dataDir: dir, mvnBin: mvn}
	rt := newRuntime()
	svc := Service{Deps: []string{first, "", second, first}}
	if err := e.installDependencyModules(context.Background(), svc, nil, rt); err != nil {
		t.Fatalf("installDependencyModules: %v", err)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("mvn called %d times, want 2: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0], filepath.Join(first, "pom.xml")) {
		t.Fatalf("first install = %q, want %s", lines[0], first)
	}
	if !strings.Contains(lines[1], filepath.Join(second, "pom.xml")) {
		t.Fatalf("second install = %q, want %s", lines[1], second)
	}
	for _, line := range lines {
		if !strings.Contains(line, "install") {
			t.Fatalf("dependency install missing goal: %q", line)
		}
	}
}

func TestRunInstallsChangedDepsBeforeServiceCompile(t *testing.T) {
	dir := t.TempDir()
	svcRoot := filepath.Join(dir, "purchase-manage")
	depRoot := filepath.Join(dir, "crcc-supplier-purchase-common")
	for _, d := range []string{svcRoot, depRoot} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "pom.xml"), []byte("<project/>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// First call installs the dependency module; the service compile fails so
	// the test stops before a Java process is ever launched.
	mvn, logPath := writeFakeMvn(t, dir, 2)
	e := &Engine{dataDir: dir, mvnBin: mvn, rt: map[string]*Runtime{}}
	svc := Service{ID: "svc-test", Name: "采购服务", ModuleDir: svcRoot, MavenRoot: svcRoot, CompileMode: "auto", Deps: []string{depRoot}}
	rt := e.Runtime(svc.ID)
	e.run(context.Background(), svc, rt)
	st, detail := rt.Status()
	if st != StatusFailed || detail != "编译失败" {
		t.Fatalf("status = %s/%q, want failed/编译失败", st, detail)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 2 {
		t.Fatalf("mvn calls = %v, want dependency install then service compile", lines)
	}
	if !strings.Contains(lines[0], filepath.Join(depRoot, "pom.xml")) {
		t.Fatalf("first mvn call = %q, want dependency module install", lines[0])
	}
	if !strings.Contains(lines[1], filepath.Join(svcRoot, "pom.xml")) {
		t.Fatalf("second mvn call = %q, want service compile", lines[1])
	}
}

func TestAutoModeCompilesWhenOnlyDepChanged(t *testing.T) {
	dir := t.TempDir()
	svcRoot := filepath.Join(dir, "purchase-manage")
	depRoot := filepath.Join(dir, "crcc-supplier-purchase-common")
	for _, d := range []string{svcRoot, depRoot} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "pom.xml"), []byte("<project/>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	last := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(svcRoot, "pom.xml"), last, last); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(depRoot, "pom.xml"), last, last); err != nil {
		t.Fatal(err)
	}
	svc := Service{MavenRoot: svcRoot, Deps: []string{depRoot}, LastCompile: time.Now().Add(-30 * time.Minute)}
	if (&Engine{}).sourcesChanged(svc) {
		t.Fatal("nothing changed since the last compile")
	}
	now := time.Now()
	if err := os.Chtimes(filepath.Join(depRoot, "pom.xml"), now, now); err != nil {
		t.Fatal(err)
	}
	if !(&Engine{}).sourcesChanged(svc) {
		t.Fatal("editing only the dependency module must still trigger a compile")
	}
}

func TestRunAutoInstallsDetectedDependencyBeforeCompile(t *testing.T) {
	root, manageRoot, serverDir, starterDir := autoDepsFixture(t, "1.0.0")
	mvn, logPath := writeFakeMvn(t, t.TempDir(), 2)
	e := &Engine{dataDir: t.TempDir(), projectsRoot: root, mvnBin: mvn, rt: map[string]*Runtime{}}
	svc := Service{
		ID: "svc-auto", Name: "采购服务", ProjectDir: manageRoot, ModuleDir: serverDir,
		MavenRoot: manageRoot, CompileMode: "auto",
	}
	rt := e.Runtime(svc.ID)
	e.run(context.Background(), svc, rt)
	st, detail := rt.Status()
	if st != StatusFailed || detail != "编译失败" {
		t.Fatalf("status = %s/%q, want failed/编译失败", st, detail)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 2 {
		t.Fatalf("mvn calls = %v, want dependency install then service compile", lines)
	}
	if !strings.Contains(lines[0], filepath.Join(starterDir, "pom.xml")) {
		t.Fatalf("first mvn call = %q, want auto-detected dependency install", lines[0])
	}
	if !strings.Contains(lines[1], filepath.Join(manageRoot, "pom.xml")) {
		t.Fatalf("second mvn call = %q, want service compile", lines[1])
	}
}
