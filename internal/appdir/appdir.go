// Package appdir resolves the shared data locations used by ToolPocket and
// by each standalone app (Ignite, VivaAPI, AI 历史).
//
// All user data lives under one folder — iCloud Drive/ToolPocket when
// iCloud Drive is available, otherwise Application Support/ToolPocket — so
// the standalone apps and the suite read and write the same workspace,
// services, history preferences and cache. Folders left by older versions
// (PangVivaSuite, iCloud Drive/VivaAPI, Application Support/VivaAPI, ~/.svc)
// are copied in on the first run.
package appdir

import (
	"os"
	"path/filepath"
)

const (
	// appDirName is the shared data folder for ToolPocket.
	appDirName = "ToolPocket"
	// legacyDirName is the shared data folder used before the app was renamed
	// to ToolPocket; its files are copied into appDirName on the first run.
	legacyDirName = "PangVivaSuite"
)

// Paths are the shared on-disk locations.
type Paths struct {
	// Root is the synced data folder (iCloud Drive or Application Support).
	Root string
	// VivaAPIWorkspace is the VivaAPI workspace JSON.
	VivaAPIWorkspace string
	// IgniteDir holds services.json, ui.json, logs and cache.
	IgniteDir string
	// HistoryCache is the AI history session index cache.
	HistoryCache string
	// HistoryPrefs is the AI history page preferences.
	HistoryPrefs string
	// ToolboxPrefs is the toolbox tool order and sidebar width.
	ToolboxPrefs string
	// SettingsPath is the suite's own settings (last tab).
	SettingsPath string
	// ElkConfig is the ELK page's connection and default query config
	// (URL, account, default field and filters), kept in the synced folder.
	ElkConfig string
	// ElkCache caches the ELK data view list and field metadata so the page
	// opens and searches at once while Kibana is refreshed in the background.
	ElkCache string
	// ClaudeRoot is the local ~/.claude/projects folder.
	ClaudeRoot string
	// CodexRoot is the local ~/.codex/sessions folder.
	CodexRoot string
	// GeminiRoot is the local ~/.gemini/tmp folder.
	GeminiRoot string
	// QwenRoot is the local ~/.qwen/tmp folder.
	QwenRoot string
}

// Default resolves and creates the shared folders, migrating data from the
// legacy locations on the first run.
func Default() Paths {
	home, _ := os.UserHomeDir()
	icloud := filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs")
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = filepath.Join(home, "Library", "Application Support")
	}
	root := ""
	if st, err := os.Stat(icloud); err == nil && st.IsDir() {
		candidate := filepath.Join(icloud, appDirName)
		if err := os.MkdirAll(candidate, 0o700); err == nil {
			root = candidate
		}
	}
	if root == "" {
		root = filepath.Join(base, appDirName)
		_ = os.MkdirAll(root, 0o700)
	}
	// Seed the new folder from the one the app used before it was renamed.
	copyTree(root, filepath.Join(icloud, legacyDirName))
	copyTree(root, filepath.Join(base, legacyDirName))
	p := Paths{
		Root:             root,
		VivaAPIWorkspace: filepath.Join(root, "vivaapi", "workspace.json"),
		IgniteDir:        filepath.Join(root, "ignite"),
		HistoryCache:     filepath.Join(root, "history-index.json"),
		HistoryPrefs:     filepath.Join(root, "history.json"),
		ToolboxPrefs:     filepath.Join(root, "toolbox.json"),
		SettingsPath:     filepath.Join(root, "settings.json"),
		ElkConfig:        filepath.Join(root, "elk.json"),
		ElkCache:         filepath.Join(root, "elk-cache.json"),
		ClaudeRoot:       filepath.Join(home, ".claude", "projects"),
		CodexRoot:        filepath.Join(home, ".codex", "sessions"),
		GeminiRoot:       filepath.Join(home, ".gemini", "tmp"),
		QwenRoot:         filepath.Join(home, ".qwen", "tmp"),
	}
	_ = os.MkdirAll(filepath.Join(root, "vivaapi"), 0o700)
	_ = os.MkdirAll(p.IgniteDir, 0o700)
	migrate(p, home, icloud)
	return p
}

// copyTree copies every regular file under src into dst that dst does not
// already have. The source folder is left untouched.
func copyTree(dst, src string) {
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return
	}
	_ = filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			_ = os.MkdirAll(target, 0o700)
			return nil
		}
		if d.Type().IsRegular() {
			copyIfMissing(path, target)
		}
		return nil
	})
}

func copyIfMissing(src, dst string) {
	if _, err := os.Stat(dst); err == nil {
		return
	}
	if st, err := os.Stat(src); err != nil || st.IsDir() {
		return
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(dst), 0o700)
	_ = os.WriteFile(dst, raw, 0o600)
}

func migrate(p Paths, home, icloud string) {
	// VivaAPI workspace: seed from the previous iCloud VivaAPI folder or the
	// local Application Support file.
	candidates := []string{filepath.Join(icloud, "VivaAPI", "workspace.json")}
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		candidates = append(candidates, filepath.Join(base, "VivaAPI", "workspace.json"))
	}
	candidates = append(candidates, filepath.Join(home, "Library", "Application Support", "VivaAPI", "workspace.json"))
	for _, c := range candidates {
		if _, err := os.Stat(p.VivaAPIWorkspace); err == nil {
			break
		}
		copyIfMissing(c, p.VivaAPIWorkspace)
	}
	// Ignite data: seed from the old ~/.svc folder.
	oldSvc := filepath.Join(home, ".svc")
	if entries, err := os.ReadDir(oldSvc); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			copyIfMissing(filepath.Join(oldSvc, e.Name()), filepath.Join(p.IgniteDir, e.Name()))
		}
	}
}
