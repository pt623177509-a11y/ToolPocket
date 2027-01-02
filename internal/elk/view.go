package elk

import (
	"fmt"
	"strconv"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"

	"toolpocket/internal/skin"
	"toolpocket/internal/uistyle"
)

// manageConnectionItem is the last entry of the connection dropdown: choosing
// it opens the connection settings instead of switching connections.
const manageConnectionItem = "管理连接…"

var searchIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(16, 10), gfx.CubicTo(16, 13.31, 13.31, 16, 10, 16),
	gfx.CubicTo(6.69, 16, 4, 13.31, 4, 10), gfx.CubicTo(4, 6.69, 6.69, 4, 10, 4),
	gfx.CubicTo(13.31, 4, 16, 6.69, 16, 10),
	gfx.MoveTo(20, 20), gfx.LineTo(15.2, 15.2),
}}

var closeIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 7), gfx.LineTo(17, 17),
	gfx.MoveTo(17, 7), gfx.LineTo(7, 17),
}}

var editIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(17, 3), gfx.LineTo(21, 7), gfx.LineTo(7, 21), gfx.LineTo(3, 21), gfx.LineTo(3, 17), gfx.ClosePath(),
	gfx.MoveTo(14, 6), gfx.LineTo(18, 10),
}}

var chevronDownIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(6, 9), gfx.LineTo(12, 15), gfx.LineTo(18, 9),
}}

var chevronRightIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(9, 6), gfx.LineTo(15, 12), gfx.LineTo(9, 18),
}}

// treeChevron mirrors Ignite's sidebar chevron button.
func treeChevron(t gfx.Theme, label string, icon gfx.Icon, onClick func()) {
	b := ui.ButtonBase(label).Size(16, 16).Shrink(0).Radius(skin.Radius(4)).Center().Tooltip(label).
		Hover(ui.Look{}.Background(t.Hover))
	b.Children(func() {
		ui.Icon(icon).Size(12, 12).Color(t.Foreground)
	})
	if b.Clicked() {
		ui.After(onClick)
	}
}

func isDarkTheme(t gfx.Theme) bool { return t.Background.Red < 0.5 }

func accentSoft(t gfx.Theme, alpha float32) gfx.Color { return skin.AccentSoft(isDarkTheme(t), alpha) }

const timeColWidth float32 = 200

func islandCard(t gfx.Theme) ui.Box {
	return ui.Column().Radius(skin.IslandRadius()).Border(1, t.Border).Background(t.Card).Shadow(skin.Shadow()).Clip()
}

// View paints the Elk log explorer page. It is called by ToolPocket's page
// function while the Elk tab is active.
func (m *Model) View() {
	m.Activate()
	t := *ui.PageTheme()
	ui.Column().Grow(1).FillWidth().Background(t.Background).Pad(skin.IslandPad()).Children(func() {
		if len(m.cfg.Connections) == 0 {
			m.setupCard(t)
			return
		}
		ui.Row().Grow(1).FillWidth().Gap(skin.IslandGap()).Children(func() {
			m.sidebar(t)
			ui.Column().Grow(1).Shrink(1).FillHeight().Gap(skin.IslandGap()).Children(func() {
				m.queryCard(t)
				ui.Row().Grow(1).FillWidth().Gap(skin.IslandGap()).Children(func() {
					m.resultsCard(t)
					if m.selectedHit >= 0 && m.selectedHit < len(m.hits) {
						m.detailPane(t, m.hits[m.selectedHit])
					}
				})
			})
		})
	})
	m.settingsModal()
	m.viewEditorModal()
	m.renameGroupModal()
	if m.tray != nil {
		m.tray.SettingsDialog(*ui.PageTheme())
	}
}

// sidebar holds the whole left column: the top bar (title, connection switcher
// with the settings entry, refresh, status), the data view filter and the
// grouped index list whose width follows the names.
func (m *Model) sidebar(t gfx.Theme) {
	m.dragTargets = map[gfx.ID]dragItem{}
	islandCard(t).Width(m.autoSidebarWidth()).Shrink(0).FillHeight().Children(func() {
		ui.Row().FillWidth().Height(38).PadLeft(12).PadRight(10).Gap(6).Items(ui.Center).Children(func() {
			ui.Text("Elk").FontSize(13).Bold().Shrink(0)
			choices := append(m.cfg.ConnNames(), manageConnectionItem)
			prev := m.connected
			sel := ui.Select(&m.activeConn, choices, nil).Grow(1).Label("ELK 连接")
			if sel.Changed() {
				choice := m.activeConn
				if choice == manageConnectionItem {
					ui.After(func() {
						m.activeConn = m.connected
						m.OpenSettings()
					})
				} else if choice != prev {
					ui.After(func() { m.SwitchConnection(choice) })
				}
			}
			if ui.Button("刷新").XSmall().Outline().Disabled(m.client == nil || m.viewsLoad).Clicked() {
				ui.After(func() { m.Refresh() })
			}
			if m.tray != nil {
				m.tray.GearButton(t)
			}
		})
		ui.Column().FillWidth().PadSides(0, 12, 8, 12).Gap(4).Children(func() {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				label := "未连接"
				color := t.MutedForeground
				if m.connErr != "" {
					label = "连接失败"
					color = t.Danger
				} else if m.version != "" {
					label = "Kibana " + m.version
					color = t.Success
				}
				ui.Text(label).FontSize(11).Color(color).Shrink(0)
				if m.status != "" {
					ui.Text(m.status).FontSize(11).Muted().Grow(1).Ellipsis()
				}
			})
			if m.connErr != "" {
				ui.Text(m.connErr).FontSize(11).Color(t.Danger).MaxLines(2)
			}
		})
		ui.Divider()
		groups := m.GroupedViews()
		count := 0
		for _, g := range groups {
			count += len(g.Views)
		}
		ui.Row().FillWidth().PadSides(12, 10, 4, 12).Gap(6).Items(ui.Center).Children(func() {
			ui.Text("数据视图").FontSize(11).Bold().Color(t.MutedForeground)
			ui.Spacer()
			if m.viewsLoad {
				ui.Spinner()
			} else {
				ui.Text(fmt.Sprintf("%d", count)).FontSize(10).Muted()
			}
		})
		ui.Row().FillWidth().PadSides(0, 10, 8, 10).Children(func() {
			field := ui.TextField(&m.viewQuery, "筛选数据视图", "筛选数据视图").Small().Icon(searchIcon).Grow(1)
			_, _ = uistyle.ClearAction(field, &m.viewQuery)
		})
		ui.Divider()
		if m.viewsErr != "" {
			ui.Text(m.viewsErr).FontSize(11).Color(t.Danger).Pad(10)
		} else if len(groups) == 0 && !m.viewsLoad && !m.fieldsLoad {
			ui.Text("没有匹配的数据视图").FontSize(11).Muted().Pad(10)
		} else {
			ui.Scroll().Grow(1).FillWidth().PadY(4).Children(func() {
				for _, g := range groups {
					// Every group gets its header, including 未定义, even when
					// it is the only group (nothing matched a project).
					m.groupRow(t, g)
					if !m.groupOpen(g.Key) {
						continue
					}
					for i, v := range g.Views {
						m.viewRow(t, v, g.Key, i < len(g.Views)-1)
					}
				}
			})
		}
	})
}

// autoSidebarWidth sizes the sidebar from the longest visible index/group
// name so names are not cut off; it grows and shrinks with the content.
func (m *Model) autoSidebarWidth() float32 {
	groups := m.GroupedViews()
	groupStyle := gfx.TextStyle{Size: 13, Weight: 600}
	nameStyle := gfx.TextStyle{Size: 13}
	countStyle := gfx.TextStyle{Size: 11}
	canvas := ui.Canvas()
	width := float32(270) // top bar: Elk + connection select + refresh/gear
	for _, g := range groups {
		// row margin 12 + row pad 14 + chevron 16 + gaps 8 + count
		w := float32(50) + canvas.TextWidthStyle(g.Name, groupStyle) + canvas.TextWidthStyle(strconv.Itoa(len(g.Views)), countStyle)
		if w > width {
			width = w
		}
		for _, v := range g.Views {
			// row margin 12 + left indent 34 + right pad 8 (hierarchy line sits under the group name text, 26)
			w := float32(54) + canvas.TextWidthStyle(m.DisplayName(v), nameStyle)
			if w > width {
				width = w
			}
		}
	}
	if width > 420 {
		width = 420
	}
	return float32(int(width + 0.999))
}

// dragInsertAfter reports whether the insertion line goes under the target:
// dragging downward inserts after, dragging upward inserts before.
func (m *Model) dragInsertAfter(src, dst dragItem) bool {
	if src.kind == "group" {
		keys := m.orderedGroupKeys()
		srcIdx, dstIdx := -1, -1
		for i, k := range keys {
			if k == src.group {
				srcIdx = i
			}
			if k == dst.group {
				dstIdx = i
			}
		}
		return srcIdx >= 0 && dstIdx >= 0 && srcIdx < dstIdx
	}
	if dst.kind == "group" {
		return true
	}
	flatSrc, flatDst, flat := -1, -1, 0
	for _, g := range m.orderedGroupKeys() {
		for _, t := range m.orderedTitlesForGroup(g) {
			if t == src.title {
				flatSrc = flat
			}
			if t == dst.title {
				flatDst = flat
			}
			flat++
		}
	}
	return flatSrc >= 0 && flatDst >= 0 && flatSrc < flatDst
}

// groupRow follows Ignite's sidebar project row: a chevron button, a 13px
// name, a muted count, a soft card with hover/selected background and a
// right-click menu to rename the group.
func (m *Model) groupRow(t gfx.Theme, g ViewGroup) {
	collapsed := !m.groupOpen(g.Key)
	chevron, arrowLabel := chevronDownIcon, "折叠分组 "+g.Name
	if collapsed {
		chevron, arrowLabel = chevronRightIcon, "展开分组 "+g.Name
	}
	selected := false
	if m.detail.Title != "" {
		selected = m.GroupDisplay(m.GroupKey(DataView{Title: m.detail.Title})) == g.Name
	}
	bg := t.Card
	if selected {
		bg = t.Selection
	}
	ui.Key("elkgroup:" + g.Key)
	key := g.Key
	pid := ui.ID()
	item := dragItem{kind: "group", group: g.Key}
	m.dragTargets[pid] = item
	row := ui.Row().FillWidth().PadY(6).PadLeft(6).PadRight(8).Gap(4).Items(ui.Center).
		Radius(skin.Radius(6)).MarginX(6).Background(bg).Hit(pid, "分组 "+g.Name).Children(func() {
		treeChevron(t, arrowLabel, chevron, func() { m.ToggleGroup(key) })
		ui.Text(g.Name).FontSize(13).Grow(1).Ellipsis()
		ui.Text(strconv.Itoa(len(g.Views))).FontSize(11).Muted()
	})
	dragging := m.drag.Dragging()
	if !selected && !(dragging && m.drag.Target() == pid) {
		row = row.Hover(ui.Look{}.Background(t.Hover))
	}
	row = row.DragSource(&m.drag).DropTarget(&m.drag, m.canDropDrag, m.dropDrag)
	if dragging && m.drag.Source() == pid {
		row = row.Opacity(uistyle.DragSourceOpacity)
	}
	if dragging && m.drag.Target() == pid {
		if src, ok := m.dragTargets[m.drag.Source()]; ok {
			after := true // a view dropped on a group header goes to its end
			if src.kind == "group" {
				after = m.dragInsertAfter(src, item)
			}
			row = row.DrawOver(func(d *ui.DrawContext) { uistyle.DrawInsertionLine(d, after) })
		}
	}
	if row.Clicked() {
		ui.After(func() { m.ToggleGroup(key) })
	}
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		if menu.Item("重命名分组…").Disabled(g.Key == "").Clicked() {
			ui.After(func() { m.OpenRenameGroup(key) })
		}
		if menu.Item("折叠/展开分组").Clicked() {
			ui.After(func() { m.ToggleGroup(key) })
		}
	})
}

// viewRow follows Pdma's middle-pane row: a 13px name, an accent-tinted
// selection with the accent text and weight, and a lighter hover.
func (m *Model) viewRow(t gfx.Theme, v DataView, groupKey string, continues bool) {
	active := m.detail.ID == v.ID
	bg := gfx.Color{}
	if active {
		bg = t.Selection
	}
	ui.Key("elkview:" + v.ID)
	vid := ui.ID()
	drag := dragItem{kind: "view", group: groupKey, title: v.Title}
	m.dragTargets[vid] = drag
	row := ui.Row().FillWidth().PadY(6).PadLeft(34).PadRight(8).Gap(8).Items(ui.Center).
		Radius(skin.Radius(6)).MarginX(6).Background(bg).Hit(vid, "数据视图 "+v.Title).
		Draw(func(d *ui.DrawContext) {
			// Like Ignite's folder rows: a vertical guide under the group's
			// name text marks which group the view belongs to; the last view
			// ends in a rounded elbow.
			uistyle.TreeGuide(d, d.Rect.X+26, d.Rect.X+32, continues, t.Border)
		}).Children(func() {
		ui.Text(m.DisplayName(v)).FontSize(13).Grow(1).Ellipsis()
	})
	dragging := m.drag.Dragging()
	targeted := dragging && m.drag.Target() == vid
	if !active && !targeted {
		row = row.Hover(ui.Look{}.Background(t.Hover))
	}
	row = row.DragSource(&m.drag).DropTarget(&m.drag, m.canDropDrag, m.dropDrag)
	if dragging && m.drag.Source() == vid {
		row = row.Opacity(uistyle.DragSourceOpacity)
	}
	if dragging && m.drag.Target() == vid {
		if src, ok := m.dragTargets[m.drag.Source()]; ok && src.kind == "view" {
			after := m.dragInsertAfter(src, drag)
			row = row.DrawOver(func(d *ui.DrawContext) { uistyle.DrawInsertionLine(d, after) })
		}
	}
	if row.Clicked() {
		id := v.ID
		ui.After(func() { m.SelectView(id) })
	}
	item := v
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		if menu.Item("编辑备注与分组…").Clicked() {
			ui.After(func() { m.OpenViewEditor(item) })
		}
	})
}

func (m *Model) queryCard(t gfx.Theme) {
	islandCard(t).FillWidth().Pad(10).Gap(8).Children(func() {
		// Row 1: which data view, the keyword search box (defaults to message,
		// supports field:value), the time range and the search button.
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			if m.fieldsLoad {
				ui.Spinner()
			}
			placeholder := "关键字搜索（默认 " + m.queryField + " 字段，支持 field:value）"
			box := ui.TextField(&m.queryText, "搜索内容", placeholder).Small().Icon(searchIcon).Grow(1)
			box, cleared := uistyle.ClearAction(box, &m.queryText)
			if box.Submitted() || cleared {
				ui.After(func() { m.Search() })
			}
			if ui.Select(&m.timeRange, timeRanges, timeRangeLabel).Width(150).Label("时间范围").Changed() {
				ui.After(func() { m.Search() })
			}
			if ui.Button("搜索").Primary().Small().Clicked() {
				ui.After(func() { m.Search() })
			}
		})
		// Row 2: the applied filters as chips in a quiet strip, each with an
		// on/off checkbox, edit and remove, and "save as default" at the end.
		ui.Row().FillWidth().Pad(6).Radius(skin.Radius(8)).Background(t.Muted.WithAlpha(0.35)).Gap(6).Items(ui.Center).Children(func() {
			// Around-documents mode adds one removable item here: the table is
			// showing the surrounding window; cancel restores the old list.
			if m.aroundMode {
				ui.Key("elkaround")
				ui.Row().PadSides(8, 4, 4, 8).Radius(skin.Radius(8)).Border(1, t.Primary.WithAlpha(0.45)).
					Background(accentSoft(t, 0.12)).Gap(4).Items(ui.Center).Children(func() {
					ui.Text("周围文档").FontSize(11).Bold().Color(t.Primary).Shrink(0)
					ui.Text("前后各").FontSize(11).Color(t.Foreground).Shrink(0)
					field := ui.TextField(&m.aroundCountText, "前后条数", "5").Small().Width(58)
					if field.Submitted() {
						text := m.aroundCountText
						ui.After(func() { m.SetAroundCount(text) })
					}
					ui.Text("条").FontSize(11).Color(t.Foreground).Shrink(0)
					if ui.Button("刷新周围").XSmall().Ghost().Clicked() {
						text := m.aroundCountText
						ui.After(func() { m.SetAroundCount(text) })
					}
					if ui.Button("取消周围文档").XSmall().Ghost().Clicked() {
						ui.After(func() { m.CancelAround() })
					}
				})
				ui.Text("周围文档不应用搜索过滤条件").FontSize(11).Muted().Grow(1).Ellipsis()
				return
			}
			ui.Text("过滤").FontSize(11).Color(t.MutedForeground).Shrink(0)
			for i, f := range m.filters {
				label := filterText(f)
				bg, color := accentSoft(t, 0.14), t.Foreground
				if f.Disabled {
					bg, color = t.Muted, t.MutedForeground
				}
				ui.Key("elkfilter:" + strconv.Itoa(i))
				// The 1px padding keeps the edit outline clear of the buttons' own backgrounds.
				chip := ui.Row().Pad(1).Radius(skin.Radius(8)).Background(bg).Gap(4).Items(ui.Center)
				if i == m.editFilter {
					chip = chip.Stroke(1, t.Primary)
				}
				chip.Children(func() {
					enabled := !f.Disabled
					if ui.Checkbox(&enabled, label).FontSize(11).Color(color).HitExact().Changed() {
						m.filters[i].Disabled = !enabled
						ui.After(m.Search)
					}
					if ui.Button("编辑过滤 " + label).XSmall().Ghost().Icon(editIcon).IconOnly().Clicked() {
						ui.After(func() { m.EditFilter(i) })
					}
					if ui.Button("移除过滤 " + label).XSmall().Ghost().Icon(closeIcon).IconOnly().Clicked() {
						ui.After(func() { m.RemoveFilter(i) })
					}
				})
			}
			if len(m.filters) > 0 {
				if ui.Button("清空过滤").XSmall().Ghost().Clicked() {
					ui.After(func() { m.ClearFilters() })
				}
			} else {
				ui.Text("暂无过滤条件").FontSize(11).Color(t.MutedForeground)
			}
			ui.Spacer()
			if ui.Button("保存为默认").XSmall().Ghost().Disabled(m.detail.Title == "").Clicked() {
				ui.After(func() { m.SaveAsDefault() })
			}
		})
		// Row 3: the filter builder, always open; it adds a filter, or edits
		// the one whose edit button was pressed. The field picker filters as
		// you type.
		ui.Row().FillWidth().Pad(6).Radius(skin.Radius(8)).Background(t.Muted.WithAlpha(0.25)).Gap(6).Items(ui.Center).Children(func() {
			ui.Combobox(&m.draftField, m.DraftFieldNames(), nil, "过滤字段").
				Width(220).Empty("没有匹配的字段")
			ui.Select(&m.draftOp, filterOps, filterOpLabel).Width(110).Label("过滤条件")
			if m.draftOp == "exists" {
				ui.Spacer()
			} else {
				ui.TextField(&m.draftValue, "过滤值", "过滤值").Small().Grow(1)
			}
			f := Filter{Field: m.draftField, Op: m.draftOp, Value: m.draftValue}
			if m.editFilter >= 0 {
				if ui.Button("取消").Small().Outline().Clicked() {
					ui.After(m.CancelEditFilter)
				}
				if ui.Button("保存修改").Small().Primary().Clicked() {
					i := m.editFilter
					ui.After(func() { m.UpdateFilter(i, f) })
				}
			} else if ui.Button("添加").Small().Primary().Clicked() {
				ui.After(func() {
					if m.AddFilter(f) {
						m.draftValue = ""
					}
				})
			}
		})
	})
}

func (m *Model) resultsCard(t gfx.Theme) {
	islandCard(t).Grow(1).Shrink(1).FillHeight().Children(func() {
		ui.Row().FillWidth().PadSides(12, 10, 8, 12).Gap(8).Items(ui.Center).Children(func() {
			if m.loading || m.aroundLoading {
				ui.Spinner()
			}
			if m.aroundMode {
				before, after := m.aroundCenter, len(m.hits)-m.aroundCenter-1
				if before < 0 {
					before = 0
				}
				if after < 0 {
					after = 0
				}
				ui.Text("周围文档").FontSize(12).Bold().Color(t.Primary)
				ui.Text(fmt.Sprintf("前 %d 条 · 后 %d 条（共 %d 条，含当前）", before, after, len(m.hits))).FontSize(11).Color(t.MutedForeground)
				ui.Text(fmt.Sprintf("耗时 %d ms", m.took)).FontSize(11).Color(t.MutedForeground)
				ui.Text("右键日志查看详情/取消周围文档").FontSize(11).Color(t.MutedForeground)
				if m.aroundErr != "" {
					ui.Text(m.aroundErr).FontSize(11).Color(t.Danger).Grow(1).MaxLines(2)
					if ui.Button("重试周围").XSmall().Outline().Clicked() {
						text := m.aroundCountText
						ui.After(func() { m.SetAroundCount(text) })
					}
				} else {
					ui.Spacer()
				}
			} else if m.searchErr != "" {
				ui.Text(m.searchErr).FontSize(11).Color(t.Danger).Grow(1).MaxLines(2)
				if ui.Button("重试").XSmall().Outline().Clicked() {
					ui.After(func() { m.Search() })
				}
			} else if m.searched {
				total := fmt.Sprintf("%d 条", m.total)
				if m.relation == "gte" {
					total = fmt.Sprintf("%d+ 条", m.total)
				}
				ui.Text(total).FontSize(12).Bold().Color(t.Foreground)
				if len(m.hits) > 0 {
					start := m.page*m.pageSize + 1
					end := m.page*m.pageSize + len(m.hits)
					ui.Text(fmt.Sprintf("第 %d–%d 条", start, end)).FontSize(11).Color(t.MutedForeground)
				}
				ui.Text(fmt.Sprintf("耗时 %d ms", m.took)).FontSize(11).Color(t.MutedForeground)
				ui.Text("字段 " + m.queryField).FontSize(11).Color(t.MutedForeground)
				ui.Text("右键日志查看详情/周围文档").FontSize(11).Color(t.MutedForeground)
				ui.Spacer()
				if ui.Button("上一页").XSmall().Outline().Disabled(m.page <= 0 || m.loading).Clicked() {
					ui.After(func() { m.PrevPage() })
				}
				ui.Text(fmt.Sprintf("第 %d 页", m.page+1)).FontSize(11).Color(t.MutedForeground)
				if ui.Button("下一页").XSmall().Outline().Disabled(m.loading || !m.hasNext()).Clicked() {
					ui.After(func() { m.NextPage() })
				}
			} else {
				ui.Text("输入关键字后回车或点击搜索").FontSize(11).Color(t.MutedForeground).Grow(1)
			}
		})
		if !m.aroundMode && m.aroundErr != "" {
			ui.Row().FillWidth().PadSides(12, 8, 6, 12).Gap(8).Items(ui.Center).Children(func() {
				ui.Text("查看周围文档失败：" + m.aroundErr).FontSize(11).Color(t.Danger).Grow(1).MaxLines(2)
				if ui.Button("重试周围").XSmall().Outline().Clicked() {
					text := m.aroundCountText
					ui.After(func() { m.SetAroundCount(text) })
				}
			})
		}
		ui.Divider()
		// Table header: two cells (time, message) with a drawn column separator.
		ui.Row().FillWidth().Height(30).Background(t.Muted.WithAlpha(0.35)).Children(func() {
			ui.Column().Width(timeColWidth).Shrink(0).FillHeight().Justify(ui.Center).PadLeft(10).Children(func() {
				ui.Text("时间").FontSize(11).Bold().Color(t.MutedForeground)
			})
			ui.Column().Width(1).Shrink(0).FillHeight().Background(t.Border)
			ui.Column().Grow(1).FillHeight().Justify(ui.Center).PadLeft(10).Children(func() {
				ui.Text("message").FontSize(11).Bold().Color(t.MutedForeground)
			})
		})
		ui.Divider()
		if len(m.hits) == 0 {
			msg := "暂无日志"
			switch {
			case m.searchErr != "":
				msg = "查询失败，请查看上方错误信息后重试"
			case m.loading:
				msg = "正在查询…"
			case !m.searched:
				msg = "点击搜索开始查询"
			}
			ui.Text(msg).FontSize(12).Color(t.MutedForeground).Pad(16)
			return
		}
		m.hitList.Label = func(i int) string {
			if i < 0 || i >= len(m.hits) {
				return ""
			}
			return "日志 " + m.hits[i].ID
		}
		m.hitList.NoTypeahead = true
		ui.List(&m.hitList, len(m.hits), func(row ui.ListRow) {
			m.resultRow(t, row)
		}).Label("日志列表").Grow(1)
		if m.hitList.Changed() {
			if sel := m.hitList.Selected(); sel >= 0 && sel < len(m.hits) {
				ui.After(func() { m.SelectHit(sel) })
			}
		}
	})
}

// resultRow is one table row: a time cell and a message cell, separated by a
// real drawn column border. The message cell is selectable text; right-click
// (on either cell) opens the detail / around-documents menu.
func (m *Model) resultRow(t gfx.Theme, row ui.ListRow) {
	i := row.Index
	if i < 0 || i >= len(m.hits) {
		return
	}
	h := m.hits[i]
	selected := m.selectedHit == i
	center := m.aroundMode && i == m.aroundCenter
	bg := gfx.Color{}
	switch {
	case center:
		bg = accentSoft(t, 0.16)
	case selected:
		bg = accentSoft(t, 0.10)
	}
	timeText := hitTime(h.Timestamp)
	if i < len(m.hitTimes) {
		timeText = m.hitTimes[i]
	}
	row.Element.FillWidth().Background(bg).Hover(ui.Look{}.Background(t.Hover)).Children(func() {
		ui.Column().Width(timeColWidth).Shrink(0).PadSides(8, 10, 6, 12).Justify(ui.Center).Children(func() {
			if center {
				ui.Row().Gap(4).Items(ui.Center).Children(func() {
					ui.Text("▶").FontSize(10).Color(t.Primary).Shrink(0)
					ui.Text(timeText).FontSize(12).Mono().Weight(600).Color(t.Primary).Ellipsis()
				})
			} else {
				ui.Text(timeText).FontSize(12).Mono().Color(t.MutedForeground).Ellipsis()
			}
		})
		ui.Column().Width(1).Shrink(0).FillHeight().Background(t.Border)
		if i < len(m.rowViews) {
			idx := i
			msg := rowMessage(h)
			if i < len(m.hitMessages) {
				msg = m.hitMessages[i]
			}
			var ranges [][2]int
			precomputed := i < len(m.hitRanges)
			if precomputed {
				ranges = m.hitRanges[i]
			}
			terms := m.highlightTerms
			m.rowViews[i].Declare(textview.Spec{
				Label:      "日志内容 " + h.ID,
				Source:     textview.Strings{msg},
				Wrap:       true,
				Font:       gfx.TextStyle{Size: 12, Color: t.Foreground},
				LineHeight: 19,
				PadX:       10,
				PadY:       6,
				Selection:  accentSoft(t, 0.24),
				Menu:       func(menu *ui.MenuItems) { m.hitMenu(menu, idx) },
				Spans: func(_ int, text string, dst []textview.Span) []textview.Span {
					if precomputed {
						return highlightSpansForRanges(t, ranges, dst)
					}
					return highlightSpans(t, terms, text, dst)
				},
			}).Grow(1).MinWidth(0)
		}
	})
	ui.ContextMenu(row.Element, func(menu *ui.MenuItems) { m.hitMenu(menu, i) })
	row.Element.DrawOver(func(d *ui.DrawContext) {
		if d.Rect.Height < 1 {
			return
		}
		d.Canvas.Fill(gfx.Rect{X: d.Rect.X, Y: d.Rect.Y + d.Rect.Height - 1, Width: d.Rect.Width, Height: 1}, t.Border)
	})
}

// hitMenu fills the right-click menu of one result row.
func (m *Model) hitMenu(menu *ui.MenuItems, n int) {
	if n < 0 || n >= len(m.hits) {
		return
	}
	if menu.Item("查看日志详情").Clicked() {
		ui.After(func() { m.SelectHit(n) })
	}
	if menu.Item("查看周围文档").Clicked() {
		ui.After(func() { m.OpenAround(n) })
	}
	if menu.Item("复制日志内容").Clicked() {
		ui.After(func() {
			if app.SetClipboardText(hitMessage(m.hits[n])) == nil {
				m.status = "已复制日志内容"
			}
		})
	}
	if m.aroundMode {
		menu.Separator()
		if menu.Item("取消周围文档（恢复列表）").Clicked() {
			ui.After(func() { m.CancelAround() })
		}
	}
}

func (m *Model) detailPane(t gfx.Theme, h Hit) {
	islandCard(t).Width(400).Shrink(0).FillHeight().Children(func() {
		ui.Row().FillWidth().PadSides(12, 8, 8, 12).Gap(6).Items(ui.Center).Children(func() {
			ui.Text("日志详情").FontSize(12).Bold().Grow(1)
			if ui.Button("复制 JSON").XSmall().Outline().Clicked() {
				raw := HitJSON(h)
				ui.After(func() {
					if err := app.SetClipboardText(raw); err == nil {
						m.status = "已复制日志 JSON"
					} else {
						m.status = "复制失败: " + err.Error()
					}
				})
			}
			if ui.Button("关闭详情").XSmall().Ghost().Clicked() {
				ui.After(func() { m.SelectHit(-1) })
			}
		})
		ui.Divider()
		// Selectable read-only text: drag to select (double-click a word,
		// triple-click a line), Cmd/Ctrl+C to copy, Cmd/Ctrl+A for all.
		terms := m.highlightTerms
		m.detailText.Declare(textview.Spec{
			Label:      "日志内容",
			Source:     textview.Strings(hitDetailLines(h)),
			Scroll:     true,
			Wrap:       true,
			Font:       gfx.TextStyle{Size: 12, Color: t.Foreground},
			LineHeight: 19,
			PadX:       12,
			PadY:       10,
			Selection:  accentSoft(t, 0.24),
			Spans: func(_ int, text string, dst []textview.Span) []textview.Span {
				return highlightSpans(t, terms, text, dst)
			},
		}).Grow(1).FillWidth()
	})
}

func (m *Model) setupCard(t gfx.Theme) {
	ui.Column().Grow(1).FillWidth().Radius(skin.IslandRadius()).Border(1, t.Border).Background(t.Card).Shadow(skin.Shadow()).
		Center().Gap(10).Pad(24).Children(func() {
		ui.Text("尚未配置 ELK 连接").FontSize(15).Bold()
		ui.Text("连接地址、账号和默认查询保存在 iCloud 配置文件：" + m.cfgPath).FontSize(12).Muted()
		ui.Text("默认搜索字段为 message，可在设置中新增或切换多个 ELK 连接。").FontSize(12).Muted()
		if ui.Button("ELK 设置").Primary().Clicked() {
			m.OpenSettings()
		}
	})
}

func (m *Model) settingsModal() {
	if !m.showSettings {
		return
	}
	ui.Modal(&m.showSettings, "ELK 设置", ui.ModalSpec{Width: 520}, func() {
		ui.Column().Gap(10).Children(func() {
			ui.Text("连接与默认查询保存在 iCloud 配置文件中，密码按 PasswordEncryptUtil 的 SM4 方式加密保存：").FontSize(11).Muted()
			ui.Text(m.cfgPath).FontSize(10).Muted().Ellipsis()
			ui.Row().FillWidth().Gap(6).Items(ui.End).Children(func() {
				idxs := make([]int, len(m.editConns))
				for i := range idxs {
					idxs[i] = i
				}
				prevIdx := m.editConnIdx
				sel := ui.Select(&m.editConnIdx, idxs, func(i int) string {
					if i >= 0 && i < len(m.editConns) {
						return m.editConns[i].Name
					}
					return ""
				}).Grow(1).Label("编辑连接")
				if sel.Changed() && m.editConnIdx != prevIdx {
					newIdx := m.editConnIdx
					ui.After(func() { m.SelectEditConn(prevIdx, newIdx) })
				}
				if ui.Button("新增连接").Outline().Small().Clicked() {
					ui.After(func() { m.AddEditConn() })
				}
				if ui.Button("删除连接").Outline().Small().Disabled(len(m.editConns) <= 1).Clicked() {
					ui.After(func() { m.RemoveEditConn() })
				}
			})
			ui.TextField(&m.setConnName, "连接名称", "名称")
			ui.TextField(&m.setURL, "Kibana 地址", "https://host:5601")
			ui.TextField(&m.setUser, "用户名", "用户名")
			ui.TextField(&m.setPass, "密码", "密码").Secure()
			ui.TextField(&m.setField, "默认搜索字段", "message")
			ui.Select(&m.setTimeRange, timeRanges, timeRangeLabel).Width(220).Label("默认时间范围")
			if m.setErr != "" {
				ui.Text(m.setErr).FontSize(11).Color(gfx.RGBA(220, 38, 38, 1))
			}
		})
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.showSettings = false
		}
		if ui.Button("保存并连接").Primary().Clicked() {
			m.SaveSettings()
		}
	})
}

func (m *Model) renameGroupModal() {
	if !m.renameGroupOpen {
		return
	}
	t := *ui.PageTheme()
	ui.Modal(&m.renameGroupOpen, "重命名分组", ui.ModalSpec{Width: 420}, func() {
		ui.Column().Gap(10).Children(func() {
			ui.Text("原分组：" + m.renameGroupOld).FontSize(11).Color(t.MutedForeground)
			field := ui.TextField(&m.renameGroupName, "分组名称", "分组名称").AutoFocus()
			if field.Submitted() {
				ui.After(func() { m.SaveRenameGroup() })
			}
			ui.Text("重命名会应用到该分组下的所有索引，并保存到 elk.json。").FontSize(11).Muted()
			if m.renameGroupErr != "" {
				ui.Text(m.renameGroupErr).FontSize(11).Color(t.Danger)
			}
		})
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.renameGroupOpen = false
		}
		if ui.Button("保存").Primary().Clicked() {
			m.SaveRenameGroup()
		}
	})
}

func (m *Model) viewEditorModal() {
	if !m.noteOpen {
		return
	}
	ui.Modal(&m.noteOpen, "索引备注与分组", ui.ModalSpec{Width: 460}, func() {
		ui.Column().Gap(10).Children(func() {
			ui.Text("索引").FontSize(11).Muted()
			ui.Text(m.noteTitle).FontSize(12).Mono()
			ui.TextField(&m.noteText, "备注名称", "留空则显示索引名称").AutoFocus()
			box := ui.Combobox(&m.noteGroup, m.GroupChoices(m.noteGroup), nil, "分组").
				FillWidth().Clearable().Empty("没有匹配的分组，可回车新建").Creatable("新建分组：")
			if name, ok := box.Created(); ok {
				ui.After(func() { m.noteGroup = name })
			}
			ui.Text("默认显示备注名称，没有备注显示索引名称。分组栏显示当前生效的分组（手动分组或按 spring.application.name 自动匹配的项目目录）；留空保存后回到自动分组，匹配不到的归入「未定义」。").FontSize(11).Muted()
			if m.noteErr != "" {
				ui.Text(m.noteErr).FontSize(11).Color(gfx.RGBA(220, 38, 38, 1))
			}
		})
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.noteOpen = false
		}
		if ui.Button("保存").Primary().Clicked() {
			m.SaveViewEditor()
		}
	})
}
