package vivaapi

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

// moduleColumnWidth is the width of the leftmost module column.
const moduleColumnWidth = 192

func (m *model) topBar(theme gfx.Theme) {
	// The tab strip gets the whole title bar width, wrapping onto new lines.
	// It is given a fixed width instead of Grow so a long tab list never makes
	// the layout squeeze the side columns; everything else stays put.
	bounds := ui.PageBounds()
	mainW := float32(bounds.Width) - 2*skin.IslandPad() - moduleColumnWidth - m.sideSplit.Pos - 2*skin.IslandGap()
	tabW := mainW - 20 - 3*8 - 140 - 60 - 4
	if tabW < 160 {
		tabW = 160
	}
	ui.Row().FillWidth().MarginBottom(skin.IslandGap()).Radius(skin.Radius(12)).Border(1, theme.Border).Background(theme.Card).Shadow(skin.Shadow()).
		PadSides(4, 10, 4, 10).Gap(8).Items(ui.Center).Children(func() {
		ui.Flow().Width(tabW).Gap(6).LineGap(6).Items(ui.Center).Children(func() {
			tabs := m.ws.TabList()
			if len(tabs) == 0 {
				ui.Text("没有打开的接口").Muted().FontSize(12).PadX(8)
			}
			for _, tab := range tabs {
				item := m.ws.FindRequest(tab.ItemID)
				if item == nil {
					continue
				}
				var cs *store.Case
				if tab.CaseID != "" {
					cs = item.FindCase(tab.CaseID)
					if cs == nil {
						continue
					}
				}
				m.tabChip(theme, item, tab, cs)
			}
		})

		ui.Spacer()
		choices, labelFn := m.envChoices()
		m.envSelect = m.ws.ActiveEnvID
		sel := ui.Select(&m.envSelect, choices, labelFn).Width(140).Height(32).Label("当前环境")
		if sel.Changed() {
			picked := m.envSelect
			if picked == "__manage__" {
				m.envSelect = m.ws.ActiveEnvID
				m.openEnvDialog()
			} else {
				m.ws.ActiveEnvID = picked
				m.persist()
			}
		}
		// VivaAPI's own settings live in the standalone app; the ToolPocket
		// suite manages its tools from the suite's own settings.
		if m.tray == nil {
			if ui.Button("设置").Small().Ghost().Clicked() {
				m.syncDialogFields()
				m.settingsOpen = true
			}
		} else if !m.tray.Suite() {
			if ui.Button("接口设置").Small().Ghost().Tooltip("VivaAPI 设置").Height(32).Clicked() {
				m.syncDialogFields()
				m.settingsOpen = true
			}
		}
	})
}

func (m *model) envChoices() ([]string, func(string) string) {
	ids := make([]string, 0, len(m.ws.Environments)+2)
	labels := make(map[string]string, len(m.ws.Environments)+2)
	ids = append(ids, "")
	labels[""] = "（无环境）"
	for _, env := range m.ws.Environments {
		ids = append(ids, env.ID)
		labels[env.ID] = env.Name
	}
	ids = append(ids, "__manage__")
	labels["__manage__"] = "管理环境…"
	return ids, func(id string) string {
		if l, ok := labels[id]; ok {
			return l
		}
		return id
	}
}

func tabChipTitle(item *store.Item, tab store.Tab, cs *store.Case) string {
	if item == nil {
		return ""
	}
	if tab.CaseID != "" && cs != nil {
		return item.Name + " / " + cs.Name
	}
	return item.Name
}

func (m *model) tabChip(theme gfx.Theme, item *store.Item, tab store.Tab, cs *store.Case) {
	active := m.ws.ActiveTabKey() == tab.ID
	bg := theme.Muted.WithAlpha(0.5)
	hoverBg := theme.Hover
	border := theme.Border
	if active {
		bg = m.accentSoft(0.14)
		hoverBg = m.accentSoft(0.2)
		border = m.accentSoft(0.35)
	} else if tab.Pinned {
		border = m.accentSoft(0.25)
	}
	method := "GET"
	if cs != nil {
		method = cs.Request.Method
	} else if item.Request != nil {
		method = item.Request.Method
	}
	title := tabChipTitle(item, tab, cs)
	tooltip := "接口：" + item.Name
	if cs != nil {
		tooltip = "用例：" + cs.Name + "\n接口：" + item.Name
	}
	if tab.Pinned {
		tooltip += "\n已固定"
	}
	ui.Key("tab-" + tab.ID)
	closeClicked := false
	tabBox := ui.Row().Height(32).PadSides(0, 8, 0, 8).Radius(skin.Radius(8)).Gap(6).Items(ui.Center).Shrink(0).Background(bg).
		Border(1, border).Transition().Hover(ui.Look{}.Background(hoverBg)).
		Hit(ui.ID(), "标签 "+title).Tooltip(tooltip).Children(func() {
		methodBadgeSized(method, theme, 36, 18, 9)
		name := ui.Text(title).FontSize(12).MaxWidth(160).Ellipsis().Shrink(0)
		if active {
			name = name.Color(m.accentText()).Weight(600)
		}
		_ = name
		if tab.Pinned {
			ui.Row().PadSides(0, 4, 0, 4).Height(16).Radius(skin.Radius(4)).Items(ui.Center).Justify(ui.Center).
				Background(m.accentSoft(0.16)).Children(func() {
				ui.Text("固定").FontSize(9).Bold().Color(m.accentText())
			})
		} else {
			closeBtn := ui.Column().Size(18, 18).Radius(skin.Radius(4)).Items(ui.Center).Justify(ui.Center).
				Hit(ui.ID(), "关闭 "+title).Transition().Hover(ui.Look{}.Background(theme.Border)).
				Tooltip("关闭标签 (" + shortcutLabel("W") + ")").Children(func() {
				ui.Text("×").FontSize(11).Color(theme.MutedForeground)
			})
			if closeBtn.Clicked() {
				closeClicked = true
			}
		}
	})
	if closeClicked {
		id := tab.ID
		ui.After(func() { m.closeTab(id) })
	} else if tabBox.Clicked() {
		m.activateTab(tab.ID)
	}
	ui.ContextMenu(tabBox, func(menu *ui.MenuItems) {
		if tab.Pinned {
			if menu.Item("取消固定标签").Clicked() {
				m.pinTab(tab.ID, false)
			}
		} else if menu.Item("固定标签").Clicked() {
			m.pinTab(tab.ID, true)
		}
		menu.Separator()
		if menu.Item("关闭").Disabled(tab.Pinned).Clicked() {
			m.closeTab(tab.ID)
		}
		if menu.Item("关闭其他").Clicked() {
			m.closeOtherTabs(tab.ID)
		}
		if menu.Item("关闭左侧").Clicked() {
			m.closeTabsLeft(tab.ID)
		}
		if menu.Item("关闭右侧").Clicked() {
			m.closeTabsRight(tab.ID)
		}
		menu.Separator()
		if menu.Item("关闭全部未固定").Clicked() {
			m.closeUnpinnedTabs()
		}
	})
}

// moduleMenu opens the management menu anchored to anchor: switch, create,
// rename, reorder, export and delete modules of the active project.
func (m *model) moduleMenu(theme gfx.Theme, anchor ui.Box) {
	ui.Menu(anchor, &m.moduleMenuOpen, func(menu *ui.MenuItems) {
		proj := m.ws.ActiveProject()
		if proj == nil || len(proj.Modules) == 0 {
			menu.Label("还没有模块")
		} else {
			menu.Label("切换模块")
			for i := range proj.Modules {
				mod := &proj.Modules[i]
				id, name := mod.ID, mod.Name
				item := menu.Item(name)
				if id == m.ws.ActiveModuleID {
					item = item.Checked(true)
				}
				if item.Clicked() {
					m.switchModule(id)
				}
			}
		}
		menu.Separator()
		if menu.Item("新建模块…").Clicked() {
			m.newModuleDialog()
		}
		if mod := m.ws.ActiveModule(); mod != nil {
			id, name := mod.ID, mod.Name
			if menu.Item("重命名当前模块…").Clicked() {
				m.renameDialog(id, name)
			}
			if menu.Item("模块认证设置…").Clicked() {
				m.openModuleAuthDialog(id)
			}
			if menu.Item("前置URL设置…").Clicked() {
				m.openModuleURLPrefixDialog(id)
			}
			if menu.Item("上移当前模块").Clicked() {
				m.moveModule(id, -1)
			}
			if menu.Item("下移当前模块").Clicked() {
				m.moveModule(id, 1)
			}
			if menu.Item("导出当前模块为 Postman JSON").Clicked() {
				m.exportModuleByID(id)
			}
			menu.Separator()
			if menu.Item("删除当前模块").Destructive().Clicked() {
				m.deleteModule(id, name)
			}
		}
	})
}

// projectMenu opens the project switcher and management menu anchored to
// anchor. Each project owns its modules and its own open interface tabs.
func (m *model) projectMenu(theme gfx.Theme, anchor ui.Box) {
	ui.Menu(anchor, &m.projectMenuOpen, func(menu *ui.MenuItems) {
		menu.Label("切换项目")
		for i := range m.ws.Projects {
			p := &m.ws.Projects[i]
			id, name := p.ID, p.Name
			item := menu.Item(name)
			if id == m.ws.ActiveProjectID {
				item = item.Checked(true)
			}
			if item.Clicked() {
				m.switchProject(id)
			}
		}
		menu.Separator()
		if menu.Item("新建项目…").Clicked() {
			m.newProjectDialog()
		}
		if menu.Item("导入项目…").Clicked() {
			m.openProjectImportFiles()
		}
		if p := m.ws.ActiveProject(); p != nil {
			id, name := p.ID, p.Name
			if menu.Item("导出当前项目…").Clicked() {
				m.exportProjectByID(id)
			}
			if menu.Item("重命名当前项目…").Clicked() {
				m.renameProjectDialog(id, name)
			}
			if menu.Item("上移当前项目").Clicked() {
				m.moveProject(id, -1)
			}
			if menu.Item("下移当前项目").Clicked() {
				m.moveProject(id, 1)
			}
			menu.Separator()
			item := menu.Item("删除当前项目").Destructive()
			if len(m.ws.Projects) <= 1 {
				item = item.Disabled(true)
			}
			if item.Clicked() {
				m.deleteProject(id, name)
			}
		}
	})
}
