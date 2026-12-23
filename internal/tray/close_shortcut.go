package tray

import (
	"runtime"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

func defaultCloseShortcut() string {
	if runtime.GOOS == "darwin" {
		return "Cmd+W"
	}
	return "Ctrl+W"
}

func parseCloseShortcut(value string) (keymap.Chord, bool) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(value)), "+")
	var mods gfx.Modifiers
	for _, part := range parts[:len(parts)-1] {
		var mod gfx.Modifiers
		switch strings.TrimSpace(part) {
		case "primary":
			mod = ui.Primary
		case "cmd", "command", "⌘":
			if runtime.GOOS != "darwin" {
				return keymap.Chord{}, false
			}
			mod = gfx.ModifierMeta
		case "ctrl", "control":
			mod = gfx.ModifierControl
		case "alt", "option":
			mod = gfx.ModifierAlt
		case "shift":
			mod = gfx.ModifierShift
		default:
			return keymap.Chord{}, false
		}
		if mods&mod != 0 {
			return keymap.Chord{}, false
		}
		mods |= mod
	}
	if mods&(ui.Primary|gfx.ModifierControl|gfx.ModifierAlt) == 0 {
		return keymap.Chord{}, false
	}
	chord, ok := keymap.Parse(mods, strings.TrimSpace(parts[len(parts)-1]))
	return chord, ok && !chord.IsMouse()
}

func (s *Shell) windowShortcut(closeWindow func()) {
	if !s.config.CloseShortcutEnabled {
		return
	}
	chord, ok := parseCloseShortcut(s.config.CloseShortcut)
	if !ok {
		chord = keymap.Chord{Modifiers: ui.Primary, Char: 'w'}
	}
	if ui.Shortcut(chord.Modifiers, chord.Name()) {
		ui.After(closeWindow)
	}
}

// MainWindowShortcut registers the close action before the tool's shortcuts.
func (s *Shell) MainWindowShortcut() {
	s.windowShortcut(func() {
		if !s.main.Closed() {
			s.CloseRequested(s.main.Close)
		}
	})
}

func (s *Shell) closeShortcutSettings() {
	ui.Column().Gap(6).Children(func() {
		if ui.Switch(&s.config.CloseShortcutEnabled, "启用关闭窗口快捷键").Changed() {
			s.Save()
			s.Invalidate()
		}
		if !s.config.CloseShortcutEnabled {
			return
		}
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			field := ui.TextField(&s.closeShortcutDraft, "关闭窗口快捷键", defaultCloseShortcut(), ui.MaxLength(48)).Grow(1)
			save := ui.Button("保存快捷键").Small().Outline()
			if field.Submitted() || save.Clicked() {
				value := strings.TrimSpace(s.closeShortcutDraft)
				_, ok := parseCloseShortcut(value)
				s.closeShortcutInvalid = value != "" && !ok
				if !s.closeShortcutInvalid {
					s.config.CloseShortcut = value
					s.closeShortcutDraft = value
					s.Save()
					s.Invalidate()
				}
			}
		})
		if s.closeShortcutInvalid {
			ui.Wrap("快捷键无效，仍使用已保存的组合键。").FontSize(11).Color(ui.PageTheme().Danger)
		}
		ui.Wrap("可输入 Primary+Shift+W；Primary 在 macOS 是 Cmd，在 Windows 是 Ctrl。留空保存可恢复默认。").FontSize(11).Muted()
	})
}
