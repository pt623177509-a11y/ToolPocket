package pdmaner

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/uistyle"
)

// View paints the PDManer document viewer/editor (three panes: files on the
// left, model categories in the middle, open tabs on the right).
func (m *Model) View() {
	if m.deleteArmed != "" && time.Since(m.deleteArmedAt) > deleteArmWindow {
		m.deleteArmed = ""
	}
	if ui.Shortcut(ui.Primary, "z") {
		ui.After(func() { m.undo() })
	}
	t := *ui.PageTheme()
	ui.Column().Grow(1).FillWidth().Background(t.Background).Pad(skin.IslandPad()).Gap(skin.IslandGap()).Children(func() {
		m.header(t)
		ui.Row().Grow(1).FillWidth().Children(func() {
			m.filesPane(t)
			m.navPane(t)
			m.midSplitter(t)
			m.tabsPane(t)
		})
	})
	if m.tray != nil {
		m.tray.SettingsDialog(t)
	}
}

func islandCard(t gfx.Theme) ui.Box {
	return ui.Column().Radius(skin.IslandRadius()).Border(1, t.Border).Background(t.Card).Shadow(skin.Shadow()).Clip()
}

func accentSoft(t gfx.Theme, alpha float32) gfx.Color {
	return t.Primary.WithAlpha(alpha)
}

// Field search highlight, tinted with the active skin's accent so it belongs
// to the same palette as selected rows: a soft wash, a hairline ring and a
// short accent bar at the start of the row.
func fieldHighlightTint(t gfx.Theme) gfx.Color { return accentSoft(t, 0.10) }

func fieldHighlightRing(t gfx.Theme) gfx.Color { return t.Primary.WithAlpha(0.45) }

func fieldHighlightBar(t gfx.Theme) gfx.Color { return t.Primary.WithAlpha(0.85) }

func (m *Model) midSplitter(t gfx.Theme) {
	// The divider is an invisible drag strip in the gap between the islands:
	// no vertical line is drawn at rest, on hover or while dragging.
	ui.Splitter(&m.midSplit).SplitterThickness(1).Mins(170, 420).Label("调整中间栏宽度").
		MarginX(3.5).DrawOver(func(d *ui.DrawContext) {
		r := d.Rect
		d.Canvas.Fill(ui.Rect{X: r.X - 4, Y: r.Y, Width: r.Width + 8, Height: r.Height}, t.Background)
	})
}

func (m *Model) header(t gfx.Theme) {
	ui.Column().FillWidth().Radius(skin.Radius(12)).Border(1, t.Border).Background(t.Card).Shadow(skin.Shadow()).
		PadSides(6, 10, 6, 12).Gap(4).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text("Pdma").FontSize(14).Bold().Color(t.Foreground)
			if ui.TextField(&m.pathInput, "文件路径", ".pdma.json 文件路径").Grow(1).Submitted() {
				m.openFromInput()
			}
			if ui.Button("打开").Primary().Clicked() {
				m.openFromInput()
			}
			if ui.Button("打开文件…").Outline().Clicked() {
				ui.After(func() { m.pickFile() })
			}
			if ui.Button("新建").Outline().Clicked() {
				ui.After(func() { m.newProject() })
			}
			if m.proj != nil {
				if ui.Button("撤回").Outline().Disabled(!m.canUndo()).Tooltip("撤回上一操作 (" + shortcutKey("Z") + ")").Clicked() {
					ui.After(func() { m.undo() })
				}
				if ui.Button("保存").Primary().Disabled(!m.dirty && m.path != "").Clicked() {
					ui.After(func() { m.save() })
				}
				if ui.Button("另存为…").Outline().Clicked() {
					ui.After(func() { m.saveAs() })
				}
			}
			ui.Spacer()
			if m.tray != nil {
				m.tray.GearButton(t)
			}
		})
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			if m.proj == nil {
				ui.Text("未打开文件").FontSize(11).Muted()
			} else {
				name := m.proj.Name
				if name == "" {
					name = "未命名模型"
				}
				ui.Text(name).FontSize(11).Muted().Ellipsis()
				if m.dirty {
					ui.Text("未保存").FontSize(11).Color(t.Warning)
				} else {
					ui.Text("已保存").FontSize(11).Muted()
				}
			}
			if m.errMsg != "" {
				ui.Text(m.errMsg).FontSize(11).Color(t.Danger).Ellipsis().Grow(1)
			} else if m.status != "" {
				ui.Text(m.status).FontSize(11).Muted().Ellipsis().Grow(1)
			}
		})
	})
}

func (m *Model) filesPane(t gfx.Theme) {
	islandCard(t).Width(152).Shrink(0).FillHeight().MarginRight(skin.IslandGap()).Children(func() {
		ui.Row().FillWidth().PadSides(10, 8, 6, 12).Gap(6).Items(ui.Center).Children(func() {
			ui.Text("文件").FontSize(12).Bold().Color(t.Foreground)
			ui.Spacer()
			ui.Text(fmt.Sprintf("%d", len(m.fileList))).FontSize(10).Muted()
		})
		m.fileTargets = map[gfx.ID]string{}
		ui.Scroll().Grow(1).FillWidth().PadSides(6, 6, 8, 6).Gap(1).Scrollbars().Children(func() {
			if m.proj != nil && m.path == "" {
				m.fileRow(t, "", "未命名模型", true, -1)
			}
			for fi, fp := range m.fileList {
				fp := fp
				active := m.proj != nil && m.path == fp
				m.fileRow(t, fp, displayFileName(fp), active, fi)
			}
			if len(m.fileList) == 0 && !(m.proj != nil && m.path == "") {
				ui.Column().Pad(8).Gap(4).Children(func() {
					ui.Text("还没有最近文件").FontSize(11).Muted()
					ui.Wrap("点顶部「打开文件…」或在路径框输入路径后点「打开」").FontSize(10).Muted()
				})
			}
		})
	})
}

func displayFileName(path string) string {
	base := filepath.Base(path)
	for _, ext := range []string{".pdma.json", ".chnr.json", ".chr.json", ".json"} {
		if strings.HasSuffix(strings.ToLower(base), ext) {
			base = base[:len(base)-len(ext)]
			break
		}
	}
	return base
}

func (m *Model) fileRow(t gfx.Theme, path, name string, active bool, order int) {
	bg := gfx.Color{}
	hoverBg := t.Hover
	fg := t.Foreground
	weight := float32(gfx.WeightRegular)
	if active {
		bg = accentSoft(t, 0.12)
		hoverBg = accentSoft(t, 0.19)
		fg = t.Primary
		weight = 600
	}
	key := path
	if key == "" {
		key = "__new__"
	}
	ui.Key("pdfile:" + key)
	hit := ui.ID()
	label := "打开文件 " + name
	if path == "" {
		label = "当前未保存文件"
	}
	var rowRect gfx.Rect
	row := ui.Row().FillWidth().PadSides(5, 8, 5, 8).Radius(skin.Radius(8)).Gap(6).Items(ui.Center).
		Background(bg).Hover(ui.Look{}.Background(hoverBg)).Hit(hit, label).Children(func() {
		n := ui.Text(name).FontSize(13).Grow(1).Basis(0).Ellipsis().Color(fg).Weight(weight)
		n.DrawOver(uistyle.RevealLabel(t, hit, &rowRect, bg, hoverBg, name, 13, weight, fg))
	})
	row.Draw(func(d *ui.DrawContext) { rowRect = d.Rect })
	if path != "" {
		row = row.DragSource(&m.drag).DropTarget(&m.drag, m.canDropFile, m.dropFile)
		m.fileTargets[hit] = path
		dragging := m.drag.Dragging()
		if dragging && m.drag.Source() == hit {
			row = row.Opacity(uistyle.DragSourceOpacity)
		}
		if dragging && m.drag.Target() == hit {
			srcPath := m.fileTargets[m.drag.Source()]
			srcIdx := -1
			for i, p := range m.fileList {
				if p == srcPath {
					srcIdx = i
					break
				}
			}
			lineBottom := srcIdx >= 0 && srcIdx < order
			row = row.DrawOver(func(d *ui.DrawContext) {
				uistyle.DrawInsertionLine(d, lineBottom)
			})
		}
	}
	if row.Clicked() && path != "" {
		m.pathInput = path
		m.openFromInput()
	}
}

func (m *Model) navPane(t gfx.Theme) {
	islandCard(t).Width(m.midSplit.Pos).Shrink(0).FillHeight().Children(func() {
		if m.proj != nil {
			ui.Column().FillWidth().PadSides(10, 8, 4, 12).Gap(4).Children(func() {
				_, _ = uistyle.ClearAction(ui.TextField(&m.tableQuery, "搜索表名", "模糊查询表名…").Small().FillWidth(), &m.tableQuery)
				_, _ = uistyle.ClearAction(ui.TextField(&m.fieldQuery, "搜索字段", "模糊查询字段…").Small().FillWidth(), &m.fieldQuery)
			})
			ui.Divider()
		}
		ui.Scroll().Grow(1).FillWidth().PadSides(6, 4, 8, 6).Gap(2).AlwaysScrollbars().Children(func() {
			if m.proj == nil {
				ui.Column().Pad(10).Gap(4).Children(func() {
					ui.Wrap("数据表 / 逻辑实体 / 多表透视 / 关系图 / 数据字典").FontSize(11).Muted()
				})
				return
			}
			filtering := strings.TrimSpace(m.tableQuery) != "" || strings.TrimSpace(m.fieldQuery) != ""
			matches := m.filteredEntities()
			m.catHeader(t, "entities", "数据表", len(m.proj.Entities), "新建表", func() { m.addEntity() })
			if !m.collapsed["entities"] || filtering {
				ui.Row().FillWidth().PadSides(4, 6, 2, 6).Children(func() {
					ui.Checkbox(&m.groupMode, "主题域模式").Small()
				})
				if filtering {
					ui.Text(fmt.Sprintf("匹配 %d 张表", len(matches))).FontSize(10).Muted().PadSides(8, 2, 2, 8)
				}
				m.entityNavList(t, matches, filtering)
			}

			m.catHeader(t, "logic", "逻辑实体", len(m.logic), "", nil)
			if !m.collapsed["logic"] {
				for _, x := range m.logic {
					x := x
					sub := fmt.Sprintf("%d 字段", len(x.Fields))
					m.itemRow(t, selLogic, x.ID, titleOf(x.DefName, x.DefKey), sub, func() { m.openTab(selLogic, x.ID) })
				}
			}

			m.catHeader(t, "views", "多表透视", len(m.views), "", nil)
			if !m.collapsed["views"] {
				for _, v := range m.views {
					v := v
					m.itemRow(t, selView, v.ID, titleOf(v.DefName, v.DefKey), fmt.Sprintf("%d 字段", len(v.Fields)), func() { m.openTab(selView, v.ID) })
				}
			}

			m.catHeader(t, "diagrams", "关系图", len(m.diagrams), "", nil)
			if !m.collapsed["diagrams"] {
				for _, dg := range m.diagrams {
					dg := dg
					m.itemRow(t, selDiagram, dg.ID, titleOf(dg.DefName, dg.DefKey), fmt.Sprintf("%d 节点", len(dg.Canvas.Cells)), func() { m.openTab(selDiagram, dg.ID) })
				}
			}

			m.catHeader(t, "dicts", "数据字典", len(m.proj.Dicts), "新建字典", func() { m.addDict() })
			if !m.collapsed["dicts"] {
				for _, d := range m.proj.Dicts {
					d := d
					sub := fmt.Sprintf("%d 项", len(d.Items))
					m.itemRow(t, selDict, d.ID, d.DefName, sub, func() { m.openTab(selDict, d.ID) })
				}
			}

			m.catHeader(t, "domains", "域", len(m.proj.Domains), "", nil)
			if !m.collapsed["domains"] {
				m.itemRow(t, selDomains, "domains", "域定义", fmt.Sprintf("%d 个域", len(m.proj.Domains)), func() {
					m.openTab(selDomains, "domains")
				})
			}
		})
	})
}

func (m *Model) entityNavList(t gfx.Theme, matches []*Entity, filtering bool) {
	item := func(e *Entity) {
		m.itemRow(t, selEntity, e.ID, entityTitle(e), "", func() { m.openTab(selEntity, e.ID) })
	}
	if filtering {
		if len(matches) == 0 {
			ui.Text("没有匹配的表").FontSize(11).Muted().PadSides(10, 6, 6, 6)
			return
		}
		for _, e := range matches {
			item(e)
		}
		return
	}
	if !m.groupMode || len(m.groups) == 0 {
		for _, e := range m.proj.Entities {
			item(e)
		}
		if m.groupMode && len(m.groups) == 0 {
			ui.Text("暂无主题域数据").FontSize(10).Muted().PadSides(10, 6, 6, 6)
		}
		return
	}
	covered := map[string]bool{}
	for _, g := range m.groups {
		g := g
		key := "group:" + g.ID
		m.groupHeader(t, key, titleOf(g.DefName, g.DefKey), len(g.RefEntities))
		for _, id := range g.RefEntities {
			covered[id] = true
		}
		if m.collapsed[key] {
			continue
		}
		for _, id := range g.RefEntities {
			if e := m.entityByID(id); e != nil {
				item(e)
			}
		}
	}
	var rest []*Entity
	for _, e := range m.proj.Entities {
		if !covered[e.ID] {
			rest = append(rest, e)
		}
	}
	if len(rest) > 0 {
		m.groupHeader(t, "group:__none__", "未分组", len(rest))
		if !m.collapsed["group:__none__"] {
			for _, e := range rest {
				item(e)
			}
		}
	}
}

func (m *Model) groupHeader(t gfx.Theme, key, title string, count int) {
	collapsed := m.collapsed[key]
	ui.Key("pdgrp:" + key)
	hit := ui.ID()
	row := ui.Row().FillWidth().PadSides(12, 4, 4, 10).Gap(4).Items(ui.Center).Radius(skin.Radius(4)).
		Hover(ui.Look{}.Background(t.Hover)).Hit(hit, "主题域 "+title).Children(func() {
		caret := "▾"
		if collapsed {
			caret = "▸"
		}
		ui.Text(caret).FontSize(9).Muted()
		ui.Text(title).FontSize(11).Bold().Color(t.MutedForeground).Grow(1).Ellipsis()
		ui.Text(fmt.Sprintf("%d", count)).FontSize(10).Muted()
	})
	if row.Clicked() {
		m.collapsed[key] = !collapsed
	}
}

func (m *Model) catHeader(t gfx.Theme, key, title string, count int, addLabel string, add func()) {
	collapsed := m.collapsed[key]
	hit := ui.ID()
	ui.Row().FillWidth().PadSides(6, 4, 4, 6).Gap(4).Items(ui.Center).Children(func() {
		lbl := ui.Row().Grow(1).Gap(4).Items(ui.Center).Hit(hit, "展开/收起 "+title).Children(func() {
			caret := "▾"
			if collapsed {
				caret = "▸"
			}
			ui.Text(caret).FontSize(9).Muted()
			ui.Text(title).FontSize(11).Bold().Color(t.MutedForeground)
			ui.Text(fmt.Sprintf("%d", count)).FontSize(10).Muted()
		})
		if lbl.Clicked() {
			m.collapsed[key] = !collapsed
		}
		if add != nil && addLabel != "" {
			if ui.Button(addLabel).XSmall().Ghost().Clicked() {
				ui.After(add)
			}
		}
	})
}

func (m *Model) itemRow(t gfx.Theme, kind, id, title, sub string, onClick func()) {
	if title == "" {
		title = "（未命名）"
	}
	tab := m.activeTabRef()
	active := tab.Kind == kind && tab.ID == id
	bg := gfx.Color{}
	hoverBg := t.Hover
	fg := t.Foreground
	weight := float32(gfx.WeightRegular)
	if active {
		bg = accentSoft(t, 0.12)
		hoverBg = accentSoft(t, 0.19)
		fg = t.Primary
		weight = 600
	}
	ui.Key("pdnav:" + kind + ":" + id)
	hit := ui.ID()
	var rowRect gfx.Rect
	row := ui.Row().FillWidth().PadSides(5, 8, 5, 8).Radius(skin.Radius(8)).Gap(6).Items(ui.Center).
		Background(bg).Hover(ui.Look{}.Background(hoverBg)).Hit(hit, "选择 "+title).Children(func() {
		name := ui.Text(title).FontSize(13).Grow(1).Basis(0).Ellipsis().Color(fg).Weight(weight)
		name.DrawOver(uistyle.RevealLabel(t, hit, &rowRect, bg, hoverBg, title, 13, weight, fg))
		if sub != "" {
			ui.Text(sub).FontSize(10).Muted().Shrink(0).Width(46).TextEnd()
		}
	})
	row.Draw(func(d *ui.DrawContext) { rowRect = d.Rect })
	if row.Clicked() {
		onClick()
	}
}

func (m *Model) tabTitle(tab tabRef) string {
	switch tab.Kind {
	case selEntity:
		if e := m.entityByID(tab.ID); e != nil {
			return titleOf(e.DefName, e.DefKey)
		}
	case selDict:
		if d := m.dictByID(tab.ID); d != nil {
			return titleOf(d.DefName, d.DefKey)
		}
	case selView:
		for _, v := range m.views {
			if v.ID == tab.ID {
				return titleOf(v.DefName, v.DefKey)
			}
		}
	case selLogic:
		for _, x := range m.logic {
			if x.ID == tab.ID {
				return titleOf(x.DefName, x.DefKey)
			}
		}
	case selDiagram:
		for _, dg := range m.diagrams {
			if dg.ID == tab.ID {
				return titleOf(dg.DefName, dg.DefKey)
			}
		}
	case selDomains:
		return "域定义"
	}
	return "项目概览"
}

func (m *Model) tabBadge(t gfx.Theme, kind string) ui.Box {
	label := "概览"
	color := t.MutedForeground
	switch kind {
	case selEntity:
		label, color = "表", t.Chart[0]
	case selLogic:
		label, color = "逻辑", t.Chart[1]
	case selView:
		label, color = "透视", t.Chart[2]
	case selDiagram:
		label, color = "关系", t.Chart[3]
	case selDict:
		label, color = "字典", t.Chart[4]
	case selDomains:
		label, color = "域", t.MutedForeground
	}
	return ui.Row().Width(32).Height(14).Shrink(0).Radius(skin.Radius(4)).Justify(ui.Center).Items(ui.Center).
		Background(color.WithAlpha(0.14)).Children(func() {
		ui.Text(label).FontSize(9).Bold().Color(color)
	})
}

func (m *Model) tabChip(t gfx.Theme, i int, tab tabRef) {
	title := m.tabTitle(tab)
	active := i == m.activeTab
	bg := t.Muted.WithAlpha(0.5)
	hoverBg := t.Hover
	border := t.Border
	fg := t.Foreground
	if active {
		bg = t.Primary.WithAlpha(0.14)
		hoverBg = t.Primary.WithAlpha(0.2)
		border = t.Primary.WithAlpha(0.35)
		fg = t.Primary
	}
	ui.Key("pdtab:" + tab.Kind + ":" + tab.ID)
	closeClicked := false
	chip := ui.Row().PadSides(2, 6, 2, 6).Radius(skin.Radius(6)).Gap(3).Items(ui.Center).Shrink(0).Background(bg).
		Border(1, border).Hover(ui.Look{}.Background(hoverBg)).Hit(ui.ID(), "切换到 "+title).Tooltip(title).Children(func() {
		m.tabBadge(t, tab.Kind)
		if active {
			ui.Text(title).FontSize(10).MaxWidth(170).Ellipsis().Shrink(0).Color(fg).Weight(600)
		} else {
			ui.Text(title).FontSize(10).MaxWidth(170).Ellipsis().Shrink(0).Color(fg)
		}
		if tab.Pinned {
			ui.Row().PadSides(0, 3, 0, 3).Height(13).Radius(skin.Radius(3)).Items(ui.Center).Justify(ui.Center).
				Background(t.Primary.WithAlpha(0.16)).Children(func() {
				ui.Text("固定").FontSize(8).Bold().Color(t.Primary)
			})
		} else if tab.Kind != selOverview {
			closeBtn := ui.Column().Size(16, 16).Radius(skin.Radius(3)).Items(ui.Center).Justify(ui.Center).
				Hit(ui.ID(), "关闭 "+title).Hover(ui.Look{}.Background(t.Border)).Tooltip("关闭标签").Children(func() {
				ui.Text("×").FontSize(9).Color(t.MutedForeground)
			})
			if closeBtn.Clicked() {
				closeClicked = true
			}
		}
	})
	if closeClicked {
		ui.After(func() { m.closeTab(i) })
	} else if chip.Clicked() {
		m.activateTab(i)
	}
	ref := tab
	ui.ContextMenu(chip, func(menu *ui.MenuItems) {
		if ref.Kind != selOverview {
			if ref.Pinned {
				if menu.Item("取消固定标签").Clicked() {
					ui.After(func() { m.setTabPinned(ref, false) })
				}
			} else {
				if menu.Item("固定标签").Clicked() {
					ui.After(func() { m.setTabPinned(ref, true) })
				}
			}
			menu.Separator()
		}
		if menu.Item("关闭").Disabled(ref.Pinned || ref.Kind == selOverview).Clicked() {
			ui.After(func() { m.closeTabRef(ref) })
		}
		if menu.Item("关闭其他").Clicked() {
			ui.After(func() { m.closeOtherTabs(ref) })
		}
		if menu.Item("关闭左侧").Clicked() {
			ui.After(func() { m.closeTabsLeft(ref) })
		}
		if menu.Item("关闭右侧").Clicked() {
			ui.After(func() { m.closeTabsRight(ref) })
		}
		menu.Separator()
		if menu.Item("关闭所有").Clicked() {
			ui.After(func() { m.closeAllTabs() })
		}
	})
}

func titleOf(name, fallback string) string {
	if strings.TrimSpace(name) != "" {
		return name
	}
	if strings.TrimSpace(fallback) != "" {
		return fallback
	}
	return "（未命名）"
}

func (m *Model) tabsPane(t gfx.Theme) {
	islandCard(t).Grow(1).Shrink(1).FillHeight().Children(func() {
		if m.proj == nil {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
				ui.Text("从左侧文件列表选择文件，或点顶部「打开文件…」").FontSize(13).Bold()
				ui.Text("支持 PDManer 4.x 的 .pdma.json：数据表、逻辑实体、多表透视、关系图、数据字典、域").FontSize(12).Muted()
			})
			return
		}
		ui.Row().FillWidth().Margin(6).MarginBottom(6).Radius(skin.Radius(10)).Border(1, t.Border).Background(t.Card).
			PadSides(5, 8, 5, 8).Items(ui.Start).Children(func() {
			ui.Flow().Grow(1).Shrink(1).Gap(4).LineGap(4).Children(func() {
				for i, tab := range m.tabs {
					m.tabChip(t, i, tab)
				}
			})
		})
		ui.Divider()
		tab := m.activeTabRef()
		ctxKey := tab.Kind + "|" + tab.ID + "|" + strings.TrimSpace(m.detailFieldQuery) + "|" + strings.TrimSpace(m.fieldQuery)
		if ctxKey != m.fieldScrollCtx {
			m.fieldScrollCtx = ctxKey
			m.fieldScrollArmed = true
		}
		// Reading the Var ties this declaration to the repaint asked for when
		// a measured field row has to be scrolled into view after this paint.
		_ = m.fieldScrollRev.Get()
		area := ui.Scroll().Grow(1).PadSides(16, 8, 12, 8).Gap(12).Sideways().Scrollbars()
		scroll := &detailScroll{area: area.ScrollState()}
		if m.fieldScrollPendingSet {
			// The offset measured from the previous paint is applied now, before
			// the layout places the rows.
			scroll.area.ScrollTo(m.fieldScrollPending)
			m.fieldScrollPendingSet = false
		}
		area = area.Draw(func(d *ui.DrawContext) {
			scroll.rect = d.Rect
			if m.revealFieldRow(scroll) {
				// The rows are already laid out this paint: ask for another
				// one, which applies the measured offset at declaration.
				m.fieldScrollRev.Set(1)
			}
		})
		area.Children(func() {
			m.tabDetail(t, scroll)
		})
	})
}

// detailScroll is the right pane's scroll area for one paint. The detail
// builders hand it the first field row that matched the field search so the
// row can be brought into view once the layout has placed it.
type detailScroll struct {
	area   *ui.ScrollState
	rect   gfx.Rect
	target *ui.Box
}

// revealFieldRow measures the matched field row against the detail viewport
// and schedules the offset that brings it into view. It reports whether a
// pending offset was set; the next declaration applies it before layout.
func (m *Model) revealFieldRow(s *detailScroll) bool {
	if s.target == nil || s.area == nil {
		return false
	}
	return m.revealFieldRect(s.area, s.rect, s.target.Rect())
}

// revealFieldRect computes the offset that puts row inside the viewport with
// a small margin. It runs at most once per armed search change.
func (m *Model) revealFieldRect(area *ui.ScrollState, viewport, row gfx.Rect) bool {
	if !m.fieldScrollArmed || viewport.Height <= 0 {
		return false
	}
	m.fieldScrollArmed = false
	top := row.Y - viewport.Y
	margin := float32(10)
	if top >= margin && top+row.Height <= viewport.Height-margin {
		return false
	}
	next := area.Offset + top - margin
	if next < 0 {
		next = 0
	}
	if next == area.Offset {
		return false
	}
	m.fieldScrollPending, m.fieldScrollPendingSet = next, true
	return true
}

func (m *Model) tabDetail(t gfx.Theme, scroll *detailScroll) {
	tab := m.activeTabRef()
	switch tab.Kind {
	case selEntity:
		if e := m.entityByID(tab.ID); e != nil {
			m.entityDetail(t, e, scroll)
			return
		}
	case selDict:
		if d := m.dictByID(tab.ID); d != nil {
			m.dictDetail(t, d)
			return
		}
	case selView:
		for i := range m.views {
			if m.views[i].ID == tab.ID {
				m.viewDetail(t, m.views[i], scroll)
				return
			}
		}
	case selLogic:
		for i := range m.logic {
			if m.logic[i].ID == tab.ID {
				m.logicDetail(t, m.logic[i], scroll)
				return
			}
		}
	case selDomains:
		m.domainsDetail(t)
		return
	case selDiagram:
		for i := range m.diagrams {
			if m.diagrams[i].ID == tab.ID {
				m.diagramDetail(t, m.diagrams[i])
				return
			}
		}
	}
	m.overviewDetail(t)
}

func formRow(label string, body func()) {
	ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
		ui.Text(label).Width(84).Muted().FontSize(12)
		body()
	})
}

func (m *Model) overviewDetail(t gfx.Theme) {
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text("项目概览").FontSize(14).Bold().Color(t.Foreground)
		ui.Text("PDManer " + m.proj.Version).FontSize(11).Muted()
	})
	formRow("项目名称", func() {
		m.detailTextField(&m.proj.Name, "项目名称", "项目名称").Grow(1)
	})
	formRow("描述", func() {
		m.detailTextField(&m.proj.Describe, "描述", "描述").Grow(1)
	})
	ui.Flow().FillWidth().Gap(12).LineGap(12).Children(func() {
		m.statCard(t, "数据表", fmt.Sprintf("%d", len(m.proj.Entities)))
		m.statCard(t, "逻辑实体", fmt.Sprintf("%d", len(m.logic)))
		m.statCard(t, "多表透视", fmt.Sprintf("%d", len(m.views)))
		m.statCard(t, "关系图", fmt.Sprintf("%d", len(m.diagrams)))
		m.statCard(t, "数据字典", fmt.Sprintf("%d", len(m.proj.Dicts)))
		m.statCard(t, "域", fmt.Sprintf("%d", len(m.proj.Domains)))
	})
	ui.Column().FillWidth().Pad(12).Radius(skin.Radius(8)).Border(1, t.Border).Gap(4).Children(func() {
		ui.Text("文件信息").FontSize(12).Bold()
		path := m.path
		if path == "" {
			path = "（尚未保存）"
		}
		ui.Text("路径：" + path).FontSize(11).Muted().Ellipsis()
		ui.Text("数据库：" + m.dbName).FontSize(11).Muted()
		ui.Text("创建时间：" + m.proj.CreatedTime + "　更新时间：" + m.proj.UpdatedTime).FontSize(11).Muted()
	})
}

func (m *Model) statCard(t gfx.Theme, label, value string) {
	ui.Column().Width(122).Pad(10).Radius(skin.Radius(8)).Border(1, t.Border).Gap(2).Children(func() {
		ui.Text(label).FontSize(10).Muted()
		ui.Text(value).FontSize(18).Bold().Color(t.Foreground)
	})
}

func (m *Model) colResizeHandles(t gfx.Theme, typeW float32) {
	type segment struct {
		w     float32
		key   string
		label string
	}
	segs := []segment{
		{m.cols.Key, "key", "字段代码"},
		{m.cols.Name, "name", "字段名称"},
		{typeW, "type", "类型"},
		{m.cols.Len, "len", "长度"},
		{m.cols.Scale, "scale", "小数位"},
		{m.cols.Check, "", ""},
		{m.cols.Check, "", ""},
		{m.cols.Check, "", ""},
		{m.cols.Spacer, "", ""},
		{m.cols.Default, "default", "默认值"},
		{m.cols.Comment, "comment", "注释"},
		{m.cols.Domain, "domain", "数据域"},
		{m.cols.Dict, "dict", "字典"},
		{m.cols.Action, "", ""},
	}
	x := float32(2) // header row left padding
	for i, sg := range segs {
		x += sg.w
		if i == len(segs)-1 {
			break
		}
		if sg.key != "" {
			r := m.colResizers[sg.key]
			if r != nil {
				boundary := x + 1
				ui.Control("调整列宽 "+sg.label, &r.handlers).Absolute().Left(boundary - 4).Top(0).Width(8).Height(24).
					Draw(func(d *ui.DrawContext) {
						col := t.Border
						if d.State.Hovered || r.dragging {
							col = t.Primary
						}
						d.Canvas.Fill(ui.Rect{X: d.Rect.X + d.Rect.Width/2 - 0.5, Y: 5, Width: 1, Height: 14}, col)
					})
			}
		}
		x += 2 // gap between columns
	}
}

// detailTextField 在初次载入已有值时从头显示，编辑时保留光标位置。
func (m *Model) detailTextField(value *string, label, placeholder string) ui.Box {
	type editorState struct {
		bound  *string
		synced string
		field  ui.Field
		editor *text.Editor
	}
	slot := ui.State[*editorState](label)
	state := *slot
	if state == nil || state.bound != value {
		state = &editorState{bound: value}
		state.editor = text.NewEditor("")
		state.field.Bind(state.editor)
		state.field.SetText(*value)
		state.field.Select(0, 0)
		state.synced = *value
		*slot = state
	}
	if state.synced != *value {
		state.field.SetText(*value)
		state.field.Select(0, 0)
		state.synced = *value
	}
	id := ui.ID()
	// viva keeps painting a field's selection after it loses focus. Collapse the
	// selection when another control takes the focus, so the previous field is
	// no longer left highlighted.
	if ui.Canvas().Focused() != id {
		if sel := state.editor.Selection(); sel.Start != sel.End {
			state.editor.SetSelection(text.Range{Start: sel.End, End: sel.End})
		}
	}
	box := ui.TextField(&state.field, label, placeholder, ui.WithID(id))
	if box.Changed() {
		*value = state.field.Text()
		state.synced = *value
		m.markDirty()
	}
	return box
}

// entityFormRow places a short label right beside its field so the gap between
// the label and the box stays small while every field starts at the same edge.
func entityFormRow(label string, body func()) {
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(label).Width(56).TextEnd().Muted().FontSize(12)
		body()
	})
}

func (m *Model) entityDetail(t gfx.Theme, e *Entity, scroll *detailScroll) {
	entityFormRow("表名", func() {
		m.detailTextField(&e.DefKey, "表名", "表名").Grow(1)
	})
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text("表显示名").Width(56).TextEnd().Muted().FontSize(12)
		m.detailTextField(&e.DefName, "表显示名", "表显示名").Grow(1).Basis(0)
		ui.Text("表注释").Width(56).TextEnd().Muted().FontSize(12)
		m.detailTextField(&e.Comment, "表注释", "表注释").Grow(1).Basis(0)
		if ui.Button("复制表").XSmall().Outline().Clicked() {
			id := e.ID
			ui.After(func() { m.cloneEntity(id) })
		}
		m.deleteButton("entity:"+e.ID, "删除表", "删除这张表", func() { m.removeEntity(e.ID) })
	})
	matched := 0
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		// Declare the bound search field first: it commits what the user typed
		// into m.detailFieldQuery, which the count and rows below read.
		uistyle.ClearAction(ui.TextField(&m.detailFieldQuery, "搜索字段名称", "搜索字段名称…").Small().Width(180), &m.detailFieldQuery)
		filtering := strings.TrimSpace(m.detailFieldQuery) != ""
		for _, f := range e.Fields {
			if m.fieldNameMatches(f.DefKey, f.DefName) {
				matched++
			}
		}
		if filtering {
			ui.Text(fmt.Sprintf("匹配 %d / %d 个字段", matched, len(e.Fields))).FontSize(11).Muted()
		} else {
			ui.Text(fmt.Sprintf("%d 个字段", len(e.Fields))).FontSize(11).Muted()
		}
		ui.Spacer()
		if ui.Button("新增字段").XSmall().Primary().Clicked() {
			id := e.ID
			ui.After(func() { m.addField(id) })
		}
	})
	if len(e.Fields) == 0 {
		ui.Column().FillWidth().Pad(16).Items(ui.Center).Gap(4).Children(func() {
			ui.Text("这张表还没有字段").FontSize(12).Muted()
			ui.Text("点「新增字段」添加").FontSize(11).Muted()
		})
		return
	}
	if matched == 0 {
		ui.Column().FillWidth().Pad(16).Items(ui.Center).Children(func() {
			ui.Text("没有匹配的字段").FontSize(12).Muted()
		})
		return
	}
	typeW := m.typeColumnWidth(t)
	// One-line-per-field table: the header names each column, rows hold inputs.
	// The vertical lines in the header are drag handles for column widths.
	ui.Stack().FillWidth().Height(24).Children(func() {
		ui.Row().FillWidth().Height(24).PadSides(4, 2, 2, 2).Gap(2).Items(ui.Center).Background(t.Muted.WithAlpha(0.35)).Radius(skin.Radius(4)).Children(func() {
			hdr := func(label string, w float32) {
				ui.Text(label).FontSize(10).Bold().Color(t.MutedForeground).Width(w).Ellipsis()
			}
			hdr("字段代码", m.cols.Key)
			hdr("字段名称", m.cols.Name)
			hdr("类型", typeW)
			hdr("长度", m.cols.Len)
			hdr("小数位", m.cols.Scale)
			ui.Text("主键").FontSize(10).Bold().Color(t.MutedForeground).Width(m.cols.Check).TextCenter()
			ui.Text("非空").FontSize(10).Bold().Color(t.MutedForeground).Width(m.cols.Check).TextCenter()
			ui.Text("自增").FontSize(10).Bold().Color(t.MutedForeground).Width(m.cols.Check).TextCenter()
			ui.Text("").Width(m.cols.Spacer)
			hdr("默认值", m.cols.Default)
			hdr("注释", m.cols.Comment)
			hdr("数据域", m.cols.Domain)
			hdr("字典", m.cols.Dict)
			ui.Text("操作").FontSize(10).Bold().Color(t.MutedForeground).Width(m.cols.Action).TextCenter()
		})
		m.colResizeHandles(t, typeW)
	})
	ui.Column().FillWidth().Gap(2).Children(func() {
		for _, f := range e.Fields {
			if !m.fieldNameMatches(f.DefKey, f.DefName) {
				continue
			}
			f := f
			ui.Key("pdfield:" + f.ID)
			row := m.fieldRow(t, e, f, typeW)
			if scroll != nil && scroll.target == nil && m.fieldHighlighted(f.DefKey, f.DefName) {
				target := row
				scroll.target = &target
			}
		}
	})
}

func (m *Model) typeColumnWidth(t gfx.Theme) float32 {
	needed := float32(0)
	if len(m.typeIDs) > 0 {
		canvas := ui.Canvas()
		extra := style.SelectDefaultWidth(t.Metrics)
		for _, id := range m.typeIDs {
			width := canvas.TextWidthWeight(m.typeShortLabel(id), t.Metrics.FontSizeM, gfx.WeightRegular) + extra
			if width > needed {
				needed = width
			}
		}
		needed = float32(math.Ceil(float64(needed)))
	}
	m.autoTypeW = needed
	return max(m.cols.Type, needed)
}

func (m *Model) typeSelectWidth(t gfx.Theme, label func(string) string, minimum float32) float32 {
	widest := float32(0)
	if len(m.typeIDs) > 0 {
		canvas := ui.Canvas()
		extra := style.SelectDefaultWidth(t.Metrics)
		for _, id := range m.typeIDs {
			width := canvas.TextWidthWeight(label(id), t.Metrics.FontSizeM, gfx.WeightRegular) + extra
			if width > widest {
				widest = width
			}
		}
	}
	return max(minimum, float32(math.Ceil(float64(widest))))
}

func (m *Model) fieldRow(t gfx.Theme, e *Entity, f *Field, typeW float32) ui.Box {
	highlighted := m.fieldHighlighted(f.DefKey, f.DefName)
	row := ui.Row().FillWidth().PadSides(4, 2, 2, 2).Gap(2).Items(ui.Center)
	if highlighted {
		row = row.DrawOver(func(d *ui.DrawContext) {
			// A row's inputs cover a row background, so the highlight is a
			// soft wash, a hairline ring and an accent bar over them.
			radius := skin.Radius(8)
			r := d.Rect
			d.Canvas.Rounded(r, radius, fieldHighlightTint(t))
			d.Canvas.RoundedOutline(r, radius, 1, fieldHighlightRing(t))
			d.Canvas.Rounded(ui.Rect{X: r.X + 1.5, Y: r.Y + 5, Width: 3, Height: r.Height - 10}, 1.5, fieldHighlightBar(t))
		})
	}
	row = row.Children(func() {
		m.detailTextField(&f.DefKey, "字段代码", "").Width(m.cols.Key)
		m.detailTextField(&f.DefName, "字段名称", "").Width(m.cols.Name)
		typeVal := f.BaseType
		if ui.Select(&typeVal, m.typeIDs, m.typeShortLabel).Label("字段类型").Width(typeW).Changed() {
			f.BaseType = typeVal
			f.Type = m.sqlTypeFor(typeVal)
			m.markDirty()
		}
		m.detailTextField((*string)(&f.Len), "长度", "").Width(m.cols.Len)
		m.detailTextField((*string)(&f.Scale), "小数位", "").Width(m.cols.Scale)
		ui.Row().Width(m.cols.Check).Items(ui.Center).Children(func() {
			if ui.Checkbox(&f.PrimaryKey, "").Label("主键").Changed() {
				m.markDirty()
			}
		})
		ui.Row().Width(m.cols.Check).Items(ui.Center).Children(func() {
			if ui.Checkbox(&f.NotNull, "").Label("非空").Changed() {
				m.markDirty()
			}
		})
		ui.Row().Width(m.cols.Check).Items(ui.Center).Children(func() {
			if ui.Checkbox(&f.AutoIncrement, "").Label("自增").Changed() {
				m.markDirty()
			}
		})
		ui.Text("").Width(m.cols.Spacer)
		m.detailTextField(&f.DefaultValue, "默认值", "").Width(m.cols.Default)
		m.detailTextField(&f.Comment, "字段注释", "").Width(m.cols.Comment)
		domVal := f.Domain
		if ui.Select(&domVal, m.domainIDs, m.domainShortLabel).Label("数据域").Width(m.cols.Domain).Changed() {
			f.Domain = domVal
			m.markDirty()
		}
		dictVal := f.RefDict
		if ui.Select(&dictVal, m.dictIDs, m.dictShortLabel).Label("引用字典").Width(m.cols.Dict).Changed() {
			f.RefDict = dictVal
			m.markDirty()
		}
		m.deleteButton("field:"+e.ID+":"+f.ID, "删除字段", "删除该字段", func() { m.removeField(e.ID, f.ID) })
	})
	return row
}

func (m *Model) dictDetail(t gfx.Theme, d *Dict) {
	ui.Flow().FillWidth().Gap(8).LineGap(8).Items(ui.Center).Children(func() {
		m.detailTextField(&d.DefKey, "字典代码", "字典代码").Width(140)
		m.detailTextField(&d.DefName, "字典名称", "字典名称").Width(140)
		m.detailTextField(&d.Intro, "字典说明", "字典说明").Width(220)
		m.deleteButton("dict:"+d.ID, "删除字典", "删除这个字典", func() { m.removeDict(d.ID) })
	})
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(fmt.Sprintf("%d 个选项", len(d.Items))).FontSize(11).Muted()
		ui.Spacer()
		if ui.Button("新增选项").XSmall().Primary().Clicked() {
			id := d.ID
			ui.After(func() { m.addDictItem(id) })
		}
	})
	if len(d.Items) == 0 {
		ui.Column().FillWidth().Pad(16).Items(ui.Center).Children(func() {
			ui.Text("这个字典还没有选项").FontSize(12).Muted()
		})
		return
	}
	ui.Column().FillWidth().Gap(6).Children(func() {
		for _, it := range d.Items {
			it := it
			ui.Key("pditem:" + it.ID)
			ui.Flow().FillWidth().PadSides(8, 8, 8, 8).Radius(skin.Radius(8)).Border(1, t.Border).Gap(8).LineGap(8).Items(ui.Center).Children(func() {
				m.detailTextField(&it.DefKey, "选项代码", "代码").Width(100)
				m.detailTextField(&it.DefName, "选项名称", "名称").Width(140)
				m.detailTextField(&it.Intro, "选项说明", "说明").Width(200)
				if ui.Checkbox(&it.Enabled, "启用").Changed() {
					m.markDirty()
				}
				m.deleteButton("dictitem:"+d.ID+":"+it.ID, "删除选项", "删除这个选项", func() { m.removeDictItem(d.ID, it.ID) })
			})
		}
	})
}

func (m *Model) domainsDetail(t gfx.Theme) {
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text("域定义").FontSize(14).Bold().Color(t.Foreground)
		ui.Text(fmt.Sprintf("%d 个域", len(m.proj.Domains))).FontSize(11).Muted()
		ui.Spacer()
		if ui.Button("新增域").XSmall().Primary().Clicked() {
			ui.After(func() { m.addDomain() })
		}
	})
	if len(m.proj.Domains) == 0 {
		ui.Column().FillWidth().Pad(16).Items(ui.Center).Children(func() {
			ui.Text("还没有域定义").FontSize(12).Muted()
		})
		return
	}
	ui.Column().FillWidth().Gap(6).Children(func() {
		for _, d := range m.proj.Domains {
			d := d
			ui.Key("pddomain:" + d.ID)
			ui.Flow().FillWidth().PadSides(8, 8, 8, 8).Radius(skin.Radius(8)).Border(1, t.Border).Gap(8).LineGap(8).Items(ui.Center).Children(func() {
				m.detailTextField(&d.DefKey, "域代码", "域代码").Width(120)
				m.detailTextField(&d.DefName, "域名称", "域名称").Width(120)
				typeVal := d.ApplyFor
				if ui.Select(&typeVal, m.typeIDs, m.typeLabel).Label("适用类型").Width(m.typeSelectWidth(t, m.typeLabel, 150)).Changed() {
					d.ApplyFor = typeVal
					m.markDirty()
				}
				m.detailTextField((*string)(&d.Len), "长度", "长度").Width(64)
				m.detailTextField((*string)(&d.Scale), "小数位", "小数位").Width(72)
				m.detailTextField(&d.UiHint, "UI提示", "UI提示").Width(150)
				m.deleteButton("domain:"+d.ID, "删除域", "删除这个域", func() { m.removeDomain(d.ID) })
			})
		}
	})
}

func (m *Model) readOnlyBadge(t gfx.Theme) {
	ui.Text("只读").FontSize(10).Muted().PadX(6).PadY(2).Radius(skin.Radius(9)).Background(t.Muted)
}

func (m *Model) viewDetail(t gfx.Theme, v viewInfo, scroll *detailScroll) {
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(v.DefName).FontSize(14).Bold().Color(t.Foreground)
		ui.Text(v.DefKey).FontSize(12).Muted()
		ui.Spacer()
		m.readOnlyBadge(t)
	})
	if v.Comment != "" {
		ui.Paragraph(v.Comment, 2).FontSize(12).Muted()
	}
	m.fieldListSummary(t, len(v.Fields), v.Fields, "这个多表透视没有字段", scroll)
}

func (m *Model) logicDetail(t gfx.Theme, x logicInfo, scroll *detailScroll) {
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(x.DefName).FontSize(14).Bold().Color(t.Foreground)
		ui.Text(x.DefKey).FontSize(12).Muted()
		ui.Spacer()
		m.readOnlyBadge(t)
	})
	if x.Comment != "" {
		ui.Paragraph(x.Comment, 2).FontSize(12).Muted()
	}
	m.fieldListSummary(t, len(x.Fields), x.Fields, "这个逻辑实体没有字段", scroll)
}

func (m *Model) fieldListSummary(t gfx.Theme, n int, fields []viewFieldInfo, empty string, scroll *detailScroll) {
	if n == 0 {
		ui.Text(empty).FontSize(12).Muted()
		return
	}
	matched := 0
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		// Declare the bound search field first so the count and rows below see
		// the query the user just typed.
		uistyle.ClearAction(ui.TextField(&m.detailFieldQuery, "搜索字段名称", "搜索字段名称…").Small().Width(180), &m.detailFieldQuery)
		for _, f := range fields {
			if m.fieldNameMatches(f.DefKey, f.DefName) {
				matched++
			}
		}
		if strings.TrimSpace(m.detailFieldQuery) != "" {
			ui.Text(fmt.Sprintf("匹配 %d / %d 个字段", matched, n)).FontSize(12).Bold()
		} else {
			ui.Text(fmt.Sprintf("%d 个字段", n)).FontSize(12).Bold()
		}
	})
	if matched == 0 {
		ui.Text("没有匹配的字段").FontSize(12).Muted()
		return
	}
	ui.Column().FillWidth().Gap(4).Children(func() {
		for i, f := range fields {
			if !m.fieldNameMatches(f.DefKey, f.DefName) {
				continue
			}
			f := f
			ui.Key(fmt.Sprintf("pdfields:%d:%s", i, f.DefKey))
			highlighted := m.fieldHighlighted(f.DefKey, f.DefName)
			row := ui.Row().FillWidth().PadSides(8, 8, 8, 8).Radius(skin.Radius(8)).Border(1, t.Border).Gap(8).Items(ui.Center)
			if highlighted {
				row = row.Background(fieldHighlightTint(t)).Border(1, fieldHighlightRing(t))
			}
			row = row.Children(func() {
				code := ui.Text(f.DefKey).FontSize(12).Width(150).Ellipsis()
				name := ui.Text(f.DefName).FontSize(12).Grow(1).Ellipsis()
				if highlighted {
					code.Color(t.Primary).Weight(600)
					name.Color(t.Foreground).Weight(600)
				}
				ui.Text(f.Type).FontSize(11).Muted().Width(90).Ellipsis()
				if f.PrimaryKey {
					ui.Text("PK").FontSize(10).Color(t.Primary).Bold()
				}
				if !f.NotNull {
					ui.Text("可空").FontSize(10).Muted()
				}
			})
			if scroll != nil && scroll.target == nil && highlighted {
				target := row
				scroll.target = &target
			}
		}
	})
}

func (m *Model) diagramDetail(t gfx.Theme, dg diagramInfo) {
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(dg.DefName).FontSize(14).Bold().Color(t.Foreground)
		ui.Text(dg.DefKey).FontSize(12).Muted()
		ui.Spacer()
		m.readOnlyBadge(t)
	})
	if dg.Comment != "" {
		ui.Paragraph(dg.Comment, 2).FontSize(12).Muted()
	}
	ui.Paragraph(fmt.Sprintf("画布包含 %d 个节点；画布数据保持原样，编辑保存不会丢失。", len(dg.Canvas.Cells)), 2).FontSize(12).Muted()
}

// deleteArmWindow is how long a delete button waits for the second press
// before it turns back into its normal label on its own.
const deleteArmWindow = 4 * time.Second

// deleteButton is a delete action: the first press arms it and shows "确认";
// the second removes the item. No dialog interrupts the work, and 撤回 or
// ⌘Z/Ctrl+Z restores what was removed.
func (m *Model) deleteButton(id, label, tip string, remove func()) {
	if m.deleteArmed == id {
		if ui.Button("确认").XSmall().Danger().Tooltip("再点一次删除，" + shortcutKey("Z") + " 可撤回").Clicked() {
			m.deleteArmed = ""
			ui.After(remove)
		}
		return
	}
	if ui.Button(label).XSmall().DangerOutline().Tooltip(tip).Clicked() {
		m.deleteArmed = id
		m.deleteArmedAt = time.Now()
		ui.Canvas().RequestFrameIn(deleteArmWindow)
	}
}
