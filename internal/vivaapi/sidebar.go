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

// locateIcon is a crosshair target for the locate-current-interface button.
var locateIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(22, 12), gfx.LineTo(18, 12),
	gfx.MoveTo(6, 12), gfx.LineTo(2, 12),
	gfx.MoveTo(12, 6), gfx.LineTo(12, 2),
	gfx.MoveTo(12, 22), gfx.LineTo(12, 18),
	gfx.MoveTo(22, 12), gfx.CubicTo(22, 17.52, 17.52, 22, 12, 22),
	gfx.CubicTo(6.48, 22, 2, 17.52, 2, 12),
	gfx.CubicTo(2, 6.48, 6.48, 2, 12, 2),
	gfx.CubicTo(17.52, 2, 22, 6.48, 22, 12),
	gfx.MoveTo(12, 13), gfx.LineTo(12.01, 13),
}}

var searchIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(16, 10), gfx.CubicTo(16, 13.31, 13.31, 16, 10, 16),
	gfx.CubicTo(6.69, 16, 4, 13.31, 4, 10), gfx.CubicTo(4, 6.69, 6.69, 4, 10, 4),
	gfx.CubicTo(13.31, 4, 16, 6.69, 16, 10),
	gfx.MoveTo(20, 20), gfx.LineTo(15.2, 15.2),
}}

var clearIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 7), gfx.LineTo(17, 17),
	gfx.MoveTo(17, 7), gfx.LineTo(7, 17),
}}

func (m *model) moduleBar(theme gfx.Theme) {
	ui.Column().Width(moduleColumnWidth).Shrink(0).FillHeight().MarginRight(skin.IslandGap()).Radius(skin.IslandRadius()).Border(1, theme.Border).Background(theme.Card).Shadow(skin.Shadow()).Clip().PadY(10).Children(func() {
		// Brand header: a slim title row, leaving the top of the column to
		// the project and environment controls.
		ui.Row().FillWidth().PadSides(6, 12, 8, 12).Gap(8).Items(ui.Center).Children(func() {
			ui.Column().Size(24, 24).Radius(skin.Radius(8)).Items(ui.Center).Justify(ui.Center).
				Gradient(ui.ToBottomRight, theme.Primary, m.accentSoft(0.55)).Children(func() {
				ui.Text("V").FontSize(13).Bold().Color(theme.PrimaryForeground)
			})
			ui.Text("VivaAPI").FontSize(14).Bold().Grow(1).Ellipsis()
			if ui.Button("定位接口").Small().Ghost().Icon(locateIcon).IconOnly().
				Disabled(m.ws.ActiveRequest() == nil).
				Tooltip("定位当前接口：跳转到当前接口所在模块并选中接口").Clicked() {
				m.locateActiveRequest()
			}
		})
		// Workspace card: the project switcher at the top of the column.
		ui.Row().FillWidth().PadSides(0, 10, 8, 10).Children(func() {
			ui.Column().FillWidth().Pad(3).Gap(2).Radius(skin.Radius(10)).Border(1, theme.Border).
				Background(theme.Muted.WithAlpha(0.28)).Children(func() {
				projectName := "未选择项目"
				if p := m.ws.ActiveProject(); p != nil {
					projectName = p.Name
				}
				btn := ui.Row().FillWidth().Height(32).PadSides(4, 6, 4, 6).Radius(skin.Radius(7)).Gap(6).Items(ui.Center).
					Transition().Hover(ui.Look{}.Background(theme.Hover)).
					Hit(ui.ID(), "当前项目").Tooltip("管理项目：切换、新建、重命名、排序、删除").Children(func() {
					ui.Text("项目").FontSize(10).Color(theme.MutedForeground).Shrink(0)
					ui.Text(projectName).FontSize(12).Bold().Grow(1).Ellipsis()
					ui.Text("▾").FontSize(10).Color(theme.MutedForeground).Shrink(0)
				})
				if btn.Clicked() {
					m.projectMenuOpen = !m.projectMenuOpen
				}
				m.projectMenu(theme, btn)
			})
		})
		// 快捷调用：项目级的临时接口工作台，入口在模块区最上面。
		ui.Row().FillWidth().PadSides(0, 10, 6, 10).Children(func() {
			m.quickBenchEntry(theme)
		})
		// Search across every interface of all modules in the project.
		ui.Row().FillWidth().PadSides(0, 10, 8, 10).Children(func() {
			search := ui.TextField(&m.moduleSearch, "搜索全部接口", "搜索全部接口").Small().Grow(1).Icon(searchIcon)
			if search.Action(clearIcon, "清除搜索").ActionClicked() {
				m.moduleSearch = ""
			}
		})
		if query := strings.TrimSpace(m.moduleSearch); query != "" {
			m.moduleSearchResults(theme, query)
		}
		// Section heading with the module management menu.
		ui.Row().FillWidth().PadSides(8, 14, 4, 10).Gap(6).Items(ui.Center).Children(func() {
			ui.Text("模块").FontSize(10).Bold().Color(theme.MutedForeground)
			if proj := m.ws.ActiveProject(); proj != nil && len(proj.Modules) > 0 {
				ui.Row().PadSides(1, 6, 1, 6).Radius(skin.Radius(8)).Background(m.accentSoft(0.14)).Children(func() {
					ui.Text(fmt.Sprintf("%d", len(proj.Modules))).FontSize(9).Bold().Color(m.accentText())
				})
			}
			ui.Spacer()
			menuBtn := ui.Button("当前模块").Children(func() {
				ui.Text("⋯").FontSize(14).Color(theme.MutedForeground)
			}).XSmall().Ghost().Tooltip("管理模块：切换、新建、重命名、排序、导出、删除")
			if menuBtn.Clicked() {
				m.moduleMenuOpen = !m.moduleMenuOpen
			}
			m.moduleMenu(theme, menuBtn)
		})
		proj := m.ws.ActiveProject()
		if proj == nil || len(proj.Modules) == 0 {
			ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Pad(12).Gap(6).Children(func() {
				ui.Text("还没有模块").FontSize(12).Muted()
				ui.Text("点击下方按钮新建").FontSize(11).Color(theme.MutedForeground)
			})
		} else {
			m.moduleTargets = map[gfx.ID]string{}
			ui.Scroll().Grow(1).Gap(2).PadSides(0, 10, 4, 10).Children(func() {
				for i := range proj.Modules {
					mod := &proj.Modules[i]
					ui.Key(mod.ID)
					selected := mod.ID == m.ws.ActiveModuleID
					bg := gfx.Color{}
					fg := theme.Foreground
					hoverBg := theme.Hover
					if selected {
						bg = m.accentSoft(0.14)
						fg = m.accentText()
						hoverBg = m.accentSoft(0.2)
					}
					modID, modName := mod.ID, mod.Name
					rowHit := ui.ID()
					m.moduleTargets[rowHit] = modID
					dragging := m.moduleDrag.Dragging()
					targeted := dragging && m.moduleDrag.Target() == rowHit
					if targeted {
						hoverBg = bg
					}
					row := ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(skin.Radius(8)).Gap(7).Items(ui.Center).
						Background(bg).Hover(ui.Look{}.Background(hoverBg))
					if selected {
						row = row.Border(1, m.accentSoft(0.3))
					}
					row = row.Hit(rowHit, "模块 "+modName).
						DragSource(&m.moduleDrag).
						DropTarget(&m.moduleDrag, m.canDropModule, m.dropModule).Children(func() {
						text := ui.Text(modName).FontSize(12).Color(fg).Grow(1).Ellipsis()
						if selected {
							text = text.Weight(600)
						}
						_ = text
					}).Tooltip(modName)
					if dragging && m.moduleDrag.Source() == rowHit {
						row = row.Opacity(uistyle.DragSourceOpacity)
					}
					if targeted {
						srcID := m.moduleTargets[m.moduleDrag.Source()]
						srcIdx := -1
						for mi := range proj.Modules {
							if proj.Modules[mi].ID == srcID {
								srcIdx = mi
								break
							}
						}
						lineBottom := srcIdx >= 0 && srcIdx < i
						row = row.DrawOver(func(d *ui.DrawContext) {
							uistyle.DrawInsertionLine(d, lineBottom)
						})
					}
					if row.Clicked() {
						m.switchModule(modID)
					}
					ui.ContextMenu(row, func(menu *ui.MenuItems) {
						if menu.Item("重命名").Clicked() {
							m.renameDialog(modID, modName)
						}
						if menu.Item("认证设置…").Clicked() {
							m.openModuleAuthDialog(modID)
						}
						if menu.Item("前置URL设置…").Clicked() {
							m.openModuleURLPrefixDialog(modID)
						}
						if menu.Item("导出为 Postman JSON").Clicked() {
							m.exportModuleByID(modID)
						}
						if menu.Item("导出脱敏分享副本…").Clicked() {
							m.exportRedactedModule(modID)
						}
						menu.Separator()
						if menu.Item("删除模块").Destructive().Clicked() {
							m.deleteModule(modID, modName)
						}
					})
				}
			})
		}
		ui.Divider().MarginX(10).MarginBottom(2)
		ui.Row().FillWidth().PadSides(8, 10, 4, 10).Children(func() {
			if ui.Button("新建模块").Children(func() {
				ui.Text("＋ 新建模块").FontSize(12).Color(m.accentText())
			}).Small().Outline().FillWidth().Tooltip("新建模块").Clicked() {
				m.newModuleDialog()
			}
		})
	})
}

// quickBenchEntry is the 快捷调用 row at the top of the module bar: the
// project's scratch bench, where requests are saved until they are moved into
// a module.
func (m *model) quickBenchEntry(theme gfx.Theme) {
	proj := m.ws.ActiveProject()
	if proj == nil {
		return
	}
	quickID := ""
	requestCount := 0
	if q := proj.Quick; q != nil {
		quickID = q.ID
		for i := range q.Items {
			if q.Items[i].Kind == store.KindRequest && !m.isQuickDraft(q.Items[i].ID) {
				requestCount++
			}
		}
	}
	selected := quickID != "" && m.ws.ActiveModuleID == quickID
	bg := theme.Muted.WithAlpha(0.35)
	hoverBg := theme.Hover
	fg := theme.Foreground
	if selected {
		bg = m.accentSoft(0.14)
		hoverBg = m.accentSoft(0.2)
		fg = m.accentText()
	}
	row := ui.Row().FillWidth().Height(32).PadSides(2, 8, 2, 8).Radius(skin.Radius(8)).Gap(7).Items(ui.Center).
		Background(bg).Hover(ui.Look{}.Background(hoverBg))
	if selected {
		row = row.Border(1, m.accentSoft(0.3))
	}
	row = row.Hit(ui.ID(), "快捷调用").
		Tooltip("快捷调用：临时保存接口，右键可移到模块成为正式接口").Children(func() {
		ui.Text("⚡").FontSize(12).Color(fg).Shrink(0)
		text := ui.Text(store.QuickModuleName).FontSize(12).Color(fg).Grow(1).Ellipsis()
		if selected {
			text = text.Weight(600)
		}
		_ = text
		if requestCount > 0 {
			ui.Row().PadSides(1, 6, 1, 6).Radius(skin.Radius(8)).Background(m.accentSoft(0.14)).Children(func() {
				ui.Text(fmt.Sprintf("%d", requestCount)).FontSize(9).Bold().Color(m.accentText())
			})
		}
	})
	if row.Clicked() {
		m.openQuickBench()
	}
}

// openQuickBench switches the interface panel to the project's quick bench,
// creating it on first use, then opens a fresh blank request page. The blank
// request is a draft: it joins the bench (and the workspace file) only once the
// user edits it; leaving it untouched drops it.
func (m *model) openQuickBench() {
	proj := m.ws.ActiveProject()
	if proj == nil {
		return
	}
	// An untouched earlier draft never becomes a bench request.
	m.dropQuickDraft()
	q := proj.EnsureQuickModule()
	m.ws.ActiveModuleID = q.ID
	m.selectedFolder = ""
	m.editingFolderID = ""
	m.ifaceSearch = ""
	if it := m.ws.AddRequest(q.ID, "", quickDraftName(q)); it != nil {
		reqID := it.ID
		m.quickDraftID = reqID
		m.quickDraftBase = itemSnapshot(m.ws.FindRequest(reqID))
		m.openRequest(reqID)
		return
	}
	m.persist()
}

// quickDraftName picks a readable name for a blank bench request that does
// not collide with the requests already on the bench.
func quickDraftName(mod *store.Module) string {
	used := make(map[string]bool, len(mod.Items))
	for i := range mod.Items {
		used[mod.Items[i].Name] = true
	}
	const base = "未命名接口"
	if !used[base] {
		return base
	}
	for n := 2; ; n++ {
		name := fmt.Sprintf("%s %d", base, n)
		if !used[name] {
			return name
		}
	}
}

// moduleSearchResult is one interface matched by the module bar search.
type moduleSearchResult struct {
	module *store.Module
	item   *store.Item
	path   string
}

// searchModuleRequests finds interfaces in every module of the active project
// whose name, method, URL or folder path matches query.
func (m *model) searchModuleRequests(query string) []moduleSearchResult {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	proj := m.ws.ActiveProject()
	if proj == nil {
		return nil
	}
	var out []moduleSearchResult
	for _, mod := range proj.ModulesWithQuick() {
		for i := range mod.Items {
			it := &mod.Items[i]
			if it.Kind != store.KindRequest || it.Request == nil || m.isQuickDraft(it.ID) {
				continue
			}
			path := moduleFolderPath(mod, it)
			hay := strings.ToLower(it.Name + " " + it.Request.Method + " " + it.Request.URL + " " + path)
			if strings.Contains(hay, q) {
				out = append(out, moduleSearchResult{module: mod, item: it, path: path})
			}
		}
	}
	return out
}

func moduleFolderPath(mod *store.Module, it *store.Item) string {
	var names []string
	for parentID := it.ParentID; parentID != ""; {
		parent := mod.FindItem(parentID)
		if parent == nil || parent.ParentID == parentID {
			break
		}
		names = append([]string{parent.Name}, names...)
		parentID = parent.ParentID
	}
	return strings.Join(names, " / ")
}

func (m *model) moduleSearchResults(theme gfx.Theme, query string) {
	results := m.searchModuleRequests(query)
	ui.Row().FillWidth().PadSides(10, 14, 4, 14).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(fmt.Sprintf("搜索到 %d 个接口", len(results))).FontSize(10).Color(theme.MutedForeground).Grow(1).Ellipsis()
		if len(results) > 0 {
			if ui.Button("清除").XSmall().Ghost().Clicked() {
				m.moduleSearch = ""
			}
		}
	})
	if len(results) == 0 {
		ui.Column().PadSides(4, 14, 8, 14).Children(func() {
			ui.Text("没有匹配的接口").FontSize(11).Color(theme.MutedForeground)
		})
		return
	}
	const maxShown = 30
	shown := results
	if len(shown) > maxShown {
		shown = shown[:maxShown]
	}
	h := float32(len(shown))*40 + 12
	if h > 240 {
		h = 240
	}
	ui.Scroll().Height(h).Gap(2).PadSides(4, 10, 6, 10).Children(func() {
		for _, r := range shown {
			mod, it := r.module, r.item
			ui.Key("gsearch-" + it.ID)
			method := "GET"
			if it.Request != nil {
				method = it.Request.Method
			}
			sub := mod.Name
			if r.path != "" {
				sub += " / " + r.path
			}
			row := ui.Row().FillWidth().PadSides(4, 6, 4, 6).Radius(skin.Radius(7)).Gap(6).Items(ui.Center).
				Hover(ui.Look{}.Background(theme.Hover)).
				Hit(ui.ID(), "搜索结果 "+it.Name).Tooltip(mod.Name + " · " + it.Name + "\n" + it.Request.URL).Children(func() {
				methodBadgeSized(method, theme, 30, 14, 8)
				ui.Column().Grow(1).Gap(0).Children(func() {
					ui.Text(it.Name).FontSize(11).Grow(1).Ellipsis()
					ui.Text(sub).FontSize(9).Color(theme.MutedForeground).Grow(1).Ellipsis()
				})
			})
			if row.Clicked() {
				m.jumpToModuleRequest(it.ID)
			}
		}
	})
}

// jumpToModuleRequest switches to the module and folder holding itemID, opens
// the interface and scrolls it into view in the sidebar.
func (m *model) jumpToModuleRequest(itemID string) {
	mod, target := m.ws.FindItem(itemID)
	if mod == nil || target == nil || target.Kind != store.KindRequest {
		return
	}
	if proj := m.ws.ProjectOfModule(mod.ID); proj != nil {
		m.ws.ActiveProjectID = proj.ID
	}
	m.ws.ActiveModuleID = mod.ID
	m.selectedFolder = ""
	m.moduleSearch = ""
	m.projectMenuOpen = false
	m.moduleMenuOpen = false
	if m.sideTab != "接口" {
		m.sideTab = "接口"
	}
	m.ifaceSearch = ""
	for parentID := target.ParentID; parentID != ""; {
		delete(m.collapsed, parentID)
		_, parent := m.ws.FindItem(parentID)
		if parent == nil || parent.ParentID == parentID {
			break
		}
		parentID = parent.ParentID
	}
	m.openRequest(target.ID)
	m.locateActiveRequest()
}
func (m *model) sidebar(theme gfx.Theme) {
	m.autoFitSidebar()
	ui.Column().Width(m.sideSplit.Pos).Shrink(0).FillHeight().Radius(skin.IslandRadius()).Border(1, theme.Border).Background(theme.Card).Shadow(skin.Shadow()).Clip().Children(func() {
		ui.Row().FillWidth().PadSides(8, 8, 0, 8).Gap(8).Items(ui.Center).Children(func() {
			sideTabBefore := m.sideTab
			ui.Tabs(&m.sideTab, []string{"接口", "历史"}, nil).Line().FontSize(12).PadY(0).Gap(2)
			if m.sideTab != sideTabBefore {
				m.persist()
			}
			ui.Spacer()
			m.envSelector(theme)
		})
		if m.sideTab == "历史" {
			m.historyPanel(theme)
		} else {
			m.interfacePanel(theme)
		}
	})
}

// envSelector declares the environment switcher at the right of the interface
// panel's tab strip: a pill that stands out from the tabs, tinted with the
// accent color while an environment is active.
func (m *model) envSelector(theme gfx.Theme) ui.Box {
	label := "（无环境）"
	active := false
	if env := m.ws.ActiveEnvironment(); env != nil {
		label = env.Name
		active = true
	}
	bg := theme.Muted.WithAlpha(0.5)
	border := theme.Border
	fg := theme.MutedForeground
	hoverBg := theme.Hover
	if active {
		bg = m.accentSoft(0.16)
		border = m.accentSoft(0.4)
		fg = m.accentText()
		hoverBg = m.accentSoft(0.26)
	}
	btn := ui.ButtonBase("当前环境").Height(32).MaxWidth(200).Radius(skin.Radius(9)).PadSides(4, 10, 4, 10).Gap(6).
		Background(bg).Border(1, border).
		Transition().Hover(ui.Look{}.Background(hoverBg)).Focus(ui.Look{}.Ring(2, theme.Ring)).
		Tooltip("切换当前环境或打开环境管理器").Children(func() {
		ui.Text("环境").FontSize(11).Color(fg).Opacity(0.75).Shrink(0)
		ui.Row().Size(6, 6).Radius(3).Background(fg).Shrink(0)
		ui.Text(label).FontSize(12).Bold().Color(fg).Grow(1).Ellipsis()
		ui.Text("▾").FontSize(10).Color(fg).Shrink(0)
	})
	if btn.Clicked() {
		m.envMenuOpen = !m.envMenuOpen
	}
	ui.Menu(btn, &m.envMenuOpen, func(menu *ui.MenuItems) {
		active := m.ws.ActiveEnvID
		if menu.Item("（无环境）").Checked(active == "").Clicked() {
			m.envMenuOpen = false
			m.ws.ActiveEnvID = ""
			m.persist()
		}
		for i := range m.ws.Environments {
			env := &m.ws.Environments[i]
			if menu.Item(env.Name).Checked(active == env.ID).Clicked() {
				m.envMenuOpen = false
				m.ws.ActiveEnvID = env.ID
				m.persist()
			}
		}
		menu.Separator()
		if menu.Item("管理环境…").Clicked() {
			m.envMenuOpen = false
			m.openEnvDialog()
		}
	})
	return btn
}

// onQuickBench reports whether the interface panel is showing the project's
// quick bench.
func (m *model) onQuickBench() bool {
	return m.ws.IsQuickModule(m.ws.ActiveModuleID)
}

// quickBenchBanner tells the user that the list below is the scratch bench:
// requests live here until they are moved into a module.
func (m *model) quickBenchBanner(theme gfx.Theme) {
	ui.Column().FillWidth().PadSides(0, 10, 0, 10).Children(func() {
		ui.Column().FillWidth().PadY(4).Gap(3).Children(func() {
			ui.Row().Gap(6).Items(ui.Center).Children(func() {
				ui.Text("⚡").FontSize(11).Color(m.accentText()).Shrink(0)
				ui.Text(store.QuickModuleName).FontSize(11).Bold().Color(m.accentText()).Grow(1).Ellipsis()
			})
			ui.Wrap("临时保存接口，右键接口可以「移到模块」，挪过去就是正式接口。").FontSize(10).Color(theme.MutedForeground)
		})
	})
}

func (m *model) interfacePanel(theme gfx.Theme) {
	ui.Column().Grow(1).Children(func() {
		if m.onQuickBench() {
			m.quickBenchBanner(theme)
		}
		ui.Row().PadSides(8, 8, 8, 8).Gap(6).Children(func() {
			search, _ := uistyle.ClearAction(ui.TextField(&m.ifaceSearch, "搜索接口", "搜索接口").Small().Grow(1), &m.ifaceSearch)
			ui.FocusBind(search, &m.ifaceFocus, m.ifaceFocusReq)
		})
		ui.Flow().PadSides(0, 6, 8, 6).Gap(4).Children(func() {
			if ui.Button("＋接口").Small().Primary().Tooltip("新建接口 (" + shortcutLabel("N") + ")").Clicked() {
				m.newRequestDialog("")
			}
			if !m.onQuickBench() {
				if ui.Button("＋文件夹").Small().Outline().Tooltip("新建文件夹").Clicked() {
					m.newFolderDialog("")
				}
			}
			importBtn := ui.Button("导入").Small().Outline().Tooltip("导入 cURL / 文件")
			if importBtn.Clicked() {
				m.importMenuOpen = !m.importMenuOpen
			}
			ui.Menu(importBtn, &m.importMenuOpen, func(menu *ui.MenuItems) {
				if menu.Item("粘贴 cURL…").Clicked() {
					m.importMenuOpen = false
					m.curlText = ""
					m.curlOpen = true
				}
				if menu.Item("粘贴或 URL 导入…").Clicked() {
					m.importMenuOpen = false
					m.openImportDialog()
				}
				if menu.Item("导入 Postman / VivaAPI 文件…").Clicked() {
					m.importMenuOpen = false
					m.openImportFiles()
				}
				if menu.Item("导入 VivaAPI 项目 JSON…").Clicked() {
					m.openProjectImportFiles()
				}
			})
		})
		mod := m.ws.ActiveModule()
		if mod == nil {
			m.emptySidebar(theme, "还没有模块", "新建模块", func() { m.newModuleDialog() })
			return
		}
		query := strings.TrimSpace(m.ifaceSearch)
		if query == "" && len(m.caseCollapsed) > 0 {
			m.caseCollapsed = map[string]string{}
		}
		vis := m.computeVisible(mod, query)
		if !m.hasVisibleRootItems(mod) {
			if query != "" {
				m.emptySidebar(theme, "没有匹配的接口", "", nil)
			} else if m.onQuickBench() {
				m.emptySidebar(theme, "快捷调用里还没有接口", "新建接口", func() { m.newRequestDialog("") })
			} else {
				m.emptySidebar(theme, "这个模块还没有接口", "新建接口", func() { m.newRequestDialog("") })
			}
			return
		}
		if vis != nil {
			anyVisible := false
			for i := range mod.Items {
				if vis[mod.Items[i].ID] {
					anyVisible = true
					break
				}
			}
			if !anyVisible {
				m.emptySidebar(theme, "没有匹配的接口", "", nil)
				return
			}
		}
		treeScroll := ui.Scroll().Grow(1).PadSides(0, 6, 8, 6).Gap(1)
		if m.locateItemID != "" {
			treeScroll = treeScroll.Draw(func(d *ui.DrawContext) {
				m.treeViewport = d.Rect
			})
		}
		switch m.locatePhase {
		case 1:
			// Start at the top so the target row is laid out and measured, then
			// scroll it into view on the next paint.
			treeScroll.ScrollState().ScrollTo(0)
			m.locateSearchAt = 0
			m.scheduleLocateNext()
		case 2:
			state := treeScroll.ScrollState()
			row, vp := m.locateRow, m.treeViewport
			if row.Height > 0 && vp.Height > 0 {
				const margin float32 = 24
				target := state.Offset
				if row.Y < vp.Y+margin {
					target += row.Y - (vp.Y + margin)
				} else if row.Y+row.Height > vp.Y+vp.Height-margin {
					target += row.Y + row.Height - (vp.Y + vp.Height - margin)
				}
				if target != state.Offset {
					state.ScrollTo(target)
					m.notify()
				}
				m.finishLocate()
				break
			}
			// The target row was outside the painted window: advance down one
			// viewport step and measure again on the next paint.
			step := vp.Height * 0.7
			if step < 120 {
				step = 120
			}
			next := m.locateSearchAt + step
			if max := state.Max(); next > max {
				next = max
			}
			if next <= m.locateSearchAt+0.5 {
				m.finishLocate()
				break
			}
			m.locateSearchAt = next
			m.locateRow = gfx.Rect{}
			state.ScrollTo(next)
			m.scheduleLocateNext()
		}
		treeScroll.Children(func() {
			m.treeNodes(theme, mod, "", 0, vis, query, nil)
			if query == "" {
				m.rootDropZone(theme, mod)
			}
		})
	})
}

// emptySidebar shows a hint (and an optional button) when the list is empty.
func (m *model) emptySidebar(theme gfx.Theme, text, button string, action func()) {
	glyph := "⌕"
	switch text {
	case "还没有模块":
		glyph = "▦"
	case "这个模块还没有接口", "快捷调用里还没有接口":
		glyph = "＋"
	}
	ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Pad(16).Gap(8).Children(func() {
		ui.Column().Size(40, 40).Radius(skin.Radius(12)).Items(ui.Center).Justify(ui.Center).
			Background(m.accentSoft(0.1)).Children(func() {
			ui.Text(glyph).FontSize(18).Bold().Color(m.accentText())
		})
		ui.Text(text).Muted().FontSize(13)
		if button != "" {
			if ui.Button(button).Small().Outline().Clicked() && action != nil {
				action()
			}
		}
		if text == "这个模块还没有接口" || text == "快捷调用里还没有接口" {
			ui.Row().Gap(6).Children(func() {
				if ui.Button("粘贴 cURL").Small().Ghost().Clicked() {
					m.curlText = ""
					m.curlOpen = true
				}
				if ui.Button("导入").Small().Ghost().Clicked() {
					m.openImportFiles()
				}
			})
		}
	})
}

// Tree row geometry shared by the row layouts, the width estimate and the
// guide lines so all three stay aligned. One nesting level steps in by
// treeIndent, exactly the room a name text occupies before its children, so a
// guide rail always hangs under the name text of the row that owns it.
const (
	treeIndent  float32 = 22
	treePadLeft float32 = 8
	treeArrowW  float32 = 10
	treeGap     float32 = 4
	treeMethodW float32 = 22
)

// Label insets: where a row's name text starts after its left padding.
const (
	folderLabelInset  = treeArrowW + treeGap
	requestLabelInset = treeArrowW + treeGap + treeMethodW + treeGap
)

// chevronRightIcon is the collapsed disclosure arrow; chevronDownIcon is
// declared beside the request pane's option fields.
var chevronRightIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(9, 6), gfx.LineTo(15, 12), gfx.LineTo(9, 18),
}}

// treeNodes declares the visible children of parentID. parentTail carries the
// ancestor branches of the parent row (see drawRowGuides); depth 0 rows are
// roots and have none.
func (m *model) treeNodes(theme gfx.Theme, mod *store.Module, parentID string, depth int, vis map[string]bool, query string, parentTail []bool) {
	var kids []*store.Item
	for i := range mod.Items {
		it := &mod.Items[i]
		if it.ParentID != parentID || m.isQuickDraft(it.ID) {
			continue
		}
		if vis != nil && !vis[it.ID] {
			continue
		}
		kids = append(kids, it)
	}
	if len(kids) == 0 {
		return
	}
	ui.Column().Gap(1).FillWidth().Children(func() {
		for i, it := range kids {
			var tail []bool
			if depth > 0 {
				tail = make([]bool, depth)
				copy(tail, parentTail)
				tail[depth-1] = i < len(kids)-1
			}
			if it.Kind == store.KindFolder {
				m.folderRow(theme, mod, it, depth, vis, query, tail)
			} else {
				ui.Column().Gap(1).FillWidth().Children(func() {
					m.requestRow(theme, mod, it, depth, query, tail)
					autoCases := query != "" && m.caseCollapsed[it.ID] != query && caseMatchesQuery(it, query)
					if len(it.Cases) > 0 && (m.caseExpanded[it.ID] || autoCases) {
						m.caseRows(theme, it, depth+1, query, tail)
					}
				})
			}
		}
	})
}

// guideRailX returns the x the guide rail of one tree level sits on: the left
// edge of the name text of the parent row at level-1, so the vertical line
// visibly descends from the name it belongs to.
func guideRailX(rowX float32, level int) float32 {
	return rowX + float32(level-1)*treeIndent + treePadLeft + folderLabelInset
}

// caseRailX is the rail of a branch of cases: it hangs under the interface
// name text, which starts past the disclosure arrow and the method badge.
func caseRailX(rowX float32, depth int) float32 {
	return rowX + float32(depth-1)*treeIndent + treePadLeft + requestLabelInset
}

// caseRowPad is the left padding of a case row: the case content starts a
// level past the interface name text, clear of its own rail.
func caseRowPad(depth int) float32 {
	return caseRailX(0, depth) + float32(treePadLeft)
}

// drawRowGuides paints the hierarchy guides of one tree row. railX is the
// rail the row's own branch hangs from and contentX is where the row's content
// starts, so the elbow joins the two. tail[k-1] says whether the branch at
// level k still has a sibling after this row, so ancestor rails only continue
// through branches that go on. Rails reach a pixel past the row so the gaps
// between rows never break the line.
func drawRowGuides(d *ui.DrawContext, theme gfx.Theme, depth int, tail []bool, contentX, railX float32) {
	if depth <= 0 || len(tail) < depth {
		return
	}
	for k := 1; k < depth; k++ {
		if !tail[k-1] {
			continue
		}
		uistyle.TreeRail(d, guideRailX(d.Rect.X, k), theme.Border)
	}
	uistyle.TreeGuide(d, railX, contentX-2, tail[depth-1], theme.Border)
}

func (m *model) folderRow(theme gfx.Theme, mod *store.Module, folder *store.Item, depth int, vis map[string]bool, query string, tail []bool) {
	collapsed := m.collapsed[folder.ID] && query == ""
	chevron := chevronDownIcon
	if collapsed {
		chevron = chevronRightIcon
	}
	ui.Key(folder.ID)
	folderHit := ui.ID()
	m.dragTargets[folderHit] = dragTargetInfo{kind: dragTargetFolder, itemID: folder.ID, moduleID: mod.ID}
	targeted := m.drag.Dragging() && m.drag.Target() == folderHit
	bg := gfx.Color{}
	hoverBg := theme.Hover
	if m.selectedFolder == folder.ID {
		bg = m.accentSoft(0.07)
		hoverBg = m.accentSoft(0.12)
	}
	if targeted {
		hoverBg = bg
	}
	var folderRowRect gfx.Rect
	nameColor, nameWeight := theme.Foreground, float32(gfx.WeightRegular)
	if m.selectedFolder == folder.ID {
		nameColor, nameWeight = m.accentText(), 600
	}
	row := ui.Row().FillWidth().PadSides(2, 8, 2, 8).PadLeft(float32(depth)*treeIndent+treePadLeft).Radius(skin.Radius(8)).Gap(treeGap).
		Items(ui.Center).Background(bg).Hover(ui.Look{}.Background(hoverBg)).
		Hit(folderHit, "文件夹 "+folder.Name).
		DropTarget(&m.drag, m.dragAccept, m.dragDrop).Children(func() {
		ui.Row().Width(treeArrowW).Height(16).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(chevron).Size(10, 10).Color(theme.MutedForeground)
		})
		folderName := ui.Text(folder.Name).FontSize(13).Grow(1).Ellipsis().Color(nameColor).Weight(nameWeight)
		folderName.DrawOver(uistyle.RevealLabel(theme, folderHit, &folderRowRect, bg, hoverBg, folder.Name, 13, nameWeight, nameColor))
		if folder.Auth != nil && authIsConfigured(*folder.Auth) {
			m.authTag()
		}
	})
	row.Draw(func(d *ui.DrawContext) {
		folderRowRect = d.Rect
		m.dragRects[folderHit] = d.Rect
		drawRowGuides(d, theme, depth, tail,
			d.Rect.X+float32(depth)*treeIndent+treePadLeft, guideRailX(d.Rect.X, depth))
	})
	if targeted {
		row = row.DrawOver(func(d *ui.DrawContext) {
			uistyle.DrawInsertionLine(d, true)
		})
	}
	if row.Clicked() {
		if m.collapsed[folder.ID] {
			delete(m.collapsed, folder.ID)
		} else {
			m.collapsed[folder.ID] = true
		}
		m.selectedFolder = folder.ID
		m.editingFolderID = folder.ID
	}
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		if menu.Item("新建接口").Clicked() {
			m.newRequestDialog(folder.ID)
		}
		if menu.Item("新建子文件夹").Clicked() {
			m.newFolderDialog(folder.ID)
		}
		if menu.Item("重命名").Clicked() {
			m.renameDialog(folder.ID, folder.Name)
		}
		if menu.Item("认证设置…").Clicked() {
			m.openFolderAuthDialog(mod.ID, folder.ID)
		}
		if menu.Item("上移").Clicked() {
			mod.MoveItem(folder.ID, -1)
			m.persist()
		}
		if menu.Item("下移").Clicked() {
			mod.MoveItem(folder.ID, 1)
			m.persist()
		}
		menu.Separator()
		if menu.Item("导出为 Postman JSON").Clicked() {
			m.exportFolderPostman(mod, folder)
		}
		menu.Separator()
		if menu.Item("删除").Destructive().Clicked() {
			m.deleteItem(mod.ID, folder.ID, folder.Name)
		}
	})
	if !collapsed {
		m.treeNodes(theme, mod, folder.ID, depth+1, vis, query, tail)
	}
}

func (m *model) requestRow(theme gfx.Theme, mod *store.Module, item *store.Item, depth int, query string, tail []bool) {
	selected := m.ws.ActiveTabID() == item.ID
	bg := gfx.Color{}
	hoverBg := theme.Hover
	if selected {
		bg = m.accentSoft(0.12)
		hoverBg = m.accentSoft(0.19)
	}
	method := "GET"
	if item.Request != nil {
		method = item.Request.Method
	}
	ui.Key(item.ID)
	rowHit := ui.ID()
	m.dragSources[rowHit] = item.ID
	m.dragTargets[rowHit] = dragTargetInfo{kind: dragTargetRequest, itemID: item.ID, moduleID: mod.ID}
	draggingSource := m.draggingRequestID() == item.ID
	rowOpacity := float32(1)
	if draggingSource {
		rowOpacity = uistyle.DragSourceOpacity
	}
	hasCases := len(item.Cases) > 0
	autoCases := query != "" && m.caseCollapsed[item.ID] != query && caseMatchesQuery(item, query)
	casesExpanded := m.caseExpanded[item.ID] || autoCases
	arrowToggled := false
	var rowRect gfx.Rect
	nameColor, nameWeight := theme.Foreground, float32(gfx.WeightRegular)
	if selected {
		nameColor, nameWeight = m.accentText(), 600
	}
	row := ui.Row().FillWidth().PadSides(2, 8, 2, 8).PadLeft(float32(depth)*treeIndent+treePadLeft).Radius(skin.Radius(8)).Gap(treeGap).
		Items(ui.Center).Background(bg).Hover(ui.Look{}.Background(hoverBg)).
		Opacity(rowOpacity).Hit(rowHit, "接口 "+item.Name).
		DragSource(&m.drag).DropTarget(&m.drag, m.dragAccept, m.dragDrop).Children(func() {
		if hasCases {
			chevron := chevronRightIcon
			label := "展开用例 " + item.Name
			if casesExpanded {
				chevron = chevronDownIcon
				label = "收起用例 " + item.Name
			}
			arrowHit := ui.ID()
			arrowBox := ui.Row().Width(treeArrowW).Height(16).Shrink(0).Items(ui.Center).Justify(ui.Center).
				Hit(arrowHit, label).Hover(ui.Look{}.Background(theme.Hover)).Radius(skin.Radius(4)).Children(func() {
				ui.Icon(chevron).Size(10, 10).Color(theme.MutedForeground)
			})
			if arrowBox.Clicked() {
				if casesExpanded {
					delete(m.caseExpanded, item.ID)
					if autoCases {
						m.caseCollapsed[item.ID] = query
					}
				} else {
					delete(m.caseCollapsed, item.ID)
					m.caseExpanded[item.ID] = true
				}
				arrowToggled = true
			}
		} else {
			ui.Text("").Width(treeArrowW).Shrink(0)
		}
		methodBadgeLetter(method, theme, treeMethodW, 18, 9)
		name := ui.Text(item.Name).FontSize(13).Grow(1).Ellipsis().Color(nameColor).Weight(nameWeight)
		name.DrawOver(uistyle.RevealLabel(theme, rowHit, &rowRect, bg, hoverBg, item.Name, 13, nameWeight, nameColor))
	})
	row.Draw(func(d *ui.DrawContext) {
		rowRect = d.Rect
		m.dragRects[rowHit] = d.Rect
		if m.locateItemID == item.ID {
			m.locateRow = d.Rect
		}
		drawRowGuides(d, theme, depth, tail,
			d.Rect.X+float32(depth)*treeIndent+treePadLeft, guideRailX(d.Rect.X, depth))
	})
	row.DrawOver(func(d *ui.DrawContext) {
		m.paintDropLine(d, rowHit, m.drag.Dragging())
	})
	if row.Clicked() && !arrowToggled {
		if m.ws.ActiveTabID() != item.ID || m.ws.ActiveCaseID() != "" || m.editingFolderID != "" {
			m.openRequest(item.ID)
		}
	}
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		if menu.Item("打开").Clicked() {
			m.openRequest(item.ID)
		}
		if menu.Item("在新标签页中打开").Clicked() {
			m.openNewTab(item.ID, "")
		}
		if m.ws.IsQuickModule(mod.ID) {
			m.quickPromoteMenu(menu, mod.ID, item)
		}
		if item.Request != nil && menu.Item("保存当前请求为用例…").Clicked() {
			m.saveCaseDialog(item)
		}
		if menu.Item("重命名").Clicked() {
			m.renameDialog(item.ID, item.Name)
		}
		if menu.Item("上移").Clicked() {
			mod.MoveItem(item.ID, -1)
			m.persist()
		}
		if menu.Item("下移").Clicked() {
			mod.MoveItem(item.ID, 1)
			m.persist()
		}
		menu.Separator()
		if menu.Item("复制为 cURL").Clicked() {
			m.copyAsCurl(item)
		}
		if menu.Item("导出为 Postman JSON").Clicked() {
			m.exportRequestPostman(item)
		}
		menu.Separator()
		if menu.Item("删除").Destructive().Clicked() {
			m.deleteItem(mod.ID, item.ID, item.Name)
		}
	})
}

// quickPromoteMenu adds the 移到模块 submenu to a quick-bench request's context
// menu: choosing a destination moves the request there as a formal interface.
// A module's folders are listed as destinations of their own, after the module.
func (m *model) quickPromoteMenu(menu *ui.MenuItems, quickModID string, item *store.Item) {
	proj := m.ws.ActiveProject()
	if proj == nil {
		return
	}
	itemID, itemName := item.ID, item.Name
	menu.Sub("移到模块", func(to *ui.MenuItems) {
		if len(proj.Modules) == 0 {
			to.Item("还没有模块").Disabled(true)
			return
		}
		for mi := range proj.Modules {
			mod := &proj.Modules[mi]
			modID, modName := mod.ID, mod.Name
			if to.Item(modName).Clicked() {
				m.promoteQuickRequest(quickModID, itemID, itemName, modID, "")
			}
			for ii := range mod.Items {
				folder := &mod.Items[ii]
				if folder.Kind != store.KindFolder {
					continue
				}
				folderID, folderName := folder.ID, folder.Name
				if to.Item("　" + folderName).Clicked() {
					m.promoteQuickRequest(quickModID, itemID, itemName, modID, folderID)
				}
			}
		}
	})
}

// promoteQuickRequest moves a quick-bench request into a module (or a folder of
// it) and leaves the bench open, so the user keeps working there.
func (m *model) promoteQuickRequest(quickModID, itemID, itemName, moduleID, folderID string) {
	mod := m.ws.FindModule(moduleID)
	if mod == nil {
		return
	}
	if moved := m.ws.PromoteRequest(quickModID, itemID, moduleID, folderID); moved == nil {
		return
	}
	m.persist()
	target := mod.Name
	if folderID != "" {
		if folder := mod.FindItem(folderID); folder != nil {
			target += " / " + folder.Name
		}
	}
	m.toaster.Show("已移到模块", "「"+itemName+"」现在是 "+target+" 的正式接口", ui.ToastSuccess)
}

// hasVisibleRootItems reports whether the module has any root-level item that
// is not the untouched quick-bench draft.
func (m *model) hasVisibleRootItems(mod *store.Module) bool {
	for i := range mod.Items {
		if mod.Items[i].ParentID == "" && !m.isQuickDraft(mod.Items[i].ID) {
			return true
		}
	}
	return false
}

// computeVisible returns the item IDs that match query, or nil when query is
// empty (everything is visible).
func (m *model) computeVisible(mod *store.Module, query string) map[string]bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	vis := map[string]bool{}
	var walk func(parent string) bool
	walk = func(parent string) bool {
		matched := false
		for i := range mod.Items {
			it := &mod.Items[i]
			if it.ParentID != parent || m.isQuickDraft(it.ID) {
				continue
			}
			if it.Kind == store.KindFolder {
				nameMatch := strings.Contains(strings.ToLower(it.Name), q)
				childMatch := walk(it.ID)
				if nameMatch || childMatch {
					vis[it.ID] = true
					if nameMatch {
						markDescendants(mod, it.ID, vis)
					}
					matched = true
				}
				continue
			}
			r := it.Request
			if r == nil {
				continue
			}
			reqMatch := strings.Contains(strings.ToLower(it.Name), q) ||
				strings.Contains(strings.ToLower(r.Method), q) ||
				strings.Contains(strings.ToLower(r.URL), q)
			if !reqMatch {
				for ci := range it.Cases {
					cs := &it.Cases[ci]
					if strings.Contains(strings.ToLower(cs.Name), q) ||
						strings.Contains(strings.ToLower(cs.Request.Method), q) ||
						strings.Contains(strings.ToLower(cs.Request.URL), q) {
						reqMatch = true
						break
					}
				}
			}
			if reqMatch {
				vis[it.ID] = true
				matched = true
			}
		}
		return matched
	}
	walk("")
	return vis
}

func markDescendants(mod *store.Module, parent string, vis map[string]bool) {
	for i := range mod.Items {
		it := &mod.Items[i]
		if it.ParentID == parent {
			vis[it.ID] = true
			if it.Kind == store.KindFolder {
				markDescendants(mod, it.ID, vis)
			}
		}
	}
}

func caseMatches(cs *store.Case, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	r := cs.Request
	return strings.Contains(strings.ToLower(cs.Name), q) ||
		strings.Contains(strings.ToLower(r.Method), q) ||
		strings.Contains(strings.ToLower(r.URL), q)
}

func caseMatchesQuery(item *store.Item, query string) bool {
	if item == nil || strings.TrimSpace(query) == "" {
		return false
	}
	for i := range item.Cases {
		if caseMatches(&item.Cases[i], query) {
			return true
		}
	}
	return false
}

// sidebarTextWidth estimates the rendered width of a tree label; CJK
// characters are full width and ASCII glyphs roughly 0.55em.
func sidebarTextWidth(s string, size float32) float32 {
	var w float32
	for _, r := range s {
		if r >= 0x2E80 {
			w += size
		} else {
			w += size * 0.55
		}
	}
	return w
}

// autoFitSidebar widens or narrows the interface sidebar to fit the visible
// tree names (up to a cap) when the module, search or expansion changes. A
// manual splitter drag is kept until the visible content changes.
func (m *model) autoFitSidebar() {
	if m.sideManual || m.sideTab != "接口" {
		return
	}
	mod := m.ws.ActiveModule()
	if mod == nil {
		return
	}
	desired := m.sidebarDesiredWidth(mod, m.ifaceSearch)
	key := fmt.Sprintf("%s|%s|%.0f", mod.ID, m.ifaceSearch, desired)
	if key == m.sideAutoKey {
		return
	}
	m.sideAutoKey = key
	if maxAllowed := maxSidebarWidth(); desired > maxAllowed {
		desired = maxAllowed
	}
	m.sideSplit.Pos = desired
	m.sidePosSeen = desired
}

func maxSidebarWidth() float32 {
	maxAllowed := ui.PageBounds().Width - moduleColumnWidth - 460 - 2*skin.IslandPad() - 2*skin.IslandGap()
	if maxAllowed < 280 {
		maxAllowed = 280
	}
	if maxAllowed > 540 {
		maxAllowed = 540
	}
	return maxAllowed
}

func (m *model) sidebarDesiredWidth(mod *store.Module, query string) float32 {
	vis := m.computeVisible(mod, query)
	maxW := float32(266)
	var walk func(parentID string, depth int)
	walk = func(parentID string, depth int) {
		for i := range mod.Items {
			it := &mod.Items[i]
			if it.ParentID != parentID || m.isQuickDraft(it.ID) {
				continue
			}
			if vis != nil && !vis[it.ID] {
				continue
			}
			if it.Kind == store.KindFolder {
				w := float32(depth)*treeIndent + treePadLeft + folderLabelInset + sidebarTextWidth(it.Name, 13) + 8
				if w > maxW {
					maxW = w
				}
				if !(m.collapsed[it.ID] && query == "") {
					walk(it.ID, depth+1)
				}
				continue
			}
			w := float32(depth)*treeIndent + treePadLeft + requestLabelInset + sidebarTextWidth(it.Name, 13) + 8
			if w > maxW {
				maxW = w
			}
			if len(it.Cases) > 0 && m.caseExpanded[it.ID] {
				for ci := range it.Cases {
					cw := caseRowPad(depth+1) + 30 + treeGap + sidebarTextWidth(it.Cases[ci].Name, 12) + 8
					if cw > maxW {
						maxW = cw
					}
				}
			}
		}
	}
	walk("", 0)
	maxW += 14
	if maxW > 540 {
		maxW = 540
	}
	if maxW < 280 {
		maxW = 280
	}
	return maxW
}

func (m *model) historyPanel(theme gfx.Theme) {
	ui.Column().Grow(1).Children(func() {
		ui.Row().PadSides(8, 8, 8, 8).Gap(6).Children(func() {
			search, _ := uistyle.ClearAction(ui.TextField(&m.historySearch, "搜索历史", "搜索历史").Small().Grow(1), &m.historySearch)
			ui.FocusBind(search, &m.historyFocus, m.historyFocusReq)
		})
		ui.Row().PadSides(2, 10, 6, 10).Gap(6).Items(ui.Center).Children(func() {
			ui.Text(fmt.Sprintf("共 %d 条（最多保留 %d 条）", len(m.ws.History), m.ws.Settings.HistoryLimit)).Muted().FontSize(11).Grow(1)
			if ui.Button("清空").XSmall().Ghost().Tooltip("清空历史").Clicked() {
				if len(m.ws.History) > 0 {
					m.askConfirm("清空全部历史记录？", "清空后无法恢复。", "清空", func() { m.clearHistory() })
				}
			}
		})
		query := strings.ToLower(strings.TrimSpace(m.historySearch))
		var rows []store.HistoryEntry
		for _, h := range m.ws.History {
			if query == "" || strings.Contains(strings.ToLower(h.Method), query) ||
				strings.Contains(strings.ToLower(h.URL), query) ||
				strings.Contains(strings.ToLower(h.Error), query) ||
				strings.Contains(fmt.Sprintf("%d", h.Status), query) {
				rows = append(rows, h)
			}
		}
		if len(rows) == 0 {
			msg := "还没有历史记录"
			if query != "" {
				msg = "没有匹配的历史记录"
			}
			ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Pad(16).Children(func() {
				ui.Text(msg).Muted()
			})
			return
		}
		ui.Scroll().Grow(1).PadSides(0, 6, 8, 6).Gap(2).Children(func() {
			for i := range rows {
				h := rows[i]
				ui.Key(h.ID)
				row := ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(skin.Radius(8)).Gap(8).Items(ui.Center).
					Hover(ui.Look{}.Background(theme.Hover)).
					Hit(ui.ID(), fmt.Sprintf("历史 %s %s %s", h.Method, h.URL, h.At.Format("15:04:05"))).Children(func() {
					methodBadge(h.Method, theme, 40)
					ui.Column().Grow(1).Gap(1).Children(func() {
						ui.Text(h.URL).FontSize(12).Grow(1).Ellipsis()
						meta := h.At.Local().Format("15:04:05") + " · "
						if h.Error != "" {
							meta += "失败 · " + h.Error
						} else {
							meta += fmt.Sprintf("%d · %s", h.Status, formatDuration(h.DurationMs))
						}
						color := theme.MutedForeground
						if h.Error != "" {
							color = theme.Danger
						} else {
							color = statusColor(h.Status, theme)
						}
						ui.Text(meta).FontSize(10).Color(color).Ellipsis()
					})
					delBtn := ui.Button("×").XSmall().Ghost().Tooltip("删除这条历史")
					if delBtn.Clicked() {
						id := h.ID
						title := "删除这条历史？"
						msg := h.Method + " " + h.URL
						m.askConfirm(title, msg+"\n删除后无法恢复。", "删除", func() { m.deleteHistory(id) })
					}
				})
				if row.Clicked() {
					m.applyHistory(h)
				}
			}
		})
	})
}
