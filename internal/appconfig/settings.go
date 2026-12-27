// Package appconfig stores the preferences shared by ToolPocket and the four
// standalone apps: the remembered tab, tray behaviour and per-tool quick
// window sizes. Everything lives in one JSON file under the shared data folder.
package appconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// QuickSize is a remembered quick window size in logical pixels.
type QuickSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Settings is the shared settings.json document.
type Settings struct {
	LastTab              string   `json:"lastTab"`
	TabOrder             []string `json:"tabOrder,omitempty"`
	ThemeMode            string   `json:"themeMode,omitempty"`
	Skin                 string   `json:"skin,omitempty"`
	TrayAction           string   `json:"trayAction,omitempty"`
	TrayTool             string   `json:"trayTool,omitempty"`
	TrayIcon             *bool    `json:"trayIcon,omitempty"`
	CloseToTray          *bool    `json:"closeToTray,omitempty"`
	CloseShortcutEnabled bool     `json:"closeShortcutEnabled,omitempty"`
	CloseShortcut        string   `json:"closeShortcut,omitempty"`
	QuickShortcutEnabled *bool    `json:"quickShortcutEnabled,omitempty"`
	QuickShortcut        string   `json:"quickShortcut,omitempty"`
	// QuickShortcutTarget is the window the global shortcut opens: "main"
	// (the default) for the app's own main window, "quick" for the quick window.
	QuickShortcutTarget string               `json:"quickShortcutTarget,omitempty"`
	QuickSizes          map[string]QuickSize `json:"quickSizes,omitempty"`
	QuickSize           *QuickSize           `json:"quickSize,omitempty"`
}

// Load reads the settings file. A missing or broken file yields defaults.
func Load(path string) Settings {
	var s Settings
	if path == "" {
		return s
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	_ = json.Unmarshal(raw, &s)
	return s
}

// Save writes the settings file atomically.
func Save(path string, s Settings) {
	if path == "" {
		return
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// Tray click actions.
const (
	TrayActionMain  = "main"
	TrayActionQuick = "quick"
)

// TrayOpensMain reports whether clicking the tray icon shows the main window.
// It defaults to true; "quick" opens the quick window instead.
func (s Settings) TrayOpensMain() bool { return s.TrayAction != TrayActionQuick }

// TrayActionOrDefault returns the configured tray click action.
func (s Settings) TrayActionOrDefault() string {
	if s.TrayAction == TrayActionQuick {
		return TrayActionQuick
	}
	return TrayActionMain
}

// SetTrayAction stores the tray click action.
func (s *Settings) SetTrayAction(action string) {
	if action == TrayActionQuick {
		s.TrayAction = TrayActionQuick
	} else {
		s.TrayAction = TrayActionMain
	}
}

// TrayIconEnabled reports whether the menu bar / tray icon should be shown.
// It defaults to true for settings files that predate the option.
func (s Settings) TrayIconEnabled() bool {
	return s.TrayIcon == nil || *s.TrayIcon
}

// SetTrayIconEnabled stores the tray icon visibility choice.
func (s *Settings) SetTrayIconEnabled(on bool) {
	s.TrayIcon = &on
}

// CloseHidesToTray reports whether closing the main window hides it instead
// of quitting. Defaults to true for older settings files.
func (s Settings) CloseHidesToTray() bool {
	return s.CloseToTray == nil || *s.CloseToTray
}

// SetCloseHidesToTray stores the close behaviour choice.
func (s *Settings) SetCloseHidesToTray(hide bool) {
	s.CloseToTray = &hide
}

// QuickShortcutOn reports whether the global quick-window shortcut is enabled.
// It defaults to on for settings files that predate the option.
func (s Settings) QuickShortcutOn() bool {
	return s.QuickShortcutEnabled == nil || *s.QuickShortcutEnabled
}

// SetQuickShortcutEnabled stores the global shortcut's on/off choice.
func (s *Settings) SetQuickShortcutEnabled(on bool) {
	s.QuickShortcutEnabled = &on
}

// Windows the global shortcut can open.
const (
	QuickShortcutMain  = "main"
	QuickShortcutQuick = "quick"
)

// QuickShortcutTargetValue returns the window the global shortcut opens;
// settings files that predate the choice open the main window.
func (s Settings) QuickShortcutTargetValue() string {
	if s.QuickShortcutTarget == QuickShortcutQuick {
		return QuickShortcutQuick
	}
	return QuickShortcutMain
}

// Size returns the remembered quick window size for tool, or def.
func (s Settings) Size(tool string, def QuickSize) QuickSize {
	if q, ok := s.QuickSizes[tool]; ok && q.Width >= 280 && q.Height >= 240 {
		return q
	}
	return def
}

// SharedSize returns the quick-window size shared by every tool, or def when
// none has been remembered yet.
func (s Settings) SharedSize(def QuickSize) QuickSize {
	if s.QuickSize != nil && s.QuickSize.Width >= 280 && s.QuickSize.Height >= 240 {
		return *s.QuickSize
	}
	return def
}

// SetSharedSize remembers the quick-window size used by every tool.
func (s *Settings) SetSharedSize(size QuickSize) {
	s.QuickSize = &size
}

// SetSize remembers a quick window size for tool.
func (s *Settings) SetSize(tool string, size QuickSize) {
	if s.QuickSizes == nil {
		s.QuickSizes = map[string]QuickSize{}
	}
	if old, ok := s.QuickSizes[tool]; ok && old == size {
		return
	}
	s.QuickSizes[tool] = size
}
