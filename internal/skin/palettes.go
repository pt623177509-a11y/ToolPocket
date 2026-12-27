package skin

import "github.com/vivaui/viva/gfx"

// classicSkin is the original indigo theme the application shipped with.
func classicSkin() Skin {
	shape := Shape{
		RadiusScale:  1,
		IslandRadius: 14,
		IslandPad:    8,
		IslandGap:    8,
		Shadow:       gfx.ShadowSM,
	}
	light := buildTheme(false, shape, func(t *gfx.Theme) {
		t.Primary = gfx.RGB(79, 70, 229)
		t.PrimaryForeground = gfx.RGB(255, 255, 255)
		t.Ring = gfx.RGB(99, 102, 241)
		t.Background = gfx.RGB(246, 247, 252)
		t.Card = gfx.RGB(255, 255, 255)
		t.CardForeground = gfx.RGB(17, 24, 39)
		t.Foreground = gfx.RGB(17, 24, 39)
		t.CardElevated = gfx.RGB(250, 251, 254)
		t.Popover = gfx.RGB(255, 255, 255)
		t.PopoverForeground = gfx.RGB(17, 24, 39)
		t.Muted = gfx.RGB(241, 243, 250)
		t.MutedForeground = gfx.RGB(100, 112, 133)
		t.Hover = gfx.RGB(245, 247, 252)
		t.Secondary = gfx.RGB(241, 243, 250)
		t.SecondaryForeground = gfx.RGB(24, 32, 51)
		t.Accent = gfx.RGB(241, 243, 250)
		t.AccentForeground = gfx.RGB(24, 32, 51)
		t.Border = gfx.RGB(226, 230, 240)
		t.Input = gfx.RGB(222, 227, 238)
		t.Selection = gfx.RGB(224, 231, 255)
		t.SelectionForeground = gfx.RGB(30, 27, 75)
		t.Info = gfx.RGB(14, 165, 233)
		t.Success = gfx.RGB(16, 185, 129)
		t.Danger = gfx.RGB(239, 68, 68)
		t.Warning = gfx.RGB(245, 158, 11)
	})
	dark := buildTheme(true, shape, func(t *gfx.Theme) {
		t.Primary = gfx.RGB(99, 102, 241)
		t.PrimaryForeground = gfx.RGB(255, 255, 255)
		t.Ring = gfx.RGB(129, 140, 248)
		t.Background = gfx.RGB(11, 13, 20)
		t.Card = gfx.RGB(18, 21, 32)
		t.CardForeground = gfx.RGB(236, 240, 250)
		t.Foreground = gfx.RGB(236, 240, 250)
		t.CardElevated = gfx.RGB(23, 27, 41)
		t.Popover = gfx.RGB(22, 26, 39)
		t.PopoverForeground = gfx.RGB(236, 240, 250)
		t.Muted = gfx.RGB(25, 29, 44)
		t.MutedForeground = gfx.RGB(148, 158, 182)
		t.Hover = gfx.RGB(32, 37, 56)
		t.Secondary = gfx.RGB(30, 35, 53)
		t.SecondaryForeground = gfx.RGB(236, 240, 250)
		t.Accent = gfx.RGB(30, 35, 53)
		t.AccentForeground = gfx.RGB(236, 240, 250)
		t.Border = gfx.RGBA(255, 255, 255, 0.09)
		t.Input = gfx.RGBA(255, 255, 255, 0.14)
		t.Selection = gfx.RGB(49, 62, 120)
		t.SelectionForeground = gfx.RGB(238, 242, 255)
		t.Info = gfx.RGB(56, 189, 248)
	})
	return Skin{
		ID:              Classic,
		Name:            "经典",
		Light:           light,
		Dark:            dark,
		Shape:           shape,
		accentTextLight: gfx.RGB(79, 70, 229),
		accentTextDark:  gfx.RGB(165, 180, 252),
		accentSoftLight: gfx.RGB(79, 70, 229),
		accentSoftDark:  gfx.RGB(129, 140, 248),
	}
}

// linearSkin follows design-md/linear.app/DESIGN.md: a near-black canvas,
// charcoal panels, hairline borders and the lavender-blue accent. The light
// palette is derived from the document's inverse-* tokens.
func linearSkin() Skin {
	// DESIGN.md: rounded md 8 for buttons/inputs, lg 12 for cards; spacing xs 8;
	// depth from surface ladder + hairline, no drop shadows; body-sm 14, caption 12.
	shape := Shape{
		RadiusScale:  1,
		IslandRadius: 12,
		IslandPad:    8,
		IslandGap:    8,
		Shadow:       gfx.ShadowNone,
		Metrics:      metrics(34, 8, 12, 12, 14, 28, 14, 24, 8),
	}
	light := buildTheme(false, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x5e6ad2)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0x5e69d1)
		t.Background = hex(0xffffff)
		t.Foreground = hex(0x08090a)
		t.Card = hex(0xffffff)
		t.CardForeground = hex(0x08090a)
		t.CardElevated = hex(0xf5f6f6)
		t.Popover = hex(0xffffff)
		t.PopoverForeground = hex(0x08090a)
		t.Muted = hex(0xf5f6f6)
		t.MutedForeground = hex(0x62666d)
		t.Hover = hex(0xf2f3f5)
		t.Border = hex(0xe1e3e7)
		t.Input = hex(0xd0d3d8)
		t.Selection = hex(0xdfe2fb)
		t.SelectionForeground = hex(0x1b1d26)
		t.Secondary = hex(0xf5f6f6)
		t.SecondaryForeground = hex(0x08090a)
		t.Accent = hex(0xf5f6f6)
		t.AccentForeground = hex(0x08090a)
		t.Success = hex(0x1a8a3c)
		t.Danger = hex(0xd93036)
		t.DangerForeground = hex(0xffffff)
		t.Warning = hex(0xb45309)
		t.Info = hex(0x5e6ad2)
		t.Chart = [5]gfx.Color{hex(0x5e6ad2), hex(0x1a8a3c), hex(0xb45309), hex(0xd93036), hex(0x7a7fad)}
	})
	dark := buildTheme(true, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x5e6ad2)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0x828fff)
		t.Background = hex(0x010102)
		t.Foreground = hex(0xf7f8f8)
		t.Card = hex(0x0f1011)
		t.CardForeground = hex(0xf7f8f8)
		t.CardElevated = hex(0x141516)
		t.Popover = hex(0x141516)
		t.PopoverForeground = hex(0xf7f8f8)
		t.Muted = hex(0x18191a)
		t.MutedForeground = hex(0x8a8f98)
		t.Hover = hex(0x191a1b)
		t.Border = hex(0x23252a)
		t.Input = hex(0x34343a)
		t.Selection = hex(0x2b3168)
		t.SelectionForeground = hex(0xf7f8f8)
		t.Secondary = hex(0x18191a)
		t.SecondaryForeground = hex(0xf7f8f8)
		t.Accent = hex(0x18191a)
		t.AccentForeground = hex(0xf7f8f8)
		t.Success = hex(0x27a644)
		t.Danger = hex(0xf2555a)
		t.DangerForeground = hex(0x1a0b0c)
		t.Warning = hex(0xf5a524)
		t.Info = hex(0x828fff)
		t.Chart = [5]gfx.Color{hex(0x5e6ad2), hex(0x27a644), hex(0xf5a524), hex(0xf2555a), hex(0x828fff)}
	})
	return Skin{
		ID:              Linear,
		Name:            "Linear",
		Source:          "designs/linear.md",
		Light:           light,
		Dark:            dark,
		Shape:           shape,
		accentTextLight: hex(0x5e6ad2),
		accentTextDark:  hex(0x828fff),
		accentSoftLight: hex(0x5e6ad2),
		accentSoftDark:  hex(0x828fff),
	}
}

// vercelSkin follows design-md/vercel/DESIGN.md: stark black-and-white,
// hairline borders and almost no shadow. The dark palette flips the polarity.
func vercelSkin() Skin {
	// DESIGN.md: --geist-radius sm 6 for in-app buttons/inputs, md 8 cards,
	// lg 12 large cards; form input height 40; exceptionally subtle stacked shadow.
	shape := Shape{
		RadiusScale:  1,
		IslandRadius: 12,
		IslandPad:    8,
		IslandGap:    8,
		Shadow:       gfx.ShadowXS,
		Metrics:      metrics(40, 6, 8, 12, 14, 24, 12, 24, 8),
	}
	light := buildTheme(false, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x171717)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0x0070f3)
		t.Background = hex(0xfafafa)
		t.Foreground = hex(0x171717)
		t.Card = hex(0xffffff)
		t.CardForeground = hex(0x171717)
		t.CardElevated = hex(0xffffff)
		t.Popover = hex(0xffffff)
		t.PopoverForeground = hex(0x171717)
		t.Muted = hex(0xf5f5f5)
		t.MutedForeground = hex(0x737373)
		t.Hover = hex(0xf2f2f2)
		t.Border = hex(0xebebeb)
		t.Input = hex(0xa1a1a1)
		// The design's selection-bg (#171717) is for text selection; the theme
		// also paints selected rows, so a neutral surface keeps row text readable.
		t.Selection = hex(0xebebeb)
		t.SelectionForeground = hex(0x171717)
		t.Secondary = hex(0xf5f5f5)
		t.SecondaryForeground = hex(0x171717)
		t.Accent = hex(0xf5f5f5)
		t.AccentForeground = hex(0x171717)
		t.Success = hex(0x0070f3)
		t.Danger = hex(0xee0000)
		t.DangerForeground = hex(0xffffff)
		t.Warning = hex(0xb45309)
		t.Info = hex(0x0070f3)
		t.Chart = [5]gfx.Color{hex(0x0070f3), hex(0x7928ca), hex(0xff0080), hex(0xf5a623), hex(0x00dfd8)}
	})
	dark := buildTheme(true, shape, func(t *gfx.Theme) {
		t.Primary = hex(0xffffff)
		t.PrimaryForeground = hex(0x000000)
		t.Ring = hex(0x0070f3)
		t.Background = hex(0x000000)
		t.Foreground = hex(0xededed)
		t.Card = hex(0x0a0a0a)
		t.CardForeground = hex(0xededed)
		t.CardElevated = hex(0x111111)
		t.Popover = hex(0x111111)
		t.PopoverForeground = hex(0xededed)
		t.Muted = hex(0x171717)
		t.MutedForeground = hex(0xa1a1a1)
		t.Hover = hex(0x1a1a1a)
		t.Border = hex(0x2e2e2e)
		t.Input = hex(0x4d4d4d)
		t.Selection = hex(0x262626)
		t.SelectionForeground = hex(0xededed)
		t.Secondary = hex(0x1a1a1a)
		t.SecondaryForeground = hex(0xededed)
		t.Accent = hex(0x1a1a1a)
		t.AccentForeground = hex(0xededed)
		t.Success = hex(0x3291ff)
		t.Danger = hex(0xff4d4d)
		t.DangerForeground = hex(0x1a0000)
		t.Warning = hex(0xf5a623)
		t.Info = hex(0x3291ff)
		t.Chart = [5]gfx.Color{hex(0x3291ff), hex(0xa78bfa), hex(0xff4d8f), hex(0xf5a623), hex(0x00dfd8)}
	})
	return Skin{
		ID:              Vercel,
		Name:            "Vercel",
		Source:          "designs/vercel.md",
		Light:           light,
		Dark:            dark,
		Shape:           shape,
		accentTextLight: hex(0x171717),
		accentTextDark:  hex(0xffffff),
		accentSoftLight: hex(0x0070f3),
		accentSoftDark:  hex(0x3291ff),
	}
}

// githubSkin follows design-md/github/DESIGN.md: a white light theme and a
// pure-black dark theme, hairline borders and a single saturated green CTA.
func githubSkin() Skin {
	// DESIGN.md: md 6 for buttons/search/select, lg 8 for cards; flat hairline
	// depth, no drop shadows; small button height 32.
	shape := Shape{
		RadiusScale:  1,
		IslandRadius: 8,
		IslandPad:    8,
		IslandGap:    8,
		Shadow:       gfx.ShadowNone,
		Metrics:      metrics(32, 6, 8, 12, 14, 28, 12, 24, 8),
	}
	light := buildTheme(false, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x08872b)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0x08872b)
		t.Background = hex(0xf2f5f3)
		t.Foreground = hex(0x1f2328)
		t.Card = hex(0xffffff)
		t.CardForeground = hex(0x1f2328)
		t.CardElevated = hex(0xf9fbf9)
		t.Popover = hex(0xffffff)
		t.PopoverForeground = hex(0x1f2328)
		t.Muted = hex(0xf2f5f3)
		t.MutedForeground = hex(0x58635b)
		t.Hover = hex(0xf0f3f1)
		t.Border = hex(0xd2d9d4)
		t.Input = hex(0xb6bfb8)
		t.Selection = hex(0xebf9f4)
		t.SelectionForeground = hex(0x0d3024)
		t.Secondary = hex(0xf2f5f3)
		t.SecondaryForeground = hex(0x1f2328)
		t.Accent = hex(0xf2f5f3)
		t.AccentForeground = hex(0x1f2328)
		t.Success = hex(0x08872b)
		t.Danger = hex(0xcf222e)
		t.DangerForeground = hex(0xffffff)
		t.Warning = hex(0x9a6700)
		t.Info = hex(0x0055d5)
		t.Chart = [5]gfx.Color{hex(0x08872b), hex(0x0055d5), hex(0x9a6700), hex(0xcf222e), hex(0x8250df)}
	})
	dark := buildTheme(true, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x08872b)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0x5fed83)
		t.Background = hex(0x000000)
		t.Foreground = hex(0xf0f6fc)
		t.Card = hex(0x0f1511)
		t.CardForeground = hex(0xf0f6fc)
		t.CardElevated = hex(0x151c17)
		t.Popover = hex(0x0f1511)
		t.PopoverForeground = hex(0xf0f6fc)
		t.Muted = hex(0x141a17)
		t.MutedForeground = hex(0xa4aea6)
		t.Hover = hex(0x1f1f1f)
		t.Border = hex(0x2a332d)
		t.Input = hex(0x353d37)
		t.Selection = hex(0x0d3024)
		t.SelectionForeground = hex(0xf0f6fc)
		t.Secondary = hex(0x1f1f1f)
		t.SecondaryForeground = hex(0xf0f6fc)
		t.Accent = hex(0x1f1f1f)
		t.AccentForeground = hex(0xf0f6fc)
		t.Success = hex(0x5fed83)
		t.Danger = hex(0xff7b72)
		t.DangerForeground = hex(0x1a0505)
		t.Warning = hex(0xd29922)
		t.Info = hex(0xa2daff)
		t.Chart = [5]gfx.Color{hex(0x5fed83), hex(0xa2daff), hex(0xd29922), hex(0xff7b72), hex(0xd2a8ff)}
	})
	return Skin{
		ID:              GitHub,
		Name:            "GitHub",
		Source:          "designs/github.md",
		Light:           light,
		Dark:            dark,
		Shape:           shape,
		accentTextLight: hex(0x08872b),
		accentTextDark:  hex(0x5fed83),
		accentSoftLight: hex(0x08872b),
		accentSoftDark:  hex(0x5fed83),
	}
}

// stripeSkin follows design-md/stripe/DESIGN.md: deep navy ink, an electric
// indigo primary, near-white surfaces and a dark dashboard track.
func stripeSkin() Skin {
	// DESIGN.md: inputs sm 6, compact cards md 8, cards lg 12, dashboard chrome
	// xl 16; spacing md 12; floating panels use the Level 2 shadow; button 16,
	// body 15, caption 13.
	shape := Shape{
		RadiusScale:  1,
		IslandRadius: 16,
		IslandPad:    12,
		IslandGap:    8,
		Shadow:       gfx.ShadowMD,
		Metrics:      metrics(34, 6, 12, 13, 15, 26, 16, 32, 12),
	}
	light := buildTheme(false, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x533afd)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0x533afd)
		t.Background = hex(0xf6f9fc)
		t.Foreground = hex(0x0d253d)
		t.Card = hex(0xffffff)
		t.CardForeground = hex(0x0d253d)
		t.CardElevated = hex(0xffffff)
		t.Popover = hex(0xffffff)
		t.PopoverForeground = hex(0x0d253d)
		t.Muted = hex(0xf6f9fc)
		t.MutedForeground = hex(0x64748d)
		t.Hover = hex(0xeef2f7)
		t.Border = hex(0xe3e8ee)
		t.Input = hex(0xa8c3de)
		t.Selection = hex(0xe6e3ff)
		t.SelectionForeground = hex(0x1c1e54)
		t.Secondary = hex(0xf6f9fc)
		t.SecondaryForeground = hex(0x0d253d)
		t.Accent = hex(0xf6f9fc)
		t.AccentForeground = hex(0x0d253d)
		t.Success = hex(0x0e7c66)
		t.Danger = hex(0xc41e55)
		t.DangerForeground = hex(0xffffff)
		t.Warning = hex(0x9b6829)
		t.Info = hex(0x0055d5)
		t.Chart = [5]gfx.Color{hex(0x533afd), hex(0xea2261), hex(0xf96bee), hex(0x9b6829), hex(0x0e7c66)}
	})
	dark := buildTheme(true, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x665efd)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0xb9b9f9)
		t.Background = hex(0x0b1020)
		t.Foreground = hex(0xf6f9fc)
		t.Card = hex(0x121b36)
		t.CardForeground = hex(0xf6f9fc)
		t.CardElevated = hex(0x1c1e54)
		t.Popover = hex(0x121b36)
		t.PopoverForeground = hex(0xf6f9fc)
		t.Muted = hex(0x1a2440)
		t.MutedForeground = hex(0xa3b1c6)
		t.Hover = hex(0x1c2846)
		t.Border = hex(0x26324f)
		t.Input = hex(0x3a4a6e)
		t.Selection = hex(0x2e2b8c)
		t.SelectionForeground = hex(0xffffff)
		t.Secondary = hex(0x1c1e54)
		t.SecondaryForeground = hex(0xf6f9fc)
		t.Accent = hex(0x1c1e54)
		t.AccentForeground = hex(0xf6f9fc)
		t.Success = hex(0x3ecf8e)
		t.Danger = hex(0xff5c8a)
		t.DangerForeground = hex(0x1a0510)
		t.Warning = hex(0xf5a623)
		t.Info = hex(0x7dd3fc)
		t.Chart = [5]gfx.Color{hex(0x665efd), hex(0xf96bee), hex(0xea2261), hex(0xf5a623), hex(0x3ecf8e)}
	})
	return Skin{
		ID:              Stripe,
		Name:            "Stripe",
		Source:          "designs/stripe.md",
		Light:           light,
		Dark:            dark,
		Shape:           shape,
		accentTextLight: hex(0x533afd),
		accentTextDark:  hex(0xb9b9f9),
		accentSoftLight: hex(0x533afd),
		accentSoftDark:  hex(0x665efd),
	}
}

// supabaseSkin follows design-md/supabase/DESIGN.md: a clean white-and-
// near-black system with one signature emerald-green CTA.
func supabaseSkin() Skin {
	// DESIGN.md: buttons sm 6 (signature radius), inputs xs 4, cards lg 12;
	// spacing sm 8; flat hairline cards with subtle Level 1 lift; button 14,
	// caption 13, heading 22.
	shape := Shape{
		RadiusScale:  1,
		IslandRadius: 12,
		IslandPad:    8,
		IslandGap:    8,
		Shadow:       gfx.ShadowXS,
		Metrics:      metrics(32, 6, 12, 13, 14, 22, 16, 32, 8),
	}
	light := buildTheme(false, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x3ecf8e)
		t.PrimaryForeground = hex(0x171717)
		t.Ring = hex(0x24b47e)
		t.Background = hex(0xfafafa)
		t.Foreground = hex(0x171717)
		t.Card = hex(0xffffff)
		t.CardForeground = hex(0x171717)
		t.CardElevated = hex(0xffffff)
		t.Popover = hex(0xffffff)
		t.PopoverForeground = hex(0x171717)
		t.Muted = hex(0xf4f4f4)
		t.MutedForeground = hex(0x707070)
		t.Hover = hex(0xf0f0f0)
		t.Border = hex(0xdfdfdf)
		t.Input = hex(0xc7c7c7)
		t.Selection = hex(0xd5f5e6)
		t.SelectionForeground = hex(0x123b2a)
		t.Secondary = hex(0xf4f4f4)
		t.SecondaryForeground = hex(0x171717)
		t.Accent = hex(0xf4f4f4)
		t.AccentForeground = hex(0x171717)
		t.Success = hex(0x24b47e)
		t.Danger = hex(0xc7007e)
		t.DangerForeground = hex(0xffffff)
		t.Warning = hex(0xa16207)
		t.Info = hex(0x054cff)
		t.Chart = [5]gfx.Color{hex(0x3ecf8e), hex(0x054cff), hex(0x6b01c2), hex(0xc7007e), hex(0xffdb13)}
	})
	dark := buildTheme(true, shape, func(t *gfx.Theme) {
		t.Primary = hex(0x3ecf8e)
		t.PrimaryForeground = hex(0x171717)
		t.Ring = hex(0x4ade80)
		t.Background = hex(0x1c1c1c)
		t.Foreground = hex(0xffffff)
		t.Card = hex(0x202020)
		t.CardForeground = hex(0xffffff)
		t.CardElevated = hex(0x262626)
		t.Popover = hex(0x202020)
		t.PopoverForeground = hex(0xffffff)
		t.Muted = hex(0x262626)
		t.MutedForeground = hex(0x9a9a9a)
		t.Hover = hex(0x2a2a2a)
		t.Border = hex(0x333333)
		t.Input = hex(0x444444)
		t.Selection = hex(0x1e5a41)
		t.SelectionForeground = hex(0xffffff)
		t.Secondary = hex(0x262626)
		t.SecondaryForeground = hex(0xffffff)
		t.Accent = hex(0x262626)
		t.AccentForeground = hex(0xffffff)
		t.Success = hex(0x3ecf8e)
		t.Danger = hex(0xff5c8a)
		t.DangerForeground = hex(0x1a0510)
		t.Warning = hex(0xffdb13)
		t.Info = hex(0x7aa2ff)
		t.Chart = [5]gfx.Color{hex(0x3ecf8e), hex(0x7aa2ff), hex(0xb98cf5), hex(0xff5c8a), hex(0xffdb13)}
	})
	return Skin{
		ID:              Supabase,
		Name:            "Supabase",
		Source:          "designs/supabase.md",
		Light:           light,
		Dark:            dark,
		Shape:           shape,
		accentTextLight: hex(0x177a55),
		accentTextDark:  hex(0x4ade80),
		accentSoftLight: hex(0x24b47e),
		accentSoftDark:  hex(0x3ecf8e),
	}
}

// cursorSkin follows design-md/cursor/DESIGN.md: a warm cream editorial canvas,
// near-black warm ink and a single Cursor Orange, with hairline cards and no
// shadows. The dark palette is a warm-dark derivation.
func cursorSkin() Skin {
	// DESIGN.md: buttons/inputs md 8, cards lg 12; spacing sm 12; hairline-only
	// depth, no drop shadows; buttons 40px tall, inputs 44px; body 16, caption 13.
	shape := Shape{
		RadiusScale:  1,
		IslandRadius: 12,
		IslandPad:    12,
		IslandGap:    12,
		Shadow:       gfx.ShadowNone,
		Metrics:      metrics(40, 8, 12, 13, 14, 26, 18, 24, 12),
	}
	light := buildTheme(false, shape, func(t *gfx.Theme) {
		t.Primary = hex(0xf54e00)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0xf54e00)
		t.Background = hex(0xf7f7f4)
		t.Foreground = hex(0x26251e)
		t.Card = hex(0xffffff)
		t.CardForeground = hex(0x26251e)
		t.CardElevated = hex(0xfafaf7)
		t.Popover = hex(0xffffff)
		t.PopoverForeground = hex(0x26251e)
		t.Muted = hex(0xefeee8)
		t.MutedForeground = hex(0x6e6b61)
		t.Hover = hex(0xf0efe9)
		t.Border = hex(0xe6e5e0)
		t.Input = hex(0xcfcdc4)
		t.Selection = hex(0xffd9c4)
		t.SelectionForeground = hex(0x26251e)
		t.Secondary = hex(0xefeee8)
		t.SecondaryForeground = hex(0x26251e)
		t.Accent = hex(0xefeee8)
		t.AccentForeground = hex(0x26251e)
		t.Success = hex(0x1f8a65)
		t.Danger = hex(0xcf2d56)
		t.DangerForeground = hex(0xffffff)
		t.Warning = hex(0x9a6a22)
		t.Info = hex(0x2f6fb5)
		t.Chart = [5]gfx.Color{hex(0xdfa88f), hex(0x9fc9a2), hex(0x9fbbe0), hex(0xc0a8dd), hex(0xc08532)}
	})
	dark := buildTheme(true, shape, func(t *gfx.Theme) {
		t.Primary = hex(0xf54e00)
		t.PrimaryForeground = hex(0xffffff)
		t.Ring = hex(0xff7a3d)
		t.Background = hex(0x171612)
		t.Foreground = hex(0xf2f0e9)
		t.Card = hex(0x211f1a)
		t.CardForeground = hex(0xf2f0e9)
		t.CardElevated = hex(0x2a2822)
		t.Popover = hex(0x211f1a)
		t.PopoverForeground = hex(0xf2f0e9)
		t.Muted = hex(0x2a2822)
		t.MutedForeground = hex(0xa09c92)
		t.Hover = hex(0x2c2a24)
		t.Border = hex(0x3a372f)
		t.Input = hex(0x4a463d)
		t.Selection = hex(0x5a2a10)
		t.SelectionForeground = hex(0xfff3ea)
		t.Secondary = hex(0x2a2822)
		t.SecondaryForeground = hex(0xf2f0e9)
		t.Accent = hex(0x2a2822)
		t.AccentForeground = hex(0xf2f0e9)
		t.Success = hex(0x3fbf91)
		t.Danger = hex(0xff6b8a)
		t.DangerForeground = hex(0x1a0a0d)
		t.Warning = hex(0xe0a84a)
		t.Info = hex(0x8fb8e0)
		t.Chart = [5]gfx.Color{hex(0xe8b39c), hex(0xa9d3ac), hex(0xa9c4e8), hex(0xcbafeb), hex(0xd9a04a)}
	})
	return Skin{
		ID:              Cursor,
		Name:            "Cursor",
		Source:          "designs/cursor.md",
		Light:           light,
		Dark:            dark,
		Shape:           shape,
		accentTextLight: hex(0xd04200),
		accentTextDark:  hex(0xff7a3d),
		accentSoftLight: hex(0xf54e00),
		accentSoftDark:  hex(0xf54e00),
	}
}
