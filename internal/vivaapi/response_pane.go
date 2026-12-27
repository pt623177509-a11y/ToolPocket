package vivaapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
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
	ui.Column().Grow(1).FillWidth().Children(func() {
		// Status row.
		ui.Row().FillWidth().PadSides(8, 12, 6, 12).Gap(10).Items(ui.Center).Children(func() {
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
			ui.Spacer()
			if resp.Error == "" {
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
			ui.Scroll().Grow(1).FillWidth().MaxWidth(m.responseMaxWidth()).PadSides(8, 16, 16, 16).Children(func() {
				ui.Wrap(resp.Error).Color(theme.Danger).FontSize(13).OverflowWrap(ui.OverflowWrapAnywhere)
			})
			return
		}
		if m.respTab == "测试" && !runHasResults(run) {
			m.respTab = "美化"
		}
		respTabs := []string{"美化", "原始", "响应头", "Cookies", "实际请求"}
		if runHasResults(run) {
			respTabs = append(respTabs, "测试")
		}
		ui.Row().PadX(8).Children(func() {
			respTabBefore := m.respTab
			ui.Tabs(&m.respTab, respTabs, nil).Line().FontSize(12).PadY(0).Gap(2)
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
			case "原始":
				key := m.activeTabKey() + "|" + item.ID + "|raw|" + strconv.Itoa(run.version)
				m.responseEditor(string(resp.Body), "text", key, "响应原始内容")
			case "响应头":
				m.responseHeaders(theme, resp)
			case "Cookies":
				m.responseCookies(theme, resp)
			case "实际请求":
				m.responseActual(theme, run)
			case "测试":
				m.responseTests(theme, run)
			default:
				m.responsePretty(theme, item, run)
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
					ui.Scroll().Grow(1).FillWidth().MaxWidth(m.responseMaxWidth()).PadSides(8, 10, 8, 10).Radius(skin.Radius(8)).
						Border(1, theme.Border).Background(theme.Muted.WithAlpha(0.3)).Children(func() {
						ui.Wrap(decoded).Mono().FontSize(12).OverflowWrap(ui.OverflowWrapAnywhere)
					})
				})
			}
		}
		if link := m.errorInfoURL(run); link != "" {
			ui.Divider()
			ui.Column().FillWidth().PadSides(8, 12, 10, 12).Gap(4).Children(func() {
				ui.Text("错误信息查询地址").Muted().FontSize(11)
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					clicked := ui.Row().Grow(1).PadSides(6, 10, 6, 10).Height(32).Radius(skin.Radius(8)).
						Border(1, theme.Border).Background(theme.Card).Items(ui.Center).
						Hit(ui.ID(), "错误信息地址").Tooltip("点击打开网址").Children(func() {
						ui.Text(link).Mono().FontSize(12).Ellipsis()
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

func (m *model) responsePretty(theme gfx.Theme, item *store.Item, run *requestRun) {
	if run.image != nil && run.bitmap != nil {
		ui.Column().Grow(1).FillWidth().Pad(12).Gap(8).Children(func() {
			ui.Text(fmt.Sprintf("图片响应 %d × %d 像素", run.bitmap.Width, run.bitmap.Height)).Muted().FontSize(12)
			uiimage.View("响应图片预览", run.image).FillWidth().Height(280)
		})
		return
	}
	key := m.activeTabKey() + "|" + item.ID + "|pretty|" + strconv.Itoa(run.version)
	m.responseEditor(run.pretty, run.prettyLanguage, key, "响应美化内容")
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
		Revision:   1,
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
	ui.Scroll().Grow(1).FillWidth().MaxWidth(m.responseMaxWidth()).PadSides(8, 16, 14, 16).Gap(8).Children(func() {
		if len(resp.Headers) == 0 {
			ui.Text("无响应头").Muted()
			return
		}
		for i, h := range resp.Headers {
			ui.KeyInt(i)
			ui.Column().Gap(2).Children(func() {
				ui.Text(h[0]).Bold().FontSize(12).Mono()
				ui.Text(h[1]).FontSize(12).Mono().Muted()
			})
		}
	})
}

func (m *model) responseCookies(theme gfx.Theme, resp *httpclient.Response) {
	ui.Scroll().Grow(1).FillWidth().PadSides(8, 16, 14, 16).Gap(10).Children(func() {
		if len(resp.Cookies) == 0 {
			ui.Text("无 Cookie").Muted()
			return
		}
		for i, ck := range resp.Cookies {
			ui.KeyInt(i)
			ui.Column().Gap(2).Children(func() {
				ui.Text(ck.Name + " = " + ck.Value).Bold().FontSize(12).Mono()
				meta := "Domain: " + ck.Domain + "  Path: " + ck.Path
				if ck.Expires != "" {
					meta += "  过期: " + ck.Expires
				}
				if ck.Secure {
					meta += "  Secure"
				}
				if ck.HTTPOnly {
					meta += "  HttpOnly"
				}
				ui.Text(meta).FontSize(11).Muted().Mono()
			})
		}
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
