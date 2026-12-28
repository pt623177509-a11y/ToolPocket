package vivaapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"toolpocket/internal/store"
)

func cookieServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/set":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/"})
			_, _ = w.Write([]byte(`{"set":true}`))
		case "/setp":
			http.SetCookie(w, &http.Cookie{Name: "p", Value: "1", Path: "/", Expires: time.Now().Add(24 * time.Hour)})
			_, _ = w.Write([]byte(`{"set":true}`))
		default:
			_, _ = w.Write([]byte("cookie=" + r.Header.Get("Cookie")))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestManualCookieSessionIsolationAndClear(t *testing.T) {
	srv := cookieServer(t)
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	opts := item.Request.EnsureOptions()
	opts.CookieSession = true
	item.Request.URL = srv.URL + "/set"
	sendAndWaitNewResponse(t, driver, m, item.ID)

	item.Request.URL = srv.URL + "/echo"
	if resp := sendAndWaitNewResponse(t, driver, m, item.ID); !strings.Contains(string(resp.Body), "cookie=sid=abc") {
		t.Fatalf("same module+env did not share session cookie: %q", resp.Body)
	}

	// Another environment keeps its own session.
	other := store.Environment{ID: "env_other", Name: "其他环境"}
	m.ws.Environments = append(m.ws.Environments, other)
	m.ws.ActiveEnvID = other.ID
	if resp := sendAndWaitNewResponse(t, driver, m, item.ID); strings.Contains(string(resp.Body), "sid=abc") {
		t.Fatalf("cookie leaked into another environment: %q", resp.Body)
	}

	// Switching back and clearing the sessions drops the cookie.
	m.ws.ActiveEnvID = m.ws.Environments[0].ID
	m.clearManualCookieSessions()
	if resp := sendAndWaitNewResponse(t, driver, m, item.ID); strings.Contains(string(resp.Body), "sid=abc") {
		t.Fatalf("cleared session still sent cookie: %q", resp.Body)
	}

	// Turning the toggle off does not store or send the session cookie.
	item.Request.URL = srv.URL + "/set"
	sendAndWaitNewResponse(t, driver, m, item.ID)
	item.Request.Settings.CookieSession = false
	item.Request.URL = srv.URL + "/echo"
	if resp := sendAndWaitNewResponse(t, driver, m, item.ID); strings.Contains(string(resp.Body), "sid=abc") {
		t.Fatalf("cookie sent with session toggle off: %q", resp.Body)
	}
}

func TestPersistedCookiesStoreAndManager(t *testing.T) {
	srv := cookieServer(t)
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL + "/setp"
	sendAndWaitNewResponse(t, driver, m, item.ID)

	if len(m.cookies) != 1 || m.cookies[0].Name != "p" || m.cookies[0].Host != "127.0.0.1" {
		t.Fatalf("persisted cookies = %+v", m.cookies)
	}
	info, err := os.Stat(m.cookiesPath())
	if err != nil {
		t.Fatalf("cookie file missing: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("cookie file mode = %o, want 600", info.Mode().Perm())
	}
	// A later request without an explicit Cookie header gets the persisted cookie.
	item.Request.URL = srv.URL + "/echo"
	if resp := sendAndWaitNewResponse(t, driver, m, item.ID); !strings.Contains(string(resp.Body), "p=1") {
		t.Fatalf("persisted cookie not attached: %q", resp.Body)
	}

	// Manage cookies from the request settings tab.
	clickLabel(t, driver, "请求设置")
	scrollUntilHitCount(t, driver, "管理 Cookie…", 1)
	clickLabel(t, driver, "管理 Cookie…")
	for _, want := range []string{"127.0.0.1", "p = 1"} {
		if !shows(driver, want) {
			t.Fatalf("cookie manager missing %q: %v", want, driver.Snapshot().Labels)
		}
	}
	clickLabel(t, driver, "删除 Cookie")
	if len(m.cookies) != 0 {
		t.Fatalf("cookie not deleted: %+v", m.cookies)
	}
	if !shows(driver, "暂无持久 Cookie") {
		t.Fatalf("empty cookie manager state missing")
	}
	clickLabel(t, driver, "关闭")
	if m.cookieManagerOpen {
		t.Fatal("cookie manager did not close")
	}

	// Persisted cookies survive a restart of the model.
	item.Request.URL = srv.URL + "/setp"
	sendAndWaitNewResponse(t, driver, m, item.ID)
	reloaded := newModel(m.path, store.NewMemorySecrets())
	if len(reloaded.cookies) != 1 || reloaded.cookies[0].Name != "p" {
		t.Fatalf("reloaded cookies = %+v", reloaded.cookies)
	}
	m.persist()
}

func testCertPEM(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "vivaapi-client-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
}

func TestClientCertificateManagerAndStorage(t *testing.T) {
	certPEM, keyPEM := testCertPEM(t)
	m, driver := openApp(t)

	clickLabel(t, driver, "请求设置")
	scrollUntilHitCount(t, driver, "客户端证书…", 1)
	clickLabel(t, driver, "客户端证书…")
	if !shows(driver, "暂无客户端证书") {
		t.Fatalf("empty certificate manager state missing")
	}
	// Invalid PEM is rejected with an inline error.
	typeInto(t, driver, "证书主机", "127.0.0.1")
	typeInto(t, driver, "客户端证书", "bad-cert")
	typeInto(t, driver, "客户端私钥", "bad-key")
	clickLabel(t, driver, "保存证书")
	if m.certErr == "" || len(m.tlsCerts) != 0 {
		t.Fatalf("invalid cert accepted: err=%q entries=%+v", m.certErr, m.tlsCerts)
	}
	// A valid certificate is saved for its host.
	typeInto(t, driver, "客户端证书", certPEM)
	typeInto(t, driver, "客户端私钥", keyPEM)
	clickLabel(t, driver, "保存证书")
	if len(m.tlsCerts) != 1 || m.tlsCerts[0].Host != "127.0.0.1" {
		t.Fatalf("saved certs = %+v (err=%q)", m.tlsCerts, m.certErr)
	}
	info, err := os.Stat(m.certsPath())
	if err != nil {
		t.Fatalf("cert file missing: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("cert file mode = %o, want 600", info.Mode().Perm())
	}
	if len(m.sendCerts()) != 1 {
		t.Fatalf("sendCerts = %+v", m.sendCerts())
	}
	// Reload from disk, then delete through the manager.
	reloaded := newModel(m.path, store.NewMemorySecrets())
	if len(reloaded.tlsCerts) != 1 || reloaded.tlsCerts[0].Host != "127.0.0.1" {
		t.Fatalf("reloaded certs = %+v", reloaded.tlsCerts)
	}
	if !shows(driver, "127.0.0.1") {
		t.Fatalf("saved host not listed: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "删除证书")
	if len(m.tlsCerts) != 0 {
		t.Fatalf("cert not deleted: %+v", m.tlsCerts)
	}
	clickLabel(t, driver, "关闭")
}

func TestClientCertificateMalformedFileStillStarts(t *testing.T) {
	m, _ := openApp(t)
	if err := os.WriteFile(m.cookiesPath(), []byte("{bad json"), 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(m.localDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.cookiesPath(), []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded := newModel(m.path, store.NewMemorySecrets())
	if len(reloaded.cookies) != 0 {
		t.Fatalf("malformed cookie file should be ignored: %+v", reloaded.cookies)
	}
}

func TestScriptVaultVisualizerAndScopeUI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.URL = srv.URL
	item.Request.PreOps = []store.PreOperation{{
		ID: "pre1", Kind: store.PreOpScript, Enabled: true,
		Script: `pm.variables.set("shared", "from-pre"); pm.vault.set("v", "vault-pre"); pm.collectionVariables.set("c", "col");`,
	}}
	item.Request.PostOps = []store.PostOperation{{
		ID: "post1", Kind: store.PostOpScript, Enabled: true,
		Script: `pm.test("has", function () { pm.expect(pm.variables.get("shared")).to.equal("from-pre"); pm.expect(pm.variables.get("c")).to.equal("col"); });
pm.vault.get("v").then(function (v) { pm.environment.set("vaultSeen", v); });
pm.visualizer.set("<b>{{title}}</b>", {title: "Visual OK"});`,
	}}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	sendAndWaitNewResponse(t, driver, m, item.ID)
	run := m.runs[item.ID]
	if run.visualization != `<b>Visual OK</b>` {
		t.Fatalf("visualization = %q", run.visualization)
	}
	if envVarValue(m, "vaultSeen") != "vault-pre" {
		t.Fatalf("vault not shared between pre and post: %q", envVarValue(m, "vaultSeen"))
	}
	clickLabel(t, driver, "测试")
	if !shows(driver, "可视化结果") || !shows(driver, "<b>Visual OK</b>") {
		t.Fatalf("visualization not shown in tests tab: %v", driver.Snapshot().Labels)
	}
}
