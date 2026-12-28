package httpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"toolpocket/internal/store"
)

func TestRequestSettingsOverrideRedirectsAndTLS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("done"))
	}))
	defer srv.Close()

	// Global: do not follow redirects. Request overrides to follow.
	global := store.DefaultSettings()
	global.FollowRedirects = false
	req := store.Request{Method: "GET", URL: srv.URL + "/start", Settings: &store.RequestSettings{FollowRedirects: store.OptionOn}}
	resp := NewClient().Send(context.Background(), req, global)
	if resp.Error != "" || resp.StatusCode != 200 || string(resp.Body) != "done" {
		t.Fatalf("request follow=on override failed: status=%d err=%q body=%q", resp.StatusCode, resp.Error, resp.Body)
	}
	// Global: follow redirects. Request overrides off.
	global.FollowRedirects = true
	req.Settings = &store.RequestSettings{FollowRedirects: store.OptionOff}
	resp = NewClient().Send(context.Background(), req, global)
	if resp.Error != "" || resp.StatusCode != http.StatusFound {
		t.Fatalf("request follow=off override failed: status=%d err=%q", resp.StatusCode, resp.Error)
	}

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secure"))
	}))
	defer tlsSrv.Close()
	// Global verifies TLS; request turns verification off.
	global = store.DefaultSettings()
	req = store.Request{Method: "GET", URL: tlsSrv.URL, Settings: &store.RequestSettings{VerifyTLS: store.OptionOff}}
	resp = NewClient().Send(context.Background(), req, global)
	if resp.Error != "" || string(resp.Body) != "secure" {
		t.Fatalf("request verifyTls=off override failed: err=%q body=%q", resp.Error, resp.Body)
	}
	// Global skips verification; request turns verification on.
	global.SkipTLSVerify = true
	req.Settings = &store.RequestSettings{VerifyTLS: store.OptionOn}
	resp = NewClient().Send(context.Background(), req, global)
	if resp.Error == "" {
		t.Fatal("request verifyTls=on should reject the self-signed certificate")
	}
}

func TestRequestSettingsTimeoutMilliseconds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-make(chan struct{}):
		}
	}))
	defer srv.Close()
	req := store.Request{Method: "GET", URL: srv.URL, Settings: &store.RequestSettings{TimeoutMs: 40}}
	resp := NewClient().Send(context.Background(), req, store.DefaultSettings())
	if !strings.Contains(resp.Error, "请求超时") {
		t.Fatalf("error = %q, want timeout", resp.Error)
	}
}

func TestProxyFromURLHonorsNoProxy(t *testing.T) {
	proxy, _ := url.Parse("http://127.0.0.1:7890")
	fn := proxyFromURL(proxy, "localhost, .internal.test, special.test:8443")
	for _, tc := range []struct {
		raw      string
		useProxy bool
	}{
		{"http://example.com/a", true},
		{"http://localhost:8080/a", false},
		{"http://api.internal.test/a", false},
		{"http://special.test:8443/a", false},
		{"http://special.test:9443/a", true},
	} {
		req, _ := http.NewRequest("GET", tc.raw, nil)
		got, err := fn(req)
		if err != nil {
			t.Fatal(err)
		}
		if (got != nil) != tc.useProxy {
			t.Fatalf("%s: proxy used = %v, want %v", tc.raw, got != nil, tc.useProxy)
		}
	}
	// "*" bypasses everything.
	fn = proxyFromURL(proxy, "*")
	req, _ := http.NewRequest("GET", "http://example.com/a", nil)
	if got, _ := fn(req); got != nil {
		t.Fatalf("wildcard should bypass proxy, got %v", got)
	}
}
