package vivaapi

import (
	"crypto/tls"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

// persistedCookie is one cross-restart cookie kept in the per-machine local
// credential directory (never in the iCloud-synced workspace).
type persistedCookie struct {
	Host     string `json:"host"`
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Domain   string `json:"domain,omitempty"`
	Path     string `json:"path,omitempty"`
	Expires  string `json:"expires,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
}

// tlsCertEntry is one per-host mTLS client certificate. It is stored in a
// private (0600) file in the local credential directory, not the workspace.
type tlsCertEntry struct {
	Host    string `json:"host"`
	CertPEM string `json:"certPem"`
	KeyPEM  string `json:"keyPem"`
}

func (m *model) cookiesPath() string {
	return filepath.Join(m.localDir, "cookies.json")
}

func (m *model) certsPath() string {
	return filepath.Join(m.localDir, "client-certs.json")
}

// loadLocalCredentials reads persisted cookies and client certificates from
// disk, ignoring a missing or unreadable file so the app still starts.
func (m *model) loadLocalCredentials() {
	if raw, err := os.ReadFile(m.cookiesPath()); err == nil {
		var items []persistedCookie
		if json.Unmarshal(raw, &items) == nil {
			m.cookies = items
		}
	}
	if raw, err := os.ReadFile(m.certsPath()); err == nil {
		var items []tlsCertEntry
		if json.Unmarshal(raw, &items) == nil {
			m.tlsCerts = items
		}
	}
}

func (m *model) saveCookies() error {
	raw, err := json.MarshalIndent(m.cookies, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(m.cookiesPath(), raw)
}

func (m *model) saveCerts() error {
	raw, err := json.MarshalIndent(m.tlsCerts, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(m.certsPath(), raw)
}

// attachPersistedCookies adds matching persisted cookies as a Cookie header
// when the request did not set one explicitly.
func (m *model) attachPersistedCookies(req *store.Request) {
	if req == nil || len(m.cookies) == 0 {
		return
	}
	for _, h := range req.Headers {
		if h.Enabled && strings.EqualFold(h.Key, "Cookie") && strings.TrimSpace(h.Value) != "" {
			return
		}
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return
	}
	host := strings.ToLower(u.Hostname())
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	https := strings.EqualFold(u.Scheme, "https")
	now := time.Now()
	var pairs []string
	for _, ck := range m.cookies {
		if ck.Host != "" && !cookieHostMatches(ck.Host, host) && !cookieHostMatches(ck.Domain, host) {
			continue
		}
		if ck.Secure && !https {
			continue
		}
		if p := ck.Path; p != "" && p != "/" && !strings.HasPrefix(path, p) {
			continue
		}
		if ck.Expires != "" {
			if t, err := time.ParseInLocation("2006-01-02 15:04:05", ck.Expires, time.Local); err == nil && t.Before(now) {
				continue
			}
		}
		pairs = append(pairs, ck.Name+"="+ck.Value)
	}
	if len(pairs) == 0 {
		return
	}
	req.Headers = append(req.Headers, store.KV{
		ID: store.NewID("kv"), Key: "Cookie", Value: strings.Join(pairs, "; "), Enabled: true,
	})
}

func cookieHostMatches(pattern, host string) bool {
	p := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(pattern, ".")))
	if p == "" || host == "" {
		return false
	}
	return host == p || strings.HasSuffix(host, "."+p)
}

// recordResponseCookies keeps persistent (with an expiry) cookies the server
// set so they are available to later sends and across restarts.
func (m *model) recordResponseCookies(resp *httpclient.Response) {
	if resp == nil || resp.Error != "" || resp.Actual == nil || len(resp.Cookies) == 0 {
		return
	}
	u, err := url.Parse(resp.Actual.URL)
	if err != nil {
		return
	}
	host := strings.ToLower(u.Hostname())
	changed := false
	for _, ck := range resp.Cookies {
		if ck.Expires == "" {
			continue // session cookie: only the in-memory cookie session keeps it
		}
		entry := persistedCookie{
			Host: host, Name: ck.Name, Value: ck.Value, Domain: ck.Domain, Path: ck.Path,
			Expires: ck.Expires, Secure: ck.Secure, HTTPOnly: ck.HTTPOnly,
		}
		replaced := false
		for i := range m.cookies {
			old := &m.cookies[i]
			if old.Host == host && old.Name == entry.Name && old.Path == entry.Path && old.Domain == entry.Domain {
				*old = entry
				replaced = true
				break
			}
		}
		if !replaced {
			m.cookies = append(m.cookies, entry)
		}
		changed = true
	}
	if changed {
		_ = m.saveCookies()
	}
}

// deleteCookie removes one persisted cookie by index and saves the file.
func (m *model) deleteCookie(index int) {
	if index < 0 || index >= len(m.cookies) {
		return
	}
	m.cookies = append(m.cookies[:index], m.cookies[index+1:]...)
	_ = m.saveCookies()
}

// clearCookies removes every persisted cookie.
func (m *model) clearCookies() {
	m.cookies = nil
	_ = m.saveCookies()
}

// sendCerts returns the client certificates to present during a send.
func (m *model) sendCerts() []httpclient.TLSCert {
	if len(m.tlsCerts) == 0 {
		return nil
	}
	out := make([]httpclient.TLSCert, len(m.tlsCerts))
	for i, c := range m.tlsCerts {
		out[i] = httpclient.TLSCert{Host: c.Host, CertPEM: c.CertPEM, KeyPEM: c.KeyPEM}
	}
	return out
}

// saveCertDraft validates the certificate form and stores or updates the
// entry for its host.
func (m *model) saveCertDraft() {
	host := strings.ToLower(strings.TrimSpace(m.certHostDraft))
	if host == "" {
		m.certErr = "请填写主机名"
		return
	}
	if _, err := tls.X509KeyPair([]byte(m.certCertDraft), []byte(m.certKeyDraft)); err != nil {
		m.certErr = "证书或私钥无效：" + err.Error()
		return
	}
	entry := tlsCertEntry{Host: host, CertPEM: m.certCertDraft, KeyPEM: m.certKeyDraft}
	replaced := false
	for i := range m.tlsCerts {
		if m.tlsCerts[i].Host == host {
			m.tlsCerts[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		m.tlsCerts = append(m.tlsCerts, entry)
	}
	if err := m.saveCerts(); err != nil {
		m.certErr = "保存失败：" + err.Error()
		return
	}
	m.certErr = ""
	m.certHostDraft, m.certCertDraft, m.certKeyDraft = "", "", ""
	m.toaster.Show("客户端证书已保存", host, ui.ToastSuccess)
}

func (m *model) deleteCert(index int) {
	if index < 0 || index >= len(m.tlsCerts) {
		return
	}
	m.tlsCerts = append(m.tlsCerts[:index], m.tlsCerts[index+1:]...)
	_ = m.saveCerts()
}

// cookieManagerDialog lists persisted cookies with per-entry delete and clear.
func (m *model) cookieManagerDialog(theme gfx.Theme) {
	if !m.cookieManagerOpen {
		return
	}
	ui.Modal(&m.cookieManagerOpen, "持久 Cookie 管理", ui.ModalSpec{Width: 640}, func() {
		ui.Column().Gap(8).FillWidth().Children(func() {
			ui.Text("保存在本机 VivaAPI 配置目录（不随 iCloud 工作区同步），仅保存带过期时间的持久 Cookie。").FontSize(11).Muted()
			if len(m.cookies) == 0 {
				ui.Text("暂无持久 Cookie").Muted()
				return
			}
			ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(skin.Radius(4)).Gap(8).Background(theme.Muted.WithAlpha(0.45)).Children(func() {
				ui.Text("主机").FontSize(11).Color(theme.MutedForeground).Width(150)
				ui.Text("Cookie").FontSize(11).Color(theme.MutedForeground).Grow(1)
				ui.Text("过期时间").FontSize(11).Color(theme.MutedForeground).Width(140)
			})
			ui.Scroll().Grow(1).MaxHeight(280).FillWidth().Children(func() {
				ui.Column().Gap(2).Children(func() {
					for i := 0; i < len(m.cookies); i++ {
						ck := m.cookies[i]
						idx := i
						ui.KeyInt(i)
						ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(skin.Radius(4)).Gap(8).Items(ui.Center).Children(func() {
							ui.Text(ck.Host).FontSize(11).Mono().Width(150).Ellipsis()
							ui.Text(ck.Name + " = " + ck.Value).FontSize(11).Mono().Grow(1).Ellipsis()
							ui.Text(ck.Expires).FontSize(11).Mono().Muted().Width(140).Ellipsis()
							if ui.Button("删除 Cookie").XSmall().Ghost().Clicked() {
								m.deleteCookie(idx)
							}
						})
					}
				})
			})
		})
	}, func() {
		if ui.Button("清空全部 Cookie").Outline().Disabled(len(m.cookies) == 0).Clicked() {
			m.clearCookies()
		}
		if ui.Button("关闭").Primary().Clicked() {
			m.cookieManagerOpen = false
		}
	})
}

// certManagerDialog manages per-host mTLS client certificates.
func (m *model) certManagerDialog(theme gfx.Theme) {
	if !m.certManagerOpen {
		return
	}
	ui.Modal(&m.certManagerOpen, "客户端证书", ui.ModalSpec{Width: 640}, func() {
		ui.Column().Gap(10).FillWidth().Children(func() {
			ui.Text("按主机配置 mTLS 客户端证书；证书与私钥仅保存在本机 VivaAPI 配置目录，私钥文件权限 0600。").FontSize(11).Muted()
			if len(m.tlsCerts) == 0 {
				ui.Text("暂无客户端证书").Muted()
			} else {
				ui.Scroll().MaxHeight(140).FillWidth().Children(func() {
					ui.Column().Gap(2).Children(func() {
						for i := 0; i < len(m.tlsCerts); i++ {
							c := m.tlsCerts[i]
							idx := i
							ui.KeyInt(i)
							ui.Row().FillWidth().PadSides(6, 8, 6, 8).Radius(skin.Radius(4)).Gap(8).Items(ui.Center).Background(theme.Muted.WithAlpha(0.3)).Children(func() {
								ui.Text(c.Host).FontSize(12).Mono().Bold().Grow(1).Ellipsis()
								if ui.Button("删除证书").XSmall().Ghost().Clicked() {
									m.deleteCert(idx)
								}
							})
						}
					})
				})
			}
			ui.Divider()
			ui.Text("添加或更新证书").FontSize(12).Bold()
			ui.TextField(&m.certHostDraft, "证书主机", "例如 api.example.com，可填 *.example.com").FillWidth()
			ui.TextArea(&m.certCertDraft, "客户端证书", "-----BEGIN CERTIFICATE-----\n…").Height(110)
			ui.TextArea(&m.certKeyDraft, "客户端私钥", "-----BEGIN PRIVATE KEY-----\n…").Height(110)
			if m.certErr != "" {
				ui.Text(m.certErr).FontSize(11).Color(theme.Danger)
			}
			ui.Row().Gap(8).Children(func() {
				if ui.Button("保存证书").Primary().Small().Clicked() {
					m.saveCertDraft()
				}
			})
		})
	}, func() {
		if ui.Button("关闭").Outline().Clicked() {
			m.certManagerOpen = false
		}
	})
}
