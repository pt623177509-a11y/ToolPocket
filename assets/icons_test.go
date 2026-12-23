package assets

import (
	"image/png"
	"os"
	"testing"
)

func iconBody(t *testing.T, path string) (width, height, left, top int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, -1, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a>>8 > 128 {
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x > maxX {
					maxX = x
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX < minX {
		t.Fatalf("%s has no visible pixels", path)
	}
	return maxX - minX + 1, maxY - minY + 1, minX - b.Min.X, minY - b.Min.Y
}

func TestToolPocketIconsMatchPlatform(t *testing.T) {
	w, h, left, top := iconBody(t, "icons/toolpocket-mac.png")
	if w < 800 || w > 840 || h < 800 || h > 840 || left < 90 || top < 90 {
		t.Fatalf("macOS icon body = %dx%d at (%d,%d), want ~824x824 with standard margin", w, h, left, top)
	}
	w, h, left, top = iconBody(t, "icons/toolpocket.png")
	if w < 950 || h < 950 || left > 30 || top > 30 {
		t.Fatalf("Windows compact icon body = %dx%d at (%d,%d), want near full canvas", w, h, left, top)
	}
}
