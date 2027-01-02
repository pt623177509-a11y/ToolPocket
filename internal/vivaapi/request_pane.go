package vivaapi

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
	"github.com/vivaui/viva/window"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

func (m *model) requestPane(theme gfx.Theme, item *store.Item) {
	selectedCase := m.activeCaseFor(item)
	req := item.Request
	if selectedCase != nil {
		req = &selectedCase.Request
	}
	if req == nil {
		return
	}
	if pathParamsNeedSync(req) {
		store.ParseURLIntoPathParams(req)
	}
	// Keep the URL field visible: when the pane is narrower than the method,
	// prefix, send and URL controls need, URL moves to its own line.
	compact := m.requestPaneWidth() < 720
	proto := req.RequestProtocol()
	ui.Column().Fill().Children(func() {
		if selectedCase != nil {
			ui.Row().FillWidth().PadSides(8, 12, 4, 12).Gap(8).Items(ui.Center).Children(func() {
				ui.Text("当前用例").FontSize(11).Muted()
				ui.Row().PadSides(1, 6, 1, 6).Radius(skin.Radius(4)).Background(m.accentSoft(0.14)).Children(func() {
					ui.Text(selectedCase.Name).FontSize(11).Bold().Color(m.accentText())
				})
				ui.Text("修改会保存到用例；点击「发送」手动调用，接口本身不变").FontSize(11).Muted().Grow(1).Ellipsis()
				if ui.Button("打开接口标签").XSmall().Ghost().Tooltip("切换到该接口自身的请求标签").Clicked() {
					m.openRequest(item.ID)
				}
			})
		}
		// URL row: method, 前置URL, URL and send (preview lives in the send menu).
		baseToken, _, _, baseInherited := m.urlPrefixState(item, req)
		tabKey := m.activeTabKey()
		if m.urlEditKey != tabKey || m.urlEditURL != req.URL || m.urlPrefix != baseToken || m.urlInherited != baseInherited {
			m.urlEditKey = tabKey
			m.urlEditURL = req.URL
			m.urlPrefix = baseToken
			m.urlInherited = baseInherited
			m.urlEdit = baseRest(item, req, m)
		}
		methods := httpclient.Methods()
		if req.Method != "" && !containsString(methods, req.Method) {
			methods = append(append([]string{}, methods...), req.Method)
		}
		if req.Method == "" {
			req.Method = "GET"
		}
		sendWidth := float32(88)
		if compact {
			sendWidth = 72
		}
		run := m.runs[m.activeTabKey()]
		protocolAndMethod := func() {
			m.protocolButton(theme, item, req)
			if proto != store.ProtocolWebSocket {
				m.methodButton(theme, methods, req)
			}
		}
		prefixButton := func() {
			if proto != store.ProtocolWebSocket {
				m.urlPrefixButton(theme, item, req, compact, baseToken)
			}
		}
		urlControl := func() {
			urlPlaceholder := "输入请求 URL，或粘贴 cURL 命令"
			if proto == store.ProtocolWebSocket {
				urlPlaceholder = "输入 WebSocket 地址，例如 ws://localhost:8080/ws"
			} else if baseToken != "" {
				urlPlaceholder = "输入接口路径，例如 /users/1"
			}
			urlField := ui.TextField(&m.urlEdit, "URL", urlPlaceholder).Grow(1)
			if urlField.Changed() {
				if m.commitURLEdit(item, req) {
					// The prefix button was declared before the field changed;
					// repaint so it reflects the new address at once.
					m.notify()
				}
			}
			if urlField.Submitted() {
				m.send(item)
			}
		}
		actions := func() {
			switch proto {
			case store.ProtocolWebSocket:
				switch {
				case run != nil && run.wsConnecting:
					if ui.Button("连接中").Small().Outline().Disabled(true).Width(sendWidth).Clicked() {
					}
				case run != nil && run.wsConnected:
					if ui.Button("断开").Danger().Width(sendWidth).Tooltip("断开 WebSocket 连接").Clicked() {
						m.disconnectWS(m.activeTabKey())
					}
				default:
					if ui.Button("连接").Primary().Width(sendWidth).Tooltip("建立 WebSocket 连接").Clicked() {
						m.send(item)
					}
				}
			default:
				if run != nil && (run.sending || run.streaming) {
					label := "取消"
					if run.streaming {
						label = "断开"
					}
					if run.canceling {
						label = "取消中"
					}
					style := ui.Button(label).Danger().Width(sendWidth)
					tip := "取消请求 (Esc)"
					if run.streaming {
						tip = "断开事件流连接"
					}
					if style.Tooltip(tip).Clicked() {
						m.cancelRequest(item.ID)
					}
				} else {
					ui.Row().Height(32).Shrink(0).Radius(skin.Radius(6)).Background(theme.Primary).Items(ui.Center).Children(func() {
						sendBtn := ui.ButtonBase("发送").Height(32).Width(sendWidth).Radius(skin.Radius(6)).
							Hover(ui.Look{}.Background(theme.PrimaryForeground.WithAlpha(0.14))).
							Focus(ui.Look{}.Ring(2, theme.Ring)).Items(ui.Center).Justify(ui.Center).
							Tooltip("发送 (" + shortcutLabel("↵") + ")").Children(func() {
							ui.Text("发送").FontSize(theme.Metrics.FontSizeM).Bold().Color(theme.PrimaryForeground)
						})
						if sendBtn.Clicked() {
							m.send(item)
						}
						ui.Divider().Vertical().Height(18).Background(theme.PrimaryForeground.WithAlpha(0.25))
						more := ui.ButtonBase("发送选项").Height(32).Width(28).Radius(skin.Radius(6)).
							Hover(ui.Look{}.Background(theme.PrimaryForeground.WithAlpha(0.14))).
							Focus(ui.Look{}.Ring(2, theme.Ring)).Tooltip("更多发送操作").Items(ui.Center).Justify(ui.Center).
							Children(func() {
								ui.Icon(chevronDownIcon).Size(12, 12).Color(theme.PrimaryForeground)
							})
						if more.Clicked() {
							m.sendMenu = !m.sendMenu
						}
						ui.Menu(more, &m.sendMenu, func(menu *ui.MenuItems) {
							if menu.Item("预览请求…").Clicked() {
								m.sendMenu = false
								m.previewOpen = true
							}
							menu.Separator()
							if menu.Item("发送并下载…").Disabled(proto == store.ProtocolSSE).Clicked() {
								m.sendMenu = false
								m.sendAndDownload(item)
							}
						})
					})
				}
			}
		}
		if compact && proto != store.ProtocolWebSocket {
			ui.Row().FillWidth().PadSides(10, 12, 6, 12).Gap(6).Items(ui.Center).Children(func() {
				protocolAndMethod()
				urlControl()
			})
			ui.Row().FillWidth().PadSides(10, 12, 6, 12).Gap(6).Items(ui.Center).Children(func() {
				prefixButton()
				ui.Spacer()
				actions()
			})
		} else {
			ui.Row().FillWidth().PadSides(10, 12, 10, 12).Gap(8).Items(ui.Center).Children(func() {
				protocolAndMethod()
				prefixButton()
				urlControl()
				actions()
			})
		}
		if proto == store.ProtocolWebSocket {
			wsTabs := []string{"消息", "请求头", "认证", "设置"}
			if !oneOf(m.wsTab, "消息", "请求头", "认证", "设置") {
				m.wsTab = "消息"
			}
			ui.Row().PadX(8).Children(func() {
				ui.Tabs(&m.wsTab, wsTabs, nil).Line().FontSize(12).PadY(0).Gap(2)
			})
			ui.Divider()
			ui.Column().Grow(1).FillWidth().Children(func() {
				run := m.runs[m.activeTabKey()]
				switch m.wsTab {
				case "请求头":
					m.headersTab(theme, req)
				case "认证":
					m.authTab(theme, item, req)
				case "设置":
					m.requestSettingsTab(theme, item, req)
				default:
					m.wsMessagesPanel(theme, run)
				}
			})
			return
		}
		m.requestSectionTabs(theme, req)
		ui.Divider()
		ui.Column().Grow(1).FillWidth().Children(func() {
			switch normalizeReqTab(m.reqTab) {
			case "请求头":
				m.headersTab(theme, req)
			case "请求体":
				m.bodyTab(theme, item, req)
			case "认证":
				m.authTab(theme, item, req)
			case "脚本":
				m.scriptsTab(theme, req)
			case "设置":
				m.requestSettingsTab(theme, item, req)
			default:
				m.paramsTab(theme, req)
			}
		})
	})
}

// pathParamsNeedSync reports whether the request's path parameter rows do not
// match the {{name}} placeholders in its URL path (for example a URL set by an
// older workspace, an import or a test).
func pathParamsNeedSync(req *store.Request) bool {
	names := store.PathParameterNames(req.URL)
	inURL := make(map[string]bool, len(names))
	for _, n := range names {
		inURL[n] = true
	}
	have := make(map[string]bool, len(req.PathParams))
	for _, kv := range req.PathParams {
		key := strings.TrimSpace(kv.Key)
		if key == "" {
			continue
		}
		if kv.Enabled && !inURL[key] {
			return true
		}
		have[key] = true
	}
	for _, n := range names {
		if !have[n] {
			return true
		}
	}
	return false
}

// baseRest returns the editable part of the request URL after its prefix.
func baseRest(item *store.Item, req *store.Request, m *model) string {
	_, _, rest, _ := m.urlPrefixState(item, req)
	return rest
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// requestPaneWidth estimates the width available to the request pane so the
// URL row can tighten its controls when the pane is narrow.
func (m *model) requestPaneWidth() float32 {
	if m.reqLayout() == "horizontal" {
		// The splitter clamps the request pane so the response keeps its
		// minimum width; use that clamped width so controls never size for
		// room the pane does not have.
		mainW := float32(ui.PageBounds().Width) - 2*skin.IslandPad() - moduleColumnWidth - m.sideSplit.Pos - 2*skin.IslandGap()
		maxW := mainW - skin.IslandGap() - 240
		w := m.respWidthSplit.Pos
		if w > maxW {
			w = maxW
		}
		if w < 300 {
			w = 300
		}
		return w
	}
	w := float32(ui.PageBounds().Width) - 2*skin.IslandPad() - moduleColumnWidth - m.sideSplit.Pos - 4*skin.IslandGap() - 4
	if w < 240 {
		w = 640
	}
	return w
}

// urlPrefixButton shows the effective URL prefix and opens a menu to choose
// it (inherit, none, or a base URL variable), replacing the old 编辑 tab field.
func (m *model) urlPrefixButton(theme gfx.Theme, item *store.Item, req *store.Request, compact bool, token string) {
	mod, it := m.ws.FindItem(item.ID)
	if mod == nil || it == nil {
		return
	}
	_, name, _, _ := m.urlPrefixState(item, req)
	label := "前置URL"
	bg := theme.Muted.WithAlpha(0.4)
	hoverBg := theme.Hover
	border := gfx.Color{}
	fg := theme.MutedForeground
	envTag := false
	tip := "选择模块前置URL（不使用 / 环境变量），作用于整个模块"
	if token != "" && name != "" {
		if value, ok := m.resolverWithVars(nil).Lookup(name); ok && strings.TrimSpace(value) != "" {
			value = strings.TrimSpace(value)
			if env := m.ws.ActiveEnvironment(); env != nil && strings.TrimSpace(env.Name) != "" {
				// The prefix is active, so show which environment supplies it
				// as a tag instead of the resolved address.
				label = strings.TrimSpace(env.Name)
				bg = m.accentSoft(0.16)
				hoverBg = m.accentSoft(0.26)
				border = m.accentSoft(0.4)
				fg = m.accentText()
				envTag = true
				tip = "环境「" + label + "」的前置URL {{" + name + "}} → " + value + "（点击切换）"
			} else {
				label = value
				bg = m.accentSoft(0.12)
				fg = m.accentText()
				tip = "模块前置URL {{" + name + "}} → " + label + "（点击切换）"
			}
		} else {
			label = "{{" + name + "}}"
			bg = theme.Warning.WithAlpha(0.14)
			fg = theme.Warning
			tip = "模块前置URL {{" + name + "}} 未配置，点击切换"
		}
	}
	maxW := float32(180)
	if compact {
		maxW = m.requestPaneWidth() - 220
		if maxW < 64 {
			maxW = 64
		}
		if maxW > 220 {
			maxW = 220
		}
	}
	base := ui.ButtonBase("前置URL").Height(32).Shrink(0).PadSides(0, 8, 0, 8).Gap(4).Radius(skin.Radius(6)).
		Background(bg)
	if envTag {
		base = base.Border(1, border).Transition()
	}
	btn := base.Hover(ui.Look{}.Background(hoverBg)).Tooltip(tip).Children(func() {
		if envTag {
			ui.Row().Size(6, 6).Radius(3).Background(fg).Shrink(0)
			ui.Text(label).FontSize(12).Bold().Color(fg).MaxWidth(maxW).Ellipsis()
		} else {
			ui.Text(label).FontSize(12).Mono().Color(fg).MaxWidth(maxW).Ellipsis()
		}
		ui.Icon(chevronDownIcon).Size(12, 12).Color(fg)
	})
	if btn.Clicked() {
		m.urlPrefixMenu = !m.urlPrefixMenu
	}
	ui.Menu(btn, &m.urlPrefixMenu, func(menu *ui.MenuItems) {
		menu.Label("模块前置URL · " + mod.Name)
		current := mod.URLPrefix
		if current == store.URLPrefixInherit {
			current = ""
		}
		choices, labelOf := m.urlPrefixChoices(false, current)
		for _, choice := range choices {
			val := choice
			checked := current == val || (current == "" && val == store.URLPrefixNone)
			if menu.Item(labelOf(val)).Checked(checked).Clicked() {
				mod.URLPrefix = val
				it.URLPrefix = store.URLPrefixInherit
				m.urlPrefixMenu = false
				m.urlEditKey = ""
				m.persist()
				m.notify()
			}
		}
	})
}

// requestSectionTabs draws the Reva-style request sections with enabled
// counts on 参数/请求头 and a dot on sections that carry content.
func (m *model) requestSectionTabs(theme gfx.Theme, req *store.Request) {
	type section struct {
		name  string
		count int
		dot   bool
	}
	countRows := func(rows []store.KV) int {
		n := 0
		for _, kv := range rows {
			if kv.Enabled && kv.Key != "" {
				n++
			}
		}
		return n
	}
	hasScripts := false
	for _, op := range req.PreOps {
		if op.Enabled {
			hasScripts = true
			break
		}
	}
	for _, op := range req.PostOps {
		if op.Enabled {
			hasScripts = true
			break
		}
	}
	opts := req.Options()
	hasSettings := opts.TimeoutMs != 0 || opts.FollowRedirects != "" || opts.VerifyTLS != "" ||
		opts.ProxyURL != "" || opts.NoProxy != "" || opts.CookieSession
	sections := []section{
		{name: "参数", count: countRows(req.PathParams) + countRows(req.Params)},
		{name: "请求头", count: countRows(req.Headers)},
		{name: "请求体", dot: requestHasBody(req)},
		{name: "认证"},
		{name: "脚本", dot: hasScripts},
		{name: "设置", dot: hasSettings},
	}
	ui.Row().FocusGroup(ui.FocusHorizontal).PadX(4).Children(func() {
		for _, sec := range sections {
			sec := sec
			active := normalizeReqTab(m.reqTab) == sec.name ||
				(sec.name == "参数" && normalizeReqTab(m.reqTab) == "")
			ui.Key("req-section-" + sec.name)
			// The visible caption stays 设置; its accessible name avoids the
			// top bar's 设置 button.
			accessible := sec.name
			if sec.name == "设置" {
				accessible = "请求设置"
			}
			fg := theme.MutedForeground
			if active {
				fg = theme.Foreground
			}
			accent := m.accentText()
			btn := ui.ButtonBase(accessible).Height(32).Shrink(0).PadSides(0, 10, 0, 10).Gap(5).
				Transition().Hover(ui.Look{}.Background(theme.Hover)).
				Focus(ui.Look{}.Ring(2, theme.Ring)).Children(func() {
				if active {
					ui.Text(sec.name).FontSize(12).Color(fg).Bold()
				} else {
					ui.Text(sec.name).FontSize(12).Color(fg)
				}
				if sec.count > 0 {
					ui.Row().Height(16).MinWidth(16).PadSides(0, 4, 0, 4).Radius(8).Items(ui.Center).Justify(ui.Center).
						Background(theme.Muted).Children(func() {
						ui.Text(strconv.Itoa(sec.count)).FontSize(9).Color(theme.MutedForeground)
					})
				}
				if sec.dot {
					ui.Row().Size(6, 6).Radius(3).Background(accent)
				}
			})
			if active {
				btn = btn.DrawOver(func(d *ui.DrawContext) {
					r := d.Rect
					d.Canvas.Fill(ui.Rect{X: r.X + 6, Y: r.Y + r.Height - 2, Width: r.Width - 12, Height: 2}, accent)
				})
			}
			if btn.Clicked() && !active {
				m.reqTab = sec.name
				m.rememberReqTab()
				m.persist()
			}
		}
	})
}

// requestHasBody reports whether the request carries any body content, used
// for the dot on the 请求体 section.
func requestHasBody(req *store.Request) bool {
	if req == nil {
		return false
	}
	switch req.Body.Type {
	case store.BodyJSON, store.BodyText, store.BodyXML, store.BodyHTML:
		return strings.TrimSpace(req.Body.Raw) != ""
	case store.BodyBinary:
		return strings.TrimSpace(req.Body.File) != ""
	case store.BodyForm, store.BodyMultipart:
		for _, kv := range req.Body.Form {
			if kv.Enabled && kv.Key != "" {
				return true
			}
		}
	}
	return false
}

// urlPrefixVarRefs returns every variable name currently selected as a
// URLPrefix by a module, folder or interface in any project.
func (m *model) urlPrefixVarRefs() map[string]bool {
	refs := map[string]bool{}
	if m == nil || m.ws == nil {
		return refs
	}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || name == store.URLPrefixInherit || name == store.URLPrefixNone {
			return
		}
		refs[name] = true
	}
	for pi := range m.ws.Projects {
		for _, mod := range m.ws.Projects[pi].ModulesWithQuick() {
			add(mod.URLPrefix)
			for i := range mod.Items {
				add(mod.Items[i].URLPrefix)
			}
		}
	}
	return refs
}

// isURLPrefixVar reports whether key is a 前置URL (base URL) variable: it
// follows the base_ / baseUrl naming convention or a module, folder or
// interface selects it as its URLPrefix.
func (m *model) isURLPrefixVar(key string) bool {
	if isBaseURLVar(key) {
		return true
	}
	k := strings.TrimSpace(key)
	return k != "" && m.urlPrefixVarRefs()[k]
}

// urlPrefixVar reports whether key is a 前置URL variable against a refs set
// already collected by urlPrefixVarRefs.
func urlPrefixVar(key string, refs map[string]bool) bool {
	if isBaseURLVar(key) {
		return true
	}
	k := strings.TrimSpace(key)
	return k != "" && refs[k]
}

// splitBaseURLPrefix splits a leading 前置URL variable such as
// {{baseUrl}}/users into its token, variable name and the remaining URL.
// URLs without such a prefix return empty token and name.
func (m *model) splitBaseURLPrefix(raw string) (token, name, rest string) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "{{") {
		return "", "", raw
	}
	end := strings.Index(s, "}}")
	if end < 0 {
		return "", "", raw
	}
	name = strings.TrimSpace(s[2:end])
	if !m.isURLPrefixVar(name) {
		return "", "", raw
	}
	return s[:end+2], name, strings.TrimSpace(s[end+2:])
}

func (m *model) paramsTab(theme gfx.Theme, req *store.Request) {
	ui.Scroll().Grow(1).PadSides(8, 12, 10, 12).Children(func() {
		ui.Column().Gap(8).FillWidth().Children(func() {
			if len(req.PathParams) > 0 {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text("路径参数").FontSize(12).Bold()
					ui.Text("路径中的 {{参数名}} 在此填写值，发送时替换到接口路径").FontSize(11).Muted().Grow(1).Ellipsis()
				})
				m.kvEditor(theme, &req.PathParams, kvOpts{
					prefix:           "路径参数",
					keyPlaceholder:   "路径参数名",
					valuePlaceholder: "路径参数值",
					keyReadOnly:      true,
					noAdd:            true,
					onRemove: func(kv store.KV) {
						req.URL = store.RemovePathParam(req.URL, kv.Key)
						store.ParseURLIntoPathParams(req)
					},
					onChange: func() { m.persist() },
				})
				ui.Divider()
				ui.Text("查询参数").FontSize(12).Bold()
			}
			m.kvEditor(theme, &req.Params, kvOpts{
				prefix:           "参数",
				keyPlaceholder:   "参数名",
				valuePlaceholder: "参数值",
				addLabel:         "＋ 添加参数",
				showType:         true,
				onChange: func() {
					store.BuildURLFromParams(req)
					m.persist()
				},
			})
		})
	})
}

func (m *model) headersTab(theme gfx.Theme, req *store.Request) {
	ui.Scroll().Grow(1).PadSides(8, 12, 10, 12).Children(func() {
		m.kvEditor(theme, &req.Headers, kvOpts{
			prefix:           "请求头",
			keyPlaceholder:   "Header 名称",
			valuePlaceholder: "Header 值",
			addLabel:         "＋ 添加请求头",
			showType:         true,
			keyChoices:       commonRequestHeaders,
			onChange:         func() { m.persist() },
		})
	})
}

type kvOpts struct {
	prefix           string
	keyPlaceholder   string
	valuePlaceholder string
	addLabel         string
	onChange         func()
	onRemove         func(store.KV)
	allowFile        bool
	requestID        string
	showType         bool
	keyChoices       []string
	keyReadOnly      bool
	noAdd            bool
}

var chevronDownIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(6, 9), gfx.LineTo(12, 15), gfx.LineTo(18, 9),
}}

var commonRequestHeaders = []string{
	"Accept", "Accept-Encoding", "Accept-Language", "Authorization", "Cache-Control",
	"Connection", "Content-Length", "Content-Type", "Cookie", "Host", "Origin", "Referer",
	"User-Agent", "X-Requested-With", "X-API-Key", "X-Request-ID", "X-Trace-ID",
	"Range", "If-Match", "If-None-Match", "Content-Disposition",
}

func (m *model) kvMenuPtr(id string) *bool {
	if m.kvMenus == nil {
		m.kvMenus = map[string]*bool{}
	}
	if p, ok := m.kvMenus[id]; ok {
		return p
	}
	p := new(bool)
	m.kvMenus[id] = p
	return p
}

var paramTypes = []string{store.ParamString, store.ParamInteger, store.ParamNumber, store.ParamBoolean, store.ParamObject, store.ParamArray}

func paramTypeLabel(t string) string {
	switch t {
	case store.ParamInteger:
		return "整数"
	case store.ParamNumber:
		return "数字"
	case store.ParamBoolean:
		return "布尔"
	case store.ParamObject:
		return "对象"
	case store.ParamArray:
		return "数组"
	default:
		return "字符串"
	}
}

// kvKeyWidth 按当前条目中最长的参数名测量宽度，并给值列留出空间。
func (m *model) kvKeyWidth(kvs []store.KV, opts kvOpts) float32 {
	theme := ui.PageTheme()
	style := gfx.TextStyle{Size: theme.Metrics.FontSizeM}
	w := float32(110)
	for i := range kvs {
		if kvs[i].Key == "" {
			continue
		}
		if cw := ui.Canvas().TextWidthStyle(kvs[i].Key, style) + 2*theme.Metrics.TextInsetX() + 12; cw > w {
			w = cw
		}
	}
	// Fixed columns: 启用 26, 类型 96, 保密 38, 删除 44, gaps 8 each,
	// plus the pane's border and inner padding.
	fixed := float32(26 + 38 + 44 + 16 + 2 + 24)
	gaps := 4
	if opts.showType {
		fixed += 96
		gaps++
	}
	if opts.allowFile {
		fixed += 38
		gaps++
	}
	fixed += float32(gaps) * 8
	room := m.requestPaneWidth() - fixed - 120
	if room < 110 {
		room = 110
	}
	if w > room {
		w = room
	}
	if w > 320 {
		w = 320
	}
	return w
}

// kvNarrow reports whether the key/value table is too narrow for one row of
// columns; the value field then takes a line of its own so it stays visible.
func (m *model) kvNarrow() bool {
	return m.requestPaneWidth() < 560
}

func (m *model) kvEditor(theme gfx.Theme, kvs *[]store.KV, opts kvOpts) {
	keyWidth := m.kvKeyWidth(*kvs, opts)
	narrow := m.kvNarrow()
	ui.Column().Gap(2).Children(func() {
		// Column headings, aligned with the data rows below.
		muted := theme.MutedForeground
		if !narrow {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).PadSides(6, 8, 6, 8).Background(theme.Muted.WithAlpha(0.45)).Radius(skin.Radius(4)).Children(func() {
				ui.Text("启用").FontSize(10).Color(muted).Width(26).TextCenter()
				if opts.showType {
					ui.Text("类型").FontSize(11).Color(muted).Width(96)
				}
				ui.Text(opts.prefix + "名").FontSize(11).Color(muted).Width(keyWidth)
				ui.Text(opts.prefix + "值").FontSize(11).Color(muted).Grow(1)
				ui.Text("保密").FontSize(11).Color(muted).Width(38).TextCenter()
				if opts.allowFile {
					ui.Text("文件").FontSize(11).Color(muted).Width(38).TextCenter()
				}
				ui.Text("操作").FontSize(11).Color(muted).Width(40).TextCenter()
			})
		}
		if len(*kvs) == 0 {
			ui.Row().FillWidth().PadSides(10, 8, 10, 8).Children(func() {
				ui.Text("暂无条目，点击下方按钮添加").FontSize(12).Muted()
			})
		}
		for i := 0; i < len(*kvs); i++ {
			kv := &(*kvs)[i]
			ui.Key(kv.ID)
			kvID := kv.ID
			rowBg := gfx.Color{}
			if i%2 == 1 {
				rowBg = theme.Muted.WithAlpha(0.28)
			}
			changed := false
			valueChanged := false
			enabled := func() {
				ui.Row().Width(26).Justify(ui.Center).Children(func() {
					if toggleCheck(theme, kv.Enabled, opts.prefix+"启用").Tooltip("启用这一行").Clicked() {
						kv.Enabled = !kv.Enabled
						changed = true
					}
				})
			}
			typeControl := func() {
				if !opts.showType {
					return
				}
				if kv.Type == "" {
					kv.Type = store.ParamString
				}
				width := float32(96)
				if narrow {
					width = 84
				}
				typeSel := ui.Select(&kv.Type, paramTypes, paramTypeLabel).Width(width).Label(opts.prefix + "类型")
				if typeSel.Changed() {
					if kv.Type == store.ParamBoolean && kv.Value != "true" && kv.Value != "false" {
						kv.Value = "true"
					}
					changed = true
				}
			}
			keyControl := func() {
				keyField := ui.TextField(&kv.Key, opts.prefix+"名", opts.keyPlaceholder).Small()
				if opts.keyReadOnly {
					keyField = keyField.ReadOnly(true)
				}
				if narrow {
					keyField = keyField.Grow(1)
				} else {
					keyField = keyField.Width(keyWidth)
				}
				if len(opts.keyChoices) > 0 {
					menuPtr := m.kvMenuPtr(kvID)
					keyField = keyField.Action(chevronDownIcon, "选择常用"+opts.prefix)
					if keyField.ActionClicked() {
						*menuPtr = !*menuPtr
					}
					ui.Menu(keyField, menuPtr, func(menu *ui.MenuItems) {
						menu.Label("常用请求头")
						for _, name := range opts.keyChoices {
							n := name
							if menu.Item(n).Clicked() {
								kv.Key = n
								*menuPtr = false
								changed = true
							}
						}
					})
				}
				if keyField.Changed() {
					changed = true
				}
			}
			valueControl := func() {
				ui.Row().Grow(1).Gap(4).Items(ui.Center).Children(func() {
					if opts.showType && kv.Type == store.ParamBoolean {
						valSel := ui.Select(&kv.Value, []string{"true", "false"}, nil).Width(110).Label(opts.prefix + "值")
						valueChanged = valSel.Changed()
					} else {
						placeholder := opts.valuePlaceholder
						if opts.showType {
							switch kv.Type {
							case store.ParamInteger:
								placeholder = "整数，例如 1"
							case store.ParamNumber:
								placeholder = "数字，例如 1.5"
							case store.ParamObject:
								placeholder = `JSON 对象，例如 {"a":1}`
							case store.ParamArray:
								placeholder = "JSON 数组，例如 [1,2]"
							}
						}
						valueField := ui.TextField(&kv.Value, opts.prefix+"值", placeholder).Grow(1).Small()
						if kv.Secret {
							valueField = valueField.Secure()
						}
						if valueField.Changed() {
							valueChanged = true
						}
						if opts.allowFile && kv.IsFile {
							if ui.Button("选择文件").XSmall().Outline().Tooltip("选择要上传的文件").Clicked() {
								m.pickUploadFile(opts.requestID, kvID)
							}
						}
					}
				})
			}
			secretControl := func() {
				if toggleChip(theme, kv.Secret, opts.prefix+"保密", "保密").Tooltip("值存入系统钥匙串，不写入工作区文件").Clicked() {
					kv.Secret = !kv.Secret
					changed = true
				}
			}
			fileControl := func() {
				if opts.allowFile {
					if toggleChip(theme, kv.IsFile, opts.prefix+"文件", "文件").Tooltip("把这一行的值作为上传文件路径").Clicked() {
						kv.IsFile = !kv.IsFile
						changed = true
					}
				}
			}
			removeControl := func() {
				m.deleteButton("kv:"+kvID, "删除这一行", func() {
					removed := *kv
					removeKVByID(kvs, kvID)
					if opts.onRemove != nil {
						opts.onRemove(removed)
					}
					if opts.onChange != nil {
						opts.onChange()
					}
					m.persist()
				})
			}
			finish := func() {
				if valueChanged {
					changed = true
				}
				if changed {
					if opts.onChange != nil {
						opts.onChange()
					}
					m.persist()
				}
			}
			if narrow {
				// Two lines: the value field gets a full-width line of its
				// own instead of collapsing to zero beside the other columns.
				ui.Column().FillWidth().Gap(4).PadSides(4, 8, 4, 8).Radius(skin.Radius(6)).Background(rowBg).Children(func() {
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						enabled()
						typeControl()
						keyControl()
						removeControl()
					})
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						valueControl()
						secretControl()
						fileControl()
					})
				})
			} else {
				ui.Row().FillWidth().Height(40).Gap(8).Items(ui.Center).PadSides(4, 8, 4, 8).Radius(skin.Radius(6)).Background(rowBg).Children(func() {
					enabled()
					typeControl()
					keyControl()
					valueControl()
					secretControl()
					fileControl()
					removeControl()
				})
			}
			finish()
		}
		if opts.noAdd {
			return
		}
		ui.Row().PadSides(6, 4, 0, 4).Children(func() {
			if ui.Button(opts.addLabel).Small().Ghost().Clicked() {
				row := store.KV{ID: store.NewID("kv"), Enabled: true}
				if opts.showType {
					// Give the row its type now: a default filled in during a
					// later paint would look like a second edit to undo.
					row.Type = store.ParamString
				}
				*kvs = append(*kvs, row)
				if opts.onChange != nil {
					opts.onChange()
				}
				m.persist()
			}
		})
	})
}

// explicitURLPrefixName returns the base URL variable at the start of an
// address, such as baseUrl in {{baseUrl}}/users.
func (m *model) explicitURLPrefixName(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "{{") {
		return ""
	}
	end := strings.Index(s, "}}")
	if end < 0 {
		return ""
	}
	name := strings.TrimSpace(s[2:end])
	if !m.isURLPrefixVar(name) {
		return ""
	}
	return name
}

// dominantModuleURLPrefix returns the 前置URL variable used explicitly by the
// largest number of request addresses in a module.
func (m *model) dominantModuleURLPrefix(mod *store.Module) (string, int) {
	if mod == nil {
		return "", 0
	}
	counts := map[string]int{}
	var order []string
	for i := range mod.Items {
		it := &mod.Items[i]
		if it.Kind != store.KindRequest || it.Request == nil {
			continue
		}
		name := m.explicitURLPrefixName(it.Request.URL)
		if name == "" {
			continue
		}
		if counts[name] == 0 {
			order = append(order, name)
		}
		counts[name]++
	}
	best, bestCount := "", 0
	for _, name := range order {
		if counts[name] > bestCount {
			best, bestCount = name, counts[name]
		}
	}
	return best, bestCount
}

// alignItemURLPrefix gives an interface whose explicit address prefix differs
// from the module's 前置URL its own configuration instead of inheriting.
func (m *model) alignItemURLPrefix(mod *store.Module, item *store.Item) bool {
	if mod == nil || item == nil || item.Kind != store.KindRequest || item.Request == nil {
		return false
	}
	explicit := m.explicitURLPrefixName(item.Request.URL)
	if explicit == "" {
		return false
	}
	if item.URLPrefix != "" && item.URLPrefix != store.URLPrefixInherit {
		return false
	}
	modulePrefix := mod.URLPrefix
	if modulePrefix == store.URLPrefixInherit || modulePrefix == store.URLPrefixNone {
		modulePrefix = ""
	}
	if explicit != modulePrefix {
		item.URLPrefix = explicit
		return true
	}
	return false
}

// alignModuleURLPrefixes applies the module's 前置URL to interfaces and gives
// differing ones their own configuration.
func (m *model) alignModuleURLPrefixes(mod *store.Module) bool {
	if mod == nil {
		return false
	}
	changed := false
	if mod.URLPrefix == "" {
		if name, _ := m.dominantModuleURLPrefix(mod); name != "" {
			mod.URLPrefix = name
			changed = true
		}
	}
	for i := range mod.Items {
		if m.alignItemURLPrefix(mod, &mod.Items[i]) {
			changed = true
		}
	}
	return changed
}

// syncModuleURLPrefixes configures every module from its most used 前置URL and
// aligns interface overrides when a workspace is opened.
func (m *model) syncModuleURLPrefixes() bool {
	changed := false
	for pi := range m.ws.Projects {
		for _, mod := range m.ws.Projects[pi].ModulesWithQuick() {
			if m.alignModuleURLPrefixes(mod) {
				changed = true
			}
		}
	}
	return changed
}

// urlPrefixState describes the URL prefix shown beside the URL field: an
// explicit leading {{baseUrl}} variable in req.URL, or the inherited module /
// folder prefix for a relative address. rest is the part the field edits.
func (m *model) urlPrefixState(item *store.Item, req *store.Request) (token, name, rest string, inherited bool) {
	if req == nil {
		return "", "", "", false
	}
	if token, name, rest := m.splitBaseURLPrefix(req.URL); token != "" {
		return token, name, rest, false
	}
	if item == nil {
		return "", "", req.URL, false
	}
	trimmed := strings.TrimSpace(req.URL)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(trimmed, "{{") {
		return "", "", req.URL, false
	}
	mod, it := m.ws.FindItem(item.ID)
	if mod == nil || it == nil {
		return "", "", req.URL, false
	}
	name, _ = mod.EffectiveURLPrefix(it)
	if name == "" {
		return "", "", req.URL, false
	}
	return "{{" + name + "}}", name, req.URL, true
}

// commitURLEdit applies the path typed into the URL field to req, keeping an
// explicit prefix token or treating the stored address as relative when the
// prefix is inherited. It reports whether the shown prefix changed.
func (m *model) commitURLEdit(item *store.Item, req *store.Request) bool {
	oldToken, oldInherited := m.urlPrefix, m.urlInherited
	typed := m.urlEdit
	trimmed := strings.TrimSpace(typed)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "curl ") || strings.HasPrefix(lower, "curl.exe ") {
		m.urlPrefix, m.urlInherited = "", false
		req.URL = trimmed
		m.urlEdit = trimmed
		m.urlEditURL = trimmed
		if !m.pasteCurlInto(item, trimmed) {
			m.toaster.Show("cURL 解析失败", "请检查命令格式", ui.ToastError)
			store.ParseURLIntoParams(req)
			store.ParseURLIntoPathParams(req)
			m.persist()
		}
		return oldToken != "" || oldInherited
	}
	full := typed
	absolute := strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
	explicit := false
	if token, _, _ := m.splitBaseURLPrefix(typed); token != "" {
		explicit = true
	}
	if !absolute && !explicit && oldToken != "" && !oldInherited {
		full = oldToken + typed
	}
	req.URL = full
	token, _, rest, inherited := m.urlPrefixState(item, req)
	if (token != oldToken || inherited != oldInherited) && rest != typed {
		m.urlEdit = rest
	}
	m.urlPrefix, m.urlInherited = token, inherited
	m.urlEditURL = full
	if mod, it := m.ws.FindItem(item.ID); mod != nil && it != nil {
		m.alignItemURLPrefix(mod, it)
	}
	store.ParseURLIntoParams(req)
	store.ParseURLIntoPathParams(req)
	m.persist()
	return token != oldToken || inherited != oldInherited
}

// applyURLPrefix prepends the effective URL prefix variable to a relative
// request address when the interface, folder or module configures one.
func (m *model) applyURLPrefix(item *store.Item, req *store.Request) {
	if item == nil || req == nil {
		return
	}
	trimmed := strings.TrimSpace(req.URL)
	if trimmed == "" {
		return
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(trimmed, "{{") {
		return
	}
	mod, it := m.ws.FindItem(item.ID)
	if mod == nil || it == nil {
		return
	}
	name, _ := mod.EffectiveURLPrefix(it)
	if name == "" {
		return
	}
	req.URL = "{{" + name + "}}" + req.URL
}

// urlPrefixChoices lists the URL prefix options for a module, folder or
// interface: 继承上级 (when allowed), 不使用, and every base URL variable of the
// active environment and the global scope.
func (m *model) urlPrefixChoices(includeInherit bool, current string) ([]string, func(string) string) {
	values := make([]string, 0, 8)
	if includeInherit {
		values = append(values, store.URLPrefixInherit)
	}
	values = append(values, store.URLPrefixNone)
	seen := map[string]bool{}
	refs := m.urlPrefixVarRefs()
	add := func(k string) {
		k = strings.TrimSpace(k)
		if k == "" || !urlPrefixVar(k, refs) || seen[k] {
			return
		}
		seen[k] = true
		values = append(values, k)
	}
	if env := m.ws.ActiveEnvironment(); env != nil {
		for i := range env.Vars {
			if env.Vars[i].Enabled {
				add(env.Vars[i].Key)
			}
		}
	}
	for i := range m.ws.Globals {
		if m.ws.Globals[i].Enabled {
			add(m.ws.Globals[i].Key)
		}
	}
	if current != "" && current != store.URLPrefixInherit && current != store.URLPrefixNone && !seen[current] {
		seen[current] = true
		values = append(values, current)
	}
	r := m.resolver()
	label := func(v string) string {
		switch v {
		case store.URLPrefixInherit:
			return "继承上级"
		case store.URLPrefixNone:
			return "不使用"
		}
		if val, ok := r.Lookup(v); ok && strings.TrimSpace(val) != "" {
			return "{{" + v + "}} · " + val
		}
		return "{{" + v + "}}（未配置值）"
	}
	return values, label
}

// urlPrefixSelector edits the 前置URL setting of a folder or interface.
func (m *model) urlPrefixSelector(theme gfx.Theme, mod *store.Module, item *store.Item, label string, onChange func()) {
	if item.URLPrefix == "" {
		item.URLPrefix = store.URLPrefixInherit
	}
	values, labelFn := m.urlPrefixChoices(true, item.URLPrefix)
	ui.Column().Gap(5).Children(func() {
		ui.Text(label).FontSize(12).Color(theme.MutedForeground)
		if ui.Select(&item.URLPrefix, values, labelFn).Width(300).Label("前置URL").Changed() {
			if onChange != nil {
				onChange()
			}
		}
		m.urlPrefixSummary(theme, mod, item)
	})
}

// urlPrefixSummary shows which URL prefix is in effect and where it comes from.
func (m *model) urlPrefixSummary(theme gfx.Theme, mod *store.Module, item *store.Item) {
	name, source := mod.EffectiveURLPrefix(item)
	text := "当前未使用前置URL（" + source + "）"
	color := theme.MutedForeground
	if name != "" {
		text = "当前生效的前置URL：{{" + name + "}}"
		if val, ok := m.resolver().Lookup(name); ok && strings.TrimSpace(val) != "" {
			text += " → " + val
		}
		text += "（来源：" + source + "）"
	} else if strings.Contains(source, "不使用") {
		color = theme.Warning
	}
	ui.Text(text).FontSize(11).Color(color).Ellipsis()
}

var bodyTypes = []string{
	store.BodyNone, store.BodyJSON, store.BodyText, store.BodyXML,
	store.BodyHTML, store.BodyForm, store.BodyMultipart, store.BodyBinary, store.BodyGraphQL,
}

func bodyTypeLabel(t string) string {
	switch t {
	case store.BodyNone:
		return "无"
	case store.BodyJSON:
		return "JSON"
	case store.BodyText:
		return "文本 (text/plain)"
	case store.BodyXML:
		return "XML"
	case store.BodyHTML:
		return "HTML"
	case store.BodyForm:
		return "表单 (x-www-form-urlencoded)"
	case store.BodyMultipart:
		return "表单 (form-data)"
	case store.BodyBinary:
		return "二进制文件"
	case store.BodyGraphQL:
		return "GraphQL"
	default:
		return t
	}
}

func (m *model) bodyTab(theme gfx.Theme, item *store.Item, req *store.Request) {
	if req.Body.Type == "" {
		req.Body.Type = store.BodyNone
	}
	ui.Column().Grow(1).FillWidth().PadSides(8, 12, 10, 12).Gap(8).Children(func() {
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			ui.Text("类型").Muted().FontSize(12)
			if ui.Select(&req.Body.Type, bodyTypes, bodyTypeLabel).Width(230).Label("请求体类型").Changed() {
				m.bodyKey = ""
				m.rememberReqTab()
				m.persist()
			}
			switch req.Body.Type {
			case store.BodyJSON:
				jsonViewBefore := m.jsonView
				ui.Choice(&m.jsonView, []string{"源码", "结构"}, nil).Label("JSON 视图")
				if m.jsonView != jsonViewBefore {
					m.persist()
				}
				if m.jsonView == "源码" {
					if ui.Button("格式化 JSON").Small().Ghost().Tooltip("格式化请求体中的 JSON").Clicked() {
						if out, ok := httpclient.PrettyJSON([]byte(req.Body.Raw)); ok {
							req.Body.Raw = string(out)
							m.bodyKey = ""
							m.persist()
						} else {
							m.toaster.Show("JSON 格式错误", "无法格式化，请检查请求体", ui.ToastWarning)
						}
					}
				}
			case store.BodyBinary:
				pathText := req.Body.File
				if pathText == "" {
					pathText = "未选择文件"
				}
				ui.Text(pathText).FontSize(12).Muted().Grow(1).Ellipsis()
				if ui.Button("选择文件").Small().Outline().Clicked() {
					m.pickBinaryFile(item.ID)
				}
			case store.BodyGraphQL:
				if ui.Button("加载 Schema").Small().Outline().Tooltip("通过当前地址、变量与认证自省获取 GraphQL Schema").Clicked() {
					m.openGraphQLSchema(item, req)
				}
			}
		})
		switch req.Body.Type {
		case store.BodyNone:
			ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text("该请求没有请求体").Muted()
			})
		case store.BodyJSON:
			if m.jsonView == "结构" {
				m.jsonStructureView(theme, item, req)
			} else {
				m.bodyEditorView(req, item, theme)
			}
		case store.BodyText, store.BodyXML, store.BodyHTML:
			m.bodyEditorView(req, item, theme)
		case store.BodyForm:
			ui.Scroll().Grow(1).Children(func() {
				m.kvEditor(theme, &req.Body.Form, kvOpts{
					prefix:           "表单",
					keyPlaceholder:   "字段名",
					valuePlaceholder: "字段值",
					addLabel:         "＋ 添加字段",
					onChange:         func() { m.persist() },
				})
			})
		case store.BodyMultipart:
			ui.Scroll().Grow(1).Children(func() {
				m.kvEditor(theme, &req.Body.Form, kvOpts{
					prefix:           "表单",
					keyPlaceholder:   "字段名",
					valuePlaceholder: "字段值或文件路径",
					addLabel:         "＋ 添加字段",
					allowFile:        true,
					requestID:        item.ID,
					onChange:         func() { m.persist() },
				})
			})
		case store.BodyBinary:
			ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Children(func() {
				if req.Body.File == "" {
					ui.Text("点击上方「选择文件」选择要上传的二进制文件").Muted()
				} else {
					ui.Text("将以 application/octet-stream 上传：" + req.Body.File).Muted()
				}
			})
		case store.BodyGraphQL:
			ui.Scroll().Grow(1).FillWidth().Children(func() {
				ui.Column().Gap(8).FillWidth().Children(func() {
					ui.Column().Gap(4).FillWidth().Children(func() {
						ui.Text("Query").FontSize(12).Bold()
						if ui.TextArea(&req.Body.Query, "GraphQL Query", "query {\n  …\n}").Height(150).Changed() {
							m.persist()
						}
					})
					ui.Column().Gap(4).FillWidth().Children(func() {
						ui.Text("Variables (JSON)").FontSize(12).Bold()
						if ui.TextArea(&req.Body.Variables, "GraphQL Variables", `{"id": 1}`).Height(90).Changed() {
							m.persist()
						}
					})
				})
			})
		}
	})
}

func bodyLanguage(t string) string {
	switch t {
	case store.BodyJSON:
		return "json"
	case store.BodyXML:
		return "xml"
	case store.BodyHTML:
		return "html"
	default:
		return "text"
	}
}

// bodyEditorView keeps one code editor alive for the active request and body
// type, recreating its document when the raw text was changed from outside
// (formatting, cURL paste, switching requests).
func (m *model) bodyEditorView(req *store.Request, item *store.Item, theme gfx.Theme) {
	raw := req.Body.Raw
	key := item.ID + "|" + req.Body.Type
	if m.bodyEditor == nil || m.bodyKey != key || m.bodySynced != raw {
		doc := text.NewEditor(raw)
		lang := bodyLanguage(req.Body.Type)
		indentAfter := "{["
		if lang == "xml" || lang == "html" {
			indentAfter = "<{"
		}
		doc.SetCode(text.CodeOptions{TabWidth: 2, HardTabs: false, AutoIndent: true, AutoClose: true, IndentAfter: indentAfter, LineComment: "//"})
		ed := codeeditor.New(doc)
		ed.Snapshot.LineNumbers = true
		ed.Snapshot.ShowCaret = true
		ed.Snapshot.Wrap = true
		ed.Snapshot.Placeholder = "输入请求体…"
		m.bodyEditor = ed
		m.bodyDoc = doc
		// Own the native text events so Enter can run the JSON/auto-indent
		// newline instead of the text model's plain line break.
		m.bodyInput.Editor = nil
		m.bodyInput.OnEvent = m.bodyTextEvent
		m.bodyInput.State = bodyTextState(doc)
		ed.Text = func(window.TextInputContext) *window.TextInput {
			m.bodyInput.State = bodyTextState(doc)
			return &m.bodyInput
		}
		ed.Key = m.bodyKeyHandler
		m.bodyKey = key
		m.bodyType = req.Body.Type
		m.bodyReqID = item.ID
		m.bodySynced = raw
	}
	lang := bodyLanguage(req.Body.Type)
	m.bodyEditor.Snapshot.Language = lang
	m.bodyEditor.Snapshot.Highlight = m.highlighterFor(lang)
	// Viva 0.7.1's ui.Control declares a default text hit before the code editor
	// paints its own (transparent, self-placed) hit; the text service reads the
	// first one, drawing a second copy of the JSON and limiting pointer placement
	// to one native line. Share the control's identity and make that first hit a
	// presentational group so only the editor's painted hit owns text input.
	ui.Part("editor")
	editorID := ui.ID()
	ui.Part("editor")
	editorView := codeeditor.View("请求体编辑器", m.bodyEditor).
		HitWith(editorID, "请求体编辑器", gfx.HitOptions{Role: gfx.RoleGroup, Cursor: gfx.PointerCursorText, Presentational: true})
	editorView.Grow(1).FillWidth()
	if editorView.Shortcut(ui.Primary, "f") {
		if !m.openResponseFind() {
			m.focusSeq++
			m.ifaceFocusReq = m.focusSeq
		}
	}
	if m.bodyDoc != nil {
		cur := m.bodyDoc.String()
		if cur != req.Body.Raw {
			req.Body.Raw = cur
			m.bodySynced = cur
			m.persist()
		}
	}
}

func bodyTextState(doc *text.Editor) window.TextState {
	if doc == nil {
		return window.TextState{}
	}
	sel := doc.Selection()
	comp, composing := doc.Composition()
	return window.TextState{
		Value:                doc.String(),
		Selection:            window.TextRange{Start: sel.Start, End: sel.End},
		SelectionReversed:    sel.Start != sel.End && doc.Caret() == sel.Start,
		Composition:          window.TextRange{Start: comp.Start, End: comp.End},
		Composing:            composing,
		TentativeComposition: doc.TentativeCompositionEnabled(),
		CompositionIdentity:  doc.TentativeCompositionIdentity(),
	}
}

// bodyTextEvent applies native text-service events to the body document. Enter
// (and Shift+Enter) gets the code-aware newline with JSON indentation.
func (m *model) bodyTextEvent(event window.TextEvent) (window.TextState, error) {
	doc := m.bodyDoc
	if doc == nil {
		return window.TextState{}, fmt.Errorf("请求体编辑器未就绪")
	}
	if event.Kind == window.TextCommandEvent && event.CompositionPhase == 0 &&
		(event.Command == window.TextInsertNewline || event.Command == window.TextInsertLineBreak) {
		if m.bodyType == store.BodyJSON {
			jsonNewline(doc)
		} else {
			options, _ := doc.Code()
			doc.InsertNewlineCode(options)
		}
		return bodyTextState(doc), nil
	}
	event.Apply(doc)
	return bodyTextState(doc), nil
}

func (m *model) bodyKeyHandler(event gfx.KeyEvent) gfx.EventResult {
	doc := m.bodyDoc
	if doc == nil || m.bodyEditor == nil {
		return gfx.EventResult{}
	}
	if command, ok := components.CodeEditorCommandForKey(event); ok && command.Apply(doc) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	// Enter inserts a newline with auto-indent; the native text path does not
	// know how to indent a code document. JSON bodies indent by nesting depth so
	// one-line objects broken with Enter line up too.
	if event.Key == gfx.KeyEnter && event.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta) == 0 {
		if m.bodyType == store.BodyJSON {
			jsonNewline(doc)
		} else {
			options, _ := doc.Code()
			doc.InsertNewlineCode(options)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement == components.TextareaMoveNone {
		return gfx.EventResult{}
	}
	value := doc.String()
	to := m.bodyEditor.Code.Move(value, doc.ByteOffset(doc.Caret()), movement)
	doc.MoveTo(utf8.RuneCountInString(value[:to]), extend)
	return gfx.EventResult{Handled: true, Repaint: true}
}

var moduleAuthTypes = []string{store.AuthNone, store.AuthBearer, store.AuthBasic, store.AuthAPIKey}
var folderAuthTypes = []string{store.AuthInherit, store.AuthNone, store.AuthBearer, store.AuthBasic, store.AuthAPIKey}
var requestAuthTypes = []string{store.AuthInherit, store.AuthNone, store.AuthBearer, store.AuthBasic, store.AuthAPIKey}

func authTypeLabel(t string) string {
	switch t {
	case store.AuthInherit:
		return "继承上级"
	case store.AuthBearer:
		return "Bearer Token"
	case store.AuthBasic:
		return "Basic Auth"
	case store.AuthAPIKey:
		return "API Key"
	default:
		return "无认证"
	}
}

func authIsConfigured(a store.Auth) bool {
	return a.Type == store.AuthBearer || a.Type == store.AuthBasic || a.Type == store.AuthAPIKey
}

func authValueDisplay(v string, secret bool) string {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return "（空）"
	}
	if secret {
		if strings.HasPrefix(trimmed, "{{") && strings.HasSuffix(trimmed, "}}") {
			return trimmed
		}
		return "••••••"
	}
	return v
}

// authTag is the small badge shown on modules and folders that have explicit auth.
func (m *model) authTag() ui.Box {
	return ui.Row().PadSides(1, 5, 1, 5).Shrink(0).Radius(skin.Radius(6)).Background(m.accentSoft(0.14)).Children(func() {
		ui.Text("认证").FontSize(9).Bold().Color(m.accentText())
	})
}

func (m *model) authSummary(theme gfx.Theme, eff store.Auth) {
	line := func(label, value string) {
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(label).FontSize(12).Color(theme.MutedForeground).Width(64)
			ui.Text(value).FontSize(12).Mono().Grow(1)
		})
	}
	ui.Column().Gap(6).Pad(10).Radius(skin.Radius(8)).Background(theme.Muted.WithAlpha(0.5)).Children(func() {
		switch eff.Type {
		case store.AuthBearer:
			line("类型", "Bearer Token")
			line("Token", authValueDisplay(eff.Token, eff.TokenSecret))
		case store.AuthBasic:
			line("类型", "Basic Auth")
			line("用户名", authValueDisplay(eff.Username, false))
			line("密码", authValueDisplay(eff.Password, eff.PasswordSecret))
		case store.AuthAPIKey:
			line("类型", "API Key")
			line("Key 名称", authValueDisplay(eff.Key, false))
			line("Key 值", authValueDisplay(eff.Value, eff.ValueSecret))
			in := eff.In
			if in == "" {
				in = "header"
			}
			if in == "query" {
				line("位置", "查询参数 (Query)")
			} else {
				line("位置", "请求头 (Header)")
			}
		default:
			ui.Text("该请求发送时不携带认证信息").FontSize(12).Muted()
		}
	})
}

func (m *model) authTab(theme gfx.Theme, item *store.Item, req *store.Request) {
	if req.Auth.Type == "" {
		req.Auth.Type = store.AuthInherit
	}
	ui.Scroll().Grow(1).PadSides(8, 12, 10, 12).Children(func() {
		ui.Column().Gap(12).Children(func() {
			ui.Column().Gap(4).Children(func() {
				ui.Text("认证类型").Muted().FontSize(12)
				if ui.Select(&req.Auth.Type, requestAuthTypes, authTypeLabel).Width(260).Label("认证类型").Changed() {
					m.persist()
				}
			})
			switch req.Auth.Type {
			case store.AuthInherit:
				mod, cur := m.ws.FindItem(item.ID)
				if mod == nil || cur == nil {
					ui.Text("无法解析上级认证").Muted()
					return
				}
				eff, source := mod.EffectiveAuth(cur)
				ui.Column().Gap(8).Children(func() {
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Row().PadSides(1, 6, 1, 6).Radius(skin.Radius(6)).Background(m.accentSoft(0.14)).Children(func() {
							ui.Text("继承").FontSize(10).Bold().Color(m.accentText())
						})
						if source == "未配置" {
							ui.Text("上级未配置认证").FontSize(13).Bold()
						} else {
							ui.Text("继承自" + source).FontSize(13).Bold()
						}
					})
					m.authSummary(theme, eff)
					ui.Text("在文件夹或模块的右键菜单 →「认证设置…」中修改上级认证；或在上方选择其他认证类型覆盖。").FontSize(12).Muted()
				})
			case store.AuthNone:
				ui.Text("该请求不使用认证（覆盖上级配置）").Muted()
			default:
				m.authFields(theme, &req.Auth, "req", func() { m.persist() })
			}
		})
	})
}

// authFields declares the inputs for an explicit auth type. The variable
// button on each field inserts an environment or global variable.
func (m *model) authFields(theme gfx.Theme, auth *store.Auth, keyPrefix string, onChange func()) {
	switch auth.Type {
	case store.AuthBearer:
		m.authField(theme, keyPrefix+":token", "Token", "输入 Bearer Token，或选择环境变量", &auth.Token, &auth.TokenSecret, onChange)
	case store.AuthBasic:
		m.authField(theme, keyPrefix+":user", "用户名", "输入用户名，或选择环境变量", &auth.Username, nil, onChange)
		m.authField(theme, keyPrefix+":pass", "密码", "输入密码，或选择环境变量", &auth.Password, &auth.PasswordSecret, onChange)
	case store.AuthAPIKey:
		m.authField(theme, keyPrefix+":key", "Key 名称", "例如 X-API-Key", &auth.Key, nil, onChange)
		m.authField(theme, keyPrefix+":value", "Key 值", "输入 API Key，或选择环境变量", &auth.Value, &auth.ValueSecret, onChange)
		ui.Column().Gap(4).Children(func() {
			ui.Text("添加到").Muted().FontSize(12)
			if auth.In == "" {
				auth.In = "header"
			}
			if ui.Select(&auth.In, []string{"header", "query"}, func(s string) string {
				if s == "query" {
					return "查询参数 (Query)"
				}
				return "请求头 (Header)"
			}).Width(220).Label("API Key 位置").Changed() {
				if onChange != nil {
					onChange()
				}
			}
		})
	}
}

func (m *model) authVarOpenPtr(key string) *bool {
	if m.authVarMenus == nil {
		m.authVarMenus = map[string]*bool{}
	}
	if p, ok := m.authVarMenus[key]; ok {
		return p
	}
	p := new(bool)
	m.authVarMenus[key] = p
	return p
}

func (m *model) authField(theme gfx.Theme, key, label, placeholder string, value *string, secret *bool, onChange func()) {
	ui.Column().Gap(4).Children(func() {
		ui.Text(label).Muted().FontSize(12)
		ui.Row().Gap(6).Items(ui.Center).Children(func() {
			box := ui.TextField(value, label, placeholder).Grow(1)
			if secret != nil && *secret {
				box = box.Secure()
			}
			changed := box.Changed()
			ptr := m.authVarOpenPtr(key)
			varBtn := ui.Button("变量").XSmall().Ghost().Tooltip("选择环境变量填入（{{变量}}）")
			if varBtn.Clicked() {
				*ptr = !*ptr
			}
			ui.Menu(varBtn, ptr, func(menu *ui.MenuItems) {
				m.authVarMenu(menu, key, value, onChange)
			})
			if secret != nil {
				if toggleChip(theme, *secret, key+"保密", "保密").Tooltip("值存入系统钥匙串，不写入工作区文件").Clicked() {
					*secret = !*secret
					changed = true
				}
			}
			if changed && onChange != nil {
				onChange()
			}
		})
	})
}

func (m *model) authVarMenu(menu *ui.MenuItems, key string, value *string, onChange func()) {
	ptr := m.authVarOpenPtr(key)
	selectVar := func(name string) {
		*value = "{{" + name + "}}"
		*ptr = false
		if onChange != nil {
			onChange()
		}
	}
	added := false
	if env := m.ws.ActiveEnvironment(); env != nil {
		labeled := false
		for i := range env.Vars {
			v := env.Vars[i]
			if !v.Enabled || v.Key == "" {
				continue
			}
			if !labeled {
				menu.Label("环境变量 · " + env.Name)
				labeled = true
			}
			name := v.Key
			if menu.Item("{{" + name + "}}").Clicked() {
				selectVar(name)
			}
			added = true
		}
	}
	labeledGlobals := false
	for i := range m.ws.Globals {
		v := m.ws.Globals[i]
		if !v.Enabled || v.Key == "" {
			continue
		}
		if !labeledGlobals {
			menu.Label("全局变量")
			labeledGlobals = true
		}
		name := v.Key
		if menu.Item("{{" + name + "}}").Clicked() {
			selectVar(name)
		}
		added = true
	}
	menu.Separator()
	menu.Label("动态变量")
	for _, name := range []string{"$timestamp", "$uuid", "$randomInt"} {
		n := name
		if menu.Item("{{" + n + "}}").Clicked() {
			selectVar(n)
		}
		added = true
	}
	if !added {
		menu.Label("暂无可用变量")
	}
}

// jsonNewline inserts a newline indented by the JSON nesting depth at the
// caret. When the caret sits right after an opener it delegates to the editor's
// InsertNewlineCode so an auto-inserted closing bracket moves to its own line.
func jsonNewline(doc *text.Editor) {
	options, _ := doc.Code()
	runes := []rune(doc.String())
	sel := doc.Selection()
	if sel.Start > len(runes) {
		sel.Start = len(runes)
	}
	if sel.End > len(runes) {
		sel.End = len(runes)
	}
	before := runes[:sel.Start]
	lastNonSpace := rune(0)
	for i := len(before) - 1; i >= 0; i-- {
		if before[i] != ' ' && before[i] != '\t' && before[i] != '\r' && before[i] != '\n' {
			lastNonSpace = before[i]
			break
		}
	}
	if lastNonSpace == '{' || lastNonSpace == '[' {
		doc.InsertNewlineCode(options)
		return
	}
	depth := jsonBraceDepth(before)
	nextNonSpace := rune(0)
	for i := sel.End; i < len(runes); i++ {
		if runes[i] != ' ' && runes[i] != '\t' && runes[i] != '\r' && runes[i] != '\n' {
			nextNonSpace = runes[i]
			break
		}
	}
	if (nextNonSpace == '}' || nextNonSpace == ']') && depth > 0 {
		depth--
	}
	doc.Insert("\n" + strings.Repeat(" ", depth*2))
}

func jsonBraceDepth(runes []rune) int {
	depth := 0
	inString := false
	escaped := false
	for _, r := range runes {
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if r == '\\' {
				escaped = true
				continue
			}
			if r == '"' {
				inString = false
			}
			continue
		}
		switch r {
		case '"':
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			if depth > 0 {
				depth--
			}
		}
	}
	return depth
}
