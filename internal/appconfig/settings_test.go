package appconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Load(path)
	if !s.TrayIconEnabled() || !s.CloseHidesToTray() || !s.TrayOpensMain() {
		t.Fatalf("defaults = icon:%v close:%v main:%v, want all true", s.TrayIconEnabled(), s.CloseHidesToTray(), s.TrayOpensMain())
	}

	s.TrayTool = "pdma"
	s.SetTrayAction("quick")
	s.SetTrayIconEnabled(false)
	s.SetCloseHidesToTray(false)
	s.SetSize("pdma", QuickSize{Width: 900, Height: 700})
	Save(path, s)

	got := Load(path)
	if got.TrayTool != "pdma" || got.TrayIconEnabled() || got.CloseHidesToTray() || got.TrayOpensMain() {
		t.Fatalf("reloaded = %+v", got)
	}
	if size := got.Size("pdma", QuickSize{Width: 960, Height: 680}); size != (QuickSize{900, 700}) {
		t.Fatalf("reloaded size = %+v", size)
	}
	if def := got.Size("toolbox", QuickSize{Width: 420, Height: 560}); def != (QuickSize{420, 560}) {
		t.Fatalf("default size = %+v", def)
	}
	// An old file with only the remembered tab keeps the tray defaults.
	old := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(old, []byte(`{"lastTab":"pdma"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldS := Load(old)
	if oldS.LastTab != "pdma" || !oldS.TrayIconEnabled() || !oldS.CloseHidesToTray() {
		t.Fatalf("legacy settings = %+v", oldS)
	}
	raw, err := json.Marshal(oldS)
	if err != nil || len(raw) == 0 {
		t.Fatalf("marshal: %v", err)
	}
}
