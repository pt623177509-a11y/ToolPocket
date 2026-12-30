package history

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/uistyle"
)

const (
	paneSplitter float32 = 1
)

func shortcutLabel(key string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

func isDarkTheme(t gfx.Theme) bool { return t.Background.Red < 0.5 }

func accentColor(t gfx.Theme) gfx.Color { return skin.AccentText(isDarkTheme(t)) }

func accentSoft(t gfx.Theme, alpha float32) gfx.Color {
	return accentColor(t).WithAlpha(alpha)
}

// agentBadge is the small colored icon tag that marks which AI tool a
// project, session or search hit belongs to.
func agentBadge(t gfx.Theme, agent string) ui.Box {
	return ui.Row().Size(16, 16).Radius(skin.Radius(4)).Background(agentColor(agent)).Center().Shrink(0).Children(func() {
		ui.Icon(agentIcon(agent)).Size(10, 10).Color(gfx.Color{Red: 1, Green: 1, Blue: 1, Alpha: 1})
	})
}

func islandCard(t gfx.Theme) ui.Box {
	return ui.Column().Radius(skin.IslandRadius()).Border(1, t.Border).Background(t.Card).Shadow(skin.Shadow()).Clip()
}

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

func formatInt(n int) string {
	s := fmt.Sprintf("%d", n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func formatCompact(n int) string {
	switch {
	case n >= 1000000:
		return fmt.Sprintf("%.1fM", float64(n)/1000000)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	if t.Year() == now.Year() {
		return t.Format("01-02 15:04")
	}
	return t.Format("2006-01-02 15:04")
}

func tokenLine(u TokenUsage) string {
	var parts []string
	if u.Input > 0 {
		parts = append(parts, "入 "+formatCompact(u.Input))
	}
	if u.Output > 0 {
		parts = append(parts, "出 "+formatCompact(u.Output))
	}
	if u.CacheRead > 0 {
		parts = append(parts, "读 "+formatCompact(u.CacheRead))
	}
	if u.CacheWrite > 0 {
		parts = append(parts, "写 "+formatCompact(u.CacheWrite))
	}
	return strings.Join(parts, " · ")
}

func truncateText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	// Cut at a rune boundary.
	cut := max
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + fmt.Sprintf("\n…（已截断，共 %d 字符）", len([]rune(s)))
}

func expandLabel(closed, open string, expanded bool) string {
	if expanded {
		return open
	}
	return closed
}

// View paints the history page. It is called by the window page function while
// the AI history tab is active.
func (m *Model) View() {
	if m.projectSplit.Dragging() || m.listSplit.Dragging() {
		if !m.wasSplitting {
			m.wasSplitting = true
		}
	} else if m.wasSplitting {
		m.wasSplitting = false
		m.SavePrefs()
	}
	if ui.Shortcut(ui.Primary, "f") {
		m.findFocusReq++
	}
	t := *ui.PageTheme()
	ui.Row().Fill().Background(t.Background).Pad(skin.IslandPad()).Children(func() {
		m.projectPane(t)
		splitterMargin := (skin.IslandGap() - paneSplitter) / 2
		hiddenSplitter(t, ui.Splitter(&m.projectSplit), "调整项目栏宽度", 150, 240).MarginX(splitterMargin)
		m.sessionPane(t)
		hiddenSplitter(t, ui.Splitter(&m.listSplit), "调整会话列表宽度", 220, 360).MarginX(splitterMargin)
		ui.Column().Grow(1).Shrink(1).FillHeight().Children(func() {
			m.centerPane(t)
		})
	})
	if m.outlineOpen {
		before := m.outlineOpen
		ui.Drawer(&m.outlineOpen, "大纲与用量", ui.DrawerSpec{Side: ui.DrawerRight, Size: 340, NonModal: true}, func() {
			m.drawerBody(t)
		}, nil)
		if before != m.outlineOpen {
			m.SavePrefs()
		}
	}
	ui.Toasts(&m.toaster)
	if m.tray != nil {
		m.tray.SettingsDialog(t)
	}
}

var projectSortChoices = []projectSort{projectSortRecent, projectSortNameAsc, projectSortNameDesc}

func projectSortLabel(order projectSort) string {
	switch order {
	case projectSortNameAsc:
		return "名称正序"
	case projectSortNameDesc:
		return "名称倒序"
	default:
		return "最近更新优先"
	}
}

func (m *Model) projectPane(t gfx.Theme) {
	sessionCount := 0
	for _, p := range m.projects {
		sessionCount += len(p.Sessions)
	}
	islandCard(t).Width(m.projectSplit.Pos).Shrink(0).FillHeight().Children(func() {
		ui.Row().FillWidth().PadSides(12, 8, 8, 12).Gap(8).Items(ui.Center).Children(func() {
			ui.Text("AI 历史").FontSize(13).Bold()
			ui.Spacer()
			if ui.Button("刷新").XSmall().Outline().Tooltip("重新扫描 Claude Code / Codex / Gemini 等 AI 工具历史").Clicked() {
				m.Refresh()
			}
			if m.tray != nil {
				m.tray.GearButton(t)
			}
		})
		ui.Row().FillWidth().PadSides(12, 8, 4, 12).Gap(8).Items(ui.Center).Children(func() {
			ui.Text("项目").FontSize(11).Bold().Color(t.Foreground)
			ui.Spacer()
			if sessionCount > 0 {
				ui.Text(fmt.Sprintf("%d 会话", sessionCount)).FontSize(10).Muted()
			}
		})
		if len(m.sidebarProjects) > 0 {
			ui.Row().FillWidth().PadSides(0, 8, 4, 12).Children(func() {
				if ui.Select(&m.prefs.ProjectSort, projectSortChoices, projectSortLabel).XSmall().Label("项目排序").Grow(1).Changed() {
					m.sortSidebarProjects()
					m.SavePrefs()
				}
			})
		}
		if m.scanning && !m.scanned {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
				ui.Spinner()
				ui.Text("正在扫描历史记录…").FontSize(12).Muted()
			})
			return
		}
		if m.scanErr != "" {
			ui.Column().Pad(12).Gap(4).Children(func() {
				ui.Text("读取历史失败").FontSize(12).Bold().Color(t.Danger)
				ui.Wrap(m.scanErr).FontSize(11).Muted()
			})
			return
		}
		if len(m.projects) == 0 {
			ui.Column().Grow(1).FillWidth().Pad(16).Items(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
				ui.Text("没有找到会话").FontSize(12).Bold()
				ui.Wrap("历史来自 " + m.rootsHint).FontSize(11).Muted().OverflowWrap(ui.OverflowWrapAnywhere).TextCenter()
			})
			return
		}
		ui.Scroll().Grow(1).FillWidth().PadSides(6, 6, 8, 6).Gap(1).Children(func() {
			allSub := "所有 AI 编程工具的项目"
			if m.agentFilter != "" {
				allSub = "所有 " + agentLabel(m.agentFilter) + " 项目"
			}
			m.projectRow(t, "", "全部项目", allSub, sessionCount)
			for _, p := range m.sidebarProjects {
				path := p.Path
				if path == "" {
					path = p.Dir
				}
				m.projectRow(t, p.Dir, p.Name, path, len(p.Sessions))
			}
		})
	})
}

// projectRow is one project of the list: the name on a single line, with the
// project's full path shown in the hover tip.
func (m *Model) projectRow(t gfx.Theme, dir, name, tip string, count int) {
	selected := m.projectFilter == dir
	bg := gfx.Color{}
	if selected {
		bg = accentSoft(t, 0.14)
	}
	key := dir
	if key == "" {
		key = "__all__"
	}
	ui.Key("project:" + key)
	hitID := ui.ID()
	row := ui.Row().FillWidth().PadSides(8, 8, 8, 8).Radius(skin.Radius(8)).Gap(8).Items(ui.Center).
		Background(bg).Hover(ui.Look{}.Background(accentSoft(t, 0.09))).Hit(hitID, "项目 "+name).Tooltip(tip).Children(func() {
		ui.Text(name).FontSize(12).Color(t.Foreground).Grow(1).Ellipsis()
		ui.Text(fmt.Sprintf("%d", count)).FontSize(10).Muted().Shrink(0)
	})
	if row.Clicked() {
		m.selectProject(dir)
	}
}

func (m *Model) sessionPane(t gfx.Theme) {
	count := 0
	for _, it := range m.rows {
		if !it.header {
			count++
		}
	}
	islandCard(t).Width(m.listSplit.Pos).Shrink(0).FillHeight().Children(func() {
		ui.Row().FillWidth().PadSides(12, 8, 6, 12).Gap(8).Items(ui.Center).Children(func() {
			ui.Text("会话").FontSize(13).Bold()
			if count > 0 {
				ui.Text(fmt.Sprintf("%d 个", count)).FontSize(10).Muted()
			}
		})
		if choices, label := m.AgentChoices(); len(choices) > 1 {
			ui.Row().FillWidth().PadSides(8, 8, 0, 8).Gap(6).Items(ui.Center).Children(func() {
				sel := ui.Select(&m.agentFilter, choices, label).Small().Label("按AI工具过滤").FillWidth()
				if sel.Changed() {
					m.onAgentFilterChanged()
				}
			})
		}
		ui.Row().FillWidth().PadSides(8, 8, 8, 8).Gap(6).Items(ui.Center).Children(func() {
			search := ui.TextField(&m.searchQuery, "搜索全部会话", "搜索全部会话…").Small().Grow(1)
			var cleared bool
			search, cleared = uistyle.ClearAction(search, &m.searchQuery)
			if search.Changed() || cleared {
				m.onSearchChanged()
			}
		})
		if m.searching {
			ui.Row().PadSides(12, 8, 8, 12).Gap(8).Items(ui.Center).Children(func() {
				ui.Spinner()
				ui.Text("正在搜索全部会话…").FontSize(11).Muted()
			})
		}
		if strings.TrimSpace(m.searchQuery) != "" {
			m.searchResultsList(t)
			return
		}
		if m.scanning && !m.scanned {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
				ui.Spinner()
				ui.Text("正在扫描历史记录…").FontSize(12).Muted()
			})
			return
		}
		if m.scanErr != "" {
			ui.Column().Pad(12).Gap(4).Children(func() {
				ui.Text("读取历史失败").FontSize(12).Bold().Color(t.Danger)
				ui.Wrap(m.scanErr).FontSize(11).Muted()
			})
			return
		}
		if len(m.rows) == 0 {
			msg := "没有找到会话"
			if m.projectFilter != "" {
				msg = "这个项目没有会话"
				if m.agentFilter != "" {
					msg = "这个项目没有 " + agentLabel(m.agentFilter) + " 的会话"
				}
			}
			ui.Column().Grow(1).FillWidth().Pad(16).Items(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
				ui.Text(msg).FontSize(12).Bold()
				if m.projectFilter == "" {
					ui.Wrap("历史来自 " + m.rootsHint).FontSize(11).Muted().OverflowWrap(ui.OverflowWrapAnywhere).TextCenter()
				}
			})
			return
		}
		m.sessionRows(t)
	})
}

func (m *Model) sessionRows(t gfx.Theme) {
	m.sessionList.Header = func(i int) bool {
		return i >= 0 && i < len(m.rows) && m.rows[i].header
	}
	m.sessionList.Label = func(i int) string {
		if i < 0 || i >= len(m.rows) {
			return ""
		}
		it := m.rows[i]
		if it.header {
			return "项目 " + it.label
		}
		return "会话 " + it.meta.DisplayTitle()
	}
	ui.List(&m.sessionList, len(m.rows), func(row ui.ListRow) {
		idx := row.Index
		if idx < 0 || idx >= len(m.rows) {
			return
		}
		it := m.rows[idx]
		if it.header {
			row.Element.FillWidth().PadSides(10, 8, 4, 10).PadTop(6).Items(ui.Center).Gap(6).
				Background(t.Background).Children(func() {
				ui.Text(it.label).FontSize(11).Bold().Color(t.Foreground)
				ui.Spacer()
				ui.Text(fmt.Sprintf("%d", it.count)).FontSize(10).Muted()
			})
			return
		}
		selected := m.selectedID == it.meta.ID && (m.selectedProjectDir == "" || m.selectedProjectDir == it.meta.ProjectDir)
		bg := gfx.Color{}
		if selected {
			bg = accentSoft(t, 0.14)
		}
		meta := it.meta
		rowBox := row.Element.FillWidth().PadSides(6, 6, 5, 6).Radius(skin.Radius(8)).MarginSides(4, 4, 1, 4).
			Background(bg).Hover(ui.Look{}.Background(accentSoft(t, 0.09))).Children(func() {
			ui.Column().FillWidth().Gap(2).Children(func() {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					agentBadge(t, meta.Agent)
					ui.Paragraph(meta.DisplayTitle(), 1).FontSize(12).Color(t.Foreground).Grow(1)
				})
				sub := agentShortLabel(meta.Agent) + " · " + formatTime(sessionStart(meta)) + fmt.Sprintf(" · %d 条", meta.UserCount+meta.AssistantCount)
				if tok := meta.Usage.Total(); tok > 0 {
					sub += " · " + formatCompact(tok) + " tok"
				}
				ui.Text(sub).FontSize(10).Muted()
			})
		})
		ui.ContextMenu(rowBox, func(menu *ui.MenuItems) {
			if menu.Item("复制会话 ID").Clicked() {
				ui.After(func() { m.CopySessionID(meta) })
			}
			if menu.Item("复制恢复命令").Clicked() {
				ui.After(func() { m.CopyResumeCommand(meta) })
			}
		})
	}).Label("会话列表").Grow(1)
	if m.sessionList.Changed() {
		if sel := m.sessionList.Selected(); sel >= 0 && sel < len(m.rows) {
			it := m.rows[sel]
			if !it.header {
				meta := it.meta
				ui.After(func() { m.startLoad(meta, -1, -1) })
			}
		}
	}
}

func sessionStart(s SessionMeta) time.Time {
	if !s.Started.IsZero() {
		return s.Started
	}
	if !s.Ended.IsZero() {
		return s.Ended
	}
	return s.ModTime
}

func (m *Model) searchResultsList(t gfx.Theme) {
	if !m.searched || m.searching {
		return
	}
	if len(m.searchResults) == 0 {
		ui.Column().Grow(1).FillWidth().Pad(16).Items(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
			ui.Text("没有匹配的内容").FontSize(12).Bold()
			ui.Text("已搜索标题与用户/助手消息（忽略大小写，空格分隔多关键词）").FontSize(11).Muted()
		})
		return
	}
	ui.Row().PadSides(12, 8, 4, 12).Children(func() {
		ui.Text(fmt.Sprintf("共 %d 条结果", len(m.searchResults))).FontSize(10).Muted()
	})
	m.resultList.Label = func(i int) string {
		if i < 0 || i >= len(m.searchResults) {
			return ""
		}
		h := m.searchResults[i]
		return "结果 " + h.Title + "：" + h.Snippet
	}
	ui.List(&m.resultList, len(m.searchResults), func(row ui.ListRow) {
		idx := row.Index
		if idx < 0 || idx >= len(m.searchResults) {
			return
		}
		hit := m.searchResults[idx]
		selected := m.resultList.Chosen(idx)
		bg := gfx.Color{}
		if selected {
			bg = accentSoft(t, 0.14)
		}
		rowBox := row.Element.FillWidth().PadSides(6, 6, 5, 6).Radius(skin.Radius(8)).MarginSides(4, 4, 1, 4).
			Background(bg).Hover(ui.Look{}.Background(accentSoft(t, 0.09))).Children(func() {
			ui.Column().FillWidth().Gap(2).Children(func() {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					agentBadge(t, hit.Agent)
					ui.Paragraph(hit.Title, 1).FontSize(12).Color(t.Foreground).Grow(1)
				})
				ui.Row().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(agentShortLabel(hit.Agent)).FontSize(10).Color(agentColor(hit.Agent))
					ui.Text(hit.Project).FontSize(10).Muted()
					ui.Text(hit.Field).FontSize(10).Color(accentColor(t))
					if hit.EntryIndex >= 0 {
						ui.Text(fmt.Sprintf("#%d", hit.EntryIndex+1)).FontSize(10).Muted()
					}
				})
				ui.Paragraph(hit.Snippet, 2).FontSize(11).Muted()
			})
		})
		ui.ContextMenu(rowBox, func(menu *ui.MenuItems) {
			if meta, ok := m.findMeta(hit.SessionID, hit.ProjectDir); ok {
				if menu.Item("复制会话 ID").Clicked() {
					ui.After(func() { m.CopySessionID(meta) })
				}
				if menu.Item("复制恢复命令").Clicked() {
					ui.After(func() { m.CopyResumeCommand(meta) })
				}
			}
		})
	}).Label("搜索结果").Grow(1)
	if m.resultList.Changed() {
		if sel := m.resultList.Selected(); sel >= 0 && sel < len(m.searchResults) {
			hit := m.searchResults[sel]
			ui.After(func() { m.OpenSearchHit(hit) })
		}
	}
}

func (m *Model) centerPane(t gfx.Theme) {
	islandCard(t).Grow(1).Shrink(1).FillWidth().FillHeight().Children(func() {
		if m.selectedID == "" {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
				ui.Text("从中间列表选择会话查看对话").FontSize(15).Bold()
				ui.Text("支持 Claude Code、Codex、Gemini CLI、Qwen Code 的消息、思考、工具调用与文件修改").FontSize(12).Muted()
			})
			return
		}
		meta := m.selectedMeta
		title := m.selectedID
		if m.transcript != nil && strings.TrimSpace(m.transcript.Title) != "" {
			title = m.transcript.Title
		} else if meta != nil {
			title = meta.DisplayTitle()
		}
		projectPath := m.selectedProjectDir
		if meta != nil && meta.CWD != "" {
			projectPath = meta.CWD
		}
		ui.Row().FillWidth().PadSides(14, 10, 10, 14).Gap(8).Items(ui.Center).Children(func() {
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Row().Gap(6).Items(ui.Center).Children(func() {
					if meta != nil && meta.Agent != "" {
						agentBadge(t, meta.Agent)
					}
					ui.Paragraph(title, 1).FontSize(14).Bold().Color(t.Foreground).Grow(1)
				})
				sub := projectPath
				if meta != nil {
					prefix := agentLabel(meta.Agent)
					if sub != "" {
						prefix += " · " + sub
					}
					sub = prefix
					if tm := formatTime(sessionStart(*meta)); tm != "" {
						sub += " · " + tm
					}
					sub += fmt.Sprintf(" · %d 条消息", lenMetaEntries(*meta))
				}
				ui.Paragraph(sub, 1).FontSize(11).Muted()
			})
			find := ui.TextField(&m.findQuery, "会话内查找", shortcutLabel("F")+" 查找…").Small().Width(170)
			var cleared bool
			find, cleared = uistyle.ClearAction(find, &m.findQuery)
			ui.FocusBind(find, &m.findFocus, m.findFocusReq)
			if find.Changed() || cleared {
				m.recomputeFind()
			}
			if strings.TrimSpace(m.findQuery) != "" {
				if len(m.findMatches) > 0 {
					ui.Text(fmt.Sprintf("%d/%d", m.findPos+1, len(m.findMatches))).FontSize(11).Muted()
				} else {
					ui.Text("无匹配").FontSize(11).Muted()
				}
				if ui.Button("上一个").XSmall().Ghost().Clicked() {
					m.jumpToFind(m.findPos - 1)
				}
				if ui.Button("下一个").XSmall().Ghost().Clicked() {
					m.jumpToFind(m.findPos + 1)
				}
			}
			if ui.Button("大纲与用量").XSmall().Outline().Tooltip("查看 token 用量与消息大纲").Clicked() {
				m.outlineOpen = true
			}
		})
		ui.Flow().FillWidth().PadSides(4, 14, 4, 14).Gap(10).LineGap(2).Items(ui.Center).Children(func() {
			ui.Text("显示类型").FontSize(10).Muted()
			for _, kind := range typeFilterOrder {
				kind := kind
				on := m.isVisible(kind)
				if ui.Checkbox(&on, "显示 "+typeLabel(kind)).Changed() {
					m.toggleType(kind)
				}
			}
			if m.transcript != nil {
				ui.Text(fmt.Sprintf("可见 %d/%d 条", len(m.visibleIdx), len(m.transcript.Entries))).FontSize(10).Muted()
			}
		})
		ui.Divider()
		if m.loadingTranscript {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
				ui.Spinner()
				ui.Text("正在加载会话…").FontSize(12).Muted()
			})
			return
		}
		if m.loadErr != "" {
			ui.Column().Grow(1).FillWidth().Pad(16).Gap(6).Children(func() {
				ui.Text("加载会话失败").FontSize(12).Bold().Color(t.Danger)
				ui.Wrap(m.loadErr).FontSize(11).Muted()
			})
			return
		}
		if m.transcript == nil {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text("正在准备…").FontSize(12).Muted()
			})
			return
		}
		tr := m.transcript
		if len(tr.Entries) == 0 {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text("这个会话没有可显示的消息").FontSize(12).Muted()
			})
			return
		}
		if len(m.visibleIdx) == 0 {
			ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
				ui.Text("当前类型筛选隐藏了全部内容").FontSize(12).Bold()
				ui.Text("勾选上方类型复选框即可重新显示").FontSize(11).Muted()
			})
			return
		}
		m.transcriptList.Label = func(i int) string {
			if i < 0 || i >= len(m.visibleIdx) {
				return ""
			}
			entryIdx := m.visibleIdx[i]
			if entryIdx < 0 || entryIdx >= len(tr.Entries) {
				return ""
			}
			e := tr.Entries[entryIdx]
			return fmt.Sprintf("消息 #%d %s", entryIdx+1, firstLine(e.Search, 80))
		}
		ui.List(&m.transcriptList, len(m.visibleIdx), func(row ui.ListRow) {
			idx := row.Index
			if idx < 0 || idx >= len(m.visibleIdx) {
				return
			}
			entryIdx := m.visibleIdx[idx]
			if entryIdx < 0 || entryIdx >= len(tr.Entries) {
				return
			}
			entry := tr.Entries[entryIdx]
			row.Element.FillWidth().PadSides(12, 12, 5, 12).Children(func() {
				m.entryCard(t, "", tr, entry, 0)
			})
		}).Label("对话内容").Grow(1)
	})
}

func lenMetaEntries(s SessionMeta) int { return s.UserCount + s.AssistantCount }

func (m *Model) entryCard(t gfx.Theme, prefix string, tr *Transcript, e Entry, depth int) {
	bg := t.Background
	border := t.Border
	switch e.Role {
	case "user":
		bg = accentSoft(t, 0.07)
		border = accentSoft(t, 0.22)
	case "meta":
		bg = t.Background
	case "system":
		bg = t.Danger.WithAlpha(0.08)
		border = t.Danger.WithAlpha(0.4)
	}
	if e.Error {
		border = t.Danger
	}
	if prefix == "" && e.Index == m.highlightEntry {
		border = accentColor(t)
	}
	card := ui.Column().FillWidth().Pad(10).Gap(6).Radius(skin.Radius(10)).Border(1, border).Background(bg)
	if depth > 0 {
		card = card.MarginLeft(10)
	}
	card.Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			role := "助手"
			roleColor := t.Info
			switch e.Role {
			case "user":
				role = "用户"
				roleColor = accentColor(t)
			case "system":
				role = "系统"
				roleColor = t.Danger
			case "meta":
				role = "元信息"
				roleColor = t.MutedForeground
			}
			ui.Text(role).FontSize(11).Bold().Color(roleColor)
			if e.Model != "" {
				ui.Text(e.Model).FontSize(10).Muted()
			}
			if !e.Time.IsZero() {
				ui.Text(formatTime(e.Time)).FontSize(10).Muted()
			}
			ui.Spacer()
			if line := tokenLine(e.Usage); line != "" {
				ui.Text(line).FontSize(10).Muted()
			}
		})
		if e.Role == "meta" {
			var parts []string
			hasText := false
			for _, b := range e.Blocks {
				if b.Kind == "text" {
					hasText = true
					if strings.TrimSpace(b.Text) != "" {
						parts = append(parts, b.Text)
					}
				}
			}
			if hasText && m.isVisible(typeMeta) {
				key := metaKey(prefix, e.Index)
				open := m.expanded[key]
				if ui.Button(expandLabel("展开元信息", "收起元信息", open)).XSmall().Ghost().Clicked() {
					m.expanded[key] = !open
				}
				if open {
					ui.Wrap(truncateText(strings.Join(parts, "\n"), 6000)).FontSize(11).Muted().Mono()
				}
			}
			for bi, blk := range e.Blocks {
				if blk.Kind == "text" || !m.blockVisible(e, blk) {
					continue
				}
				m.renderBlock(t, prefix, tr, e, bi, blk, depth)
			}
			return
		}
		for bi, blk := range e.Blocks {
			if !m.blockVisible(e, blk) {
				continue
			}
			m.renderBlock(t, prefix, tr, e, bi, blk, depth)
		}
		if e.Error && len(e.Blocks) == 0 {
			ui.Text("API 错误").FontSize(11).Color(t.Danger)
		}
	})
}

func (m *Model) renderBlock(t gfx.Theme, prefix string, tr *Transcript, e Entry, bi int, blk Block, depth int) {
	switch blk.Kind {
	case "text":
		ui.Wrap(blk.Text).FontSize(13).Color(t.Foreground)
	case "thinking":
		key := thinkingKey(prefix, e.Index, bi)
		open := m.expanded[key]
		if ui.Button(expandLabel("思考", "收起思考", open)).XSmall().Ghost().Clicked() {
			m.expanded[key] = !open
		}
		if open {
			ui.Column().FillWidth().Pad(8).Radius(skin.Radius(8)).Background(t.Background).Border(1, t.Border).Children(func() {
				ui.Wrap(truncateText(blk.Text, 12000)).FontSize(12).Muted()
			})
		}
	case "tool_use":
		m.renderTool(t, prefix, e, bi, blk, depth)
	case "tool_result":
		ui.Text("工具结果").FontSize(10).Muted()
		color := t.Foreground
		if blk.ResultError {
			color = t.Danger
		}
		ui.Wrap(truncateText(blk.Result, 4000)).Mono().FontSize(11).Color(color)
	}
}

func (m *Model) renderTool(t gfx.Theme, prefix string, e Entry, bi int, blk Block, depth int) {
	key := toolKey(prefix, e.Index, bi)
	open := m.expanded[key]
	ui.Column().FillWidth().Pad(8).Gap(6).Radius(skin.Radius(8)).Border(1, t.Border).Background(t.Card).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text(blk.ToolName).FontSize(11).Bold().Color(accentColor(t)).PadX(6).PadY(2).Radius(skin.Radius(6)).Background(accentSoft(t, 0.14)).Shrink(0)
			ui.Paragraph(blk.Summary, 1).FontSize(12).Color(t.Foreground).Grow(1)
			if blk.Result != "" {
				status := "✓"
				color := t.Success
				if blk.ResultError {
					status = "✗"
					color = t.Danger
				}
				ui.Text(status).FontSize(11).Bold().Color(color)
			}
			if ui.Button(expandLabel("详情", "收起", open)).XSmall().Ghost().Clicked() {
				m.expanded[key] = !open
			}
		})
		if blk.Subagent != nil {
			subKey := prefix + "sub:" + blk.ToolID
			subOpen := m.expanded[subKey]
			ref := blk.Subagent
			label := "展开子代理"
			if ref.AgentType != "" || ref.Description != "" {
				label += "：" + strings.TrimSpace(ref.AgentType+" · "+ref.Description)
			}
			if subOpen {
				label = "收起子代理"
				if ref.AgentType != "" || ref.Description != "" {
					label += "：" + strings.TrimSpace(ref.AgentType+" · "+ref.Description)
				}
			}
			if ui.Button(label).XSmall().Outline().Clicked() {
				m.expanded[subKey] = !subOpen
				if !subOpen {
					m.LoadSubagent(ref)
				}
			}
			if subOpen {
				sub := m.LoadSubagent(ref)
				if sub == nil {
					msg := m.subagentEr[ref.ToolUseID]
					if msg == "" {
						msg = "子代理记录不可用"
					}
					ui.Text("子代理加载失败：" + msg).FontSize(11).Color(t.Danger)
				} else {
					ui.Column().FillWidth().Gap(6).PadTop(4).Children(func() {
						ui.Row().Gap(6).Items(ui.Center).Children(func() {
							ui.Text("子代理对话").FontSize(11).Bold().Color(accentColor(t))
							ui.Text(fmt.Sprintf("%d 条消息 · %s tok", len(sub.Entries), formatCompact(sub.Usage.Total()))).FontSize(10).Muted()
						})
						for _, se := range sub.Entries {
							m.entryCard(t, subKey+":", sub, se, depth+1)
						}
					})
				}
			}
		}
		if !open {
			if len(blk.Diff) > 0 {
				adds, dels := 0, 0
				for _, d := range blk.Diff {
					if d.Kind == '+' && adds >= 0 {
						adds++
					} else if d.Kind == '-' {
						dels++
					}
				}
				ui.Text(fmt.Sprintf("文件修改 +%d -%d", adds, dels)).FontSize(10).Muted()
			}
			return
		}
		if blk.FilePath != "" {
			ui.Row().Gap(6).Items(ui.Center).Children(func() {
				ui.Text("文件").FontSize(10).Muted()
				ui.Paragraph(blk.FilePath, 1).Mono().FontSize(11).Color(t.Foreground).Grow(1)
			})
		}
		if len(blk.Diff) > 0 {
			ui.Text("文件修改").FontSize(10).Muted()
			m.renderDiff(t, blk.Diff)
		} else if blk.Input != "" {
			ui.Text("参数").FontSize(10).Muted()
			ui.Wrap(truncateText(blk.Input, 8000)).Mono().FontSize(11).Color(t.Foreground)
		}
		if blk.Result != "" {
			label := "结果"
			color := t.Foreground
			if blk.ResultError {
				label = "错误"
				color = t.Danger
			}
			ui.Text(label).FontSize(10).Muted()
			ui.Wrap(truncateText(blk.Result, 4000)).Mono().FontSize(11).Color(color)
		}
	})
}

func (m *Model) renderDiff(t gfx.Theme, lines []DiffLine) {
	const maxLines = 400
	ui.Column().FillWidth().Gap(1).Pad(6).Radius(skin.Radius(6)).Background(t.Background).Children(func() {
		for i, d := range lines {
			if i >= maxLines {
				ui.Text(fmt.Sprintf("… 还有 %d 行未显示", len(lines)-maxLines)).FontSize(10).Muted()
				break
			}
			color := t.Foreground
			prefix := " "
			switch d.Kind {
			case '+':
				color = t.Success
				prefix = "+"
			case '-':
				color = t.Danger
				prefix = "-"
			case '@':
				color = t.MutedForeground
				prefix = ""
			}
			ui.Text(prefix + d.Text).Mono().FontSize(11).Color(color)
		}
	})
}

func (m *Model) drawerBody(t gfx.Theme) {
	ui.Column().FillWidth().FillHeight().Children(func() {
		if m.transcript == nil {
			ui.Column().FillWidth().Pad(14).Children(func() {
				ui.Text("打开会话后显示用量与大纲").FontSize(12).Muted()
			})
			return
		}
		tr := m.transcript
		usage := tr.Usage
		subUsage := TokenUsage{}
		subCount := 0
		if m.selectedMeta != nil {
			subUsage = m.selectedMeta.SubagentUsage
			subCount = m.selectedMeta.Subagents
		}
		ui.Column().FillWidth().PadSides(4, 4, 8, 4).Gap(4).Children(func() {
			ui.Text("Token 用量").FontSize(11).Bold().Color(t.Foreground)
			statRow(t, "输入", usage.Input)
			statRow(t, "输出", usage.Output)
			statRow(t, "缓存写", usage.CacheWrite)
			statRow(t, "缓存读", usage.CacheRead)
			statRow(t, "合计", usage.Total())
			if subCount > 0 {
				ui.Wrap(fmt.Sprintf("子代理 %d 个 · 合计 %s tok（入 %s / 出 %s）", subCount, formatInt(subUsage.Total()), formatInt(subUsage.Input), formatInt(subUsage.Output))).FontSize(10).Muted()
			}
			ui.Text(fmt.Sprintf("消息 %d 条", len(tr.Entries))).FontSize(10).Muted()
			if len(tr.Models) > 0 {
				ui.Wrap("模型：" + strings.Join(tr.Models, "、")).FontSize(10).Muted()
			}
		})
		ui.Divider()
		ui.Row().PadSides(4, 8, 4, 4).Children(func() {
			ui.Text(fmt.Sprintf("消息大纲 (%d)", len(m.outline))).FontSize(11).Bold().Color(t.Foreground)
		})
		m.outlineList.Label = func(i int) string {
			if i < 0 || i >= len(m.outline) {
				return ""
			}
			return "大纲 " + m.outline[i].Label
		}
		ui.List(&m.outlineList, len(m.outline), func(row ui.ListRow) {
			idx := row.Index
			if idx < 0 || idx >= len(m.outline) {
				return
			}
			it := m.outline[idx]
			selected := m.outlineList.Chosen(idx)
			bg := gfx.Color{}
			if selected {
				bg = accentSoft(t, 0.14)
			}
			row.Element.FillWidth().PadSides(6, 4, 4, 6).Radius(skin.Radius(8)).MarginSides(2, 2, 1, 2).
				Background(bg).Hover(ui.Look{}.Background(accentSoft(t, 0.09))).Children(func() {
				ui.Column().FillWidth().Gap(1).Children(func() {
					who := "你"
					whoColor := accentColor(t)
					if it.Role == "assistant" {
						who = "助手"
						whoColor = t.Info
					}
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						ui.Text(who).FontSize(10).Bold().Color(whoColor)
						ui.Text(fmt.Sprintf("#%d", it.EntryIndex+1)).FontSize(10).Muted()
					})
					ui.Paragraph(it.Label, 2).FontSize(11).Color(t.Foreground)
				})
			})
		}).Label("消息大纲").Grow(1)
		if m.outlineList.Changed() {
			if sel := m.outlineList.Selected(); sel >= 0 && sel < len(m.outline) {
				target := m.outline[sel].EntryIndex
				ui.After(func() {
					m.highlightEntry = target
					if row := m.rowOfEntry(target); row >= 0 {
						m.transcriptList.ScrollTo(row, ui.ListStart)
					}
				})
			}
		}
	})
}

func statRow(t gfx.Theme, label string, n int) {
	ui.Row().FillWidth().Items(ui.Center).Children(func() {
		ui.Text(label).FontSize(11).Muted()
		ui.Spacer()
		ui.Text(formatInt(n)).FontSize(11).Color(t.Foreground).Mono()
	})
}
