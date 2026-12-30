package vivaapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	uiimage "github.com/vivaui/viva/ui/image"
	"github.com/vivaui/viva/ui/textview"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

const (
	// detailDefaultHeight is how tall the decoded detailMessage pane opens;
	// detailMinContent and detailMinBlock are the limits its splitter keeps.
	detailDefaultHeight float32 = 180
	detailMinContent    float32 = 100
	detailMinBlock      float32 = 64
)

func (m *model) responsePane(theme gfx.Theme, item *store.Item) {
	run := m.runs[m.activeTabKey()]
	if m.activeProtocol(item) == store.ProtocolWebSocket {
		m.wsSummaryPane(theme, run)
		return
	}
	ui.Column().Grow(1).FillWidth().Children(func() {
		// Status row.
		ui.Flow().FillWidth().PadSides(8, 12, 6, 12).Gap(10).LineGap(4).Items(ui.Center).Children(func() {
			if run != nil && run.caseName != "" {
				ui.Row().PadSides(2, 8, 2, 8).Height(22).Radius(skin.Radius(6)).Items(ui.Center).Justify(ui.Center).
					Background(m.accentSoft(0.14)).Children(func() {
					ui.Text("用例：" + run.caseName).FontSize(11).Bold().Color(m.accentText())
				})
			}
			if run != nil && run.sending {
				ui.Spinner().Size(14, 14)
				ui.Text("发送中…").Muted().FontSize(12)
				if ui.Button("取消").Small().DangerOutline().Clicked() {
					m.cancelRequest(item.ID)
				}
				return
			}
			if run == nil || run.resp == nil {
				ui.Text("响应").Bold()
				ui.Text("尚未发送").Muted().FontSize(12)
				return
			}
			resp := run.resp
			if resp.Error != "" {
				ui.Row().PadSides(3, 9, 3, 9).Height(24).Radius(skin.Radius(6)).Items(ui.Center).Justify(ui.Center).
					Background(theme.Danger.WithAlpha(0.14)).Children(func() {
					ui.Text("请求失败").FontSize(11).Bold().Color(theme.Danger)
				})
			} else {
				statusCol := statusColor(resp.StatusCode, theme)
				ui.Row().PadSides(3, 9, 3, 9).Height(24).Radius(skin.Radius(6)).Items(ui.Center).Justify(ui.Center).
					Background(statusCol.WithAlpha(0.14)).Children(func() {
					ui.Row().Size(6, 6).Radius(3).Background(statusCol)
					ui.Text(resp.Status).FontSize(11).Bold().Color(statusCol)
				})
			}
			ui.Text("耗时 " + formatDuration(resp.Duration.Milliseconds())).Muted().FontSize(12)
			if resp.Size > 0 {
				ui.Text("大小 " + formatSize(resp.Size)).Muted().FontSize(12)
			}
			if resp.Truncated {
				ui.Text("已截断（超过 10 MB）").Color(theme.Warning).FontSize(12)
			}
			if len(run.assertions) > 0 {
				passed := 0
				for _, a := range run.assertions {
					if a.Passed {
						passed++
					}
				}
				col := theme.Success
				if passed < len(run.assertions) {
					col = theme.Danger
				}
				ui.Row().PadSides(2, 8, 2, 8).Height(22).Radius(skin.Radius(6)).Items(ui.Center).Justify(ui.Center).
					Background(col.WithAlpha(0.14)).Children(func() {
					ui.Text(fmt.Sprintf("断言 %d/%d", passed, len(run.assertions))).FontSize(11).Bold().Color(col)
				})
			}
			if len(run.extracts) > 0 {
				ui.Row().PadSides(2, 8, 2, 8).Height(22).Radius(skin.Radius(6)).Items(ui.Center).Justify(ui.Center).
					Background(m.accentSoft(0.14)).Children(func() {
					ui.Text(fmt.Sprintf("提取 %d", len(run.extracts))).FontSize(11).Bold().Color(m.accentText())
				})
			}
			if run.streaming {
				ui.Row().PadSides(2, 8, 2, 8).Height(22).Radius(skin.Radius(6)).Items(ui.Center).Justify(ui.Center).
					Background(theme.Info.WithAlpha(0.14)).Children(func() {
					ui.Text("事件流接收中").FontSize(11).Bold().Color(theme.Info)
				})
				if ui.Button("断开连接").XSmall().DangerOutline().Clicked() {
					m.cancelRequest(item.ID)
				}
			}
			if resp.Error == "" {
				tabKey := m.activeTabKey()
				if base := m.respBaselines[tabKey]; base == nil {
					if ui.Button("固定基准").Small().Ghost().Tooltip("把当前响应固定为基准，之后可与新响应对比").Clicked() {
						if len(resp.Body) == 0 {
							m.toaster.Show("无法固定基准", "当前响应没有内容", ui.ToastWarning)
						} else if len(resp.Body) > compareBaselineLimit {
							m.toaster.Show("无法固定基准", "响应超过 1 MB，不支持对比", ui.ToastWarning)
						} else {
							m.respBaselines[tabKey] = &responseBaseline{
								Body: append([]byte(nil), resp.Body...), Status: resp.Status, StatusCode: resp.StatusCode,
								Truncated: resp.Truncated, ContentType: resp.ContentType,
							}
							m.toaster.Show("已固定基准响应", resp.Status, ui.ToastSuccess)
						}
					}
				} else {
					if ui.Button("对比基准").Small().Outline().Tooltip("与固定的基准响应做结构化对比").Clicked() {
						m.respCompareDiff = diffResponseBodies(base.Body, resp.Body)
						m.respCompareKey = tabKey + "|" + strconv.Itoa(run.version)
						m.respCompareOpen = true
					}
					if ui.Button("取消基准").XSmall().Ghost().Tooltip("清除固定的基准响应").Clicked() {
						delete(m.respBaselines, tabKey)
						m.respCompareOpen = false
					}
				}
				if ui.Button("复制响应").Small().Ghost().Clicked() {
					m.copyResponse(run)
				}
			}
			if ui.Button("保存到文件").Small().Ghost().Clicked() {
				m.saveResponseFile(run)
			}
		})

		if run == nil || run.resp == nil {
			hint := "点击「发送」查看响应"
			if run != nil && run.sending {
				hint = "正在等待响应…"
			}
			ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
				ui.Column().Size(40, 40).Radius(skin.Radius(12)).Items(ui.Center).Justify(ui.Center).
					Background(m.accentSoft(0.08)).Children(func() {
					ui.Text("⇄").FontSize(18).Bold().Color(m.accentText())
				})
				ui.Text(hint).Muted().FontSize(13)
			})
			return
		}

		resp := run.resp
		if resp.Error != "" {
			title, hint := classifyResponseError(resp.Error)
			ui.Column().Grow(1).FillWidth().PadSides(8, 12, 8, 12).Gap(8).Children(func() {
				ui.Column().Gap(6).FillWidth().Pad(10).Radius(skin.Radius(8)).
					Background(theme.Danger.WithAlpha(0.10)).Border(1, theme.Danger.WithAlpha(0.30)).Children(func() {
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Text(title).FontSize(12).Bold().Color(theme.Danger)
						ui.Spacer()
						if ui.Button("打开请求设置").XSmall().Outline().Clicked() {
							m.reqTab = "设置"
							m.rememberReqTab()
							m.persist()
						}
					})
					ui.Text(hint).FontSize(11).Muted()
				})
				ui.Scroll().Grow(1).FillWidth().Children(func() {
					ui.Wrap(resp.Error).Color(theme.Danger).FontSize(13).OverflowWrap(ui.OverflowWrapAnywhere)
				})
			})
			return
		}

		tabs := []string{"正文", "响应头", "Cookies", "Timeline", "Trace", "实际请求"}
		if run.isSSE {
			tabs = append([]string{"事件流"}, tabs...)
		}
		if runHasResults(run) {
			tabs = append(tabs, "测试")
		}
		valid := false
		for _, tab := range tabs {
			if tab == m.respTab {
				valid = true
				break
			}
		}
		if !valid {
			m.respTab = "正文"
		}
		ui.Flow().PadX(8).Gap(2).LineGap(0).Children(func() {
			respTabBefore := m.respTab
			accent := m.accentText()
			for _, tab := range tabs {
				tab := tab
				active := m.respTab == tab
				fg := theme.MutedForeground
				if active {
					fg = theme.Foreground
				}
				ui.Key("resp-section-" + tab)
				btn := ui.ButtonBase(tab).Height(32).Shrink(0).PadSides(0, 10, 0, 10).
					Transition().Hover(ui.Look{}.Background(theme.Hover)).
					Focus(ui.Look{}.Ring(2, theme.Ring)).Children(func() {
					if active {
						ui.Text(tab).FontSize(12).Color(fg).Bold()
					} else {
						ui.Text(tab).FontSize(12).Color(fg)
					}
				})
				if active {
					btn = btn.DrawOver(func(d *ui.DrawContext) {
						r := d.Rect
						d.Canvas.Fill(ui.Rect{X: r.X + 6, Y: r.Y + r.Height - 2, Width: r.Width - 12, Height: 2}, accent)
					})
				}
				if btn.Clicked() && !active {
					m.respTab = tab
				}
			}
			if m.respTab != respTabBefore {
				m.persist()
			}
		})
		ui.Divider()
		// The decoded detailMessage sits at the bottom in its own pane: its top
		// edge is a splitter that resizes it, and it can be closed and reopened.
		detailKey := m.activeTabKey() + "|" + item.ID + "|" + strconv.Itoa(run.version)
		decoded := run.detailDecoded
		showDetail := decoded != "" && m.detailClosed != detailKey
		if showDetail && m.detailPosKey != detailKey {
			m.detailPosKey = detailKey
			paneH := m.respSplit.Span - m.respSplit.Pos - 8
			if paneH < detailMinContent+detailMinBlock+24 {
				paneH = 360
			}
			m.detailSplit.Pos = max(detailMinContent, paneH-detailDefaultHeight)
		}
		content := ui.Column().FillWidth()
		if showDetail {
			content = content.Height(m.detailSplit.Pos)
		} else {
			content = content.Grow(1)
		}
		content.Children(func() {
			switch m.respTab {
			case "事件流":
				m.responseSSE(theme, run)
			case "响应头":
				m.responseHeaders(theme, resp)
			case "Cookies":
				m.responseCookies(theme, resp)
			case "Timeline":
				m.responseTimeline(theme, run)
			case "Trace":
				m.responseTrace(theme, run)
			case "实际请求":
				m.responseActual(theme, run)
			case "测试":
				m.responseTests(theme, run)
			default:
				m.responseBody(theme, run)
			}
		})
		if decoded != "" {
			if !showDetail {
				ui.Row().FillWidth().PadSides(8, 12, 8, 12).Items(ui.Center).Children(func() {
					ui.Spacer()
					if ui.Button("显示 detailMessage 解码").XSmall().Ghost().Tooltip("展开解码后的 detailMessage").Clicked() {
						m.detailClosed = ""
						m.detailPosKey = ""
					}
				})
			} else {
				ui.Splitter(&m.detailSplit).Label("调整解码内容高度").Mins(detailMinContent, detailMinBlock)
				ui.Column().Grow(1).FillWidth().PadSides(8, 12, 10, 12).Gap(4).Children(func() {
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						ui.Text("detailMessage 解码（Base64）").Muted().FontSize(11).Grow(1)
						if ui.Button("复制").Small().Ghost().Tooltip("复制解码后的 detailMessage").Clicked() {
							if err := ui.SetClipboardText(decoded); err != nil {
								m.toaster.Show("复制失败", err.Error(), ui.ToastError)
							} else {
								m.toaster.Show("已复制解码后的 detailMessage", "", ui.ToastSuccess)
							}
						}
						if ui.Button("关闭").Small().Ghost().Tooltip("收起 detailMessage 解码").Clicked() {
							m.detailClosed = detailKey
						}
					})
					if m.detailViewKey != detailKey {
						m.detailViewKey = detailKey
						m.detailLines = textview.Strings(strings.Split(decoded, "\n"))
						m.detailView = textview.View{}
					}
					clipboard := ui.CurrentPage().Clipboard()
					copyText := func(text string) {
						if clipboard != nil {
							_ = clipboard.SetClipboardText(text)
						}
					}
					spec := textview.Spec{
						Label:      "detailMessage 解码内容",
						Source:     m.detailLines,
						Font:       gfx.TextStyle{Size: 12, Mono: true, Color: theme.Foreground},
						LineHeight: 18,
						PadX:       10,
						PadY:       8,
						Selection:  theme.Selection,
						Scroll:     true,
						Wrap:       true,
						Copy:       copyText,
						Menu: func(menu *ui.MenuItems) {
							if menu.Item("复制").Disabled(!m.detailView.Has()).Clicked() {
								if selected := m.detailView.Text(); selected != "" {
									copyText(selected)
									m.toaster.Show("已复制所选内容", "", ui.ToastSuccess)
								}
							}
							if menu.Item("全选").Clicked() {
								m.detailView.SelectAll()
							}
							if menu.Item("复制全部").Clicked() {
								copyText(decoded)
								m.toaster.Show("已复制解码后的 detailMessage", "", ui.ToastSuccess)
							}
						},
					}
					m.detailView.Declare(spec).Grow(1).FillWidth().MaxWidth(m.responseMaxWidth()).Radius(skin.Radius(8)).
						Border(1, theme.Border).Background(theme.Muted.WithAlpha(0.3))
				})
			}
		}
		if link := m.errorInfoURL(run); link != "" {
			ui.Divider()
			ui.Column().FillWidth().PadSides(8, 12, 10, 12).Gap(4).Children(func() {
				ui.Text("错误信息查询地址").Muted().FontSize(11)
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					clicked := ui.Row().Grow(1).PadSides(6, 10, 6, 10).Radius(skin.Radius(8)).
						Border(1, theme.Border).Background(theme.Card).Items(ui.Center).
						Hit(ui.ID(), "错误信息地址").Tooltip("点击打开网址").Children(func() {
						ui.Wrap(link).Mono().FontSize(12).OverflowWrap(ui.OverflowWrapAnywhere)
					}).Clicked()
					if clicked {
						if err := app.OpenURL(link); err != nil {
							m.toaster.Show("打开失败", err.Error(), ui.ToastError)
						}
					}
					if ui.Button("复制").Small().Outline().Tooltip("复制错误信息地址").Clicked() {
						if err := ui.SetClipboardText(link); err != nil {
							m.toaster.Show("复制失败", err.Error(), ui.ToastError)
						} else {
							m.toaster.Show("已复制错误信息地址", "", ui.ToastSuccess)
						}
					}
					if ui.Button("打开").Small().Outline().Tooltip("在浏览器中打开").Clicked() {
						if err := app.OpenURL(link); err != nil {
							m.toaster.Show("打开失败", err.Error(), ui.ToastError)
						}
					}
				})
			})
		}
	})
}

// detailMessageDecoded returns the body's detailMessage decoded from base64
// when it is one: an error response sends the server's stack trace that way,
// which is unreadable in the body above.
func detailMessageDecoded(body []byte) string {
	var payload struct {
		DetailMessage string `json:"detailMessage"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	return decodeBase64Text(payload.DetailMessage)
}

// decodeBase64Text decodes a base64 string when the result is readable text.
// It accepts what the toolbox's Base64 tool does: standard or URL-safe, padded
// or not, with whitespace ignored, and the variant some servers send where the
// text was rotated two characters left (the 变体解码 of the toolbox moves the
// last two characters back to the front). Anything else yields "", so a plain
// message is never taken for an encoded one.
func decodeBase64Text(s string) string {
	s = stripBase64Space(s)
	if len(s) < 16 {
		return ""
	}
	candidates := []string{s}
	if trimmed := strings.TrimRight(s, "="); len(trimmed) >= 2 {
		candidates = append(candidates, trimmed[len(trimmed)-2:]+trimmed[:len(trimmed)-2])
	}
	for _, c := range candidates {
		if out, ok := decodeBase64Bytes(c); ok && readableText(out) {
			return string(out)
		}
	}
	return ""
}

// decodeBase64Bytes decodes one candidate with any of the base64 alphabets,
// padding optional.
func decodeBase64Bytes(s string) ([]byte, bool) {
	s = strings.TrimRight(s, "=")
	if len(s) < 16 || len(s)%4 == 1 {
		return nil, false
	}
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		out, err := enc.DecodeString(s)
		if err == nil && len(out) >= 8 {
			return out, true
		}
	}
	return nil, false
}

// stripBase64Space removes whitespace pasted or sent along with base64 text.
func stripBase64Space(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// readableText reports whether b is valid UTF-8 without control characters
// other than line breaks and tabs.
func readableText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// errorInfoURL builds the error-info query link shown under an error response
// (HTTP 4xx/5xx, or a 200 body marked bizError/exception) whose body carries an
// id, when the setting is on.
func (m *model) errorInfoURL(run *requestRun) string {
	if run == nil || run.resp == nil || !m.ws.Settings.ErrorInfoEnabled {
		return ""
	}
	resp := run.resp
	if resp.Error != "" {
		return ""
	}
	var payload struct {
		ID        string `json:"id"`
		BizError  bool   `json:"bizError"`
		Exception string `json:"exception"`
	}
	if err := json.Unmarshal(resp.Body, &payload); err != nil || strings.TrimSpace(payload.ID) == "" {
		return ""
	}
	if resp.StatusCode < 400 && !payload.BizError && strings.TrimSpace(payload.Exception) == "" {
		return ""
	}
	if resp.Actual == nil {
		return ""
	}
	u, err := url.Parse(resp.Actual.URL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	prefix := m.ws.Settings.ErrorInfoPath
	if prefix == "" {
		prefix = store.DefaultSettings().ErrorInfoPath
	}
	return u.Scheme + "://" + u.Host + prefix + payload.ID
}

// responseBody renders the 正文 tab: 美化 / 原始 / 预览 modes, folding, find
// highlighting and the JSONPath filter entry.
func (m *model) responseBody(theme gfx.Theme, run *requestRun) {
	resp := run.resp
	if m.respBodyMode == "" {
		m.respBodyMode = "美化"
	}
	if !oneOf(m.respBodyMode, "美化", "原始", "预览") {
		m.respBodyMode = "美化"
	}
	isImage := run.image != nil && run.bitmap != nil
	language := run.prettyLanguage
	content := run.pretty
	if m.respBodyMode == "原始" {
		language = "text"
		content = string(resp.Body)
	}
	allowFolds := m.respBodyMode == "美化" && (language == "json" || language == "xml")
	foldKey := m.activeTabKey() + "|" + strconv.Itoa(run.version) + "|" + m.respBodyMode
	var folds []jsonFold
	if allowFolds {
		if m.respFoldKey != foldKey {
			m.respFoldKey = foldKey
			if language == "json" {
				folds = computeJSONFolds(content)
			} else {
				folds = computeXMLFolds(content)
			}
			m.respFoldFolds = folds
		} else {
			folds = m.respFoldFolds
		}
	} else {
		m.respFoldKey = foldKey
		m.respFoldFolds = nil
	}
	if m.respFoldState == nil {
		m.respFoldState = map[string]map[int]bool{}
	}
	if m.respBaselines == nil {
		m.respBaselines = map[string]*responseBaseline{}
	}
	collapsed := m.respFoldState[foldKey]
	if collapsed == nil {
		collapsed = map[int]bool{}
		m.respFoldState[foldKey] = collapsed
	}
	baseLines := strings.Split(content, "\n")
	visible, trails, headers := baseLines, map[int]foldTrail{}, map[int]int{}
	if len(folds) > 0 {
		visible, trails, headers = foldBody(baseLines, folds, collapsed)
	}
	m.respFoldTrails, m.respFoldHeaders = trails, headers
	findable := m.respBodyMode != "预览"
	if findable {
		m.computeResponseMatches(foldKey, visible)
	}

	ui.Row().FillWidth().PadSides(8, 12, 2, 12).Gap(8).Items(ui.Center).Children(func() {
		modeBefore := m.respBodyMode
		ui.Choice(&m.respBodyMode, []string{"美化", "原始", "预览"}, nil).Label("响应视图")
		if m.respBodyMode != modeBefore {
			m.persist()
			m.respFindIndex = 0
			m.respFindKey = ""
		}
		if m.respBodyMode == "美化" {
			if language == "json" {
				ui.Text("JSON").FontSize(10).Mono().Bold().Muted().PadSides(1, 6, 1, 6).
					Background(theme.Muted).Radius(skin.Radius(4)).
					Border(1, theme.Border)
			} else if language == "xml" {
				ui.Text("XML").FontSize(10).Mono().Bold().Muted().PadSides(1, 6, 1, 6).
					Background(theme.Muted).Radius(skin.Radius(4)).
					Border(1, theme.Border)
			}
		}
		ui.Spacer()
		if allowFolds && len(folds) > 0 {
			if ui.Button("收起全部").XSmall().Ghost().Tooltip("折叠全部区块").Clicked() {
				for _, f := range folds {
					collapsed[f.Header] = true
				}
				m.respKey = ""
			}
			if ui.Button("展开全部").XSmall().Ghost().Tooltip("展开全部区块").Clicked() {
				for _, f := range folds {
					delete(collapsed, f.Header)
				}
				m.respKey = ""
			}
		}
		if findable {
			if ui.Button("查找").XSmall().Ghost().Tooltip("在响应正文中查找").Clicked() {
				m.respFindOpen = !m.respFindOpen
				if !m.respFindOpen {
					m.respFindQuery = ""
					m.respMatches = nil
					m.respFindKey = ""
				}
			}
			if ui.Button("筛选").XSmall().Ghost().Tooltip("按 JSONPath 筛选 JSON 响应").Disabled(resp.Truncated).Clicked() {
				m.respFilterOpen = true
				m.respFilterOut = ""
				m.respFilterErr = ""
				m.respFilterCount = 0
			}
		}
	})
	if m.respBodyMode == "预览" {
		m.responsePreview(theme, run)
		return
	}
	if m.respFindOpen {
		ui.Row().FillWidth().PadSides(8, 12, 2, 12).Gap(6).Items(ui.Center).Children(func() {
			before := m.respFindQuery
			findField := ui.TextField(&m.respFindQuery, "查找响应", "在响应中查找").Small().Grow(1)
			ui.FocusBind(findField, &m.findFocus, m.findFocusReq)
			if m.respFindQuery != before {
				m.respFindIndex = 0
				m.respFindKey = ""
				m.respFindScroll = ""
			}
			m.computeResponseMatches(foldKey, visible)
			if len(m.respMatches) > 0 {
				ui.Text(fmt.Sprintf("%d/%d", m.respFindIndex+1, len(m.respMatches))).FontSize(11).Muted().Mono()
			} else {
				ui.Text("0/0").FontSize(11).Muted().Mono()
			}
			if ui.Button("上一个").XSmall().Ghost().Disabled(len(m.respMatches) == 0).Clicked() {
				if n := len(m.respMatches); n > 0 {
					m.respFindIndex = (m.respFindIndex - 1 + n) % n
				}
			}
			if ui.Button("下一个").XSmall().Ghost().Disabled(len(m.respMatches) == 0).Clicked() {
				if n := len(m.respMatches); n > 0 {
					m.respFindIndex = (m.respFindIndex + 1) % n
				}
			}
			if ui.Button("关闭查找").XSmall().Ghost().Clicked() {
				m.respFindOpen = false
				m.respFindQuery = ""
				m.respMatches = nil
				m.respFindKey = ""
			}
		})
	}
	if isImage && m.respBodyMode == "美化" {
		ui.Column().Grow(1).FillWidth().Pad(12).Gap(8).Children(func() {
			ui.Text(fmt.Sprintf("图片响应 %d × %d 像素", run.bitmap.Width, run.bitmap.Height)).Muted().FontSize(12)
			uiimage.View("响应图片预览", run.image).FillWidth().Height(280)
		})
		return
	}
	m.responseFoldedEditor(theme, run, visible, language, foldKey)
}

// computeResponseMatches refreshes the find hits for the visible body lines.
func (m *model) computeResponseMatches(foldKey string, visible []string) {
	if !m.respFindOpen || m.respFindQuery == "" {
		m.respMatches = nil
		m.respFindKey = ""
		m.respMatchByLine = nil
		return
	}
	matchKey := foldKey + "|" + m.respFindQuery
	if m.respFindKey != matchKey {
		m.respFindKey = matchKey
		m.respFindIndex = 0
	}
	m.respMatches = computeMatches(visible, m.respFindQuery)
	if len(m.respMatches) == 0 {
		m.respFindIndex = 0
	} else if m.respFindIndex < 0 || m.respFindIndex >= len(m.respMatches) {
		m.respFindIndex = 0
	}
	byLine := map[int][]int{}
	for i, mt := range m.respMatches {
		byLine[mt.Line] = append(byLine[mt.Line], i)
	}
	m.respMatchByLine = byLine
}

// responseFoldedEditor shows the visible response lines with folding buttons,
// find highlighting and the selection copy menu.
// responseLineCells counts the fixed-pitch cells a response line occupies,
// matching the textview grid (wide characters take two cells, tabs align to 4).
func responseLineCells(s string) int {
	cells := 0
	for _, r := range s {
		switch {
		case r == '\t':
			cells += 4 - cells%4
		case r == '\r':
		case r < 0x80:
			cells++
		default:
			cells += text.CellWidth(r)
		}
	}
	return cells
}

func (m *model) responseFoldedEditor(theme gfx.Theme, run *requestRun, visible []string, language, foldKey string) {
	key := m.activeTabKey() + "|" + strconv.Itoa(run.version) + "|" + m.respBodyMode + "|" + foldKey
	if m.respKey != key {
		m.respKey = key
		m.respView = textview.View{}
	}
	m.respLines = textview.Strings(visible)
	hl := m.highlighterFor(language)
	clipboard := ui.CurrentPage().Clipboard()
	copyText := func(text string) {
		if clipboard != nil {
			_ = clipboard.SetClipboardText(text)
		}
	}
	matches := m.respMatches
	byLine := m.respMatchByLine
	curIndex := m.respFindIndex
	findOn := m.respFindOpen
	trails := m.respFoldTrails
	headers := m.respFoldHeaders
	warnBg := theme.Warning.WithAlpha(0.32)
	curBg := m.accentSoft(0.55)
	label := "响应原始内容"
	if m.respBodyMode == "美化" {
		label = "响应美化内容"
	}
	// Pretty-printed JSON keeps its lines intact and scrolls sideways
	// instead of wrapping at the pane width.
	wrap := !(m.respBodyMode == "美化" && language == "json")
	contentWidth := float32(0)
	if !wrap {
		cellW, _ := ui.Canvas().MonoCellSize(13, gfx.MonoSystem)
		maxCells := 0
		for _, line := range visible {
			if cells := responseLineCells(line) + 12; cells > maxCells {
				maxCells = cells
			}
		}
		contentWidth = float32(maxCells)*cellW + 2*8
	}
	spec := textview.Spec{
		Label:        label,
		Source:       m.respLines,
		Font:         gfx.TextStyle{Size: 13, Mono: true, Color: theme.Foreground},
		LineHeight:   19,
		PadX:         8,
		PadY:         6,
		Selection:    theme.Selection,
		Scroll:       true,
		Wrap:         wrap,
		ContentWidth: contentWidth,
		Spans: func(n int, line string, dst []textview.Span) []textview.Span {
			if hl != nil {
				for _, r := range hl(language, line, nil) {
					if r.End > r.Start {
						dst = append(dst, textview.Span{From: r.Start, To: r.End, Color: r.Color, Italic: r.Italic})
					}
				}
			}
			if findOn {
				for _, mi := range byLine[n] {
					if mi >= len(matches) {
						continue
					}
					mt := matches[mi]
					span := textview.Span{From: mt.Start, To: mt.End, Background: warnBg}
					if mi == curIndex {
						span.Background = curBg
						span.Bold = true
					}
					dst = append(dst, span)
				}
			}
			return dst
		},
		Trail: func(n int) textview.Trail {
			tr, ok := trails[n]
			if !ok {
				return textview.Trail{}
			}
			text := "▾"
			if tr.Collapsed {
				text = "▸ " + strconv.Itoa(tr.Hidden) + " 行"
			}
			return textview.Trail{Text: text, Button: true, Style: gfx.TextStyle{Size: 11, Color: theme.MutedForeground}}
		},
		PressTrail: func(n int) {
			header, ok := headers[n]
			if !ok {
				return
			}
			if m.respFoldState[foldKey] == nil {
				m.respFoldState[foldKey] = map[int]bool{}
			}
			m.respFoldState[foldKey][header] = !m.respFoldState[foldKey][header]
			m.respKey = ""
			m.notify()
		},
		Copy: copyText,
		Menu: func(menu *ui.MenuItems) {
			if menu.Item("复制").Disabled(!m.respView.Has()).Clicked() {
				if selected := m.respView.Text(); selected != "" {
					copyText(selected)
					m.toaster.Show("已复制所选内容", "", ui.ToastSuccess)
				}
			}
			if menu.Item("全选").Clicked() {
				m.respView.SelectAll()
			}
			if menu.Item("复制全部").Clicked() {
				copyText(strings.Join(m.respLines, "\n"))
				m.toaster.Show("已复制全部响应", "", ui.ToastSuccess)
			}
		},
	}
	if findOn && len(matches) > 0 && curIndex >= 0 && curIndex < len(matches) {
		scrollKey := m.respFindKey + "|" + strconv.Itoa(curIndex)
		if m.respFindScroll != scrollKey {
			m.respFindScroll = scrollKey
			m.respView.ScrollTo(matches[curIndex].Line)
		}
	}
	viewBox := m.respView.Declare(spec).Grow(1).FillWidth()
	if viewBox.Shortcut(ui.Primary, "f") {
		m.openResponseFind()
	}
}

// responsePreview renders the preview mode for images and HTML responses.
func (m *model) responsePreview(theme gfx.Theme, run *requestRun) {
	resp := run.resp
	if run.image != nil && run.bitmap != nil {
		ui.Column().Grow(1).FillWidth().Pad(12).Gap(8).Children(func() {
			ui.Text(fmt.Sprintf("图片响应 %d × %d 像素", run.bitmap.Width, run.bitmap.Height)).Muted().FontSize(12)
			uiimage.View("响应预览图片", run.image).FillWidth().Height(280)
		})
		return
	}
	ct := strings.ToLower(resp.ContentType)
	if strings.Contains(ct, "html") {
		text := htmlToText(string(resp.Body))
		ui.Scroll().Grow(1).FillWidth().PadSides(10, 14, 12, 14).Children(func() {
			if strings.TrimSpace(text) == "" {
				ui.Text("（HTML 内容为空）").Muted()
				return
			}
			ui.Paragraph(text, 0).FillWidth().FontSize(13)
		})
		return
	}
	ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text("该响应类型暂无可用的预览（仅支持图片与 HTML）").Muted().FontSize(12)
	})
}

// responseTimeline shows each phase of the send and its share of the time.
func (m *model) responseTimeline(theme gfx.Theme, run *requestRun) {
	resp := run.resp
	ui.Scroll().Grow(1).FillWidth().MinWidth(0).PadSides(8, 12, 10, 12).Gap(10).Children(func() {
		phases := resp.Timeline
		if len(phases) == 0 {
			phases = []httpclient.ResponsePhase{{Name: "总耗时", Duration: resp.Duration}}
		}
		var maxDur time.Duration
		for _, p := range phases {
			if p.Duration > maxDur {
				maxDur = p.Duration
			}
		}
		ui.Column().Gap(10).FillWidth().MinWidth(0).Children(func() {
			ui.Row().Gap(8).Items(ui.Center).MinWidth(0).Children(func() {
				ui.Text("请求阶段").FontSize(12).Bold()
				ui.Text("总耗时 " + formatDuration(resp.Duration.Milliseconds())).Muted().FontSize(11)
				if len(resp.Hops) > 1 {
					ui.Text(fmt.Sprintf("重定向 %d 次", len(resp.Hops)-1)).Muted().FontSize(11)
				}
			})
			for i, p := range phases {
				ui.KeyInt(i)
				ui.Column().Gap(3).FillWidth().MinWidth(0).Children(func() {
					ui.Row().FillWidth().Gap(8).Items(ui.Center).MinWidth(0).Children(func() {
						ui.Text(p.Name).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
						ui.Text("起始 " + phaseDuration(p.Start)).Muted().FontSize(10).Mono()
						ui.Text(phaseDuration(p.Duration)).FontSize(12).Mono().Bold()
					})
					share := float32(0.02)
					if maxDur > 0 {
						share = float32(p.Duration) / float32(maxDur)
						if share < 0.02 {
							share = 0.02
						}
					}
					ui.Row().FillWidth().Height(6).Radius(3).Background(theme.Muted).Children(func() {
						ui.Row().WidthPercent(share * 100).Height(6).Radius(3).Background(m.accentText())
					})
				})
			}
		})
	})
}

func phaseDuration(d time.Duration) string {
	ms := float64(d) / float64(time.Millisecond)
	if ms < 1 && d > 0 {
		return "<1 ms"
	}
	return fmt.Sprintf("%.0f ms", ms)
}

// responseTrace shows the connection details and every hop of the redirect chain.
func (m *model) responseTrace(theme gfx.Theme, run *requestRun) {
	resp := run.resp
	ui.Scroll().Grow(1).FillWidth().MinWidth(0).PadSides(8, 12, 10, 12).Gap(10).Children(func() {
		ui.Column().Gap(10).FillWidth().MinWidth(0).Children(func() {
			meta := func(label, value string) {
				ui.Row().FillWidth().MinWidth(0).Gap(8).Children(func() {
					ui.Text(label).FontSize(11).Muted().Width(64).Shrink(0)
					ui.Text(value).FontSize(11).Mono().Grow(1).MinWidth(0).Ellipsis()
				})
			}
			ui.Column().Gap(4).FillWidth().Pad(10).Radius(skin.Radius(8)).Background(theme.Muted.WithAlpha(0.35)).Children(func() {
				conn := resp.HTTPVersion
				if resp.RemoteAddr != "" {
					conn += " · " + resp.RemoteAddr
				}
				if resp.ReusedConn {
					conn += " · 复用连接"
				}
				if strings.TrimSpace(conn) == "" {
					conn = "（无连接信息）"
				}
				meta("连接", conn)
				tls := "未使用 TLS"
				if resp.TLSVersion != "" {
					tls = resp.TLSVersion
					if resp.TLSCipher != "" {
						tls += " · " + resp.TLSCipher
					}
					if resp.TLSServerName != "" {
						tls += " · SNI " + resp.TLSServerName
					}
					if resp.TLSVerified {
						tls += " · 证书已验证"
					} else {
						tls += " · 未校验证书"
					}
				}
				meta("TLS", tls)
				meta("代理", resp.Proxy)
				follow := "不跟随重定向"
				if resp.FollowRedirects {
					follow = "跟随重定向"
				}
				hops := len(resp.Hops)
				if hops == 0 {
					hops = 1
				}
				meta("重定向", fmt.Sprintf("%s · 共 %d 跳", follow, hops))
			})
			for i, hop := range resp.Hops {
				ui.KeyInt(i)
				col := statusColor(hop.StatusCode, theme)
				ui.Key("trace-hop-" + strconv.Itoa(i))
				ui.Column().Gap(6).FillWidth().MinWidth(0).Pad(10).Radius(skin.Radius(8)).Border(1, theme.Border).Background(theme.Card).Children(func() {
					ui.Row().FillWidth().MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
						ui.Text(fmt.Sprintf("#%d", i+1)).Muted().FontSize(11).Mono()
						methodBadge(hop.Method, theme, 40)
						ui.Text(hop.URL).FontSize(12).Mono().Grow(1).MinWidth(0).Ellipsis()
						ui.Row().PadSides(2, 6, 2, 6).Radius(skin.Radius(4)).Background(col.WithAlpha(0.14)).Children(func() {
							ui.Text(hop.Status).FontSize(10).Bold().Color(col)
						})
						ui.Text(formatDuration(hop.Duration.Milliseconds())).Muted().FontSize(11).Mono()
					})
					if len(hop.RequestHeaders) > 0 {
						ui.Text("请求头").FontSize(11).Bold().Color(theme.MutedForeground)
						for _, h := range hop.RequestHeaders {
							ui.Text(h[0] + ": " + h[1]).FontSize(11).Mono().Muted().FillWidth().MinWidth(0).Ellipsis()
						}
					}
					if len(hop.ResponseHeaders) > 0 {
						ui.Text("响应头").FontSize(11).Bold().Color(theme.MutedForeground)
						for _, h := range hop.ResponseHeaders {
							ui.Text(h[0] + ": " + h[1]).FontSize(11).Mono().Muted().FillWidth().MinWidth(0).Ellipsis()
						}
					}
				})
			}
		})
	})
}

// responseCompareDialog shows the structural difference between the pinned
// baseline response and the current one.
func (m *model) responseCompareDialog(theme gfx.Theme) {
	if !m.respCompareOpen {
		return
	}
	ui.Modal(&m.respCompareOpen, "响应对比", ui.ModalSpec{Width: 640}, func() {
		tabKey := m.activeTabKey()
		base := m.respBaselines[tabKey]
		run := m.runs[tabKey]
		ui.Column().Gap(10).FillWidth().Children(func() {
			head := ""
			if base != nil {
				head = "基准 " + base.Status
			}
			if run != nil && run.resp != nil {
				head += "  →  当前 " + run.resp.Status
			}
			ui.Text(strings.TrimSpace(head)).FontSize(12).Bold()
			d := m.respCompareDiff
			if d.Error != "" {
				ui.Text(d.Error).Color(theme.Danger).FontSize(12)
				return
			}
			if d.JSON {
				if len(d.Changes) == 0 {
					ui.Text("两次响应 JSON 内容一致").Muted().FontSize(12)
					return
				}
				ui.Text(fmt.Sprintf("JSON 结构差异 %d 处", len(d.Changes))).FontSize(12).Bold()
				ui.Scroll().Grow(1).MaxHeight(380).FillWidth().Children(func() {
					ui.Column().Gap(6).FillWidth().Children(func() {
						for i, c := range d.Changes {
							ui.KeyInt(i)
							col := theme.Warning
							if c.Kind == "新增" {
								col = theme.Success
							} else if c.Kind == "删除" {
								col = theme.Danger
							}
							ui.Column().Gap(2).FillWidth().Pad(8).Radius(skin.Radius(6)).Background(theme.Muted.WithAlpha(0.35)).Children(func() {
								ui.Row().Gap(6).Items(ui.Center).Children(func() {
									ui.Row().PadSides(1, 5, 1, 5).Radius(skin.Radius(4)).Background(col.WithAlpha(0.16)).Children(func() {
										ui.Text(c.Kind).FontSize(10).Bold().Color(col)
									})
									ui.Text(c.Pointer).FontSize(12).Mono().Bold().Grow(1).Ellipsis()
								})
								if c.Old != "" {
									ui.Text("基准：" + c.Old).FontSize(11).Mono().Color(theme.Danger).Ellipsis()
								}
								if c.New != "" {
									ui.Text("当前：" + c.New).FontSize(11).Mono().Color(theme.Success).Ellipsis()
								}
							})
						}
					})
				})
				return
			}
			ui.Text(d.Summary).FontSize(12).Bold()
			if len(d.TextLines) == 0 {
				return
			}
			ui.Scroll().Grow(1).MaxHeight(380).FillWidth().Children(func() {
				ui.Column().Gap(0).FillWidth().Children(func() {
					for i, line := range d.TextLines {
						ui.KeyInt(i)
						col := theme.MutedForeground
						if strings.HasPrefix(line, "+") {
							col = theme.Success
						} else if strings.HasPrefix(line, "-") {
							col = theme.Danger
						} else if strings.TrimSpace(line) != "" {
							col = theme.Foreground
						}
						ui.Text(line).FontSize(11).Mono().Color(col).Ellipsis()
					}
				})
			})
		})
	}, func() {
		if ui.Button("关闭").Primary().Clicked() {
			m.respCompareOpen = false
		}
	})
}

// responseFilterDialog filters a JSON response by a restricted JSONPath.
func (m *model) responseFilterDialog(theme gfx.Theme) {
	if !m.respFilterOpen {
		return
	}
	ui.Modal(&m.respFilterOpen, "JSONPath 筛选", ui.ModalSpec{Width: 600}, func() {
		ui.Column().Gap(8).FillWidth().Children(func() {
			ui.Text("语法：$ 根节点、.name 字段、[n] 索引、[*] 全部元素、.* 通配、..name 递归查找；仅支持 JSON 响应。").FontSize(11).Muted()
			field := ui.TextField(&m.respFilterQuery, "JSONPath 查询", "例如 $.data[*].id").AutoFocus()
			if field.Submitted() {
				m.runResponseFilter()
			}
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				if ui.Button("运行筛选").Primary().Small().Clicked() {
					m.runResponseFilter()
				}
				if m.respFilterErr != "" {
					ui.Text(m.respFilterErr).FontSize(11).Color(theme.Danger)
				} else if m.respFilterOut != "" {
					ui.Text(fmt.Sprintf("匹配 %d 条", m.respFilterCount)).FontSize(11).Muted()
				}
				ui.Spacer()
				if ui.Button("复制结果").XSmall().Outline().Disabled(m.respFilterOut == "").Clicked() {
					if err := ui.SetClipboardText(m.respFilterOut); err != nil {
						m.toaster.Show("复制失败", err.Error(), ui.ToastError)
					} else {
						m.toaster.Show("已复制筛选结果", "", ui.ToastSuccess)
					}
				}
			})
			if m.respFilterOut != "" {
				ui.Scroll().Grow(1).MaxHeight(320).FillWidth().Pad(8).Radius(skin.Radius(8)).
					Border(1, theme.Border).Background(theme.Muted.WithAlpha(0.25)).Children(func() {
					ui.Wrap(m.respFilterOut).Mono().FontSize(11)
				})
			}
		})
	}, func() {
		if ui.Button("关闭").Outline().Clicked() {
			m.respFilterOpen = false
		}
	})
}

func (m *model) runResponseFilter() {
	run := m.runs[m.activeTabKey()]
	if run == nil || run.resp == nil {
		m.respFilterErr = "没有可筛选的响应"
		return
	}
	if run.resp.Truncated {
		m.respFilterErr = "响应过大已被截断，无法筛选"
		return
	}
	out, count, err := filterJSONPath(run.resp.Body, m.respFilterQuery)
	if err != nil {
		m.respFilterOut = ""
		m.respFilterCount = 0
		m.respFilterErr = err.Error()
		return
	}
	m.respFilterOut = out
	m.respFilterCount = count
	m.respFilterErr = ""
}

// responseActual shows the concrete request that was sent (variables resolved,
// auth and default headers merged) and its copy-ready cURL command.
func (m *model) responseActual(theme gfx.Theme, run *requestRun) {
	if run == nil || run.resp == nil {
		return
	}
	a := run.resp.Actual
	if a == nil {
		msg := "未能生成实际请求信息"
		if run.resp.Error != "" {
			msg = "请求未能发出：" + run.resp.Error
		}
		ui.Scroll().Grow(1).MaxWidth(m.responseMaxWidth()).PadSides(10, 16, 14, 16).Children(func() {
			ui.Wrap(msg).FontSize(13).Color(theme.Danger).OverflowWrap(ui.OverflowWrapAnywhere)
		})
		return
	}
	ui.Column().Grow(1).FillWidth().Children(func() {
		ui.Row().FillWidth().PadSides(8, 14, 6, 14).Gap(8).Items(ui.Center).Children(func() {
			methodBadge(a.Method, theme, 46)
			ui.Text("变量已解析，认证与默认请求头已合并").FontSize(11).Muted().Grow(1).Ellipsis()
			if ui.Button("复制 cURL").Small().Outline().Clicked() {
				if err := ui.SetClipboardText(a.Curl); err != nil {
					m.toaster.Show("复制失败", err.Error(), ui.ToastError)
				} else {
					m.toaster.Show("已复制 cURL 命令", "", ui.ToastSuccess)
				}
			}
			if ui.Button("复制 URL").Small().Ghost().Clicked() {
				if err := ui.SetClipboardText(a.URL); err != nil {
					m.toaster.Show("复制失败", err.Error(), ui.ToastError)
				} else {
					m.toaster.Show("已复制请求地址", "", ui.ToastSuccess)
				}
			}
		})
		ui.Divider()
		var b strings.Builder
		b.WriteString(a.Method + " " + a.URL + "\n\n")
		b.WriteString("请求头\n")
		if len(a.Headers) == 0 {
			b.WriteString("  （无）\n")
		} else {
			for _, h := range a.Headers {
				b.WriteString("  " + h[0] + ": " + h[1] + "\n")
			}
		}
		b.WriteString("\n请求体\n")
		switch {
		case a.BodyFile != "":
			b.WriteString("  （二进制文件：" + a.BodyFile + "）\n")
		case a.Body == "":
			b.WriteString("  （无）\n")
		default:
			b.WriteString(a.Body)
			if !strings.HasSuffix(a.Body, "\n") {
				b.WriteString("\n")
			}
			if a.BodyTruncated {
				b.WriteString("  …（请求体过长，已截断）\n")
			}
		}
		b.WriteString("\ncURL\n")
		b.WriteString(a.Curl)
		key := m.activeTabKey() + "|actual||" + strconv.Itoa(run.version)
		m.responseEditor(b.String(), "text", key, "实际请求内容")
	})
}

func (m *model) responseEditor(content, language, key, label string) {
	if m.respKey != key {
		m.respKey = key
		m.respLines = textview.Strings(strings.Split(content, "\n"))
		m.respView = textview.View{}
	}
	theme := *ui.PageTheme()
	hl := m.highlighterFor(language)
	clipboard := ui.CurrentPage().Clipboard()
	copyText := func(text string) {
		if clipboard != nil {
			_ = clipboard.SetClipboardText(text)
		}
	}
	spec := textview.Spec{
		Label:      label,
		Source:     m.respLines,
		Font:       gfx.TextStyle{Size: 13, Mono: true, Color: theme.Foreground},
		LineHeight: 19,
		PadX:       8,
		PadY:       6,
		Selection:  theme.Selection,
		Scroll:     true,
		Wrap:       true,
		Spans: func(_ int, line string, dst []textview.Span) []textview.Span {
			if hl == nil {
				return dst
			}
			for _, r := range hl(language, line, nil) {
				if r.End > r.Start {
					dst = append(dst, textview.Span{From: r.Start, To: r.End, Color: r.Color, Italic: r.Italic})
				}
			}
			return dst
		},
		Copy: copyText,
		Menu: func(menu *ui.MenuItems) {
			if menu.Item("复制").Disabled(!m.respView.Has()).Clicked() {
				if selected := m.respView.Text(); selected != "" {
					copyText(selected)
					m.toaster.Show("已复制所选内容", "", ui.ToastSuccess)
				}
			}
			if menu.Item("全选").Clicked() {
				m.respView.SelectAll()
			}
			if menu.Item("复制全部").Clicked() {
				copyText(strings.Join(m.respLines, "\n"))
				m.toaster.Show("已复制全部响应", "", ui.ToastSuccess)
			}
		},
	}
	m.respView.Declare(spec).Grow(1).FillWidth()
}

// responseMaxWidth bounds scroll content in the response pane so long text
// wraps to the pane instead of widening the layout and squeezing the sidebars.
func (m *model) responseMaxWidth() float32 {
	w := ui.PageBounds().Width - moduleColumnWidth - m.sideSplit.Pos - 8 - 44
	if w < 240 {
		w = 240
	}
	return w
}

func (m *model) responseHeaders(theme gfx.Theme, resp *httpclient.Response) {
	ui.Scroll().Grow(1).FillWidth().MinWidth(0).PadSides(8, 12, 10, 12).Gap(2).Children(func() {
		if len(resp.Headers) == 0 {
			ui.Text("无响应头").Muted()
			return
		}
		ui.Row().FillWidth().MinWidth(0).PadSides(6, 8, 6, 8).Radius(skin.Radius(4)).Gap(8).Items(ui.Center).Background(theme.Muted.WithAlpha(0.45)).Children(func() {
			ui.Text("名称").FontSize(11).Color(theme.MutedForeground).Width(220)
			ui.Text("值").FontSize(11).Color(theme.MutedForeground).Grow(1).MinWidth(0)
		})
		for i, h := range resp.Headers {
			ui.KeyInt(i)
			rowBg := gfx.Color{}
			if i%2 == 1 {
				rowBg = theme.Muted.WithAlpha(0.25)
			}
			ui.Row().FillWidth().MinWidth(0).PadSides(6, 8, 6, 8).Radius(skin.Radius(4)).Gap(8).Background(rowBg).Children(func() {
				ui.Text(h[0]).FontSize(12).Mono().Bold().Width(220).Ellipsis()
				ui.Wrap(h[1]).FontSize(12).Mono().Muted().Grow(1).MinWidth(0).OverflowWrap(ui.OverflowWrapAnywhere)
			})
		}
	})
}

func (m *model) responseCookies(theme gfx.Theme, resp *httpclient.Response) {
	if len(resp.Cookies) == 0 {
		ui.Scroll().Grow(1).FillWidth().PadSides(8, 12, 10, 12).Children(func() {
			ui.Text("无 Cookie").Muted()
		})
		return
	}
	float := func(v bool) string {
		if v {
			return "是"
		}
		return "否"
	}
	colWidths := []float32{120, 150, 110, 70, 130, 64, 56}
	headers := []string{"名称", "值", "Domain", "Path", "过期时间", "HttpOnly", "Secure"}
	ui.Scroll().Grow(1).FillWidth().PadSides(8, 12, 10, 12).Sideways().Children(func() {
		ui.Column().FillWidth().MinWidth(720).Gap(2).Children(func() {
			ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(skin.Radius(4)).Gap(8).Items(ui.Center).Background(theme.Muted.WithAlpha(0.45)).Children(func() {
				for i, title := range headers {
					ui.Text(title).FontSize(11).Color(theme.MutedForeground).Width(colWidths[i])
				}
			})
			for i, ck := range resp.Cookies {
				ui.KeyInt(i)
				expires := ck.Expires
				if expires == "" {
					expires = "会话"
				}
				values := []string{ck.Name, ck.Value, ck.Domain, ck.Path, expires, float(ck.HTTPOnly), float(ck.Secure)}
				rowBg := gfx.Color{}
				if i%2 == 1 {
					rowBg = theme.Muted.WithAlpha(0.25)
				}
				ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(skin.Radius(4)).Gap(8).Items(ui.Center).Background(rowBg).Children(func() {
					for j, value := range values {
						ui.Text(value).FontSize(12).Mono().Width(colWidths[j]).Ellipsis()
					}
				})
			}
		})
	})
}

// prepareResponse chooses how the response body is shown: pretty JSON/XML,
// highlighted markup, a binary notice, or an image preview.
func (m *model) prepareResponse(run *requestRun) {
	resp := run.resp
	if resp == nil {
		return
	}
	run.detailDecoded = detailMessageDecoded(resp.Body)
	ct := strings.ToLower(resp.ContentType)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	raw := string(resp.Body)
	switch {
	case strings.HasPrefix(ct, "image/"):
		if bmp, ok := decodeBitmap(resp.Body); ok {
			run.bitmap = &bmp
			img := uiimage.New()
			img.Reset().Bitmap(bmp).Fit()
			run.image = img
		}
		run.pretty = fmt.Sprintf("（图片响应，%d 字节）", len(resp.Body))
		run.prettyLanguage = "text"
	case strings.Contains(ct, "json"):
		if out, ok := httpclient.PrettyJSON(resp.Body); ok {
			run.pretty = string(out)
		} else {
			run.pretty = raw
		}
		run.prettyLanguage = "json"
	case strings.Contains(ct, "xml"):
		if formatted := formatXML(resp.Body); formatted != "" {
			run.pretty = formatted
		} else {
			run.pretty = raw
		}
		run.prettyLanguage = "xml"
	case strings.Contains(ct, "html"):
		run.pretty = raw
		run.prettyLanguage = "html"
	default:
		if out, ok := httpclient.PrettyJSON(resp.Body); ok && (ct == "" || strings.Contains(ct, "text/plain")) {
			run.pretty = string(out)
			run.prettyLanguage = "json"
		} else if isTextual(ct, resp.Body) {
			run.pretty = raw
			run.prettyLanguage = "text"
		} else {
			run.pretty = fmt.Sprintf("（二进制响应，共 %d 字节，可切换到「原始」查看）", len(resp.Body))
			run.prettyLanguage = "text"
		}
	}
}

func isTextual(ct string, body []byte) bool {
	if strings.HasPrefix(ct, "text/") || strings.Contains(ct, "javascript") ||
		strings.Contains(ct, "xml") || strings.Contains(ct, "json") ||
		strings.Contains(ct, "x-www-form-urlencoded") || strings.Contains(ct, "csv") {
		return true
	}
	if ct == "" && len(body) > 0 {
		sample := body
		if len(sample) > 1024 {
			sample = sample[:1024]
		}
		return utf8.Valid(sample)
	}
	return false
}
