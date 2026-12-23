package tray

import "testing"

func TestStatusIconsDecode(t *testing.T) {
	for _, tool := range []string{"toolpocket", ToolIgnite, ToolAPI, ToolPDMA, ToolHistory} {
		icon, err := statusIcon(tool)
		if err != nil {
			t.Fatalf("statusIcon(%s): %v", tool, err)
		}
		if icon.Size < 1 || len(icon.RGBA) != icon.Size*icon.Size*4 {
			t.Fatalf("statusIcon(%s) = size %d pixels %d", tool, icon.Size, len(icon.RGBA))
		}
	}
}
