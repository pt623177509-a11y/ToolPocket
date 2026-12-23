package main

import (
	"sync"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"

	"toolpocket/assets"
)

var (
	windowIconOnce sync.Once
	windowIconVal  app.WindowIcon

	logoBitmapOnce sync.Once
	logoBitmapVal  gfx.Bitmap
)

func appWindowIcon() app.WindowIcon {
	windowIconOnce.Do(func() {
		if icon, err := iconpng.DecodeFit(assets.ToolPocketIconPNG, 512); err == nil {
			windowIconVal = icon
		}
	})
	return windowIconVal
}

func appLogoBitmap() gfx.Bitmap {
	logoBitmapOnce.Do(func() {
		icon, err := iconpng.DecodeFit(assets.ToolPocketIconPNG, 64)
		if err != nil || icon.Size <= 0 || len(icon.RGBA) < icon.Size*icon.Size*4 {
			return
		}
		pix := make([]byte, len(icon.RGBA))
		for i := 0; i < len(icon.RGBA); i += 4 {
			r := uint32(icon.RGBA[i])
			g := uint32(icon.RGBA[i+1])
			b := uint32(icon.RGBA[i+2])
			a := uint32(icon.RGBA[i+3])
			// gfx.Bitmap uses premultiplied BGRA.
			pix[i] = byte((b*a + 127) / 255)
			pix[i+1] = byte((g*a + 127) / 255)
			pix[i+2] = byte((r*a + 127) / 255)
			pix[i+3] = byte(a)
		}
		logoBitmapVal = gfx.Bitmap{
			Pix:     pix,
			Width:   icon.Size,
			Height:  icon.Size,
			Stride:  icon.Size * 4,
			ID:      0x54504c4f474f0001, // "TPLOGO\0\1"
			Version: 1,
		}
	})
	return logoBitmapVal
}
