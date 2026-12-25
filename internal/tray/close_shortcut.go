package tray

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/appconfig"
)

func defaultQuickShortcut() string {
	if runtime.GOOS == "darwin" {
		return "Cmd+Shift+X"
	}
	return "Ctrl+Shift+X"
}

func parseQuickShortcut(value string) (keymap.Chord, bool) {
	chord, ok := parseCloseShortcut(value)
	if !ok || chord.IsMouse() {
		return keymap.Chord{}, false
	}
	name := strings.ToUpper(chord.Name())
	if len(name) == 1 && ((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= '0' && name[0] <= '9')) {
		return chord, true
	}
	if strings.HasPrefix(name, "F") {
		if n, err := strconv.Atoi(name[1:]); err == nil && n >= 1 && n <= 24 {
			return chord, true
		}
	}
	switch name {
	case "SPACE", "ENTER", "ESCAPE", "TAB":
		return chord, true
	}
	return keymap.Chord{}, false
}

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
	s.MainWindowShortcutWith(nil)
}

// MainWindowShortcutWith registers the close action where the page may take
// the press first: closeOwn runs when the chord is pressed; when it returns
// true the page closed something of its own (a tab) and the window stays open,
// otherwise the main window closes as usual.
func (s *Shell) MainWindowShortcutWith(closeOwn func() bool) {
	s.windowShortcut(func() {
		if closeOwn != nil && closeOwn() {
			return
		}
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

// refreshQuickShortcut registers or re-registers the global shortcut that shows
// and hides the quick window. It runs on the window/app thread.
func (s *Shell) refreshQuickShortcut() {
	if s.quickShortcutStop != nil {
		s.quickShortcutStop()
		s.quickShortcutStop = nil
	}
	if !s.config.QuickShortcutOn() {
		s.quickShortcutNote = ""
		return
	}
	value := strings.TrimSpace(s.config.QuickShortcut)
	if value == "" {
		value = defaultQuickShortcut()
	}
	chord, ok := parseQuickShortcut(value)
	if !ok {
		s.quickShortcutNote = "快捷键无效，未注册"
		return
	}
	if s.application == nil {
		s.quickShortcutNote = ""
		return
	}
	key := strings.ToUpper(chord.Name())
	stop, err := app.RegisterGlobalShortcutWithResult(
		app.GlobalShortcut{Modifiers: chord.Modifiers, Key: key},
		func() {
			s.postToApp(func() { s.runQuickShortcut() })
		},
		func(res app.GlobalShortcutResult) {
			s.postToApp(func() {
				if res.Err != nil {
					s.quickShortcutNote = "注册失败：" + res.Err.Error()
				} else if res.Status == app.GlobalShortcutCanceled || res.Status == app.GlobalShortcutFailed {
					s.quickShortcutNote = "系统未允许注册该快捷键"
				} else if res.Status == app.GlobalShortcutBound {
					trigger := chord.Label()
					if strings.TrimSpace(res.Trigger) != "" {
						trigger = res.Trigger
					}
					s.quickShortcutNote = "已启用：" + trigger
				}
				s.Invalidate()
			})
		},
	)
	if err != nil {
		s.quickShortcutNote = "注册失败：" + err.Error()
		return
	}
	s.quickShortcutStop = stop
	s.quickShortcutNote = "已启用：" + chord.Label()
}

// postToApp hands work to the application's event-loop thread. When there is
// no application (tests) it runs immediately.
func (s *Shell) postToApp(fn func()) {
	if s.application != nil && s.application.Delivery().Post(fn) {
		return
	}
	if s.application == nil {
		fn()
	}
}

// runQuickShortcut acts when the global shortcut fires: it opens and hides the
// app's own main window (本体), or toggles the quick window, whichever the
// setting chose; the main window is the default.
func (s *Shell) runQuickShortcut() {
	if s.config.QuickShortcutTargetValue() == appconfig.QuickShortcutQuick {
		s.toggleQuickShortcut()
		return
	}
	s.toggleMain()
}

// toggleQuickShortcut shows or hides the quick window from the global shortcut.
func (s *Shell) toggleQuickShortcut() {
	if s.quick != nil {
		s.closeQuick()
		return
	}
	s.openQuick(s.quickAnchor)
}

func quickTargetLabel(value string) string {
	if value == appconfig.QuickShortcutQuick {
		return "快速窗口"
	}
	return "本体"
}

// quickShortcutSettings edits the global shortcut and which window it opens.
func (s *Shell) quickShortcutSettings() {
	ui.Column().Gap(6).Children(func() {
		on := s.config.QuickShortcutOn()
		if ui.Switch(&on, "启用窗口快捷键").Changed() {
			s.config.SetQuickShortcutEnabled(on)
			s.Save()
			s.refreshQuickShortcut()
			s.Invalidate()
		}
		if !on {
			return
		}
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			ui.Text("按下后打开").FontSize(12).Muted()
			target := s.config.QuickShortcutTargetValue()
			if ui.Select(&target, []string{appconfig.QuickShortcutMain, appconfig.QuickShortcutQuick}, quickTargetLabel).Width(160).Label("快捷键打开的窗口").Changed() {
				s.config.QuickShortcutTarget = target
				s.Save()
				s.Invalidate()
			}
		})
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			field := ui.TextField(&s.quickShortcutDraft, "窗口快捷键", defaultQuickShortcut(), ui.MaxLength(48)).Grow(1)
			save := ui.Button("保存窗口快捷键").Small().Outline()
			if field.Submitted() || save.Clicked() {
				value := strings.TrimSpace(s.quickShortcutDraft)
				if value == "" {
					value = defaultQuickShortcut()
				}
				_, ok := parseQuickShortcut(value)
				s.quickShortcutInvalid = !ok
				if ok {
					s.config.QuickShortcut = value
					s.quickShortcutDraft = value
					s.Save()
					s.refreshQuickShortcut()
					s.Invalidate()
				}
			}
		})
		if s.quickShortcutInvalid {
			ui.Wrap("快捷键无效（全局快捷键需带修饰键，支持字母、数字、F1–F24、回车、Tab、Esc）。").FontSize(11).Color(ui.PageTheme().Danger)
		}
		note := s.quickShortcutNote
		if note == "" {
			value := strings.TrimSpace(s.config.QuickShortcut)
			if value == "" {
				value = defaultQuickShortcut()
			}
			if chord, ok := parseQuickShortcut(value); ok {
				note = "当前生效：" + chord.Label()
			}
		}
		if note != "" {
			ui.Text(note).FontSize(11).Muted()
		}
		ui.Wrap("用于全局打开所选窗口（本体为应用主窗口，默认本体）；默认 Cmd+Shift+X（macOS），其他平台默认 Ctrl+Shift+X。Primary 在 macOS 是 Cmd，在 Windows 是 Ctrl。留空保存可恢复默认。").FontSize(11).Muted()
	})
}
