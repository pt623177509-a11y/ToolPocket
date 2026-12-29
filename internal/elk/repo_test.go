package elk

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanRepoGroupsBySpringApplicationName(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "EPUR-GYS", "epur-supplier-registry", "crcc-purchase", "svc", "src", "main", "resources", "bootstrap.yml"),
		"server:\n  port: 8080\nspring:\n  application:\n    name: crcc-purchase-registry-manage\n  cloud:\n    nacos:\n      discovery:\n        service: not-an-app-name\n")
	writeTestFile(t, filepath.Join(root, "EPUR-WZBM", "epur-mat-manage", "app", "src", "main", "resources", "application-fat.yml"),
		"spring.application.name: crcc-mat-manage\n")
	writeTestFile(t, filepath.Join(root, "EPUR-WZBM", "epur-mat-manage", "app", "src", "main", "resources", "application-pro.properties"),
		"# comment\nspring.application.name=crcc-mat-pro\n")
	// Build output and placeholder configs must not be matched.
	writeTestFile(t, filepath.Join(root, "EPUR-X", "other-project", "target", "classes", "bootstrap.yml"),
		"spring:\n  application:\n    name: ignored-name\n")
	writeTestFile(t, filepath.Join(root, "EPUR-X", "other-project", "src", "main", "resources", "application.yml"),
		"spring:\n  application:\n    name: ${SOME_PLACEHOLDER}\n")

	idx := scanRepo(root)
	cases := map[string]string{
		"crcc-purchase-registry-manage":          "epur-supplier-registry",
		"epur-fat_crcc-purchase-registry-manage": "epur-supplier-registry",
		"epur-pro_crcc-purchase-registry-manage": "epur-supplier-registry",
		"epur-fat_crcc-mat-manage":               "epur-mat-manage",
		"epur-pro_crcc-mat-pro":                  "epur-mat-manage",
		"crcc-mat-pro":                           "epur-mat-manage",
		"ignored-name":                           "",
		"not-found-service":                      "",
		"*log":                                   "",
		"epur-fat_supplier-frontend-nginx":       "",
	}
	for title, want := range cases {
		if got := idx.groupFor(title); got != want {
			t.Errorf("groupFor(%q) = %q, want %q", title, got, want)
		}
	}
	projects := idx.projects()
	if len(projects) != 2 || projects[0] != "epur-mat-manage" || projects[1] != "epur-supplier-registry" {
		t.Fatalf("projects = %v", projects)
	}
}

func TestScanRepoMissingDirectoryIsEmpty(t *testing.T) {
	idx := scanRepo(filepath.Join(t.TempDir(), "nope"))
	if got := idx.groupFor("anything"); got != "" {
		t.Fatalf("groupFor on missing repo = %q", got)
	}
	if idx := scanRepo(""); idx == nil || len(idx.byApp) != 0 {
		t.Fatalf("scanRepo(\"\") = %+v", idx)
	}
}
