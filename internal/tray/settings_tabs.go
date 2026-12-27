package tray

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
)

// SettingsWithTabs lays out a settings page with a left column of tabs and the
// active tab's content on the right. Clicking a tab switches the page.
func SettingsWithTabs(theme gfx.Theme, active *string, tabs []string, body func(tab string)) {
	if active == nil || len(tabs) == 0 {
		return
	}
	if !containsTab(tabs, *active) {
		*active = tabs[0]
	}
	// Size the tab column once from the widest name at the selected weight, so
	// every tab has the same full-width label and switching never changes it.
	tabWidth := float32(132)
	for _, tab := range tabs {
		if w := ui.Canvas().TextWidthWeight(tab, 13, 600) + 36; w > tabWidth {
			tabWidth = w
		}
	}
	if tabWidth > 220 {
		tabWidth = 220
	}
	ui.Row().FillWidth().Height(540).Gap(14).Children(func() {
		ui.Column().Width(tabWidth).Height(540).Gap(4).Children(func() {
			for _, tab := range tabs {
				tt := tab
				selected := *active == tt
				bg := gfx.Color{}
				fg := theme.Foreground
				weight := float32(gfx.WeightRegular)
				if selected {
					bg = theme.Primary.WithAlpha(0.12)
					fg = theme.Primary
					weight = 600
				}
				ui.Key("settings-tab:" + tt)
				row := ui.Row().FillWidth().Height(34).PadSides(0, 12, 0, 12).Radius(skin.Radius(8)).Items(ui.Center).
					Background(bg).Transition().Hover(ui.Look{}.Background(theme.Hover)).
					HitWith(ui.ID(), tt, gfx.HitOptions{Role: gfx.RoleTab, Value: tt, Selected: selected}).
					Children(func() {
						ui.Text(tt).FontSize(13).Weight(weight).Color(fg).Grow(1)
					})
				if row.Clicked() {
					*active = tt
				}
			}
		})
		ui.Column().Width(1).Height(540).Background(theme.Border).Children(func() {})
		ui.Scroll().Grow(1).Height(540).PadSides(0, 2, 0, 2).Children(func() {
			body(*active)
		})
	})
}

func containsTab(tabs []string, tab string) bool {
	for _, item := range tabs {
		if item == tab {
			return true
		}
	}
	return false
}
