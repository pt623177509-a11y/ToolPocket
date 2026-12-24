package vivaapi

import (
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/store"
)

// page declares the whole window. It runs again on every repaint and reads the
// model; clicks and shortcuts change the model where they are declared.
const (
	islandPad            float32 = 8
	islandGap            float32 = 8
	islandRadius         float32 = 14
	paneSplitter         float32 = 1
	minRequestPaneHeight float32 = 170
)

// trackSidebarWidth remembers a width the user dragged or moved with the
// keyboard so the next launch reopens with it. Automatic fitting records its
// own width in sidePosSeen, so it is not mistaken for a user choice.
func (m *model) trackSidebarWidth() {
	if m.sideSplit.Pos == m.sidePosSeen {
		return
	}
	m.sidePosSeen = m.sideSplit.Pos
	m.sideManual = true
	m.ws.UI.SidebarWidth = m.sideSplit.Pos
	m.persist()
}

// trackResponseHeight 只保存用户调整的位置，不保存因窗口变小而临时限位的位置。
func (m *model) trackResponseHeight() {
	pos, span := m.respSplit.Pos, m.respSplit.Span
	changed := span > 0 && span == m.respSpanSeen && pos != m.respPosSeen
	m.respPosSeen, m.respSpanSeen = pos, span
	if changed {
		m.ws.UI.RespHeight = pos
		m.persist()
	}
}

// hiddenIdleSplitter turns the splitter into an invisible drag strip in the
// gray gap between islands: no line is drawn, even while hovered or dragged.
func hiddenIdleSplitter(theme gfx.Theme, b ui.Box, label string, first, second float32) ui.Box {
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

func (m *model) page() {
	if time.Since(m.lastWorkspaceCheck) >= 500*time.Millisecond {
		m.lastWorkspaceCheck = time.Now()
		m.reloadWorkspaceIfChanged()
	}
	if m.pendingToast[0] != "" {
		kind := ui.ToastInfo
		if m.pendingToast[2] == "error" {
			kind = ui.ToastError
		}
		m.toaster.Show(m.pendingToast[0], m.pendingToast[1], kind)
		m.pendingToast = [3]string{}
	}

	// Shortcuts are declared where they act.
	if ui.Shortcut(ui.Primary, "enter") {
		m.send(m.ws.ActiveRequest())
	}
	if ui.Shortcut(ui.Primary, "n") {
		m.newRequestDialog("")
	}
	if ui.Shortcut(ui.Primary, "w") {
		if id := m.ws.ActiveTabKey(); id != "" {
			m.closeTab(id)
		}
	}
	if ui.Shortcut(ui.Primary, "f") {
		m.focusSeq++
		if m.sideTab == "历史" {
			m.historyFocusReq = m.focusSeq
		} else {
			m.ifaceFocusReq = m.focusSeq
		}
	}
	if ui.Shortcut(ui.Primary, "z") {
		m.undo()
	}
	if ui.Shortcut(0, "escape") {
		if id := m.ws.ActiveTabKey(); id != "" {
			m.cancelRequest(id)
		}
	}

	m.syncReqTabForActiveTab()
	// The first paint runs on the window thread, where asking the platform
	// for its appearance is safe.
	if !m.systemSynced {
		m.systemSynced = true
		m.syncSystemAppearance()
	}
	if m.nativeSyncPending {
		m.syncNativeAppearance()
	}

	if m.deleteArmed != "" && time.Since(m.deleteArmedAt) > deleteArmWindow {
		m.deleteArmed = ""
	}
	m.clearDragRegistry()
	m.trackSidebarWidth()
	m.trackResponseHeight()

	theme := *ui.PageTheme()
	ui.Row().Fill().Background(theme.Background).Pad(islandPad).Children(func() {
		m.moduleBar(theme)
		m.sidebar(theme)
		splitterMargin := (islandGap - paneSplitter) / 2
		hiddenIdleSplitter(theme, ui.Splitter(&m.sideSplit), "调整侧栏宽度", 190, 430).MarginX(splitterMargin)
		ui.Column().Grow(1).FillHeight().Children(func() {
			m.topBar(theme)
			m.mainArea(theme)
		})
	})
	m.dialogs(theme)
	ui.Toasts(&m.toaster)
}

// islandPanel styles one floating panel of the page. The panels sit on the
// window background with a soft outline and shadow, separated by gaps.
func islandPanel(theme gfx.Theme) ui.Box {
	return ui.Column().Radius(islandRadius).Border(1, theme.Border).Background(theme.Card).Shadow(gfx.ShadowSM).Clip()
}

// mainArea is the request/response work area for the active tab.
func (m *model) mainArea(theme gfx.Theme) {
	if m.editingFolderID != "" {
		mod, folder := m.ws.FindItem(m.editingFolderID)
		if mod != nil && folder != nil && folder.Kind == store.KindFolder {
			islandPanel(theme).Grow(1).FillWidth().Children(func() {
				m.folderEditor(theme, mod, folder)
			})
			return
		}
		m.editingFolderID = ""
	}
	item := m.ws.ActiveRequest()
	if item == nil {
		m.emptyMain(theme)
		return
	}
	splitterMargin := (islandGap - paneSplitter) / 2
	ui.Column().Grow(1).Children(func() {
		islandPanel(theme).Height(m.respSplit.Pos).Children(func() {
			m.requestPane(theme, item)
		})
		hiddenIdleSplitter(theme, ui.Splitter(&m.respSplit), "调整请求与响应的高度", minRequestPaneHeight, 140).MarginY(splitterMargin)
		islandPanel(theme).Grow(1).Children(func() {
			m.responsePane(theme, item)
		})
	})
}

func (m *model) emptyMain(theme gfx.Theme) {
	islandPanel(theme).Grow(1).Fill().Items(ui.Center).Justify(ui.Center).Gap(12).Children(func() {
		ui.Column().Size(56, 56).Radius(16).Items(ui.Center).Justify(ui.Center).
			Background(m.accentSoft(0.12)).Children(func() {
			ui.Text("⇄").FontSize(24).Bold().Color(m.accentText())
		})
		ui.Text("选择一个接口开始调试").FontSize(17).Bold()
		ui.Text("从左侧选择接口，或新建接口、粘贴 cURL 开始").Muted().FontSize(13)
		ui.Row().Gap(8).Children(func() {
			if ui.Button("新建接口").Primary().Clicked() {
				m.newRequestDialog("")
			}
			if ui.Button("粘贴 cURL").Outline().Clicked() {
				m.curlText = ""
				m.curlOpen = true
			}
		})
	})
}

// methodBadge is the soft colored method pill shown in lists, tabs and history.
func methodBadge(method string, theme gfx.Theme, width float32) ui.Box {
	return methodBadgeSized(method, theme, width, 18, 9)
}

func methodBadgeSized(method string, theme gfx.Theme, width, height, fontSize float32) ui.Box {
	if method == "" {
		method = "GET"
	}
	color := methodColor(method, theme)
	return ui.Row().Width(width).Height(height).Shrink(0).Radius(4).Justify(ui.Center).Items(ui.Center).
		Background(color.WithAlpha(0.14)).Children(func() {
		ui.Text(method).FontSize(fontSize).Bold().Color(color)
	})
}

func methodColor(method string, theme gfx.Theme) gfx.Color {
	switch strings.ToUpper(method) {
	case "GET", "HEAD":
		return theme.Success
	case "POST":
		return theme.Info
	case "PUT", "PATCH":
		return theme.Warning
	case "DELETE":
		return theme.Danger
	default:
		return theme.MutedForeground
	}
}

func statusColor(code int, theme gfx.Theme) gfx.Color {
	switch {
	case code >= 500:
		return theme.Danger
	case code >= 400:
		return theme.Warning
	case code >= 300:
		return theme.Info
	case code >= 200:
		return theme.Success
	default:
		return theme.MutedForeground
	}
}

// toggleCheck is a compact checkbox-like hit target; its label is the
// accessible name and the check mark shows when on.
func toggleCheck(theme gfx.Theme, on bool, label string) ui.Box {
	bg := gfx.Color{}
	fg := theme.Foreground
	if on {
		bg = theme.Primary
		fg = theme.PrimaryForeground
	}
	return ui.Column().Size(20, 20).Radius(4).Items(ui.Center).Justify(ui.Center).
		Border(1, theme.Border).Background(bg).Hit(ui.ID(), label).Children(func() {
		if on {
			ui.Text("✓").FontSize(12).Color(fg)
		}
	})
}

// toggleChip is a small on/off text button.
func toggleChip(theme gfx.Theme, on bool, label, text string) ui.Box {
	bg := gfx.Color{}
	fg := theme.MutedForeground
	if on {
		bg = theme.Primary
		fg = theme.PrimaryForeground
	}
	return ui.Row().PadSides(3, 6, 3, 6).Height(24).Radius(4).Border(1, theme.Border).
		Items(ui.Center).Justify(ui.Center).Background(bg).Transition().
		Hover(ui.Look{}.Background(theme.Hover)).Hit(ui.ID(), label).Children(func() {
		ui.Text(text).FontSize(11).Color(fg)
	})
}

func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return "?"
}
