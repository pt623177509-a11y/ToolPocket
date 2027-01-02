package pdmaner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrefsPathsMigrateAcrossUsers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	prefsPath := filepath.Join(t.TempDir(), "pdma-files.json")

	legacy := prefsState{
		Files: []string{
			"/Users/pangtao1/Documents/a.pdma.json",
			"/opt/shared/b.pdma.json",
		},
		LastFile: "/Users/pangtao1/Documents/a.pdma.json",
		MidWidth: 180,
	}
	raw, _ := json.MarshalIndent(legacy, "", "  ")
	if err := os.WriteFile(prefsPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	m := NewWithPrefs(prefsPath)
	wantA := filepath.Join(home, "Documents", "a.pdma.json")
	if len(m.fileList) != 2 || m.fileList[0] != wantA || m.fileList[1] != "/opt/shared/b.pdma.json" {
		t.Fatalf("fileList = %v", m.fileList)
	}
	if m.savedSession.LastFile != wantA {
		t.Fatalf("saved LastFile = %q, want %q", m.savedSession.LastFile, wantA)
	}

	// The prefs file was rewritten to portable form on load.
	var stored prefsState
	storedRaw, err := os.ReadFile(prefsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(storedRaw, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored.Files) != 2 || stored.Files[0] != "~/Documents/a.pdma.json" || stored.Files[1] != "/opt/shared/b.pdma.json" {
		t.Fatalf("stored files = %v", stored.Files)
	}
	if stored.LastFile != "~/Documents/a.pdma.json" {
		t.Fatalf("stored lastFile = %q", stored.LastFile)
	}
	if stored.MidWidth != 180 {
		t.Fatalf("stored midWidth = %v", stored.MidWidth)
	}

	// A second start finds nothing to migrate and does not rewrite.
	stat1, _ := os.Stat(prefsPath)
	_ = NewWithPrefs(prefsPath)
	stat2, _ := os.Stat(prefsPath)
	if !stat1.ModTime().Equal(stat2.ModTime()) {
		t.Fatal("prefs were rewritten when nothing changed")
	}

	// Normal saves write portable paths too.
	m.path = wantA
	m.persistState()
	storedRaw, _ = os.ReadFile(prefsPath)
	var saved prefsState
	if err := json.Unmarshal(storedRaw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.LastFile != "~/Documents/a.pdma.json" {
		t.Fatalf("persisted lastFile = %q", saved.LastFile)
	}
	for _, f := range saved.Files {
		if f == wantA {
			t.Fatalf("persisted files contain absolute home path: %v", saved.Files)
		}
	}
}

func TestPrefsSessionPathsPortable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	prefsPath := filepath.Join(t.TempDir(), "pdma-files.json")
	doc := filepath.Join(home, "Documents", "a.pdma.json")
	legacy := prefsState{
		Files:    []string{doc},
		LastFile: doc,
		Sessions: map[string]fileSession{
			"/Users/pangtao1/Documents/a.pdma.json": {
				Tabs: []tabRef{{Kind: selDict, ID: "D1", Pinned: true}},
			},
		},
	}
	raw, _ := json.MarshalIndent(legacy, "", "  ")
	if err := os.WriteFile(prefsPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewWithPrefs(prefsPath)
	sess, ok := m.fileSessions[fileKey(doc)]
	if !ok || len(sess.Tabs) != 1 || !sess.Tabs[0].Pinned {
		t.Fatalf("sessions not migrated: %+v", m.fileSessions)
	}
	m.path = doc
	m.persistState()
	storedRaw, err := os.ReadFile(prefsPath)
	if err != nil {
		t.Fatal(err)
	}
	var stored prefsState
	if err := json.Unmarshal(storedRaw, &stored); err != nil {
		t.Fatal(err)
	}
	if _, ok := stored.Sessions["~/Documents/a.pdma.json"]; !ok || len(stored.Sessions) != 1 {
		t.Fatalf("stored sessions = %+v", stored.Sessions)
	}
	for key := range stored.Sessions {
		if strings.HasPrefix(key, "/") {
			t.Fatalf("stored session key leaks absolute path: %q", key)
		}
	}
}
