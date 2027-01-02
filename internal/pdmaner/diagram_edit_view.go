package pdmaner

import (
	"fmt"
	"math"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
)

func (m *Model) selectDiagramCell(kind, id string) {
	m.diagSelKind, m.diagSelID = kind, id
}

func (m *Model) clearDiagramSelection() {
	m.diagSelKind, m.diagSelID = "", ""
}

func stringIn(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// diagramFieldOptions lists the fields of a table node as select options:
// the ids and a display label for each.
func (m *Model) diagramFieldOptions(dg *diagramInfo, cellID string) (ids []string, labels map[string]string) {
	labels = map[string]string{}
	sc := m.diagramScene(dg)
	for i := range sc.tables {
		tb := &sc.tables[i]
		if tb.cellID != cellID {
			continue
		}
		for _, f := range tb.fields {
			ids = append(ids, f.ID)
			label := titleOf(f.Key, f.ID)
			if strings.TrimSpace(f.Name) != "" {
				label += " · " + f.Name
			}
			labels[f.ID] = label
		}
		return ids, labels
	}
	return nil, labels
}

// defaultDiagramField picks the field a new relation starts on: the primary
// key when the table has one, else its first drawn field.
func (m *Model) defaultDiagramField(dg *diagramInfo, cellID string) string {
	sc := m.diagramScene(dg)
	for i := range sc.tables {
		tb := &sc.tables[i]
		if tb.cellID != cellID {
			continue
		}
		for _, f := range tb.fields {
			if f.PK {
				return f.ID
			}
		}
		if len(tb.fields) > 0 {
			return tb.fields[0].ID
		}
	}
	return ""
}

// openDiagramRelationModal prepares the add-relation dialog with sensible
// defaults: the first two tables on the canvas and their primary keys.
func (m *Model) openDiagramRelationModal(dg *diagramInfo) {
	sc := m.diagramScene(dg)
	m.diagRelOpen = true
	m.diagRelErr = ""
	m.diagRelType = "1:n"
	m.diagRelSrc, m.diagRelDst = "", ""
	m.diagRelSrcField, m.diagRelDstField = "", ""
	if len(sc.tables) > 0 {
		m.diagRelSrc = sc.tables[0].cellID
		m.diagRelSrcField = m.defaultDiagramField(dg, m.diagRelSrc)
		m.diagRelDst = sc.tables[0].cellID
		if len(sc.tables) > 1 {
			m.diagRelDst = sc.tables[1].cellID
		}
		m.diagRelDstField = m.defaultDiagramField(dg, m.diagRelDst)
	}
}

func (m *Model) diagramRelationValid(srcCell, srcField, dstCell, dstField string) bool {
	if srcCell == "" || dstCell == "" || srcField == "" || dstField == "" {
		return false
	}
	src, okS := m.diagramFieldOptions(m.diagramByID(m.diagView.id), srcCell)
	dst, okD := m.diagramFieldOptions(m.diagramByID(m.diagView.id), dstCell)
	return okS != nil && okD != nil && stringIn(src, srcField) && stringIn(dst, dstField)
}

// diagramDetail paints one relationship diagram: editable name, code and
// comment above the zoom/edit toolbar and the pannable, zoomable canvas.
func (m *Model) diagramDetail(t gfx.Theme, dg *diagramInfo) {
	if m.diagView.id != dg.ID {
		m.diagView.reset(dg.ID)
		m.clearDiagramSelection()
		m.diagAddOpen, m.diagRelOpen = false, false
		m.diagAddQuery, m.diagRelErr = "", ""
	}
	sc := m.diagramScene(dg)
	if m.diagView.zoom <= 0 && m.diagView.rect.Width > 0 && m.diagView.rect.Height > 0 {
		m.diagView.applyFit(sc, m.diagView.rect)
	}
	ui.Column().Grow(1).FillWidth().PadSides(16, 8, 12, 8).Gap(8).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text("名称").FontSize(11).Muted()
			m.detailTextField(&dg.DefName, "关系图名称", "关系图名称").Grow(1).Basis(0)
			ui.Text("代码").FontSize(11).Muted()
			m.detailTextField(&dg.DefKey, "关系图代码", "关系图代码").Grow(1).Basis(0)
			ui.Spacer()
			m.deleteButton("diagram:"+dg.ID, "删除关系图", "删除这张关系图", func() { m.removeDiagram(dg.ID) })
		})
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text("注释").FontSize(11).Muted()
			m.detailTextField(&dg.Comment, "关系图注释", "关系图注释（可选）").Grow(1)
			if len(sc.tables) > 0 {
				ui.Text(fmt.Sprintf("%d 张表 · %d 条关系", len(sc.tables), len(sc.edges))).FontSize(11).Muted()
			} else if len(sc.shapes) > 0 {
				ui.Text(fmt.Sprintf("%d 个节点 · %d 条连线", len(sc.shapes), len(sc.edges))).FontSize(11).Muted()
			}
		})
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			if ui.Button("适应画布").XSmall().Outline().Tooltip("把整张关系图放进画布").Clicked() {
				m.diagramFit(sc)
			}
			if ui.Button("缩小").XSmall().Outline().Tooltip("缩小视图").Clicked() {
				m.diagramZoomBy(0.8)
			}
			ztext := "--"
			if m.diagView.zoom > 0 {
				ztext = fmt.Sprintf("%d%%", int(math.Round(float64(m.diagView.zoom*100))))
			}
			ui.Text(ztext).FontSize(11).Muted().Width(44).TextCenter()
			if ui.Button("放大").XSmall().Outline().Tooltip("放大视图").Clicked() {
				m.diagramZoomBy(1.25)
			}
			if ui.Button("原始比例").XSmall().Ghost().Tooltip("缩放到 100%").Clicked() {
				m.diagramZoomTo100()
			}
			if ui.Button("添加表").XSmall().Outline().Tooltip("从数据表或逻辑实体添加一个节点").Clicked() {
				m.diagAddOpen = true
				m.diagAddQuery = ""
			}
			if ui.Button("添加关系").XSmall().Outline().Tooltip("在两张表之间添加一条关系").Clicked() {
				m.openDiagramRelationModal(dg)
			}
			ui.Spacer()
			ui.Text("拖动表移动位置 · 拖动空白平移 · 滚轮缩放 · 双击表打开详情").FontSize(11).Muted()
		})
		// What is selected on the canvas: its actions and properties.
		switch m.diagSelKind {
		case "table":
			if tb := m.sceneTableByCell(dg, m.diagSelID); tb != nil {
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text("已选表：" + tb.title).FontSize(11).Bold().Color(t.Foreground)
					if ui.Button("打开数据表").XSmall().Outline().Clicked() {
						kind, id := tb.targetKind, tb.targetID
						ui.After(func() {
							if kind != "" && id != "" {
								m.openTab(kind, id)
							}
						})
					}
					if ui.Button("删除表节点").XSmall().DangerOutline().Tooltip("只从关系图移除该节点及其关系，不删除数据表本身").Clicked() {
						ui.After(func() { m.removeDiagramSelection(dg) })
					}
				})
			}
		case "edge":
			if cell := diagramCellPtr(dg, m.diagSelID); cell != nil {
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text("已选关系").FontSize(11).Bold().Color(t.Foreground)
					cur := cell.Relation
					opts := []string{"1:n", "n:1", "1:1"}
					if cur != "" && !stringIn(opts, cur) {
						opts = append([]string{cur}, opts...)
					}
					ui.Text("类型").FontSize(11).Muted()
					if ui.Select(&cur, opts, nil).Label("关系类型").XSmall().Width(96).Changed() {
						id := cell.ID
						ui.After(func() { m.setDiagramEdgeRelation(dg, id, cur) })
					}
					if ui.Button("删除关系").XSmall().DangerOutline().Tooltip("删除选中的关系线").Clicked() {
						ui.After(func() { m.removeDiagramSelection(dg) })
					}
				})
			}
		}
		dgID := dg.ID
		ui.Control("关系图画布", &m.diagHandlers).Grow(1).FillWidth().Clip().
			Background(t.Muted.WithAlpha(0.16)).Border(1, t.Border).Radius(skin.Radius(10)).
			Draw(func(d *ui.DrawContext) { m.drawDiagram(d, dgID) })
		if m.diagAddOpen {
			m.diagramAddModal(t, dg)
		}
		if m.diagRelOpen {
			m.diagramRelationModal(t, dg)
		}
	})
}

func (m *Model) diagramAddModal(t gfx.Theme, dg *diagramInfo) {
	ui.Modal(&m.diagAddOpen, "添加表到关系图", ui.ModalSpec{Width: 460}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.TextField(&m.diagAddQuery, "搜索表", "搜索表名或代码…").FillWidth()
			cands := m.diagramAddCandidates(dg, m.diagAddQuery)
			if len(cands) == 0 {
				ui.Text("没有可添加的数据表（可能都已在画布上）").FontSize(12).Muted()
				return
			}
			ui.Scroll().FillWidth().Height(280).Gap(2).Children(func() {
				for _, c := range cands {
					c := c
					ui.Key("diagadd:" + c.id)
					row := ui.Row().FillWidth().PadSides(8, 8, 6, 8).Radius(skin.Radius(8)).Gap(8).Items(ui.Center).
						Hit(ui.ID(), "添加表 "+c.title).Hover(ui.Look{}.Background(t.Hover)).Children(func() {
						ui.Text(c.title).FontSize(12).Grow(1).Basis(0).Ellipsis().Color(t.Foreground)
						if c.sub != "" {
							ui.Text(c.sub).FontSize(10).Muted()
						}
					})
					if row.Clicked() {
						id, logic := c.id, c.logic
						ui.After(func() { m.addDiagramTableNode(dg, id, logic) })
					}
				}
			})
		})
	}, nil)
}

func (m *Model) diagramRelationModal(t gfx.Theme, dg *diagramInfo) {
	sc := m.diagramScene(dg)
	cellIDs := make([]string, 0, len(sc.tables))
	titles := map[string]string{}
	for i := range sc.tables {
		tb := &sc.tables[i]
		cellIDs = append(cellIDs, tb.cellID)
		titles[tb.cellID] = tb.title
	}
	cellLabel := func(id string) string {
		if title, ok := titles[id]; ok {
			return title
		}
		return id
	}
	ui.Modal(&m.diagRelOpen, "添加关系", ui.ModalSpec{Width: 480}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			if len(cellIDs) == 0 {
				ui.Text("画布上还没有数据表，请先点「添加表」").FontSize(12).Muted()
				return
			}
			if !stringIn(cellIDs, m.diagRelSrc) {
				m.diagRelSrc = cellIDs[0]
				m.diagRelSrcField = ""
			}
			if !stringIn(cellIDs, m.diagRelDst) {
				m.diagRelDst = m.diagRelSrc
				m.diagRelDstField = ""
			}
			formLine := func(label string, body func()) {
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(label).Width(56).TextEnd().Muted().FontSize(12)
					body()
				})
			}
			formLine("源表", func() {
				if ui.Select(&m.diagRelSrc, cellIDs, cellLabel).Label("源表").Grow(1).Changed() {
					m.diagRelSrcField = m.defaultDiagramField(dg, m.diagRelSrc)
				}
			})
			srcIDs, srcLabels := m.diagramFieldOptions(dg, m.diagRelSrc)
			if len(srcIDs) == 0 {
				m.diagRelSrcField = ""
			} else if !stringIn(srcIDs, m.diagRelSrcField) {
				m.diagRelSrcField = m.defaultDiagramField(dg, m.diagRelSrc)
			}
			formLine("源字段", func() {
				if len(srcIDs) == 0 {
					ui.Text("这张表没有可选的字段").FontSize(12).Muted()
					return
				}
				fieldLabel := func(id string) string {
					if l, ok := srcLabels[id]; ok {
						return l
					}
					return id
				}
				ui.Select(&m.diagRelSrcField, srcIDs, fieldLabel).Label("源字段").Grow(1)
			})
			formLine("目标表", func() {
				if ui.Select(&m.diagRelDst, cellIDs, cellLabel).Label("目标表").Grow(1).Changed() {
					m.diagRelDstField = m.defaultDiagramField(dg, m.diagRelDst)
				}
			})
			dstIDs, dstLabels := m.diagramFieldOptions(dg, m.diagRelDst)
			if len(dstIDs) == 0 {
				m.diagRelDstField = ""
			} else if !stringIn(dstIDs, m.diagRelDstField) {
				m.diagRelDstField = m.defaultDiagramField(dg, m.diagRelDst)
			}
			formLine("目标字段", func() {
				if len(dstIDs) == 0 {
					ui.Text("这张表没有可选的字段").FontSize(12).Muted()
					return
				}
				fieldLabel := func(id string) string {
					if l, ok := dstLabels[id]; ok {
						return l
					}
					return id
				}
				ui.Select(&m.diagRelDstField, dstIDs, fieldLabel).Label("目标字段").Grow(1)
			})
			formLine("关系", func() {
				ui.Select(&m.diagRelType, []string{"1:n", "n:1", "1:1"}, nil).Label("关系类型").Grow(1)
			})
			if m.diagRelErr != "" {
				ui.Text(m.diagRelErr).FontSize(11).Color(t.Danger)
			}
		})
	}, func() {
		ui.Row().FillWidth().Justify(ui.End).Gap(8).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				ui.After(func() {
					m.diagRelOpen = false
					m.diagRelErr = ""
				})
			}
			if ui.Button("确定添加").Primary().Clicked() {
				src, sf := m.diagRelSrc, m.diagRelSrcField
				dst, df := m.diagRelDst, m.diagRelDstField
				rel := m.diagRelType
				if !m.diagramRelationValid(src, sf, dst, df) {
					m.diagRelErr = "请为源表和目标表都选择字段"
				} else {
					ui.After(func() { m.addDiagramRelation(dg, src, sf, dst, df, rel) })
				}
			}
		})
	})
}
