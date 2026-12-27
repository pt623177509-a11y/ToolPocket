// Package skin holds the application's colour and shape skins. Each skin is
// a light and a dark gfx.Theme derived from a design specification under
// internal/skin/designs, plus the shape tokens (corner radii, island spacing,
// shadow strength, control metrics) that give the design its character.
package skin

import (
	"math"
	"sync/atomic"

	"github.com/vivaui/viva/gfx"
)

// Skin identifiers. The zero choice is Classic, which matches the original
// indigo theme the application shipped with.
const (
	Classic  = "classic"
	Linear   = "linear"
	Vercel   = "vercel"
	GitHub   = "github"
	Stripe   = "stripe"
	Supabase = "supabase"
	Cursor   = "cursor"
)

// Shape carries the non-colour tokens a skin controls. Metrics left zero keep
// the base theme's metrics.
type Shape struct {
	// RadiusScale scales the decorative corner radii of custom elements.
	RadiusScale  float32
	IslandRadius float32 // radius of the page's island cards
	IslandPad    float32 // outer padding of the page
	IslandGap    float32 // gap between islands
	Shadow       gfx.ShadowLevel
	Metrics      gfx.Metrics
}

// Skin is one selectable look: a light and a dark theme plus a shape.
type Skin struct {
	ID   string
	Name string
	// Source names the design document the palette comes from.
	Source string

	Light gfx.Theme
	Dark  gfx.Theme
	Shape Shape

	accentTextLight gfx.Color
	accentTextDark  gfx.Color
	accentSoftLight gfx.Color
	accentSoftDark  gfx.Color
}

// Theme returns the skin's theme for the requested appearance.
func (s *Skin) Theme(dark bool) gfx.Theme {
	if dark {
		return s.Dark
	}
	return s.Light
}

// AccentText is the brand accent for text and indicators.
func (s *Skin) AccentText(dark bool) gfx.Color {
	if dark {
		return s.accentTextDark
	}
	return s.accentTextLight
}

// AccentSoft is the translucent brand tint for selected rows and badges.
func (s *Skin) AccentSoft(dark bool, alpha float32) gfx.Color {
	if dark {
		return s.accentSoftDark.WithAlpha(alpha)
	}
	return s.accentSoftLight.WithAlpha(alpha)
}

var (
	registry []Skin
	byID     map[string]*Skin
	active   atomic.Pointer[Skin]
)

func init() {
	registry = []Skin{
		classicSkin(),
		linearSkin(),
		vercelSkin(),
		githubSkin(),
		stripeSkin(),
		supabaseSkin(),
		cursorSkin(),
	}
	byID = make(map[string]*Skin, len(registry))
	for i := range registry {
		byID[registry[i].ID] = &registry[i]
	}
	active.Store(&registry[0])
}

// All returns every registered skin in display order.
func All() []*Skin {
	out := make([]*Skin, len(registry))
	for i := range registry {
		out[i] = &registry[i]
	}
	return out
}

// IDs returns the identifiers of every skin in display order.
func IDs() []string {
	out := make([]string, len(registry))
	for i := range registry {
		out[i] = registry[i].ID
	}
	return out
}

// Normalize maps an unknown or empty identifier to Classic.
func Normalize(id string) string {
	if _, ok := byID[id]; ok {
		return id
	}
	return Classic
}

// Get returns the skin for id, falling back to Classic when unknown.
func Get(id string) *Skin {
	if s, ok := byID[id]; ok {
		return s
	}
	return &registry[0]
}

// Name returns the display name of a skin identifier.
func Name(id string) string { return Get(id).Name }

// Theme returns the theme of a skin for the requested appearance.
func Theme(id string, dark bool) gfx.Theme { return Get(id).Theme(dark) }

// Activate makes id the skin whose shape tokens the UI helpers below read.
func Activate(id string) { active.Store(Get(id)) }

func current() *Skin { return active.Load() }

// Radius scales a decorative corner radius by the active skin's radius scale.
func Radius(px float32) float32 {
	scale := current().Shape.RadiusScale
	if scale <= 0 || scale == 1 {
		return px
	}
	v := px * scale
	if v < 0.5 {
		v = 0.5
	}
	return float32(math.Round(float64(v)*2) / 2)
}

// IslandRadius is the active skin's island card corner radius.
func IslandRadius() float32 { return current().Shape.IslandRadius }

// IslandPad is the active skin's outer page padding.
func IslandPad() float32 { return current().Shape.IslandPad }

// IslandGap is the active skin's gap between islands.
func IslandGap() float32 { return current().Shape.IslandGap }

// Shadow is the active skin's elevation for island cards.
func Shadow() gfx.ShadowLevel { return current().Shape.Shadow }

// AccentText is the active skin's brand accent for text and indicators.
func AccentText(dark bool) gfx.Color { return current().AccentText(dark) }

// AccentSoft is the active skin's translucent brand tint.
func AccentSoft(dark bool, alpha float32) gfx.Color { return current().AccentSoft(dark, alpha) }

func hex(v uint32) gfx.Color { return gfx.RGB24(v) }

func alpha(v uint32, a float32) gfx.Color { return gfx.RGB24(v).WithAlpha(a) }

func metrics(h, rc, rs, fs, fm, fl, px, ps, gap float32) gfx.Metrics {
	m := gfx.DefaultMetrics()
	m.ControlHeight = h
	m.RadiusControl = rc
	m.RadiusSurface = rs
	m.FontSizeS = fs
	m.FontSizeM = fm
	m.FontSizeL = fl
	m.PadControlX = px
	m.PadSurface = ps
	m.GapItem = gap
	return m
}

// buildTheme starts from Viva's base theme and applies the palette.
func buildTheme(dark bool, shape Shape, apply func(*gfx.Theme)) gfx.Theme {
	var t gfx.Theme
	if dark {
		t = gfx.DarkTheme()
	} else {
		t = gfx.LightTheme()
	}
	if shape.Metrics != (gfx.Metrics{}) {
		t.Metrics = shape.Metrics
	}
	apply(&t)
	return t
}
