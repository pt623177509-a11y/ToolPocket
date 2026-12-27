package skin

import (
	"math"
	"os"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRegistryOrderAndNames(t *testing.T) {
	want := []struct{ id, name string }{
		{Classic, "经典"},
		{Linear, "Linear"},
		{Vercel, "Vercel"},
		{GitHub, "GitHub"},
		{Stripe, "Stripe"},
		{Supabase, "Supabase"},
		{Cursor, "Cursor"},
	}
	ids := IDs()
	if len(ids) != len(want) {
		t.Fatalf("registered %d skins, want %d", len(ids), len(want))
	}
	for i, w := range want {
		if ids[i] != w.id {
			t.Fatalf("skin[%d] = %q, want %q", i, ids[i], w.id)
		}
		if got := Name(w.id); got != w.name {
			t.Fatalf("Name(%q) = %q, want %q", w.id, got, w.name)
		}
		s := Get(w.id)
		if s.Source != "" {
			if _, err := designFile(s.Source); err != nil {
				t.Fatalf("skin %q source %q missing: %v", w.id, s.Source, err)
			}
		}
	}
}

func TestUnknownSkinFallsBackToClassic(t *testing.T) {
	if got := Normalize("does-not-exist"); got != Classic {
		t.Fatalf("Normalize unknown = %q, want %q", got, Classic)
	}
	if Get("") != Get(Classic) {
		t.Fatal("empty id did not resolve to classic")
	}
	if Theme("nope", false) != Get(Classic).Light || Theme("nope", true) != Get(Classic).Dark {
		t.Fatal("unknown skin theme is not the classic theme")
	}
}

func TestPalettesMatchDesignSources(t *testing.T) {
	cases := []struct {
		id    string
		dark  bool
		field string
		got   gfx.Color
		want  uint32
	}{
		{Classic, false, "Primary", Get(Classic).Light.Primary, 0x4f46e5},
		{Classic, true, "Background", Get(Classic).Dark.Background, 0x0b0d14},
		{Linear, true, "Background", Get(Linear).Dark.Background, 0x010102},
		{Linear, true, "Primary", Get(Linear).Dark.Primary, 0x5e6ad2},
		{Linear, false, "Primary", Get(Linear).Light.Primary, 0x5e6ad2},
		{Vercel, false, "Primary", Get(Vercel).Light.Primary, 0x171717},
		{Vercel, false, "Background", Get(Vercel).Light.Background, 0xfafafa},
		{Vercel, true, "Background", Get(Vercel).Dark.Background, 0x000000},
		{GitHub, false, "Primary", Get(GitHub).Light.Primary, 0x08872b},
		{GitHub, true, "Background", Get(GitHub).Dark.Background, 0x000000},
		{GitHub, true, "Card", Get(GitHub).Dark.Card, 0x0f1511},
		{Stripe, false, "Primary", Get(Stripe).Light.Primary, 0x533afd},
		{Stripe, false, "Foreground", Get(Stripe).Light.Foreground, 0x0d253d},
		{Supabase, false, "Primary", Get(Supabase).Light.Primary, 0x3ecf8e},
		{Supabase, true, "Background", Get(Supabase).Dark.Background, 0x1c1c1c},
		{Cursor, false, "Primary", Get(Cursor).Light.Primary, 0xf54e00},
		{Cursor, false, "Background", Get(Cursor).Light.Background, 0xf7f7f4},
	}
	for _, c := range cases {
		if c.got != hex(c.want) {
			t.Errorf("%s dark=%v %s = %+v, want #%06x", c.id, c.dark, c.field, c.got, c.want)
		}
	}
}

func TestEverySkinHasReadableThemes(t *testing.T) {
	for _, s := range All() {
		for _, dark := range []bool{false, true} {
			th := s.Theme(dark)
			name := s.ID
			if dark {
				name += "/dark"
			} else {
				name += "/light"
			}
			// Surfaces and text must be opaque and distinct between appearances.
			if th.Primary == (gfx.Color{}) || th.Background == (gfx.Color{}) || th.Card == (gfx.Color{}) {
				t.Errorf("%s: zero colour in theme", name)
			}
			if contrast(th.Foreground, th.Background) < 4.5 {
				t.Errorf("%s: foreground/background contrast %.2f < 4.5", name, contrast(th.Foreground, th.Background))
			}
			if contrast(th.CardForeground, th.Card) < 4.5 {
				t.Errorf("%s: card foreground/card contrast %.2f < 4.5", name, contrast(th.CardForeground, th.Card))
			}
			if contrast(th.PopoverForeground, th.Popover) < 4.5 {
				t.Errorf("%s: popover foreground/popover contrast %.2f < 4.5", name, contrast(th.PopoverForeground, th.Popover))
			}
			if contrast(th.PrimaryForeground, th.Primary) < 3.0 {
				t.Errorf("%s: primary foreground/primary contrast %.2f < 3.0", name, contrast(th.PrimaryForeground, th.Primary))
			}
			if contrast(th.SelectionForeground, th.Selection) < 4.5 {
				t.Errorf("%s: selection foreground/selection contrast %.2f < 4.5", name, contrast(th.SelectionForeground, th.Selection))
			}
			// Selected rows paint Selection as their background with the regular
			// foreground text (Ignite), so that pair must be readable too.
			if contrast(th.Foreground, th.Selection) < 4.5 {
				t.Errorf("%s: foreground/selection contrast %.2f < 4.5", name, contrast(th.Foreground, th.Selection))
			}
			if contrast(th.MutedForeground, th.Background) < 3.0 {
				t.Errorf("%s: muted foreground/background contrast %.2f < 3.0", name, contrast(th.MutedForeground, th.Background))
			}
			if contrast(s.AccentText(dark), th.Background) < 3.0 {
				t.Errorf("%s: accent text/background contrast %.2f < 3.0", name, contrast(s.AccentText(dark), th.Background))
			}
		}
		if s.Light.Background == s.Dark.Background {
			t.Errorf("%s: light and dark backgrounds are identical", s.ID)
		}
	}
}

func TestShapeTokens(t *testing.T) {
	t.Cleanup(func() { Activate(Classic) })
	Activate(Classic)
	if Radius(8) != 8 || Radius(14) != 14 {
		t.Fatalf("classic radius scaled: %g %g", Radius(8), Radius(14))
	}
	if IslandRadius() != 14 || IslandPad() != 8 || IslandGap() != 8 || Shadow() != gfx.ShadowSM {
		t.Fatalf("classic shape changed: %+v", Get(Classic).Shape)
	}
	if Get(Classic).Shape.Metrics != (gfx.Metrics{}) {
		t.Fatal("classic skin should keep the base metrics")
	}

	// Design tokens from each DESIGN.md: radii map 1:1 (xs 4, sm 6, md 8, lg 12),
	// cards take the card radius, and shadows/controls follow the document.
	Activate(Vercel)
	if Radius(8) != 8 || Radius(6) != 6 {
		t.Fatalf("vercel radius not mapped 1:1: %g %g", Radius(8), Radius(6))
	}
	if Shadow() != gfx.ShadowXS || IslandRadius() != 12 {
		t.Fatalf("vercel shape = %+v", Get(Vercel).Shape)
	}
	m := Get(Vercel).Dark.Metrics
	if m.RadiusControl != 6 || m.RadiusSurface != 8 || m.ControlHeight != 40 {
		t.Fatalf("vercel metrics = %+v", m)
	}

	Activate(Cursor)
	if Shadow() != gfx.ShadowNone || IslandPad() != 12 || IslandGap() != 12 || IslandRadius() != 12 {
		t.Fatalf("cursor shape = %+v", Get(Cursor).Shape)
	}
	if Get(Cursor).Light.Metrics.ControlHeight != 40 || Get(Cursor).Light.Metrics.RadiusControl != 8 {
		t.Fatalf("cursor metrics = %+v", Get(Cursor).Light.Metrics)
	}
	Activate(Linear)
	if IslandPad() != 8 || IslandGap() != 8 || IslandRadius() != 12 || Shadow() != gfx.ShadowNone {
		t.Fatalf("linear shape = %+v", Get(Linear).Shape)
	}
	if Get(Linear).Light.Metrics.ControlHeight != 34 || Get(Linear).Light.Metrics.RadiusControl != 8 {
		t.Fatalf("linear metrics = %+v", Get(Linear).Light.Metrics)
	}
	Activate(Stripe)
	if Shadow() != gfx.ShadowMD || IslandRadius() != 16 || IslandPad() != 12 || IslandGap() != 8 {
		t.Fatalf("stripe shape = %+v", Get(Stripe).Shape)
	}
	if Get(Stripe).Light.Metrics.RadiusControl != 6 || Get(Stripe).Light.Metrics.FontSizeM != 15 {
		t.Fatalf("stripe metrics = %+v", Get(Stripe).Light.Metrics)
	}
	Activate(Supabase)
	if Shadow() != gfx.ShadowXS || IslandRadius() != 12 || Get(Supabase).Light.Metrics.FontSizeL != 22 {
		t.Fatalf("supabase shape = %+v metrics = %+v", Get(Supabase).Shape, Get(Supabase).Light.Metrics)
	}
	Activate(GitHub)
	if Shadow() != gfx.ShadowNone || IslandRadius() != 8 || Get(GitHub).Light.Metrics.RadiusControl != 6 {
		t.Fatalf("github shape = %+v metrics = %+v", Get(GitHub).Shape, Get(GitHub).Light.Metrics)
	}
	Activate("unknown")
	if IslandRadius() != 14 {
		t.Fatal("unknown skin did not fall back to classic shape")
	}
}

func TestAccentColours(t *testing.T) {
	t.Cleanup(func() { Activate(Classic) })
	Activate(Classic)
	if AccentText(false) != gfx.RGB(79, 70, 229) || AccentText(true) != gfx.RGB(165, 180, 252) {
		t.Fatal("classic accent text changed")
	}
	if AccentSoft(true, 0.5) != gfx.RGB(129, 140, 248).WithAlpha(0.5) {
		t.Fatal("classic accent soft changed")
	}
	Activate(Linear)
	if AccentText(false) != hex(0x5e6ad2) || AccentText(true) != hex(0x828fff) {
		t.Fatal("linear accent text not applied")
	}
}

func designFile(name string) (string, error) {
	if _, err := os.Stat(name); err != nil {
		return "", err
	}
	return name, nil
}

func luminance(c gfx.Color) float64 {
	lin := func(v float32) float64 {
		f := float64(v)
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.Red) + 0.7152*lin(c.Green) + 0.0722*lin(c.Blue)
}

func over(fg, bg gfx.Color) gfx.Color {
	a := fg.Alpha
	if a >= 1 {
		return fg
	}
	return gfx.Color{
		Red:   fg.Red*a + bg.Red*(1-a),
		Green: fg.Green*a + bg.Green*(1-a),
		Blue:  fg.Blue*a + bg.Blue*(1-a),
		Alpha: 1,
	}
}

func contrast(fg, bg gfx.Color) float64 {
	f := over(fg, bg)
	b := over(bg, gfx.Color{Red: 1, Green: 1, Blue: 1, Alpha: 1})
	l1, l2 := luminance(f), luminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}
