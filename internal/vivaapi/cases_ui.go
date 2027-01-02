package vivaapi

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/store"
	"toolpocket/internal/uistyle"
)

// activeCaseFor returns the case shown by the active tab when that tab belongs
// to item, or nil when the interface's own request is shown.
func (m *model) activeCaseFor(item *store.Item) *store.Case {
	if item == nil {
		return nil
	}
	tab := m.ws.CurrentTab()
	if tab == nil || tab.ItemID != item.ID || tab.CaseID == "" {
		return nil
	}
	return item.FindCase(tab.CaseID)
}

// caseRows renders the saved interface cases as children of a request row in
// the interface tree. Cases are shown while expanded; clicking a case opens a
// dedicated case tab, and the context menu can open extra instances.
// parentTail carries the request row's branches so the ancestor rails stay
// continuous through the case rows.
func (m *model) caseRows(theme gfx.Theme, item *store.Item, depth int, query string, parentTail []bool) {
	if item == nil || len(item.Cases) == 0 {
		return
	}
	var rows []*store.Case
	for i := range item.Cases {
		cs := &item.Cases[i]
		if strings.TrimSpace(query) != "" && !caseMatches(cs, query) {
			continue
		}
		rows = append(rows, cs)
	}
	ui.Column().Gap(1).FillWidth().Children(func() {
		for i, cs := range rows {
			tail := make([]bool, depth)
			copy(tail, parentTail)
			tail[depth-1] = i < len(rows)-1
			ui.Key("case:" + cs.ID)
			hit := ui.ID()
			active := false
			if tab := m.ws.CurrentTab(); tab != nil && tab.ItemID == item.ID && tab.CaseID == cs.ID {
				active = true
			}
			bg := gfx.Color{}
			hoverBg := theme.Hover
			if active {
				bg = m.accentSoft(0.07)
				hoverBg = m.accentSoft(0.12)
			}
			var rowRect gfx.Rect
			nameColor, nameWeight := theme.Foreground, float32(gfx.WeightRegular)
			if active {
				nameColor, nameWeight = m.accentText(), 600
			}
			row := ui.Row().FillWidth().PadSides(2, 8, 2, 8).PadLeft(caseRowPad(depth)).Radius(skin.Radius(7)).Gap(treeGap).
				Items(ui.Center).Background(bg).Hover(ui.Look{}.Background(hoverBg)).
				Hit(hit, "用例 "+cs.Name).Children(func() {
				ui.Row().PadSides(1, 5, 1, 5).Shrink(0).Radius(skin.Radius(4)).Background(m.accentSoft(0.14)).Children(func() {
					ui.Text("用例").FontSize(9).Bold().Color(m.accentText())
				})
				name := ui.Text(cs.Name).FontSize(12).Grow(1).Ellipsis().Color(nameColor).Weight(nameWeight)
				name.DrawOver(uistyle.RevealLabel(theme, hit, &rowRect, bg, hoverBg, cs.Name, 12, nameWeight, nameColor))
			})
			row.Draw(func(d *ui.DrawContext) {
				rowRect = d.Rect
				drawRowGuides(d, theme, depth, tail, d.Rect.X+caseRowPad(depth), caseRailX(d.Rect.X, depth))
			})
			if row.Clicked() {
				m.openCaseTab(item.ID, cs.ID)
			}
			ui.ContextMenu(row, func(menu *ui.MenuItems) {
				if menu.Item("打开").Clicked() {
					m.openCaseTab(item.ID, cs.ID)
				}
				if menu.Item("在新标签页中打开").Clicked() {
					m.openNewTab(item.ID, cs.ID)
				}
				menu.Separator()
				if menu.Item("用接口请求覆盖此用例").Clicked() {
					m.overwriteCase(item.ID, cs.ID)
				}
				if menu.Item("重命名").Clicked() {
					m.renameCaseDialog(item.ID, cs.ID)
				}
				menu.Separator()
				if menu.Item("删除").Destructive().Clicked() {
					m.deleteCase(item.ID, cs.ID, cs.Name)
				}
			})
		}
	})
}

func (m *model) saveCaseDialog(item *store.Item) {
	if item == nil || item.Request == nil {
		return
	}
	name := fmt.Sprintf("用例 %d", len(item.Cases)+1)
	m.openInput("case-save", "保存为用例", name, item.ID, "", "")
}

func (m *model) renameCaseDialog(itemID, caseID string) {
	_, it := m.ws.FindItem(itemID)
	if it == nil {
		return
	}
	cs := it.FindCase(caseID)
	if cs == nil {
		return
	}
	m.openInput("case-rename", "重命名用例", cs.Name, cs.ID, itemID, "")
}

// effectiveCaseRequest resolves the authentication a case uses when called: an
// explicit case auth stays as saved, while inherit follows the request's
// folder/module chain.
func (m *model) effectiveCaseRequest(item *store.Item, cs store.Case) store.Request {
	req := store.CloneRequest(cs.Request)
	if req.Auth.Type == "" || req.Auth.Type == store.AuthInherit {
		if mod, it := m.ws.FindItem(item.ID); mod != nil && it != nil {
			if eff, _ := mod.EffectiveAuth(it); eff.Type != "" {
				req.Auth = eff
			}
		}
	}
	return req
}

func (m *model) overwriteCase(itemID, caseID string) {
	_, it := m.ws.FindItem(itemID)
	if it == nil || it.Request == nil {
		return
	}
	cs := it.FindCase(caseID)
	if cs == nil {
		return
	}
	cs.Request = store.CloneRequest(*it.Request)
	m.resetRequestView()
	m.persist()
	m.toaster.Show("已更新用例", cs.Name, ui.ToastSuccess)
}

func (m *model) deleteCase(itemID, caseID, name string) {
	m.askConfirm("删除用例「"+name+"」？", "删除后无法恢复，接口本身不会被修改。", "删除", func() {
		_, it := m.ws.FindItem(itemID)
		if it == nil {
			return
		}
		var tabIDs []string
		for pi := range m.ws.Projects {
			for ti := range m.ws.Projects[pi].Tabs {
				t := m.ws.Projects[pi].Tabs[ti]
				if t.ItemID == itemID && t.CaseID == caseID {
					tabIDs = append(tabIDs, t.ID)
				}
			}
		}
		kept := it.Cases[:0]
		for _, cs := range it.Cases {
			if cs.ID != caseID {
				kept = append(kept, cs)
			}
		}
		it.Cases = kept
		if len(it.Cases) == 0 {
			delete(m.caseExpanded, it.ID)
		}
		m.ws.CloseTabsForCase(itemID, caseID)
		for _, id := range tabIDs {
			m.cancelRequest(id)
			delete(m.runs, id)
		}
		m.resetRequestView()
		m.persist()
	})
}
