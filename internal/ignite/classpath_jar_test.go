package ignite

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteClasspathJarManifestFormat(t *testing.T) {
	dir := t.TempDir()
	classesDir := filepath.Join(dir, "target", "classes")
	if err := os.MkdirAll(classesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	jarFile := filepath.Join(dir, "my lib", "demo-1.0.jar")
	if err := os.MkdirAll(filepath.Dir(jarFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jarFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	cp := classesDir + string(os.PathListSeparator) + jarFile
	outJar := filepath.Join(dir, "cp.jar")
	if err := writeClasspathJar(outJar, cp); err != nil {
		t.Fatalf("writeClasspathJar: %v", err)
	}

	zr, err := zip.OpenReader(outJar)
	if err != nil {
		t.Fatalf("open jar: %v", err)
	}
	defer zr.Close()

	if len(zr.File) != 1 || zr.File[0].Name != "META-INF/MANIFEST.MF" {
		t.Fatalf("unexpected jar entries: %+v", zr.File)
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		t.Fatal(err)
	}

	text := string(raw)
	for _, line := range strings.Split(text, "\r\n") {
		if len(line) > 70 {
			t.Fatalf("manifest line exceeds 70 bytes (%d): %q", len(line), line)
		}
	}
	unfolded := strings.ReplaceAll(text, "\r\n ", "")
	if !strings.Contains(unfolded, "Manifest-Version: 1.0\r\n") {
		t.Fatalf("missing Manifest-Version: %q", text)
	}
	if !strings.Contains(unfolded, "/target/classes/ ") {
		t.Fatalf("directory entry must end with '/': %q", unfolded)
	}
	if !strings.Contains(unfolded, "/my%20lib/demo-1.0.jar") {
		t.Fatalf("spaces must be percent-encoded: %q", unfolded)
	}
}
