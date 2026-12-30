package toolbox

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/uistyle"
)

const (
	paneSplitter float32 = 1
)

func hiddenSplitter(theme gfx.Theme, b ui.Box, label string, first, second float32) ui.Box {
	return b.SplitterThickness(paneSplitter).Mins(first, second).Label(label).DrawOver(func(d *ui.DrawContext) {
		r := d.Rect
		if r.Width < r.Height {
			r.X -= 2
			r.Width += 4
		} else {
			r.Y -= 2
			r.Height += 4
		}
		d.Canvas.Fill(r, theme.Background)
	})
}

func isDarkTheme(t gfx.Theme) bool { return t.Background.Red < 0.5 }

func accentColor(t gfx.Theme) gfx.Color { return skin.AccentText(isDarkTheme(t)) }

func accentSoft(t gfx.Theme, alpha float32) gfx.Color {
	return accentColor(t).WithAlpha(alpha)
}

func islandCard(t gfx.Theme) ui.Box {
	return ui.Column().Radius(skin.IslandRadius()).Border(1, t.Border).Background(t.Card).Shadow(skin.Shadow()).Clip()
}

// View paints the toolbox page. It is called by the window page function while
// the 工具箱 tab is active.
func (m *Model) View() {
	if m.sideSplit.Dragging() {
		m.wasSplitting = true
	} else if m.wasSplitting {
		m.wasSplitting = false
		m.savePrefs()
	}
	t := *ui.PageTheme()
	ui.Row().Fill().Background(t.Background).Pad(skin.IslandPad()).Children(func() {
		m.sidebar(t)
		splitterMargin := (skin.IslandGap() - paneSplitter) / 2
		hiddenSplitter(t, ui.Splitter(&m.sideSplit), "调整工具栏宽度", 180, 420).MarginX(splitterMargin)
		islandCard(t).Grow(1).Shrink(1).FillHeight().Children(func() {
			switch m.active {
			case toolIDCard:
				m.idCardContent(t)
			case toolCommon:
				m.commonContent(t)
			case toolBastion:
				m.bastionContent(t)
			default:
				m.base64Content(t)
			}
		})
	})
	ui.Toasts(&m.toaster)
}

func (m *Model) sidebar(t gfx.Theme) {
	width := m.sideSplit.Pos
	if width < 120 {
		width = 230
	}
	islandCard(t).Width(width).Shrink(0).FillHeight().Children(func() {
		ui.Row().FillWidth().PadSides(12, 8, 8, 12).Gap(8).Items(ui.Center).Children(func() {
			ui.Text("工具箱").FontSize(13).Bold()
			ui.Spacer()
			ui.Text(fmt.Sprintf("%d 个工具", len(m.toolList))).FontSize(10).Muted()
		})
		ui.Divider()
		ui.Scroll().Grow(1).FillWidth().PadSides(6, 6, 8, 6).Gap(2).Children(func() {
			m.targets = map[gfx.ID]string{}
			for ti, tool := range m.toolList {
				tool := tool
				m.toolRow(t, tool, ti)
			}
		})
	})
}

func (m *Model) toolRow(t gfx.Theme, tool toolDef, order int) {
	selected := m.active == tool.id
	bg := gfx.Color{}
	if selected {
		bg = accentSoft(t, 0.14)
	}
	ui.Key("tool:" + tool.id)
	hitID := ui.ID()
	m.targets[hitID] = tool.id
	dragging := m.toolDrag.Dragging()
	targeted := dragging && m.toolDrag.Target() == hitID
	hoverBg := accentSoft(t, 0.09)
	if targeted {
		hoverBg = bg
	}
	row := ui.Row().FillWidth().PadSides(8, 8, 8, 8).Radius(skin.Radius(8)).Gap(8).Items(ui.Center).
		Background(bg).Hover(ui.Look{}.Background(hoverBg)).Hit(hitID, tool.name).Children(func() {
		ui.Column().Grow(1).Gap(2).Children(func() {
			ui.Text(tool.name).FontSize(12).Color(t.Foreground)
			ui.Paragraph(tool.desc, 1).FontSize(10).Muted()
		})
	})
	row = row.DragSource(&m.toolDrag).DropTarget(&m.toolDrag, m.canDropTool, m.dropTool)
	if dragging && m.toolDrag.Source() == hitID {
		row = row.Opacity(uistyle.DragSourceOpacity)
	}
	if targeted {
		srcID := m.targets[m.toolDrag.Source()]
		srcIdx := -1
		for i, tool := range m.toolList {
			if tool.id == srcID {
				srcIdx = i
				break
			}
		}
		lineBottom := srcIdx >= 0 && srcIdx < order
		row = row.DrawOver(func(d *ui.DrawContext) {
			uistyle.DrawInsertionLine(d, lineBottom)
		})
	}
	if row.Clicked() {
		m.active = tool.id
		if tool.id == toolBastion {
			m.refreshBastion()
		}
	}
}

func (m *Model) header(t gfx.Theme, title, desc string) {
	ui.Column().FillWidth().PadSides(16, 12, 10, 16).Gap(4).Children(func() {
		ui.Text(title).FontSize(14).Bold().Color(t.Foreground)
		ui.Paragraph(desc, 2).FontSize(11).Muted()
	})
	ui.Divider()
}

func (m *Model) base64Content(t gfx.Theme) {
	m.header(t, "Base64 编解码", "在上方文本框输入内容，点击按钮后文本框内容会变为结果。变体解码会先清除末尾的 =，再把最后两位移到开头后按标准 Base64 解码。")
	ui.Column().Grow(1).FillWidth().Pad(16).Gap(12).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			if ui.Button("编码").Primary().Clicked() {
				m.encode()
			}
			if ui.Button("解码").Outline().Clicked() {
				m.decode(false)
			}
			if ui.Button("变体解码").Outline().Clicked() {
				m.decode(true)
			}
			ui.Spacer()
			if m.b64Status != "" {
				color := t.MutedForeground
				if m.b64Err {
					color = t.Danger
				}
				ui.Text(m.b64Status).FontSize(11).Color(color).Ellipsis()
			}
		})
		ui.TextArea(&m.b64Text, "Base64 内容", "输入要编码的文本，或粘贴 Base64 文本进行解码…").
			Grow(1).FillWidth().MinHeight(160)
	})
}

func formRow(label string, body func()) {
	ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
		ui.Text(label).Width(84).Muted().FontSize(12)
		body()
	})
}

func (m *Model) commonContent(t gfx.Theme) {
	m.header(t, "通用信息", "输入多行 ID 或逗号分隔的内容，转换为 SQL IN 条件；也可以按当前时间（年月日_时）生成数据表备份 SQL。")
	ui.Scroll().Grow(1).FillWidth().Pad(16).Gap(14).Children(func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text("ID 转 IN 条件").FontSize(12).Bold().Color(t.Foreground)
				ui.Text("支持换行、空格或逗号分隔").FontSize(10).Muted()
			})
			ui.TextArea(&m.commonInput, "输入内容", "请输入内容（每行一个 ID，或用逗号分隔）").FillWidth().Height(140)
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				if ui.Button("id转换in条件").Primary().Clicked() {
					m.commonToIn()
				}
				if ui.Button("去除空格").Outline().Clicked() {
					m.commonRemoveSpaces()
				}
				if ui.Button("逗号分隔转换").Outline().Clicked() {
					m.commonCommaSplit()
				}
				if ui.Button("复制结果").Outline().Disabled(m.commonResult == "").Clicked() {
					m.copyText(m.commonResult, "转换结果")
				}
			})
			ui.Text("转换结果").FontSize(12).Bold().Color(t.Foreground)
			ui.TextArea(&m.commonResult, "转换结果", "转换结果会显示在这里").FillWidth().Height(120).ReadOnly(true).Mono()
		})
		ui.Column().FillWidth().Pad(14).Radius(skin.Radius(10)).Border(1, t.Border).Background(t.Muted.WithAlpha(0.22)).Gap(10).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text("数据备份 SQL").FontSize(12).Bold().Color(t.Foreground)
				ui.Text("基于时间（年月日_时）").FontSize(10).Muted().
					PadSides(6, 7, 4, 7).Radius(skin.Radius(4)).Background(accentSoft(t, 0.12)).Color(accentColor(t))
			})
			formRow("表名称", func() {
				if ui.TextField(&m.bakTableName, "表名称", "请输入表名").Width(260).Submitted() {
					m.generateBakSQL()
				}
				if ui.Button("生成备份表SQL").Primary().Clicked() {
					m.generateBakSQL()
				}
				if ui.Button("复制 SQL").Outline().Disabled(m.bakSQL == "").Clicked() {
					m.copyText(m.bakSQL, "备份 SQL")
				}
			})
			ui.Text("备份 SQL").FontSize(12).Bold().Color(t.Foreground)
			ui.TextField(&m.bakSQL, "备份 SQL 结果", "生成结果会显示在这里").FillWidth().ReadOnly(true).Mono()
		})
	})
}

func (m *Model) idCardContent(t gfx.Theme) {
	m.header(t, "中国身份证生成", "按出生省市区、性别、出生日期批量生成 18 位居民身份证号码（仅供测试与开发使用）。")
	ui.Scroll().Grow(1).FillWidth().Pad(16).Gap(12).Children(func() {
		formRow("出生省市区", func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				if ui.Select(&m.provinceIdx, m.provinceChoices, m.provinceLabel).Label("省份").Width(220).Changed() {
					m.onProvinceChanged()
				}
				if ui.Select(&m.cityIdx, m.cityChoices, m.cityLabel).Label("城市").Width(220).Changed() {
					m.onCityChanged()
				}
				ui.Select(&m.districtIdx, m.districtChoices, m.districtLabel).Label("区县").Width(220)
			})
		})
		formRow("性别", func() {
			ui.Choice(&m.gender, []string{"男", "女"}, nil)
		})
		formRow("出生日期", func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				if ui.Select(&m.birthYear, m.yearChoices, yearLabel).Label("出生年").Width(112).Changed() {
					m.resetDays()
				}
				if ui.Select(&m.birthMonth, m.monthChoices, monthLabel).Label("出生月").Width(88).Changed() {
					m.resetDays()
				}
				ui.Select(&m.birthDay, m.dayChoices, dayLabel).Label("出生日").Width(88)
			})
		})
		formRow("生成数量", func() {
			m.qtyInput.View("生成数量", &m.qty).Width(150)
		})
		ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
			if ui.Button("生成").Primary().Clicked() {
				m.generateIDs()
			}
			if ui.Button("复制全部").Outline().Disabled(len(m.ids) == 0).Clicked() {
				m.copyAllIDs()
			}
			ui.Spacer()
			if m.idsMsg != "" {
				ui.Text(m.idsMsg).FontSize(11).Muted().Ellipsis()
			}
		})
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text("生成结果").FontSize(12).Bold().Color(t.Foreground)
			ui.Text(fmt.Sprintf("%d 个", len(m.ids))).FontSize(11).Muted()
		})
		if len(m.ids) == 0 {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text("点击「生成」后在这里显示身份证号码").FontSize(12).Muted()
			})
			return
		}
		ui.Scroll().Grow(1).FillWidth().Gap(6).Children(func() {
			for _, id := range m.ids {
				id := id
				m.idRow(t, id)
			}
		})
	})
}

func (m *Model) idRow(t gfx.Theme, id string) {
	copied := m.copied[id]
	ui.Key("id:" + id)
	bg := t.Muted.WithAlpha(0.35)
	box := ui.Row().Width(280).PadSides(10, 10, 8, 12).Radius(skin.Radius(8)).Gap(10).Items(ui.Center).Background(bg)
	if copied {
		box = box.Background(t.Success.WithAlpha(0.14)).Border(1, t.Success.WithAlpha(0.4))
	}
	box.Children(func() {
		ui.Text(id).Mono().FontSize(13).Grow(1).Color(t.Foreground)
		if copied {
			if ui.Button("已复制").XSmall().Success().Clicked() {
				m.copyID(id)
			}
		} else if ui.Button("复制").XSmall().Outline().Clicked() {
			m.copyID(id)
		}
	})
}
