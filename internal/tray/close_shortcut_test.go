package tray

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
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
