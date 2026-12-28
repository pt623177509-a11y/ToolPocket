package pathportable

import (
	"path/filepath"
	"testing"
)

func TestPortableAndExpandRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	p := filepath.Join(home, "Documents", "IdeaProjects", "demo")
	portable := Portable(p)
	if portable != "~/Documents/IdeaProjects/demo" {
		t.Fatalf("Portable(%q) = %q", p, portable)
	}
	if got := Expand(portable); got != p {
		t.Fatalf("Expand(%q) = %q, want %q", portable, got, p)
	}
	if got := Portable(home); got != "~" {
		t.Fatalf("Portable(home) = %q", got)
	}
	if got := Expand("~"); got != home {
		t.Fatalf("Expand(~) = %q, want %q", got, home)
	}
}

func TestPortableLeavesOtherPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, p := range []string{
		"",
		"/Library/Java/JavaVirtualMachines/zulu-11.jdk/Contents/Home",
		"/Users/pangtao1/Documents/project",
		"relative/path",
		"~/already/portable",
	} {
		if got := Portable(p); got != p {
			t.Errorf("Portable(%q) = %q, want unchanged", p, got)
		}
	}
}

func TestNormalizeLegacyForeignHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	got, changed := Normalize("/Users/pangtao1/Documents/IdeaProjects/demo")
	want := filepath.Join(home, "Documents", "IdeaProjects", "demo")
	if got != want || !changed {
		t.Fatalf("Normalize = (%q, %v), want (%q, true)", got, changed, want)
	}
}

func TestNormalizePortableNeedsNoRewrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	got, changed := Normalize("~/Documents/demo")
	if got != filepath.Join(home, "Documents", "demo") || changed {
		t.Fatalf("Normalize = (%q, %v)", got, changed)
	}
}

func TestNormalizeCurrentHomePathIsMigrated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	p := filepath.Join(home, "Documents", "demo")
	got, changed := Normalize(p)
	if got != p || !changed {
		t.Fatalf("Normalize(%q) = (%q, %v), want kept and migrated", p, got, changed)
	}
}

func TestNormalizeForeignShapeCases(t *testing.T) {
	home := "/home/bob"
	notExist := func(string) bool { return false }
	exist := func(string) bool { return true }

	cases := []struct {
		in      string
		want    string
		changed bool
	}{
		{"/home/alice/proj", filepath.Join(home, "proj"), true},
		{"/Users/alice", home, true},
		{"/root/.m2", filepath.Join(home, ".m2"), true},
		{`C:\Users\alice\Documents\proj`, filepath.Join(home, "Documents", "proj"), true},
		{"C:/Users/alice/Documents/proj", filepath.Join(home, "Documents", "proj"), true},
		{"/opt/shared", "/opt/shared", false},
		{"/Users/alice/proj", "/Users/alice/proj", false},
		{"/Users/alicex/proj", "/Users/alicex/proj", false},
		{"/homeware/proj", "/homeware/proj", false},
		{"/rooted/proj", "/rooted/proj", false},
	}
	for _, tc := range cases {
		exists := notExist
		if tc.want == tc.in {
			exists = exist
		}
		got, changed := normalizeWith(tc.in, home, exists)
		if got != tc.want || changed != tc.changed {
			t.Errorf("normalizeWith(%q) = (%q, %v), want (%q, %v)", tc.in, got, changed, tc.want, tc.changed)
		}
	}
}

func TestNormalizeExistsLocallyKeepsPath(t *testing.T) {
	home := "/home/bob"
	// A path that matches another user's home shape but exists on this
	// machine must not be rewritten.
	got, changed := normalizeWith("/Users/alice/shared", home, func(p string) bool { return p == "/Users/alice/shared" })
	if got != "/Users/alice/shared" || changed {
		t.Fatalf("got (%q, %v)", got, changed)
	}
}

func TestNormalizeIsIdempotentAfterMigration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	legacy := "/Users/pangtao1/Documents/demo"
	first, c1 := Normalize(legacy)
	if !c1 {
		t.Fatal("first Normalize should report a rewrite")
	}
	portable := Portable(first)
	second, c2 := Normalize(portable)
	if second != first || c2 {
		t.Fatalf("second Normalize = (%q, %v), want (%q, false)", second, c2, first)
	}
	// The migrated file must not trigger another write on the next start.
	third, c3 := Normalize(portable)
	if third != first || c3 {
		t.Fatalf("third Normalize = (%q, %v)", third, c3)
	}
}

func TestNormalizeAllAndPortableAll(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	list := []string{"/Users/pangtao1/a", "/opt/tool", "~/b"}
	if !NormalizeAll(list) {
		t.Fatal("NormalizeAll should report a change")
	}
	want := []string{filepath.Join(home, "a"), "/opt/tool", filepath.Join(home, "b")}
	for i := range want {
		if list[i] != want[i] {
			t.Errorf("NormalizeAll[%d] = %q, want %q", i, list[i], want[i])
		}
	}
	back := PortableAll(list)
	if back[0] != "~/a" || back[1] != "/opt/tool" || back[2] != "~/b" {
		t.Errorf("PortableAll = %v", back)
	}
}
