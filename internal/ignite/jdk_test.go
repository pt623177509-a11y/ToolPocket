package ignite

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverJDKsWindowsLayout(t *testing.T) {
	root := t.TempDir()

	for _, name := range []string{"jdk-11", "jdk-21.0.11"} {
		bin := filepath.Join(root, name, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, "java.exe"), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Non-JDK folder should be ignored.
	if err := os.MkdirAll(filepath.Join(root, "not-a-jdk"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := discoverJDKsIn("windows", []string{root}, filepath.Join(root, "jdk-11"))
	if len(got) != 2 {
		t.Fatalf("got %d JDKs (%+v), want 2", len(got), got)
	}
	if got[0].Name != "jdk-11" || got[1].Name != "jdk-21.0.11" {
		t.Fatalf("unexpected JDK names: %+v", got)
	}
}
