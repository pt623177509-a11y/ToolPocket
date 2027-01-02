package vivaapi

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

// closedTab remembers a closed tab so ⌘⇧T can reopen it.
type closedTab struct {
	ItemID string
	CaseID string
}

type quickResult struct {
	kind     string
	label    string
	moduleID string
	itemID   string
	caseID   string
}

func (m *model) recordClosedTab(itemID, caseID string) {
	if itemID == "" {
		return
	}
	m.closedTabs = append(m.closedTabs, closedTab{ItemID: itemID, CaseID: caseID})
	if len(m.closedTabs) > 30 {
		m.closedTabs = m.closedTabs[len(m.closedTabs)-30:]
	}
}

// reopenClosedTab restores the most recently closed tab that still exists.
func (m *model) reopenClosedTab() {
	for len(m.closedTabs) > 0 {
		last := m.closedTabs[len(m.closedTabs)-1]
		m.closedTabs = m.closedTabs[:len(m.closedTabs)-1]
		item := m.ws.FindRequest(last.ItemID)
		if item == nil {
			continue
		}
		if last.CaseID != "" && item.FindCase(last.CaseID) == nil {
			last.CaseID = ""
		}
		if mod, _ := m.ws.FindItem(item.ID); mod != nil {
			m.ws.ActiveModuleID = mod.ID
		}
		m.editingFolderID = ""
		if m.ws.OpenNewTab(item.ID, last.CaseID) == nil {
			continue
		}
		m.resetRequestView()
		m.persist()
		m.notify()
		return
	}
}

// cycleTab activates the next (delta 1) or previous (delta -1) open tab.
func (m *model) cycleTab(delta int) {
	p := m.ws.ActiveProject()
	if p == nil || len(p.Tabs) < 2 {
		return
	}
	active := m.ws.ActiveTabKey()
	idx := 0
	found := false
	for i := range p.Tabs {
		if p.Tabs[i].ID == active {
			idx, found = i, true
			break
		}
	}
	if !found {
		return
	}
	next := (idx + delta + len(p.Tabs)) % len(p.Tabs)
	if !m.ws.ActivateTab(p.Tabs[next].ID) {
		return
	}
	m.resetRequestView()
	m.persist()
	m.notify()
}

// quickOpenResults lists module items, folders and cases matching the palette
// query across every module of the active project.
func (m *model) quickOpenResults() []quickResult {
	proj := m.ws.ActiveProject()
	if proj == nil {
		return nil
	}
	query := strings.ToLower(strings.TrimSpace(m.quickQuery))
	var out []quickResult
	for _, mod := range proj.ModulesWithQuick() {
		for ii := range mod.Items {
			it := &mod.Items[ii]
			if m.isQuickDraft(it.ID) {
				continue
			}
			if it.Kind == store.KindFolder {
				label := mod.Name + " / " + it.Name
				if query == "" || strings.Contains(strings.ToLower(label), query) {
					out = append(out, quickResult{kind: "文件夹", label: label, moduleID: mod.ID, itemID: it.ID})
				}
				continue
			}
			if it.Kind != store.KindRequest {
				continue
			}
			label := mod.Name + " / " + it.Name
			if query == "" || strings.Contains(strings.ToLower(label), query) {
				out = append(out, quickResult{kind: "接口", label: label, moduleID: mod.ID, itemID: it.ID})
			}
			for ci := range it.Cases {
				cs := &it.Cases[ci]
				caseLabel := label + " / " + cs.Name
				if query == "" || strings.Contains(strings.ToLower(caseLabel), query) {
					out = append(out, quickResult{kind: "用例", label: caseLabel, moduleID: mod.ID, itemID: it.ID, caseID: cs.ID})
				}
			}
			if len(out) >= 60 {
				return out[:60]
			}
		}
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

func (m *model) openQuickResult(r quickResult) {
	m.quickOpen = false
	m.quickQuery = ""
	m.ws.ActiveModuleID = r.moduleID
	m.selectedFolder = ""
	if strings.TrimSpace(m.ifaceSearch) != "" {
		m.ifaceSearch = ""
	}
	switch r.kind {
	case "文件夹":
		m.editingFolderID = r.itemID
		m.persist()
	case "用例":
		m.openCaseTab(r.itemID, r.caseID)
	default:
		m.openRequest(r.itemID)
	}
	m.notify()
}

// quickOpenDialog declares the ⌘K quick open palette.
func (m *model) quickOpenDialog(theme gfx.Theme) {
	if !m.quickOpen {
		return
	}
	ui.Modal(&m.quickOpen, "快速打开", ui.ModalSpec{Width: 560}, func() {
		ui.Column().Gap(8).FillWidth().Children(func() {
			field := ui.TextField(&m.quickQuery, "快速打开", "搜索接口、文件夹或用例…").AutoFocus()
			results := m.quickOpenResults()
			if field.Submitted() && len(results) > 0 {
				m.openQuickResult(results[0])
			}
			if len(results) == 0 {
				ui.Text("没有匹配的接口、文件夹或用例").Muted().FontSize(12).Pad(8)
				return
			}
			ui.Scroll().Grow(1).MaxHeight(360).FillWidth().Children(func() {
				ui.Column().Gap(2).Children(func() {
					for i, r := range results {
						res := r
						ui.KeyInt(i)
						row := ui.Row().FillWidth().PadSides(6, 10, 6, 10).Height(34).Radius(skin.Radius(6)).Gap(8).Items(ui.Center).
							Transition().Hover(ui.Look{}.Background(theme.Hover)).
							Hit(ui.ID(), res.label).Tooltip(res.kind + "：" + res.label).Children(func() {
							ui.Row().PadSides(1, 6, 1, 6).Radius(skin.Radius(4)).Background(m.accentSoft(0.14)).Children(func() {
								ui.Text(res.kind).FontSize(9).Bold().Color(m.accentText())
							})
							ui.Text(res.label).FontSize(12).Grow(1).Ellipsis()
						})
						if row.Clicked() {
							m.openQuickResult(res)
						}
					}
				})
			})
		})
	}, func() {
		if ui.Button("关闭").Outline().Clicked() {
			m.quickOpen = false
		}
	})
}

// openResponseFind switches the response pane to the body view and opens the
// in-body find bar; it reports whether a response was available.
func (m *model) openResponseFind() bool {
	run := m.activeRun()
	if run == nil || run.resp == nil || run.resp.Error != "" {
		return false
	}
	m.respTab = "正文"
	if m.respBodyMode == "预览" || m.respBodyMode == "" {
		m.respBodyMode = "美化"
	}
	m.respFindOpen = true
	m.findFocusReq++
	m.findFocus = m.findFocusReq
	return true
}
