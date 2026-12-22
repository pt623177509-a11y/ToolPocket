package appdir

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestDefaultMigratesLegacyICloudFolder(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("iCloud 目录迁移只在 macOS 生效")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	icloud := filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs")
	legacy := filepath.Join(icloud, legacyDirName)
	writeTestFile(t, filepath.Join(legacy, "vivaapi", "workspace.json"), `{"old":true}`)
	writeTestFile(t, filepath.Join(legacy, "ignite", "services.json"), `[]`)
	writeTestFile(t, filepath.Join(legacy, "settings.json"), `{"tab":"toolbox"}`)
	// A value already present in the new folder must win over the legacy one.
	current := filepath.Join(icloud, appDirName)
	writeTestFile(t, filepath.Join(current, "settings.json"), `{"tab":"vivaapi"}`)

	p := Default()

	if p.Root != current {
		t.Fatalf("Root = %q, want %q", p.Root, current)
	}
	if got := readTestFile(t, p.VivaAPIWorkspace); got != `{"old":true}` {
		t.Fatalf("workspace migrated as %q", got)
	}
	if got := readTestFile(t, filepath.Join(p.IgniteDir, "services.json")); got != `[]` {
		t.Fatalf("services migrated as %q", got)
	}
	if got := readTestFile(t, p.SettingsPath); got != `{"tab":"vivaapi"}` {
		t.Fatalf("existing settings overwritten: %q", got)
	}
	if got := readTestFile(t, filepath.Join(legacy, "settings.json")); got != `{"tab":"toolbox"}` {
		t.Fatalf("legacy folder was changed: %q", got)
	}
}

func TestDefaultWithoutICloudUsesApplicationSupport(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Application Support 回退只在 macOS 生效")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	base := filepath.Join(home, "Library", "Application Support")
	legacy := filepath.Join(base, legacyDirName)
	writeTestFile(t, filepath.Join(legacy, "history.json"), `{"last":"session"}`)

	p := Default()

	if want := filepath.Join(base, appDirName); p.Root != want {
		t.Fatalf("Root = %q, want %q", p.Root, want)
	}
	if got := readTestFile(t, p.HistoryPrefs); got != `{"last":"session"}` {
		t.Fatalf("history prefs migrated as %q", got)
	}
}
