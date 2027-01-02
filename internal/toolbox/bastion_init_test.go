package toolbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// freshDBeaver returns a bastionPaths fixture whose DBeaver launcher is the
// original binary (no shim yet) and whose helper scripts do not exist.
func freshDBeaverFixture(t *testing.T) bastionPaths {
	t.Helper()
	p := bastionFixture(t, time.Now())
	if err := os.Remove(p.shimScript); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{bastionDataGripName, bastionDBXName} {
		_ = os.Remove(filepath.Join(filepath.Dir(p.shimScript), name))
	}
	if err := os.Remove(p.dbeaverOrig); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.dbeaverBin, []byte("original dbeaver binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInstallBastionShimFirstRun(t *testing.T) {
	p := freshDBeaverFixture(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	rep, err := installBastionShim(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Steps) == 0 {
		t.Fatal("expected init steps")
	}
	// The three scripts are installed and executable.
	for path, mode := range map[string]os.FileMode{
		p.shimScript: 0o755,
		filepath.Join(filepath.Dir(p.shimScript), bastionDataGripName): 0o711,
		filepath.Join(filepath.Dir(p.shimScript), bastionDBXName):      0o755,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("script not installed: %s: %v", path, err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("%s mode = %o, want %o", path, info.Mode().Perm(), mode)
		}
	}
	// The {{HOME}} placeholder is filled with the current home directory.
	shim, err := os.ReadFile(p.shimScript)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(shim), "{{HOME}}") {
		t.Fatalf("HOME placeholder left in shim:\n%s", shim)
	}
	if !strings.Contains(string(shim), home) {
		t.Fatalf("shim should point at the current home %q", home)
	}
	// DBeaver's launcher is now the stub and the original binary is kept.
	orig, err := os.ReadFile(p.dbeaverOrig)
	if err != nil || string(orig) != "original dbeaver binary" {
		t.Fatalf("dbeaver.orig = %q err=%v", orig, err)
	}
	bin, err := os.ReadFile(p.dbeaverBin)
	if err != nil {
		t.Fatal(err)
	}
	if !isShimStub(p.dbeaverBin) {
		t.Fatalf("dbeaver launcher is not a stub:\n%s", bin)
	}
	if !strings.Contains(string(bin), p.shimScript) {
		t.Fatalf("stub should exec %s:\n%s", p.shimScript, bin)
	}
	if info, err := os.Stat(p.dbeaverBin); err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("stub mode = %v err=%v", info, err)
	}
	// The tns directory and the sessions subdirectory exist.
	for _, dir := range []string{filepath.Dir(p.tnsFile), p.sessionsDir} {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Fatalf("missing dir %s: %v", dir, err)
		}
	}
	// A second run changes nothing.
	before, _ := os.ReadFile(p.shimScript)
	rep2, err := installBastionShim(p)
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Backuped {
		t.Fatalf("second run should not back anything up: %v", rep2.Steps)
	}
	after, _ := os.ReadFile(p.shimScript)
	if string(before) != string(after) {
		t.Fatal("second run rewrote the shim")
	}
	if _, err := os.Stat(p.dbeaverOrig + ".bak-" + time.Now().Format("20060102-150405")); err == nil {
		t.Fatal("second run should leave the original binary alone")
	}
}

func TestInstallBastionShimBacksUpChangedScript(t *testing.T) {
	p := freshDBeaverFixture(t)
	if _, err := installBastionShim(p); err != nil {
		t.Fatal(err)
	}
	// Simulate a locally modified shim: the next init keeps it beside the new one.
	if err := os.WriteFile(p.shimScript, []byte("#!/bin/bash\n# locally edited\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rep, err := installBastionShim(p)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Backuped {
		t.Fatalf("expected a backup step: %v", rep.Steps)
	}
	matches, err := filepath.Glob(p.shimScript + ".bak-*")
	if err != nil || len(matches) != 1 {
		t.Fatalf("backup files = %v err=%v", matches, err)
	}
	raw, _ := os.ReadFile(matches[0])
	if !strings.Contains(string(raw), "locally edited") {
		t.Fatalf("backup content = %q", raw)
	}
	// The installed shim is the embedded one again.
	installed, _ := os.ReadFile(p.shimScript)
	if !strings.Contains(string(installed), "==== shim start") {
		t.Fatalf("shim was not restored:\n%s", installed)
	}
}

func TestInstallBastionShimRestoresStubPointingAtRealScript(t *testing.T) {
	p := freshDBeaverFixture(t)
	if _, err := installBastionShim(p); err != nil {
		t.Fatal(err)
	}
	// A hand-written stub pointing somewhere else is replaced.
	if err := os.WriteFile(p.dbeaverBin, []byte("#!/bin/bash\nexec /old/path/bastion-shim \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := installBastionShim(p); err != nil {
		t.Fatal(err)
	}
	bin, _ := os.ReadFile(p.dbeaverBin)
	if strings.Contains(string(bin), "/old/path") || !strings.Contains(string(bin), p.shimScript) {
		t.Fatalf("stub not rewritten:\n%s", bin)
	}
}

func TestInstallBastionShimMissingDBeaver(t *testing.T) {
	p := freshDBeaverFixture(t)
	if err := os.Remove(p.dbeaverBin); err != nil {
		t.Fatal(err)
	}
	if _, err := installBastionShim(p); err == nil {
		t.Fatal("expected an error when DBeaver is not installed")
	}
}

func TestBastionViewInitButtonInstallsAndReports(t *testing.T) {
	now := time.Date(2026, 12, 30, 13, 40, 0, 0, time.Local)
	p := freshDBeaverFixture(t)
	p.dbeaverBin = filepath.Join(p.dbeaverApp, "dbeaver")
	p.dbeaverOrig = filepath.Join(p.dbeaverApp, "dbeaver.orig")
	if err := os.MkdirAll(p.dbeaverApp, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFileForTest(t, p.dbeaverBin, "original dbeaver binary")

	m := New()
	m.bastionPaths = &p
	m.bastionProbe = fixtureProbe(now)
	m.active = toolBastion
	m.refreshBastion()

	page := ui.NewPage(ui.PageConfig{View: func() { m.View() }})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 1200, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	var x, y float32
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "初始化" && !hit.IsLabel {
			x, y = hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2
			found = true
		}
	}
	if !found {
		t.Fatalf("初始化 button not found; hits:\n%s", hitLabelsForTest(driver))
	}
	if err := driver.Click(x, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !isShimStub(p.dbeaverBin) {
		t.Fatal("clicking 初始化 did not install the DBeaver stub")
	}
	if len(m.bastionInitLog) == 0 || m.bastionInitErr != "" {
		t.Fatalf("init log = %v err = %q", m.bastionInitLog, m.bastionInitErr)
	}
	// The panel now reports the shim as enabled.
	if !m.bastion.Shim.StubInstalled || !m.bastion.Shim.ScriptPresent {
		t.Fatalf("shim state after init = %+v", m.bastion.Shim)
	}
	var joined strings.Builder
	for _, txt := range driver.Snapshot().Texts {
		joined.WriteString(txt.Value + "\n")
	}
	if !strings.Contains(joined.String(), "最近一次初始化") {
		t.Fatalf("init section missing; texts:\n%s", joined.String())
	}
}

func hitLabelsForTest(driver *app.Driver) string {
	var parts []string
	for _, hit := range driver.Snapshot().Hits {
		if !hit.IsLabel && strings.TrimSpace(hit.Label) != "" {
			parts = append(parts, hit.Label)
		}
	}
	return strings.Join(parts, " | ")
}
