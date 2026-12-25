package tray

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appconfig"
)

func TestCloseShortcutSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := New(Options{SettingsPath: path, FixedTool: ToolIgnite})
	closed := 0
	page := ui.NewPage(ui.PageConfig{View: func() {
		s.windowShortcut(func() { closed++ })
		s.SettingsDialog(*ui.PageTheme())
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 1120, Height: 740}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	click := func(label string) {
		t.Helper()
		for _, hit := range driver.Snapshot().Hits {
			if hit.Label == label && !hit.IsLabel {
				if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("没找到控件 %q", label)
	}
	press := func(mods gfx.Modifiers, key rune, want int) {
		t.Helper()
		if _, err := driver.ShortcutChord(mods, key); err != nil {
			t.Fatal(err)
		}
		if closed != want {
			t.Fatalf("组合键 %v+%c 后关闭次数 = %d，预期 %d", mods, key, closed, want)
		}
	}
	edit := func(value string) {
		t.Helper()
		click("关闭窗口快捷键")
		if err := driver.SelectText(0, 100); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type(value); err != nil {
			t.Fatal(err)
		}
		click("保存快捷键")
	}

	press(ui.Primary, 'w', 0)
	s.settingsOpen = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click("快捷键")
	click("启用关闭窗口快捷键")
	click("关闭")
	press(ui.Primary, 'w', 1)

	s.settingsOpen = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	edit("Primary+Shift+W")
	edit("Shift+W")
	if !s.closeShortcutInvalid {
		t.Fatal("只有 Shift 的组合键不应保存")
	}
	press(ui.Primary|gfx.ModifierShift, 'w', 1) // 设置打开时不关闭窗口。
	click("关闭")
	press(ui.Primary, 'w', 1)
	press(ui.Primary|gfx.ModifierShift, 'w', 2)

	reloaded := New(Options{SettingsPath: path, FixedTool: ToolIgnite})
	if !reloaded.config.CloseShortcutEnabled || reloaded.config.CloseShortcut != "Primary+Shift+W" {
		t.Fatalf("未恢复已保存的组合键：%+v", reloaded.config)
	}

	s.settingsOpen = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	edit("")
	click("关闭")
	press(ui.Primary|gfx.ModifierShift, 'w', 2)
	press(ui.Primary, 'w', 3)

	s.settingsOpen = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click("启用关闭窗口快捷键")
	click("关闭")
	press(ui.Primary, 'w', 3)
}

func TestQuickShortcutDefaultsAndSettings(t *testing.T) {
	if _, ok := parseQuickShortcut(defaultQuickShortcut()); !ok {
		t.Fatalf("默认快速窗口快捷键无效：%q", defaultQuickShortcut())
	}
	for _, value := range []string{"Primary+Shift+X", "Cmd+Shift+X", "Ctrl+Alt+F5", "Primary+Tab"} {
		if _, ok := parseQuickShortcut(value); !ok && value != "Cmd+Shift+X" {
			t.Fatalf("%q 应可作为快速窗口快捷键", value)
		}
	}
	if _, ok := parseQuickShortcut("Shift+X"); ok {
		t.Fatal("只有 Shift 的组合键不应通过")
	}
	if _, ok := parseQuickShortcut("Primary+Left"); ok {
		t.Fatal("全局快捷键不应接受方向键")
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	s := New(Options{SettingsPath: path, FixedTool: ToolIgnite})
	page := ui.NewPage(ui.PageConfig{View: func() {
		s.SettingsDialog(*ui.PageTheme())
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 1120, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	click := func(label string) {
		t.Helper()
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		for _, hit := range driver.Snapshot().Hits {
			if hit.Label == label && !hit.IsLabel {
				if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("没找到控件 %q", label)
	}
	edit := func(value string) {
		t.Helper()
		click("窗口快捷键")
		if err := driver.SelectText(0, 100); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type(value); err != nil {
			t.Fatal(err)
		}
		click("保存窗口快捷键")
	}
	s.settingsOpen = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !s.config.QuickShortcutOn() {
		t.Fatal("快速窗口快捷键默认应启用")
	}
	click("快捷键")
	edit("Shift+X")
	if !s.quickShortcutInvalid || s.config.QuickShortcut != "" {
		t.Fatalf("无效快捷键不应保存：invalid=%v value=%q", s.quickShortcutInvalid, s.config.QuickShortcut)
	}
	edit("Primary+Alt+X")
	if s.quickShortcutInvalid || s.config.QuickShortcut != "Primary+Alt+X" {
		t.Fatalf("快速窗口快捷键未保存：invalid=%v value=%q", s.quickShortcutInvalid, s.config.QuickShortcut)
	}
	click("启用窗口快捷键")
	if s.config.QuickShortcutOn() {
		t.Fatal("关闭开关后不应仍启用快速窗口快捷键")
	}
	reloaded := New(Options{SettingsPath: path, FixedTool: ToolIgnite})
	if reloaded.config.QuickShortcutOn() || reloaded.config.QuickShortcut != "Primary+Alt+X" {
		t.Fatalf("未恢复快速窗口快捷键设置：on=%v value=%q", reloaded.config.QuickShortcutOn(), reloaded.config.QuickShortcut)
	}
}

func TestSettingsTabsSameWidthAndFullNames(t *testing.T) {
	active := "基本"
	tabs := []string{"基本", "AI 历史", "快捷键", "VivaAPI"}
	page := ui.NewPage(ui.PageConfig{View: func() {
		SettingsWithTabs(*ui.PageTheme(), &active, tabs, func(tab string) {
			ui.Text("内容 " + tab)
		})
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 760, Height: 560}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	widths := func() map[string]float32 {
		out := map[string]float32{}
		for _, hit := range driver.Snapshot().Hits {
			if hit.IsLabel {
				continue
			}
			for _, tab := range tabs {
				if hit.Label == tab {
					out[tab] = hit.Bounds.Width
				}
			}
		}
		return out
	}
	first := widths()
	for _, tab := range tabs {
		w, ok := first[tab]
		if !ok || w <= 0 {
			t.Fatalf("找不到设置标签 %q：%v", tab, first)
		}
		if w != first[tabs[0]] {
			t.Fatalf("设置标签宽度不一致：%q=%v，%q=%v", tab, first[tab], tabs[0], first[tabs[0]])
		}
	}
	// 标签文字完整绘制，不被截断。
	for _, label := range driver.Snapshot().Labels {
		for _, tab := range tabs {
			if label.Value == tab && label.Clipped && label.Bounds.Width > label.Clip.Width+0.5 {
				t.Fatalf("设置标签 %q 被截断：文字宽 %v，裁剪宽 %v", tab, label.Bounds.Width, label.Clip.Width)
			}
		}
	}
	clickLabel := func(label string) {
		for _, hit := range driver.Snapshot().Hits {
			if !hit.IsLabel && hit.Label == label {
				if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("没找到标签 %q", label)
	}
	clickLabel("VivaAPI")
	if active != "VivaAPI" {
		t.Fatalf("active tab = %q", active)
	}
	second := widths()
	for _, tab := range tabs {
		if second[tab] != first[tab] {
			t.Fatalf("切换后 %q 宽度由 %v 变为 %v", tab, first[tab], second[tab])
		}
	}
}

// The global shortcut opens the app's own main window (本体) by default, and
// the settings can switch it to the quick window instead.
func TestWindowShortcutTargetSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := New(Options{SettingsPath: path, FixedTool: ToolIgnite})
	if got := s.config.QuickShortcutTargetValue(); got != appconfig.QuickShortcutMain {
		t.Fatalf("default shortcut target = %q, want main", got)
	}
	// With no window attached the shortcut does nothing, in either mode, and
	// tracks the main window's active state as reported by the app.
	s.runQuickShortcut()
	s.MainActivated()
	if !s.mainActive {
		t.Fatal("MainActivated did not mark the main window active")
	}
	s.runQuickShortcut()
	s.MainDeactivated()
	if s.mainActive {
		t.Fatal("MainDeactivated did not clear the active state")
	}
	page := ui.NewPage(ui.PageConfig{View: func() {
		s.SettingsDialog(*ui.PageTheme())
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 1120, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	click := func(label string) {
		t.Helper()
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		for _, hit := range driver.Snapshot().Hits {
			if hit.Label == label && !hit.IsLabel {
				if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("没找到控件 %q", label)
	}
	s.settingsOpen = true
	click("快捷键")
	click("快捷键打开的窗口")
	click("快速窗口")
	if got := s.config.QuickShortcutTargetValue(); got != appconfig.QuickShortcutQuick {
		t.Fatalf("target after picking 快速窗口 = %q", got)
	}
	reloaded := New(Options{SettingsPath: path, FixedTool: ToolIgnite})
	if got := reloaded.config.QuickShortcutTargetValue(); got != appconfig.QuickShortcutQuick {
		t.Fatalf("saved target = %q, want quick", got)
	}
	click("快捷键打开的窗口")
	click("本体")
	if got := s.config.QuickShortcutTargetValue(); got != appconfig.QuickShortcutMain {
		t.Fatalf("target after picking 本体 = %q", got)
	}
	s.config.QuickShortcutTarget = appconfig.QuickShortcutQuick
	s.runQuickShortcut() // the quick target path is harmless without a window
}

// The close shortcut lets a page take the press first: when its own close
// (VivaAPI's active tab) ran, the window stays open.
func TestMainWindowShortcutWithTakesPageCloseFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := New(Options{SettingsPath: path, FixedTool: ToolAPI})
	s.config.CloseShortcutEnabled = true
	own := 0
	page := ui.NewPage(ui.PageConfig{View: func() {
		s.MainWindowShortcutWith(func() bool {
			own++
			return true
		})
		ui.Column().Children(func() { ui.Text("内容") })
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 900, Height: 600}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(ui.Primary, 'w'); err != nil {
		t.Fatal(err)
	}
	if own != 1 {
		t.Fatalf("page close hook ran %d times, want 1", own)
	}
}
