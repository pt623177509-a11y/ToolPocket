package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrefsProjectDirMigratesAcrossUsers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	raw := `{"lastSession":"s1","projectDir":"/Users/pangtao1/Documents/proj","listWidth":300}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	p := loadPrefs(path)
	want := filepath.Join(home, "Documents", "proj")
	if p.ProjectDir != want {
		t.Fatalf("ProjectDir = %q, want %q", p.ProjectDir, want)
	}
	stored, _ := os.ReadFile(path)
	if !strings.Contains(string(stored), `"~/Documents/proj"`) || strings.Contains(string(stored), "/Users/pangtao1") {
		t.Fatalf("prefs were not rewritten portable: %s", stored)
	}

	// A second start finds nothing to migrate and does not rewrite.
	stat1, _ := os.Stat(path)
	p2 := loadPrefs(path)
	stat2, _ := os.Stat(path)
	if !stat1.ModTime().Equal(stat2.ModTime()) {
		t.Fatal("prefs were rewritten when nothing changed")
	}
	if p2.ProjectDir != want {
		t.Fatalf("second load ProjectDir = %q", p2.ProjectDir)
	}

	// Project keys with an agent prefix keep the prefix.
	codexPath := filepath.Join(dir, "history-codex.json")
	if err := os.WriteFile(codexPath, []byte(`{"projectDir":"codex:/Users/pangtao1/Documents/proj"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	pc := loadPrefs(codexPath)
	if pc.ProjectDir != "codex:"+want {
		t.Fatalf("codex ProjectDir = %q", pc.ProjectDir)
	}
	stored, _ = os.ReadFile(codexPath)
	if !strings.Contains(string(stored), `"codex:~/Documents/proj"`) {
		t.Fatalf("codex prefs not portable: %s", stored)
	}

	// SavePrefs writes portable paths.
	m := &Model{prefsPath: path, selectedID: "s1", selectedProjectDir: want}
	m.SavePrefs()
	stored, _ = os.ReadFile(path)
	if !strings.Contains(string(stored), `"~/Documents/proj"`) {
		t.Fatalf("SavePrefs not portable: %s", stored)
	}
	if strings.Contains(string(stored), home) {
		t.Fatalf("SavePrefs leaked absolute home: %s", stored)
	}
}
