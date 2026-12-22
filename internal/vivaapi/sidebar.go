package vivaapi

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/store"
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

func (m *model) moduleBar(theme gfx.Theme) {
	ui.Column().Width(moduleColumnWidth).FillHeight().MarginRight(islandGap).Radius(islandRadius).Border(1, theme.Border).Background(theme.Card).Shadow(gfx.ShadowSM).Clip().PadY(10).Children(func() {
		// Brand header.
		ui.Row().FillWidth().PadSides(4, 12, 10, 12).Gap(8).Items(ui.Center).Children(func() {
			ui.Column().Size(26, 26).Radius(8).Items(ui.Center).Justify(ui.Center).Background(theme.Primary).Children(func() {
				ui.Text("V").FontSize(14).Bold().Color(theme.PrimaryForeground)
			})
			ui.Column().Grow(1).Children(func() {
				ui.Text("VivaAPI").FontSize(14).Bold()
				ui.Text("API Workspace").FontSize(10).Color(theme.MutedForeground)
			})
			if ui.Button("定位接口").Small().Ghost().Icon(locateIcon).IconOnly().
				Disabled(m.ws.ActiveRequest() == nil).
				Tooltip("定位当前接口：跳转到当前接口所在模块并选中接口").Clicked() {
				m.locateActiveRequest()
			}
		})
		// Project switcher lives in the left column, leaving the top bar to tabs.
		ui.Row().FillWidth().PadSides(0, 10, 8, 10).Children(func() {
			projectName := "未选择项目"
			if p := m.ws.ActiveProject(); p != nil {
				projectName = p.Name
			}
			btn := ui.Button("当前项目").Children(func() {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text("项目").FontSize(10).Color(theme.MutedForeground)
					ui.Text(projectName).FontSize(13).Bold().Grow(1).Ellipsis()
					ui.Text("▾").FontSize(11).Color(theme.MutedForeground)
				})
			}).Small().Outline().FillWidth().Tooltip("管理项目：切换、新建、重命名、排序、删除")
			if btn.Clicked() {
				m.projectMenuOpen = !m.projectMenuOpen
			}
			m.projectMenu(theme, btn)
		})
		// Section heading with the module management menu.
		ui.Row().FillWidth().PadSides(8, 14, 2, 10).Gap(6).Items(ui.Center).Children(func() {
			ui.Text("模块").FontSize(11).Bold().Color(theme.MutedForeground)
			if proj := m.ws.ActiveProject(); proj != nil && len(proj.Modules) > 0 {
				ui.Row().PadSides(1, 7, 1, 7).Radius(8).Background(m.accentSoft(0.14)).Children(func() {
					ui.Text(fmt.Sprintf("%d", len(proj.Modules))).FontSize(10).Bold().Color(m.accentText())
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
			ui.Scroll().Grow(1).Gap(2).PadSides(4, 10, 4, 10).Children(func() {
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
						hoverBg = m.accentSoft(0.22)
					}
					modID, modName := mod.ID, mod.Name
					row := ui.Row().FillWidth().PadSides(7, 10, 7, 10).Radius(8).Gap(6).Items(ui.Center).
						Background(bg).Transition().Hover(ui.Look{}.Background(hoverBg)).
						Hit(ui.ID(), "模块 "+modName).Children(func() {
						text := ui.Paragraph(modName, 3).FontSize(13).Color(fg).Grow(1)
						if selected {
							text = text.Weight(600)
						}
						_ = text
						if authIsConfigured(mod.Auth) {
							m.authTag()
						}
					}).Tooltip(modName)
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
						if menu.Item("导出为 Postman JSON").Clicked() {
							m.exportModuleByID(modID)
						}
						menu.Separator()
						if menu.Item("删除模块").Destructive().Clicked() {
							m.deleteModule(modID, modName)
						}
					})
				}
			})
		}
		ui.Row().FillWidth().PadSides(8, 10, 4, 10).Children(func() {
			if ui.Button("新建模块").Children(func() {
				ui.Text("＋ 新建模块").FontSize(12).Color(m.accentText())
			}).Small().Outline().FillWidth().Tooltip("新建模块").Clicked() {
				m.newModuleDialog()
			}
		})
	})
}

func (m *model) sidebar(theme gfx.Theme) {
	m.autoFitSidebar()
	ui.Column().Width(m.sideSplit.Pos).FillHeight().Radius(islandRadius).Border(1, theme.Border).Background(theme.Card).Shadow(gfx.ShadowSM).Clip().Children(func() {
		ui.Row().PadSides(8, 8, 0, 8).Children(func() {
			sideTabBefore := m.sideTab
			ui.Tabs(&m.sideTab, []string{"接口", "历史"}, nil).Line().FontSize(12).PadY(0).Gap(2)
			if m.sideTab != sideTabBefore {
				m.persist()
			}
		})
		if m.sideTab == "历史" {
			m.historyPanel(theme)
		} else {
			m.interfacePanel(theme)
		}
	})
}

func (m *model) interfacePanel(theme gfx.Theme) {
	ui.Column().Grow(1).Children(func() {
		ui.Row().PadSides(8, 8, 8, 8).Gap(6).Children(func() {
			search := ui.TextField(&m.ifaceSearch, "搜索接口", "搜索接口").Small().Grow(1)
			ui.FocusBind(search, &m.ifaceFocus, m.ifaceFocusReq)
		})
		ui.Flow().PadSides(0, 6, 8, 6).Gap(4).Children(func() {
			if ui.Button("＋接口").Small().Primary().Tooltip("新建接口 (" + shortcutLabel("N") + ")").Clicked() {
				m.newRequestDialog("")
			}
			if ui.Button("＋文件夹").Small().Outline().Tooltip("新建文件夹").Clicked() {
				m.newFolderDialog("")
			}
			importBtn := ui.Button("导入").Small().Outline().Tooltip("导入 cURL / 文件")
			if importBtn.Clicked() {
				m.importMenuOpen = !m.importMenuOpen
			}
			ui.Menu(importBtn, &m.importMenuOpen, func(menu *ui.MenuItems) {
				if menu.Item("粘贴 cURL…").Clicked() {
					m.curlText = ""
					m.curlOpen = true
				}
				if menu.Item("导入 Postman / VivaAPI 文件…").Clicked() {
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
		vis := computeVisible(mod, query)
		if len(mod.Children("")) == 0 {
			if query != "" {
				m.emptySidebar(theme, "没有匹配的接口", "", nil)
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
					m.invalidator.Invalidate()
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
			m.treeNodes(theme, mod, "", 0, vis, query)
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
	case "这个模块还没有接口":
		glyph = "＋"
	}
	ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Pad(16).Gap(8).Children(func() {
		ui.Column().Size(40, 40).Radius(12).Items(ui.Center).Justify(ui.Center).
			Background(m.accentSoft(0.1)).Children(func() {
			ui.Text(glyph).FontSize(18).Bold().Color(m.accentText())
		})
		ui.Text(text).Muted().FontSize(13)
		if button != "" {
			if ui.Button(button).Small().Outline().Clicked() && action != nil {
				action()
			}
		}
		if text == "这个模块还没有接口" {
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

func (m *model) treeNodes(theme gfx.Theme, mod *store.Module, parentID string, depth int, vis map[string]bool, query string) {
	for i := range mod.Items {
		it := &mod.Items[i]
		if it.ParentID != parentID {
			continue
		}
		if vis != nil && !vis[it.ID] {
			continue
		}
		if it.Kind == store.KindFolder {
			m.folderRow(theme, mod, it, depth, vis, query)
		} else {
			ui.Column().Gap(1).FillWidth().Children(func() {
				m.requestRow(theme, mod, it, depth, query)
				autoCases := query != "" && caseMatchesQuery(it, query)
				if len(it.Cases) > 0 && (m.caseExpanded[it.ID] || autoCases) {
					m.caseRows(theme, it, depth+1, query)
				}
			})
		}
	}
}

func (m *model) folderRow(theme gfx.Theme, mod *store.Module, folder *store.Item, depth int, vis map[string]bool, query string) {
	collapsed := m.collapsed[folder.ID] && query == ""
	arrow := "▾"
	if collapsed {
		arrow = "▸"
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
		bg = m.accentSoft(0.18)
	}
	var folderRowRect gfx.Rect
	nameColor, nameWeight := theme.Foreground, float32(gfx.WeightRegular)
	if m.selectedFolder == folder.ID {
		nameColor, nameWeight = m.accentText(), 600
	}
	row := ui.Row().FillWidth().PadSides(5, 8, 5, 8).PadLeft(float32(depth)*14+8).Radius(8).Gap(6).
		Items(ui.Center).Background(bg).Transition().Hover(ui.Look{}.Background(hoverBg)).
		Hit(folderHit, "文件夹 "+folder.Name).
		DropTarget(&m.drag, m.dragAccept, m.dragDrop).Children(func() {
		ui.Text(arrow).FontSize(11).Color(theme.MutedForeground).Width(14).Shrink(0).TextCenter()
		folderName := ui.Text(folder.Name).FontSize(13).Grow(1).Ellipsis().Color(nameColor).Weight(nameWeight)
		folderName.DrawOver(m.revealSidebarLabel(theme, folderHit, &folderRowRect, bg, hoverBg, folder.Name, 13, nameWeight, nameColor))
		if folder.Auth != nil && authIsConfigured(*folder.Auth) {
			m.authTag()
		}
	})
	row.Draw(func(d *ui.DrawContext) {
		folderRowRect = d.Rect
		m.dragRects[folderHit] = d.Rect
	})
	if row.Clicked() {
		if m.collapsed[folder.ID] {
			delete(m.collapsed, folder.ID)
		} else {
			m.collapsed[folder.ID] = true
		}
		m.selectedFolder = folder.ID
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
		ui.Column().Gap(1).Children(func() {
			m.treeNodes(theme, mod, folder.ID, depth+1, vis, query)
		})
	}
}

func (m *model) requestRow(theme gfx.Theme, mod *store.Module, item *store.Item, depth int, query string) {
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
		rowOpacity = 0.45
	}
	hasCases := len(item.Cases) > 0
	autoCases := query != "" && caseMatchesQuery(item, query)
	casesExpanded := m.caseExpanded[item.ID] || autoCases
	arrowToggled := false
	var rowRect gfx.Rect
	nameColor, nameWeight := theme.Foreground, float32(gfx.WeightRegular)
	if selected {
		nameColor, nameWeight = m.accentText(), 600
	}
	row := ui.Row().FillWidth().PadSides(5, 8, 5, 8).PadLeft(float32(depth)*14+8).Radius(8).Gap(8).
		Items(ui.Center).Background(bg).Transition().Hover(ui.Look{}.Background(hoverBg)).
		Opacity(rowOpacity).Hit(rowHit, "接口 "+item.Name).
		DragSource(&m.drag).DropTarget(&m.drag, m.dragAccept, m.dragDrop).Children(func() {
		if hasCases {
			arrow := "▸"
			label := "展开用例 " + item.Name
			if casesExpanded {
				arrow = "▾"
				label = "收起用例 " + item.Name
			}
			arrowHit := ui.ID()
			arrowBox := ui.Row().Width(14).Height(18).Shrink(0).Items(ui.Center).Justify(ui.Center).
				Hit(arrowHit, label).Hover(ui.Look{}.Background(theme.Hover)).Radius(4).Children(func() {
				ui.Text(arrow).FontSize(11).Color(theme.MutedForeground).TextCenter()
			})
			if arrowBox.Clicked() {
				if autoCases && !m.caseExpanded[item.ID] {
					m.caseExpanded[item.ID] = true
				} else if m.caseExpanded[item.ID] {
					delete(m.caseExpanded, item.ID)
				} else {
					m.caseExpanded[item.ID] = true
				}
				arrowToggled = true
			}
		} else {
			ui.Text("").Width(14).Shrink(0)
		}
		methodBadge(method, theme, 40)
		name := ui.Text(item.Name).FontSize(13).Grow(1).Ellipsis().Color(nameColor).Weight(nameWeight)
		name.DrawOver(m.revealSidebarLabel(theme, rowHit, &rowRect, bg, hoverBg, item.Name, 13, nameWeight, nameColor))
	})
	row.Draw(func(d *ui.DrawContext) {
		rowRect = d.Rect
		m.dragRects[rowHit] = d.Rect
		if m.locateItemID == item.ID {
			m.locateRow = d.Rect
		}
	})
	row.DrawOver(func(d *ui.DrawContext) {
		m.paintDropLine(d, rowHit, m.drag.Dragging())
	})
	if row.Clicked() && !arrowToggled {
		if m.ws.ActiveTabID() != item.ID || m.ws.ActiveCaseID() != "" {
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

const sidebarRevealSlot uint8 = 74

var sidebarRevealMotion = gfx.Motion{Duration: 220 * time.Millisecond, Easing: gfx.EaseInOut}

func blendOver(base, top gfx.Color) gfx.Color {
	a := top.Alpha
	return gfx.Color{
		Red:   base.Red*(1-a) + top.Red*a,
		Green: base.Green*(1-a) + top.Green*a,
		Blue:  base.Blue*(1-a) + top.Blue*a,
		Alpha: 1,
	}
}

func mixColor(a, b gfx.Color, t float32) gfx.Color {
	return gfx.Color{
		Red:   a.Red + (b.Red-a.Red)*t,
		Green: a.Green + (b.Green-a.Green)*t,
		Blue:  a.Blue + (b.Blue-a.Blue)*t,
		Alpha: 1,
	}
}

// revealSidebarLabel paints the truncated single-line name continuing over the
// pane to the right on hover, easing out and drawing back on pointer leave.
func (m *model) revealSidebarLabel(theme gfx.Theme, owner gfx.ID, rowRect *gfx.Rect, normalBg, hoverBg gfx.Color, text string, size, weight float32, color gfx.Color) func(*ui.DrawContext) {
	return func(d *ui.DrawContext) {
		r := d.Rect
		if r.Width <= 0 {
			return
		}
		style := gfx.TextStyle{Size: size, Weight: weight, Color: color}
		fullW := d.Canvas.TextWidthStyle(text, style)
		if fullW <= r.Width+0.5 {
			d.Canvas.Animate(owner, sidebarRevealSlot, 0, sidebarRevealMotion)
			return
		}
		show := !owner.IsZero() && d.Canvas.Hovered() == owner && d.Canvas.Pressed().IsZero() &&
			d.Canvas.WindowActive() && !d.Canvas.HoverFromLayout()
		target := float32(0)
		if show {
			target = 1
		}
		progress := d.Canvas.Animate(owner, sidebarRevealSlot, target, sidebarRevealMotion)
		if progress <= 0.001 {
			return
		}
		rr := *rowRect
		if rr.Width <= 0 || rr.Height <= 0 {
			rr = r
		}
		bandColor := mixColor(blendOver(theme.Card, normalBg), blendOver(theme.Card, hoverBg), progress)
		extra := fullW - r.Width + 8
		if extra < 0 {
			extra = 0
		}
		right := r.X + r.Width + extra*progress
		if maxRight := d.Frame.Bounds().Right() - 8; right > maxRight {
			right = maxRight
		}
		if right <= r.X+1 {
			return
		}
		band := gfx.Rect{X: r.X, Y: rr.Y + 1, Width: right - r.X, Height: rr.Height - 2}
		if band.Height < 18 {
			band = gfx.Rect{X: r.X, Y: rr.Y, Width: right - r.X, Height: rr.Height}
		}
		d.Canvas.PushLayer(uint16(ui.LayerPaneChrome))
		defer d.Canvas.PopLayer()
		d.Canvas.PushOverlayClip(band)
		defer d.Canvas.PopOverlayClip()
		d.Canvas.Rounded(band, 8, bandColor)
		d.Canvas.Label(text, gfx.Rect{X: r.X, Y: r.Y, Width: fullW, Height: r.Height}, style)
	}
}

// computeVisible returns the item IDs that match query, or nil when query is
// empty (everything is visible).
func computeVisible(mod *store.Module, query string) map[string]bool {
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
			if it.ParentID != parent {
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
	maxAllowed := ui.PageBounds().Width - moduleColumnWidth - 460 - 2*islandPad - 2*islandGap
	if maxAllowed < 280 {
		maxAllowed = 280
	}
	if maxAllowed > 540 {
		maxAllowed = 540
	}
	return maxAllowed
}

func (m *model) sidebarDesiredWidth(mod *store.Module, query string) float32 {
	vis := computeVisible(mod, query)
	maxW := float32(266)
	var walk func(parentID string, depth int)
	walk = func(parentID string, depth int) {
		for i := range mod.Items {
			it := &mod.Items[i]
			if it.ParentID != parentID {
				continue
			}
			if vis != nil && !vis[it.ID] {
				continue
			}
			if it.Kind == store.KindFolder {
				w := float32(depth)*14 + 8 + 14 + 6 + sidebarTextWidth(it.Name, 13) + 8
				if w > maxW {
					maxW = w
				}
				if !(m.collapsed[it.ID] && query == "") {
					walk(it.ID, depth+1)
				}
				continue
			}
			w := float32(depth)*14 + 8 + 14 + 8 + 40 + 8 + sidebarTextWidth(it.Name, 13) + 8
			if w > maxW {
				maxW = w
			}
			if len(it.Cases) > 0 && m.caseExpanded[it.ID] {
				for ci := range it.Cases {
					cw := float32(depth+1)*14 + 8 + 30 + 6 + sidebarTextWidth(it.Cases[ci].Name, 12) + 8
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
			search := ui.TextField(&m.historySearch, "搜索历史", "搜索历史").Small().Grow(1)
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
				row := ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(8).Gap(8).Items(ui.Center).
					Transition().Hover(ui.Look{}.Background(theme.Hover)).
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
