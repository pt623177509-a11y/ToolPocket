package tray

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/appconfig"
	"toolpocket/internal/skin"
)

func TestSkinSettingPersistsAndApplies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := New(Options{SettingsPath: path, FixedTool: ToolIgnite})
	if s.Skin() != skin.Classic {
		t.Fatalf("default skin = %q, want classic", s.Skin())
	}
	page := ui.NewPage(ui.PageConfig{View: func() {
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

	s.settingsOpen = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click("皮肤")
	click("Linear")
	if s.Skin() != skin.Linear {
		t.Fatalf("skin after picking Linear = %q", s.Skin())
	}
	if s.Theme().Background != skin.Theme(skin.Linear, s.Dark()).Background {
		t.Fatalf("shell theme did not follow the Linear skin: %+v", s.Theme().Background)
	}
	if got := appconfig.Load(path).Skin; got != skin.Linear {
		t.Fatalf("saved skin = %q, want linear", got)
	}

	reloaded := New(Options{SettingsPath: path, FixedTool: ToolIgnite})
	if reloaded.Skin() != skin.Linear {
		t.Fatalf("reloaded skin = %q, want linear", reloaded.Skin())
	}
	if reloaded.Theme().Background != skin.Theme(skin.Linear, reloaded.Dark()).Background {
		t.Fatalf("reloaded shell did not apply Linear: %+v", reloaded.Theme().Background)
	}

	reloaded.SetSkin("not-a-skin")
	if reloaded.Skin() != skin.Classic {
		t.Fatalf("unknown skin did not fall back to classic: %q", reloaded.Skin())
	}
	if reloaded.Theme().Background != skin.Theme(skin.Classic, reloaded.Dark()).Background {
		t.Fatalf("unknown skin did not restore the classic theme")
	}
}
