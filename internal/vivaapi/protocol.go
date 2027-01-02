package vivaapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

// ---------- protocol selector ----------

func protocolLabel(p string) string {
	switch p {
	case store.ProtocolSSE:
		return "SSE"
	case store.ProtocolWebSocket:
		return "WS"
	default:
		return "HTTP"
	}
}

// protocolButton selects the request protocol (HTTP / SSE / WebSocket) and
// applies the defaults each protocol needs.
func (m *model) protocolButton(theme gfx.Theme, item *store.Item, req *store.Request) {
	cur := req.RequestProtocol()
	btn := ui.ButtonBase("协议").Height(32).Shrink(0).PadSides(0, 8, 0, 8).Gap(4).Radius(skin.Radius(6)).
		Background(theme.Muted.WithAlpha(0.4)).Hover(ui.Look{}.Background(theme.Hover)).
		Tooltip("选择请求协议：HTTP / SSE / WebSocket").Children(func() {
		ui.Text(protocolLabel(cur)).FontSize(12).Mono().Bold()
		ui.Icon(chevronDownIcon).Size(12, 12).Color(theme.MutedForeground)
	})
	if btn.Clicked() {
		m.protocolMenu = !m.protocolMenu
	}
	ui.Menu(btn, &m.protocolMenu, func(menu *ui.MenuItems) {
		menu.Label("请求协议")
		options := []struct{ value, label string }{
			{store.ProtocolHTTP, "HTTP"},
			{store.ProtocolSSE, "SSE (事件流)"},
			{store.ProtocolWebSocket, "WebSocket"},
		}
		for _, opt := range options {
			val := opt.value
			if menu.Item(opt.label).Checked(cur == val).Clicked() {
				m.protocolMenu = false
				m.setProtocol(req, val)
				m.persist()
				m.notify()
			}
		}
	})
}

// methodButton selects the request method with the same look as the protocol
// button beside it and a menu of the methods.
func (m *model) methodButton(theme gfx.Theme, methods []string, req *store.Request) {
	btn := ui.ButtonBase("请求方法").Height(32).Shrink(0).PadSides(0, 8, 0, 8).Gap(4).Radius(skin.Radius(6)).
		Background(theme.Muted.WithAlpha(0.4)).Hover(ui.Look{}.Background(theme.Hover)).
		Tooltip("选择请求方法").Children(func() {
		ui.Text(req.Method).FontSize(12).Mono().Bold()
		ui.Icon(chevronDownIcon).Size(12, 12).Color(theme.MutedForeground)
	})
	if btn.Clicked() {
		m.methodMenu = !m.methodMenu
	}
	ui.Menu(btn, &m.methodMenu, func(menu *ui.MenuItems) {
		menu.Label("请求方法")
		for _, method := range methods {
			val := method
			if menu.Item(val).Checked(req.Method == val).Clicked() {
				m.methodMenu = false
				req.Method = val
				if _, remembered := m.ws.UI.ReqTabs[m.activeReqKey()]; !remembered {
					m.reqTab = m.defaultReqTab()
				}
				m.persist()
				m.notify()
			}
		}
	})
}

// setProtocol changes the request protocol and adds the headers the protocol
// expects (SSE defaults to GET + Accept: text/event-stream).
func (m *model) setProtocol(req *store.Request, proto string) {
	if req == nil {
		return
	}
	if proto == store.ProtocolHTTP {
		req.Protocol = ""
		return
	}
	req.Protocol = proto
	if proto == store.ProtocolSSE {
		if strings.TrimSpace(req.Method) == "" {
			req.Method = "GET"
		}
		hasAccept := false
		for i := range req.Headers {
			if req.Headers[i].Enabled && strings.EqualFold(req.Headers[i].Key, "Accept") {
				hasAccept = true
				break
			}
		}
		if !hasAccept {
			req.Headers = append(req.Headers, store.KV{ID: store.NewID("kv"), Key: "Accept", Value: "text/event-stream", Enabled: true})
		}
	}
}

// clientFor returns the HTTP client for one send: the shared client with
// configured mTLS certificates, or the per module/environment in-memory
// cookie session client when 使用临时 Cookie 会话 is on.
func (m *model) clientFor(req store.Request, sessionKey string) *httpclient.Client {
	certs := m.sendCerts()
	if req.Options().CookieSession {
		if m.manualCookies == nil {
			m.manualCookies = map[string]*httpclient.Client{}
		}
		session := m.manualCookies[sessionKey]
		if session == nil {
			session = httpclient.NewClient()
			m.manualCookies[sessionKey] = session
		}
		return session.WithCerts(certs)
	}
	return m.client.WithCerts(certs)
}

// ---------- SSE ----------

func (m *model) startSSE(id string, req store.Request, resolved store.Request, settings store.Settings, caseID, caseName, sessionKey string) {
	ctx, cancel := context.WithCancel(context.Background())
	m.cancels[id] = cancel
	run := &requestRun{isSSE: true, sending: true, startedAt: time.Now(), caseID: caseID, caseName: caseName}
	m.runs[id] = run
	m.respTab = "事件流"
	client := m.clientFor(resolved, sessionKey)
	go func() {
		err := client.OpenSSE(ctx, resolved, settings,
			func(resp *httpclient.Response) {
				m.post(func() {
					if m.runs[id] != run {
						return
					}
					run.resp = resp
					run.sending = false
					run.streaming = true
					run.version++
					m.notify()
				})
			},
			func(ev httpclient.SSEEvent) {
				m.post(func() {
					if m.runs[id] != run {
						return
					}
					run.sseEvents = append(run.sseEvents, sseEventRecord{Event: ev.Event, Data: ev.Data, ID: ev.ID, Retry: ev.Retry, At: ev.At})
					m.notify()
				})
			})
		m.post(func() { m.finishSSE(id, run, err) })
	}()
}

func (m *model) finishSSE(id string, run *requestRun, err error) {
	delete(m.cancels, id)
	if m.runs[id] != run {
		return
	}
	run.sending = false
	run.streaming = false
	run.sseDone = true
	if err != nil && !run.canceling && err.Error() != "" {
		if run.resp == nil {
			run.resp = &httpclient.Response{}
		}
		if run.resp.Error == "" {
			run.resp.Error = err.Error()
		}
	}
	if run.resp == nil {
		run.resp = &httpclient.Response{Status: "事件流已结束"}
	}
	run.resp.Duration = time.Since(run.startedAt)
	entry := store.HistoryEntry{
		Method: "GET", Status: run.resp.StatusCode, DurationMs: run.resp.Duration.Milliseconds(), Error: run.resp.Error,
	}
	if run.resp.Actual != nil {
		entry.Method = run.resp.Actual.Method
		entry.URL = run.resp.Actual.URL
	}
	m.ws.AddHistory(entry)
	run.version++
	m.persist()
	m.notify()
}

// responseSSE renders the 事件流 tab.
func (m *model) responseSSE(theme gfx.Theme, run *requestRun) {
	ui.Column().Grow(1).FillWidth().Children(func() {
		ui.Row().FillWidth().PadSides(8, 12, 4, 12).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(fmt.Sprintf("事件流（%d 个事件）", len(run.sseEvents))).FontSize(12).Bold()
			if run.streaming {
				ui.Spinner().Size(12, 12)
				ui.Text("接收中…").Muted().FontSize(11)
				if ui.Button("断开连接").XSmall().DangerOutline().Clicked() {
					m.cancelRequest(m.activeTabKey())
				}
			} else if run.sseDone {
				ui.Text("连接已结束").Muted().FontSize(11)
			}
		})
		ui.Scroll().Grow(1).FillWidth().PadSides(8, 12, 8, 12).Gap(6).Children(func() {
			if len(run.sseEvents) == 0 {
				ui.Text("等待事件…").Muted().FontSize(12).Pad(8)
				return
			}
			for i, ev := range run.sseEvents {
				ui.KeyInt(i)
				ui.Column().Gap(2).FillWidth().Pad(8).Radius(skin.Radius(6)).Background(theme.Muted.WithAlpha(0.3)).Children(func() {
					meta := fmt.Sprintf("#%d %s · %s", i+1, ev.Event, ev.At.Format("15:04:05"))
					if ev.ID != "" {
						meta += " · id=" + ev.ID
					}
					ui.Text(meta).FontSize(10).Muted()
					ui.Wrap(ev.Data).FontSize(12).Mono().FillWidth()
				})
			}
		})
	})
}

// ---------- WebSocket ----------

func (m *model) startWS(id string, resolved store.Request, settings store.Settings, sessionKey string) {
	if existing := m.runs[id]; existing != nil && (existing.wsConnecting || existing.wsConnected) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancels[id] = cancel
	run := &requestRun{isWS: true, wsConnecting: true, startedAt: time.Now()}
	m.runs[id] = run
	client := m.clientFor(resolved, sessionKey)
	go func() {
		conn, resp, err := client.DialWS(ctx, resolved, settings)
		m.post(func() {
			if m.runs[id] != run {
				if conn != nil {
					_ = conn.Close()
				}
				return
			}
			run.wsConnecting = false
			run.version++
			if err != nil {
				run.wsConnected = false
				run.wsErr = err.Error()
				if run.resp == nil {
					run.resp = &httpclient.Response{}
				}
				run.resp.Error = err.Error()
				delete(m.cancels, id)
				m.notify()
				return
			}
			run.wsConn = conn
			run.wsConnected = true
			run.wsErr = ""
			run.resp = resp
			m.notify()
			go m.readWS(id, run, conn, ctx)
		})
	}()
}

func (m *model) readWS(id string, run *requestRun, conn *httpclient.WSConn, ctx context.Context) {
	for {
		op, data, err := conn.ReadMessage()
		now := time.Now()
		if err != nil {
			m.post(func() {
				if m.runs[id] != run || run.wsConn != conn {
					return
				}
				run.wsConnected = false
				run.wsConn = nil
				delete(m.cancels, id)
				if err != io.EOF && ctx.Err() == nil {
					run.wsErr = err.Error()
				}
				run.version++
				m.notify()
			})
			return
		}
		text := string(data)
		if op == httpclient.WSOpcodeBinary {
			text = fmt.Sprintf("（二进制 %d 字节）%s", len(data), base64.StdEncoding.EncodeToString(data))
		}
		m.post(func() {
			if m.runs[id] != run {
				return
			}
			run.wsMessages = append(run.wsMessages, wsMessageRecord{Outgoing: false, Opcode: op, Data: text, At: now})
			m.notify()
		})
	}
}

func (m *model) disconnectWS(id string) {
	run := m.runs[id]
	if run == nil {
		return
	}
	if cancel, ok := m.cancels[id]; ok {
		cancel()
		delete(m.cancels, id)
	}
	if run.wsConn != nil {
		conn := run.wsConn
		run.wsConn = nil
		go func() { _ = conn.Close() }()
	}
	run.wsConnecting = false
	run.wsConnected = false
	run.version++
	m.notify()
}

// wsMessagesPanel is the 消息 tab of a WebSocket request: the frame log and
// the composer.
func (m *model) wsMessagesPanel(theme gfx.Theme, run *requestRun) {
	if m.wsDraftKey != m.activeReqKey() {
		m.wsDraftKey = m.activeReqKey()
		m.wsDraft = ""
	}
	if m.wsTab == "" {
		m.wsTab = "消息"
	}
	ui.Column().Grow(1).FillWidth().Children(func() {
		ui.Row().FillWidth().PadSides(8, 12, 6, 12).Gap(8).Items(ui.Center).Children(func() {
			status := "未连接"
			dot := theme.MutedForeground
			switch {
			case run != nil && run.wsConnecting:
				status, dot = "连接中…", theme.Warning
			case run != nil && run.wsConnected:
				status, dot = "已连接", theme.Success
			case run != nil && run.wsErr != "":
				status, dot = "连接失败："+run.wsErr, theme.Danger
			}
			ui.Row().Size(8, 8).Radius(4).Background(dot)
			ui.Text(status).FontSize(12).Color(dot).Grow(1).Ellipsis()
			if run != nil && len(run.wsMessages) > 0 {
				if ui.Button("清空消息").XSmall().Ghost().Clicked() {
					run.wsMessages = nil
				}
			}
		})
		ui.Scroll().Grow(1).FillWidth().PadSides(8, 12, 6, 12).Gap(6).Children(func() {
			if run == nil || len(run.wsMessages) == 0 {
				ui.Text("连接后在这里查看收发的消息帧").Muted().FontSize(12).Pad(8)
				return
			}
			for i, msg := range run.wsMessages {
				ui.KeyInt(i)
				ui.Column().Gap(2).FillWidth().Pad(8).Radius(skin.Radius(6)).Background(theme.Muted.WithAlpha(0.3)).Children(func() {
					label := "← 收到"
					if msg.Outgoing {
						label = "→ 发送"
					}
					ui.Text(fmt.Sprintf("%s · %s", label, msg.At.Format("15:04:05"))).FontSize(10).Muted()
					ui.Wrap(msg.Data).FontSize(12).Mono().FillWidth()
				})
			}
		})
		ui.Divider()
		ui.Row().FillWidth().PadSides(8, 12, 8, 12).Gap(8).Items(ui.Center).Children(func() {
			send := func() {
				text := m.wsDraft
				if strings.TrimSpace(text) == "" || run == nil || !run.wsConnected || run.wsConn == nil {
					return
				}
				if err := run.wsConn.SendText(text); err != nil {
					m.toaster.Show("发送失败", err.Error(), ui.ToastError)
					return
				}
				run.wsMessages = append(run.wsMessages, wsMessageRecord{Outgoing: true, Opcode: httpclient.WSOpcodeText, Data: text, At: time.Now()})
				m.wsDraft = ""
				m.notify()
			}
			connected := run != nil && run.wsConnected
			field := ui.TextField(&m.wsDraft, "WebSocket 消息", "输入要发送的文本消息").Grow(1).Disabled(!connected)
			if field.Submitted() {
				send()
			}
			if ui.Button("发送消息").Primary().Small().Disabled(!connected).Clicked() {
				send()
			}
		})
	})
}

// wsSummaryPane replaces the response pane for WebSocket requests.
func (m *model) wsSummaryPane(theme gfx.Theme, run *requestRun) {
	ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
		ui.Column().Size(44, 44).Radius(skin.Radius(12)).Items(ui.Center).Justify(ui.Center).
			Background(m.accentSoft(0.1)).Children(func() {
			ui.Text("WS").FontSize(14).Bold().Color(m.accentText())
		})
		ui.Text("WebSocket 会话").FontSize(15).Bold()
		status := "尚未连接"
		col := theme.MutedForeground
		switch {
		case run != nil && run.wsConnecting:
			status, col = "连接中…", theme.Warning
		case run != nil && run.wsConnected:
			status, col = "已连接", theme.Success
		case run != nil && run.wsErr != "":
			status, col = "连接失败："+run.wsErr, theme.Danger
		case run != nil && run.wsMessages != nil:
			status = "连接已断开"
		}
		ui.Text(status).FontSize(12).Color(col)
		ui.Text("在请求区的「消息」页签中连接并收发消息帧").Muted().FontSize(12)
	})
}

// activeProtocol returns the protocol of the active request or case.
func (m *model) activeProtocol(item *store.Item) string {
	if cs := m.activeCaseFor(item); cs != nil {
		return cs.Request.RequestProtocol()
	}
	if item != nil && item.Request != nil {
		return item.Request.RequestProtocol()
	}
	return store.ProtocolHTTP
}

// ---------- GraphQL schema ----------

type gqlSchema struct {
	QueryType string
	Types     []gqlType
}

type gqlType struct {
	Name   string
	Kind   string
	Fields []gqlField
}

type gqlField struct {
	Name string
	Type string
}

type gqlTypeRef struct {
	Kind   string      `json:"kind"`
	Name   string      `json:"name"`
	OfType *gqlTypeRef `json:"ofType"`
}

func (r *gqlTypeRef) String() string {
	if r == nil {
		return ""
	}
	if r.OfType == nil {
		if r.Name != "" {
			return r.Name
		}
		return r.Kind
	}
	inner := r.OfType.String()
	switch r.Kind {
	case "LIST":
		return "[" + inner + "]"
	case "NON_NULL":
		return inner + "!"
	default:
		return inner
	}
}

// openGraphQLSchema loads the schema of the active GraphQL request and opens
// the schema dialog.
func (m *model) openGraphQLSchema(item *store.Item, req *store.Request) {
	if item == nil || req == nil {
		return
	}
	m.gqlOpen = true
	m.gqlSearch = ""
	m.loadGraphQLSchema(item, req)
}

func (m *model) loadGraphQLSchema(item *store.Item, req *store.Request) {
	key := item.ID + "|" + m.activeReqKey()
	m.gqlKey = key
	m.gqlLoading = true
	m.gqlErr = ""
	// Build the introspection request from the current request's URL, headers,
	// auth and variables, replacing only its body.
	r := store.CloneRequest(*req)
	m.applyURLPrefix(item, &r)
	rules := m.resolver()
	r = rules.ResolveRequest(r)
	payload, _ := json.Marshal(map[string]any{"query": httpclient.GraphQLIntrospectionQuery})
	r.Protocol = ""
	r.Method = "POST"
	r.Body = store.Body{Type: store.BodyJSON, Raw: string(payload)}
	hasCT := false
	for i := range r.Headers {
		if r.Headers[i].Enabled && strings.EqualFold(r.Headers[i].Key, "Content-Type") {
			r.Headers[i].Value = "application/json"
			hasCT = true
		}
	}
	if !hasCT {
		r.Headers = append(r.Headers, store.KV{ID: store.NewID("kv"), Key: "Content-Type", Value: "application/json", Enabled: true})
	}
	m.attachPersistedCookies(&r)
	settings := m.ws.Settings
	client := m.client.WithCerts(m.sendCerts())
	go func() {
		resp := client.Send(context.Background(), r, settings)
		var schema *gqlSchema
		var errText string
		if resp.Error != "" {
			errText = resp.Error
		} else {
			schema, errText = parseGraphQLSchema(resp.Body)
		}
		m.post(func() {
			if m.gqlKey != key {
				return
			}
			m.gqlLoading = false
			if errText != "" {
				m.gqlErr = "加载 Schema 失败：" + errText
				m.gqlSchema = nil
			} else {
				m.gqlSchema = schema
				m.gqlErr = ""
			}
			m.notify()
		})
	}()
}

func parseGraphQLSchema(body []byte) (*gqlSchema, string) {
	var payload struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
		Data struct {
			Schema *struct {
				QueryType struct {
					Name string `json:"name"`
				} `json:"queryType"`
				Types []struct {
					Name   string `json:"name"`
					Kind   string `json:"kind"`
					Fields []struct {
						Name string      `json:"name"`
						Type *gqlTypeRef `json:"type"`
					} `json:"fields"`
				} `json:"types"`
			} `json:"__schema"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, "响应不是有效的 JSON"
	}
	if len(payload.Errors) > 0 {
		return nil, payload.Errors[0].Message
	}
	if payload.Data.Schema == nil {
		return nil, "响应中没有 __schema"
	}
	out := &gqlSchema{QueryType: payload.Data.Schema.QueryType.Name}
	for _, t := range payload.Data.Schema.Types {
		if strings.HasPrefix(t.Name, "__") || t.Name == "" {
			continue
		}
		gt := gqlType{Name: t.Name, Kind: t.Kind}
		for _, f := range t.Fields {
			gt.Fields = append(gt.Fields, gqlField{Name: f.Name, Type: f.Type.String()})
		}
		out.Types = append(out.Types, gt)
	}
	sort.Slice(out.Types, func(i, j int) bool {
		if out.Types[i].Name == out.QueryType {
			return true
		}
		if out.Types[j].Name == out.QueryType {
			return false
		}
		return out.Types[i].Name < out.Types[j].Name
	})
	return out, ""
}

// graphQLSchemaDialog shows the loaded schema with a type/field search filter.
func (m *model) graphQLSchemaDialog(theme gfx.Theme) {
	if !m.gqlOpen {
		return
	}
	ui.Modal(&m.gqlOpen, "GraphQL Schema", ui.ModalSpec{Width: 660}, func() {
		ui.Column().Gap(8).FillWidth().Children(func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				ui.TextField(&m.gqlSearch, "搜索 Schema", "按类型名或字段名筛选").Grow(1).Small()
				if ui.Button("重新加载").XSmall().Outline().Clicked() {
					if item, req := m.activePreviewRequest(); item != nil {
						m.loadGraphQLSchema(item, req)
					}
				}
			})
			switch {
			case m.gqlLoading:
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					ui.Spinner().Size(14, 14)
					ui.Text("正在自省获取 Schema…").Muted().FontSize(12)
				})
			case m.gqlErr != "":
				ui.Text(m.gqlErr).Color(theme.Danger).FontSize(12)
			case m.gqlSchema == nil:
				ui.Text("尚未加载 Schema").Muted().FontSize(12)
			default:
				query := strings.ToLower(strings.TrimSpace(m.gqlSearch))
				ui.Scroll().Grow(1).MaxHeight(380).FillWidth().Children(func() {
					ui.Column().Gap(8).FillWidth().Children(func() {
						shown := 0
						for i, t := range m.gqlSchema.Types {
							fields := make([]gqlField, 0, len(t.Fields))
							for _, f := range t.Fields {
								if query == "" || strings.Contains(strings.ToLower(t.Name), query) || strings.Contains(strings.ToLower(f.Name), query) {
									fields = append(fields, f)
								}
							}
							if query != "" && len(fields) == 0 && !strings.Contains(strings.ToLower(t.Name), query) {
								continue
							}
							shown++
							ui.KeyInt(i)
							ui.Column().Gap(2).FillWidth().Pad(8).Radius(skin.Radius(6)).Background(theme.Muted.WithAlpha(0.3)).Children(func() {
								ui.Row().Gap(6).Items(ui.Center).Children(func() {
									ui.Text(t.Name).FontSize(12).Bold().Mono()
									ui.Text(t.Kind).FontSize(9).Muted()
								})
								for _, f := range fields {
									ui.Text(f.Name + ": " + f.Type).FontSize(11).Mono().Muted()
								}
							})
						}
						if shown == 0 {
							ui.Text("没有匹配的类型或字段").Muted().FontSize(12)
						}
					})
				})
			}
		})
	}, func() {
		if ui.Button("关闭").Primary().Clicked() {
			m.gqlOpen = false
		}
	})
}
