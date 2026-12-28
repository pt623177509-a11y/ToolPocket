package httpclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"toolpocket/internal/store"
)

// selfSignedCert builds a self-signed certificate that works for 127.0.0.1 as
// both server and client certificate.
func selfSignedCert(t *testing.T) (certPEM, keyPEM string, cert tls.Certificate, pool *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "vivaapi-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		t.Fatal(err)
	}
	pool = x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(certPEM))
	return certPEM, keyPEM, pair, pool
}

func TestMTLSClientCertificatePerHost(t *testing.T) {
	certPEM, keyPEM, pair, pool := selfSignedCert(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "no client cert", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte("mutual"))
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{pair},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
	}
	srv.StartTLS()
	defer srv.Close()

	settings := store.DefaultSettings()
	settings.SkipTLSVerify = true
	req := store.Request{Method: "GET", URL: srv.URL + "/secure"}

	// Without a client certificate the handshake fails.
	resp := NewClient().Send(context.Background(), req, settings)
	if resp.Error == "" {
		t.Fatal("request without a client certificate should fail")
	}

	// With a matching host certificate the handshake succeeds.
	certs := []TLSCert{{Host: "127.0.0.1", CertPEM: certPEM, KeyPEM: keyPEM}}
	resp = NewClient().WithCerts(certs).Send(context.Background(), req, settings)
	if resp.Error != "" || string(resp.Body) != "mutual" {
		t.Fatalf("mTLS send failed: err=%q body=%q", resp.Error, resp.Body)
	}

	// A certificate configured for another host is not presented.
	certs = []TLSCert{{Host: "other.example", CertPEM: certPEM, KeyPEM: keyPEM}}
	resp = NewClient().WithCerts(certs).Send(context.Background(), req, settings)
	if resp.Error == "" {
		t.Fatal("certificate for another host should not be used")
	}

	// A malformed certificate reports an error before sending.
	bad := []TLSCert{{Host: "127.0.0.1", CertPEM: "bad", KeyPEM: keyPEM}}
	resp = NewClient().WithCerts(bad).Send(context.Background(), req, settings)
	if resp.Error == "" {
		t.Fatal("malformed certificate should report an error")
	}
}

func TestRedirectStripsCredentialsOnlyAcrossOrigins(t *testing.T) {
	type seen struct {
		auth, key, trace string
	}
	ch := make(chan seen, 4)
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ch <- seen{auth: r.Header.Get("Authorization"), key: r.Header.Get("X-API-Key"), trace: r.Header.Get("X-Trace")}
		_, _ = w.Write([]byte("dest"))
	}))
	defer dest.Close()

	var origin *httptest.Server
	origin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, "/same2", http.StatusFound)
		case "/same2":
			ch <- seen{auth: r.Header.Get("Authorization"), key: r.Header.Get("X-API-Key"), trace: r.Header.Get("X-Trace")}
			_, _ = w.Write([]byte("same"))
		case "/cross":
			http.Redirect(w, r, dest.URL+"/dest", http.StatusFound)
		}
	}))
	defer origin.Close()

	newReq := func(path string) store.Request {
		return store.Request{
			Method: "GET",
			URL:    origin.URL + path,
			Headers: []store.KV{
				{ID: "h1", Key: "Authorization", Value: "Bearer secret", Enabled: true},
				{ID: "h2", Key: "X-Trace", Value: "trace-1", Enabled: true},
			},
			Auth: store.Auth{Type: store.AuthAPIKey, Key: "X-API-Key", Value: "key-secret", In: "header"},
		}
	}
	settings := store.DefaultSettings()

	// Same origin keeps credentials.
	resp := NewClient().Send(context.Background(), newReq("/same"), settings)
	if resp.Error != "" || string(resp.Body) != "same" {
		t.Fatalf("same-origin redirect failed: err=%q body=%q", resp.Error, resp.Body)
	}
	got := <-ch
	if got.auth != "Bearer secret" || got.key != "key-secret" || got.trace != "trace-1" {
		t.Fatalf("same-origin headers = %+v", got)
	}

	// Cross origin strips Authorization and the API key header, keeping the rest.
	resp = NewClient().Send(context.Background(), newReq("/cross"), settings)
	if resp.Error != "" || string(resp.Body) != "dest" {
		t.Fatalf("cross-origin redirect failed: err=%q body=%q", resp.Error, resp.Body)
	}
	got = <-ch
	if got.auth != "" || got.key != "" {
		t.Fatalf("credentials leaked across origins: %+v", got)
	}
	if got.trace != "trace-1" {
		t.Fatalf("custom header lost on redirect: %+v", got)
	}
}
