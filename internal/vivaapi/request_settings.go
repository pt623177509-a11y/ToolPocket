package vivaapi

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/store"
)

// toggleOptionLabel labels a three-state request option, showing the
// inherited global state beside the inherit choice.
func toggleOptionLabel(globalOn bool) func(string) string {
	inherited := "关闭"
	if globalOn {
		inherited = "开启"
	}
	return func(v string) string {
		switch v {
		case store.OptionOn:
			return "开启"
		case store.OptionOff:
			return "关闭"
		default:
			return "继承（当前：" + inherited + "）"
		}
	}
}

// requestSettingsTab shows the per-request transport overrides (timeout, redirects,
// TLS verification, proxy), the temporary cookie session switch, and the
// entries to the persistent cookie and client certificate managers.
func (m *model) requestSettingsTab(theme gfx.Theme, item *store.Item, req *store.Request) {
	key := m.activeReqKey()
	cur := req.Options()
	if m.settingsReqKey != key || m.settingsSeenMs != cur.TimeoutMs ||
		m.settingsSeenProx != cur.ProxyURL || m.settingsSeenNo != cur.NoProxy {
		m.settingsReqKey = key
		m.settingsTimeout = ""
		if cur.TimeoutMs > 0 {
			m.settingsTimeout = strconv.Itoa(cur.TimeoutMs)
		}
		m.settingsProxy = cur.ProxyURL
		m.settingsNoProxy = cur.NoProxy
		m.settingsSeenMs = cur.TimeoutMs
		m.settingsSeenProx = cur.ProxyURL
		m.settingsSeenNo = cur.NoProxy
	}
	global := m.ws.Settings
	ui.Scroll().Grow(1).PadSides(8, 12, 12, 12).Children(func() {
		ui.Column().Gap(8).FillWidth().Children(func() {
			// Timeout.
			ui.Column().Gap(3).FillWidth().Children(func() {
				ui.Text("超时（毫秒）").FontSize(12).Bold()
				placeholder := "继承全局（" + strconv.Itoa(global.TimeoutSeconds) + " 秒）"
				field := ui.TextField(&m.settingsTimeout, "请求超时", placeholder).Width(220)
				if field.Changed() {
					text := strings.TrimSpace(m.settingsTimeout)
					if text == "" {
						req.EnsureOptions().TimeoutMs = 0
						m.settingsSeenMs = 0
						m.persist()
					} else if n, err := strconv.Atoi(text); err == nil && n >= 0 {
						req.EnsureOptions().TimeoutMs = n
						m.settingsSeenMs = n
						m.persist()
					}
				}
				ui.Text("留空继承全局默认；0 表示不限时。").FontSize(11).Muted()
			})

			ui.Divider()

			// Follow redirects.
			ui.Column().Gap(3).FillWidth().Children(func() {
				ui.Text("跟随重定向").FontSize(12).Bold()
				follow := cur.FollowRedirects
				box := ui.Choice(&follow, []string{store.OptionInherit, store.OptionOn, store.OptionOff}, toggleOptionLabel(global.FollowRedirects)).Label("跟随重定向")
				if box.Changed() {
					req.EnsureOptions().FollowRedirects = follow
					m.persist()
				}
				ui.Text("关闭时不自动跟随 3xx，直接显示跳转响应。").FontSize(11).Muted()
			})

			// Verify TLS.
			ui.Column().Gap(3).FillWidth().Children(func() {
				ui.Text("校验 TLS 证书").FontSize(12).Bold()
				verify := cur.VerifyTLS
				box := ui.Choice(&verify, []string{store.OptionInherit, store.OptionOn, store.OptionOff}, toggleOptionLabel(!global.SkipTLSVerify)).Label("校验 TLS 证书")
				if box.Changed() {
					req.EnsureOptions().VerifyTLS = verify
					m.persist()
				}
				ui.Text("关闭后忽略服务端证书校验（仅用于自签名的测试环境）。").FontSize(11).Muted()
			})

			ui.Divider()

			// Per-request proxy.
			ui.Column().Gap(3).FillWidth().Children(func() {
				ui.Text("代理").FontSize(12).Bold()
				proxyField := ui.TextField(&m.settingsProxy, "请求代理", "留空继承全局；direct 直连；或 http://127.0.0.1:7890").FillWidth()
				if proxyField.Changed() {
					req.EnsureOptions().ProxyURL = strings.TrimSpace(m.settingsProxy)
					m.settingsSeenProx = req.Options().ProxyURL
					m.persist()
				}
				noProxyField := ui.TextField(&m.settingsNoProxy, "不代理的主机", "例如 localhost,.internal.test，逗号分隔").FillWidth()
				if noProxyField.Changed() {
					req.EnsureOptions().NoProxy = strings.TrimSpace(m.settingsNoProxy)
					m.settingsSeenNo = req.Options().NoProxy
					m.persist()
				}
				state := "当前：继承全局（"
				if global.UseSystemProxy {
					state += "使用系统代理）"
				} else {
					state += "不使用系统代理）"
				}
				ui.Text(state).FontSize(11).Muted()
			})

			ui.Divider()

			// Temporary cookie session.
			ui.Column().Gap(4).FillWidth().Children(func() {
				ui.Text("Cookie 会话").FontSize(12).Bold()
				session := cur.CookieSession
				sw := ui.Switch(&session, "使用临时 Cookie 会话")
				if sw.Changed() {
					req.EnsureOptions().CookieSession = session
					m.persist()
				}
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					ui.Text("同一模块与环境下的多次手动发送共享服务端 Cookie（仅保存在内存）。").FontSize(11).Muted().Grow(1).Ellipsis()
					if ui.Button("清空手动 Cookie 会话").XSmall().Outline().Clicked() {
						m.clearManualCookieSessions()
					}
				})
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					if ui.Button("管理 Cookie…").XSmall().Outline().Tooltip("查看和删除持久保存的 Cookie").Clicked() {
						m.cookieManagerOpen = true
					}
					if ui.Button("客户端证书…").XSmall().Outline().Tooltip("管理按主机配置的 mTLS 客户端证书").Clicked() {
						m.certManagerOpen = true
					}
				})
			})
		})
	})
}

// clearManualCookieSessions drops the in-memory cookie sessions kept for
// requests that turned on 使用临时 Cookie 会话.
func (m *model) clearManualCookieSessions() {
	m.manualCookies = map[string]*httpclient.Client{}
	m.toaster.Show("已清空手动 Cookie 会话", "", ui.ToastSuccess)
}
