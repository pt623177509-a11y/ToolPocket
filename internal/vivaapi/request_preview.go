package vivaapi

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

// requestPreview is the resolved request shown in the 请求预览 dialog.
type requestPreview struct {
	preview httpclient.ActualRequest
	missing []string
	err     string
}

// buildRequestPreview resolves variables, authentication and default headers
// for the active request without sending it.
func (m *model) buildRequestPreview(item *store.Item, req *store.Request) requestPreview {
	if item == nil || req == nil {
		return requestPreview{err: "没有可预览的请求"}
	}
	r := store.CloneRequest(*req)
	m.applyURLPrefix(item, &r)
	resolver := m.resolver()
	missing := resolver.MissingInRequest(r)
	resolved := resolver.ResolveRequest(r)
	actual, err := httpclient.PreviewRequest(resolved, m.ws.Settings)
	if err != nil {
		return requestPreview{missing: missing, err: err.Error()}
	}
	return requestPreview{preview: actual, missing: missing}
}

func (m *model) activePreviewRequest() (*store.Item, *store.Request) {
	item := m.ws.ActiveRequest()
	if item == nil || item.Request == nil {
		return nil, nil
	}
	if cs := m.activeCaseFor(item); cs != nil {
		return item, &cs.Request
	}
	return item, item.Request
}

// previewDialog shows the concrete request that 发送 would put on the wire.
func (m *model) previewDialog(theme gfx.Theme) {
	if !m.previewOpen {
		return
	}
	item, req := m.activePreviewRequest()
	ui.Modal(&m.previewOpen, "请求预览", ui.ModalSpec{Width: 600}, func() {
		if item == nil || req == nil {
			ui.Text("没有可预览的接口").Muted()
			return
		}
		p := m.buildRequestPreview(item, req)
		ui.Column().Gap(10).FillWidth().Children(func() {
			if len(p.missing) > 0 {
				names := make([]string, len(p.missing))
				for i, n := range p.missing {
					names[i] = "{{" + n + "}}"
				}
				ui.Column().Gap(6).FillWidth().Pad(10).Radius(skin.Radius(8)).Background(theme.Warning.WithAlpha(0.14)).Children(func() {
					ui.Text("存在未定义变量：" + strings.Join(names, "、")).Color(theme.Warning).FontSize(12).Bold()
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Text("发送时会按原样保留；可在环境变量或全局变量中定义。").FontSize(11).Muted().Grow(1)
						if ui.Button("管理变量…").XSmall().Outline().Clicked() {
							m.previewOpen = false
							m.openEnvDialog()
						}
					})
				})
			}
			if p.err != "" {
				ui.Text("请求预览失败：" + p.err).Color(theme.Danger).FontSize(12)
				return
			}
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				methodBadge(p.preview.Method, theme, 48)
				ui.Text(p.preview.URL).Mono().FontSize(12).Grow(1).Ellipsis()
			})
			ui.Divider()
			ui.Scroll().FillWidth().MaxHeight(380).Children(func() {
				ui.Column().Gap(10).FillWidth().Children(func() {
					ui.Column().Gap(4).FillWidth().Children(func() {
						ui.Text("请求头").FontSize(12).Bold()
						if len(p.preview.Headers) == 0 {
							ui.Text("（无）").FontSize(12).Muted()
						}
						for i, h := range p.preview.Headers {
							ui.KeyInt(i)
							value := h[1]
							if value == "" {
								value = "（空）"
							}
							ui.Text(h[0] + ": " + value).FontSize(12).Mono().Color(theme.MutedForeground)
						}
					})
					ui.Column().Gap(4).FillWidth().Children(func() {
						ui.Text("请求体").FontSize(12).Bold()
						switch {
						case p.preview.BodyFile != "":
							ui.Text("（二进制文件：" + p.preview.BodyFile + "）").FontSize(12).Mono().Muted()
						case p.preview.Body == "":
							ui.Text("（无）").FontSize(12).Muted()
						default:
							body := p.preview.Body
							if p.preview.BodyTruncated {
								body += "\n…（请求体过长，已截断）"
							}
							ui.Wrap(body).FontSize(12).Mono().FillWidth()
						}
					})
				})
			})
		})
	}, func() {
		if item == nil || req == nil {
			if ui.Button("关闭").Outline().Clicked() {
				m.previewOpen = false
			}
			return
		}
		p := m.buildRequestPreview(item, req)
		if ui.Button("复制 cURL").Outline().Disabled(p.err != "" || p.preview.Curl == "").Clicked() {
			if err := ui.SetClipboardText(p.preview.Curl); err != nil {
				m.toaster.Show("复制失败", err.Error(), ui.ToastError)
			} else {
				m.toaster.Show("已复制 cURL 命令", "", ui.ToastSuccess)
			}
		}
		if ui.Button("关闭").Primary().Clicked() {
			m.previewOpen = false
		}
	})
}
