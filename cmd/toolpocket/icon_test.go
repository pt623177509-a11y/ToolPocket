package main

import "testing"

func TestToolPocketIconsDecode(t *testing.T) {
	icon := appWindowIcon()
	if icon.Size != 512 {
		t.Fatalf("expected window icon size 512, got %d", icon.Size)
	}
	if len(icon.RGBA) != icon.Size*icon.Size*4 {
		t.Fatalf("unexpected RGBA length %d", len(icon.RGBA))
	}

	bm := appLogoBitmap()
	if bm.Width != 64 || bm.Height != 64 {
		t.Fatalf("expected logo bitmap 64x64, got %dx%d", bm.Width, bm.Height)
	}
	if len(bm.Pix) != bm.Width*bm.Height*4 {
		t.Fatalf("unexpected bitmap Pix length %d", len(bm.Pix))
	}
}
