package httpclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"toolpocket/internal/store"
)

// MaxBodyBytes caps how much of a response body is kept in memory.
const MaxBodyBytes = 10 << 20

// ActualRequest is the request that went on the wire for one send: variables
// resolved, authentication and default headers merged, and the body encoded as
// sent. Curl is a copy-ready cURL command for the same request.
type ActualRequest struct {
	Method        string
	URL           string
	Headers       [][2]string
	Body          string
	BodyTruncated bool
	BodyFile      string
	Curl          string
}

// Response is the result of one sent request. Error is non-empty when the
// request could not be sent or the connection failed.
type Response struct {
	Status      string
	StatusCode  int
	Headers     [][2]string
	Cookies     []ResponseCookie
	Body        []byte
	Duration    time.Duration
	Size        int
	ContentType string
	Truncated   bool
	Error       string
	Actual      *ActualRequest

	// Timeline holds the timed stages of the send (DNS, connect, TLS, waiting
	// for the response and reading the body), measured from the request start.
	Timeline []ResponsePhase
	// Hops is the redirect chain in order; the response shown is the last hop.
	Hops []ResponseHop
	// Connection details of the final hop.
	HTTPVersion   string
	RemoteAddr    string
	TLSVersion    string
	TLSCipher     string
	TLSServerName string
	TLSVerified   bool
	ReusedConn    bool
	// Effective send options used for this response.
	FollowRedirects bool
	VerifyTLS       bool
	Proxy           string
}

// ResponsePhase is one timed stage of a send, measured from the request start.
type ResponsePhase struct {
	Name     string
	Start    time.Duration
	Duration time.Duration
}

// ResponseHop is one HTTP exchange of a send: an intermediate redirect or the
// final request.
type ResponseHop struct {
	Method          string
	URL             string
	Status          string
	StatusCode      int
	RequestHeaders  [][2]string
	ResponseHeaders [][2]string
	Duration        time.Duration
}

// ResponseCookie is one cookie the server set.
type ResponseCookie struct {
	Name     string
	Value    string
	Domain   string
	Path     string
	Expires  string
	Secure   bool
	HTTPOnly bool
}

// TLSCert is one per-host client certificate used for mTLS.
type TLSCert struct {
	Host    string
	CertPEM string
	KeyPEM  string
}

// Client keeps the cookie jar across requests and optional client
// certificates for mTLS.
type Client struct {
	jar   http.CookieJar
	certs []TLSCert
}

// NewClient returns a client with an empty cookie jar.
func NewClient() *Client {
	jar, _ := cookiejar.New(nil)
	// CookieJar never fails with nil options.
	return &Client{jar: jar}
}

// WithCerts returns a copy of the client that presents the given per-host
// client certificates during the TLS handshake.
func (c *Client) WithCerts(certs []TLSCert) *Client {
	if len(certs) == 0 {
		return c
	}
	var cp Client
	if c != nil {
		cp = *c
	}
	cp.certs = certs
	return &cp
}

// ClearCookies forgets every stored cookie.
func (c *Client) ClearCookies() {
	jar, _ := cookiejar.New(nil)
	c.jar = jar
}

// BuildRequest turns a resolved request specification into an *http.Request
// and the client options derived from settings.
func BuildRequest(ctx context.Context, req store.Request, settings store.Settings) (*http.Request, *http.Client, error) {
	return buildRequest(ctx, req, settings, nil)
}

func buildRequest(ctx context.Context, req store.Request, settings store.Settings, certs []TLSCert) (*http.Request, *http.Client, error) {
	target, err := normalizeURL(req.URL)
	if err != nil {
		return nil, nil, err
	}

	var body io.Reader
	contentType := ""
	switch req.Body.Type {
	case store.BodyJSON:
		body = strings.NewReader(store.FilterJSONBody(req.Body.Raw, req.Body.DisabledJSON))
		contentType = rawContentType(req.Body.Type)
	case store.BodyText, store.BodyXML, store.BodyHTML:
		body = strings.NewReader(req.Body.Raw)
		contentType = rawContentType(req.Body.Type)
	case store.BodyForm:
		values := url.Values{}
		for _, kv := range req.Body.Form {
			if kv.Enabled && kv.Key != "" {
				values.Add(kv.Key, kv.Value)
			}
		}
		body = strings.NewReader(values.Encode())
		contentType = "application/x-www-form-urlencoded"
	case store.BodyGraphQL:
		payload, err := GraphQLPayload(req.Body.Query, req.Body.Variables)
		if err != nil {
			return nil, nil, err
		}
		body = bytes.NewReader(payload)
		contentType = "application/json"
	case store.BodyMultipart:
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		for _, kv := range req.Body.Form {
			if !kv.Enabled || kv.Key == "" {
				continue
			}
			if kv.IsFile {
				path := strings.TrimSpace(kv.Value)
				if path == "" {
					continue
				}
				file, err := os.Open(path)
				if err != nil {
					return nil, nil, fmt.Errorf("打开上传文件 %q 失败: %w", path, err)
				}
				part, err := writer.CreateFormFile(kv.Key, filepath.Base(path))
				if err != nil {
					_ = file.Close()
					return nil, nil, err
				}
				if _, err := io.Copy(part, file); err != nil {
					_ = file.Close()
					return nil, nil, err
				}
				_ = file.Close()
			} else {
				if err := writer.WriteField(kv.Key, kv.Value); err != nil {
					return nil, nil, err
				}
			}
		}
		if err := writer.Close(); err != nil {
			return nil, nil, err
		}
		body = &buf
		contentType = writer.FormDataContentType()
	case store.BodyBinary:
		path := strings.TrimSpace(req.Body.File)
		if path == "" {
			return nil, nil, errors.New("未选择要上传的二进制文件")
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, nil, fmt.Errorf("打开文件 %q 失败: %w", path, err)
		}
		body = file
		contentType = "application/octet-stream"
	}

	// Validate typed parameters and headers, and use their canonical text.
	for i := range req.Headers {
		kv := &req.Headers[i]
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		canonical, err := store.CanonicalValue(*kv)
		if err != nil {
			return nil, nil, fmt.Errorf("请求头 %s: %v", kv.Key, err)
		}
		kv.Value = canonical
	}
	for i := range req.Params {
		kv := &req.Params[i]
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		if _, err := store.CanonicalValue(*kv); err != nil {
			return nil, nil, fmt.Errorf("参数 %s: %v", kv.Key, err)
		}
	}

	// API key in the query string goes onto the URL before parsing.
	if req.Auth.Type == store.AuthAPIKey && req.Auth.In == "query" && req.Auth.Key != "" {
		u, err := url.Parse(target)
		if err != nil {
			return nil, nil, err
		}
		q := u.Query()
		q.Set(req.Auth.Key, req.Auth.Value)
		u.RawQuery = q.Encode()
		target = u.String()
	}

	httpReq, err := http.NewRequestWithContext(ctx, methodOf(req.Method), target, body)
	if err != nil {
		return nil, nil, err
	}

	// Headers first, so Auth and Content-Type defaults fill in only what the
	// user did not set.
	for _, kv := range req.Headers {
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		httpReq.Header.Add(kv.Key, kv.Value)
	}
	switch req.Auth.Type {
	case store.AuthBearer:
		httpReq.Header.Set("Authorization", "Bearer "+req.Auth.Token)
	case store.AuthBasic:
		httpReq.SetBasicAuth(req.Auth.Username, req.Auth.Password)
	case store.AuthAPIKey:
		if req.Auth.Key != "" && req.Auth.In != "query" {
			httpReq.Header.Set(req.Auth.Key, req.Auth.Value)
		}
	}
	if contentType != "" && httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", contentType)
	}
	if settings.UserAgent != "" && httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", settings.UserAgent)
	}

	transport := &http.Transport{}
	var proxy func(*http.Request) (*url.URL, error)
	if settings.UseSystemProxy {
		proxy = http.ProxyFromEnvironment
	}
	if raw := strings.TrimSpace(req.Options().ProxyURL); raw != "" {
		switch strings.ToLower(raw) {
		case "direct", "none":
			proxy = nil
		default:
			proxyURL, err := url.Parse(raw)
			if err != nil || proxyURL.Host == "" || (proxyURL.Scheme != "http" && proxyURL.Scheme != "https") {
				return nil, nil, fmt.Errorf("代理地址无效 %q（请填写 http(s):// 地址，或 direct 直连）", raw)
			}
			proxy = proxyFromURL(proxyURL, req.Options().NoProxy)
		}
	}
	transport.Proxy = proxy
	verifyTLS := !settings.SkipTLSVerify
	switch req.Options().VerifyTLS {
	case store.OptionOn:
		verifyTLS = true
	case store.OptionOff:
		verifyTLS = false
	}
	tlsConfig := &tls.Config{InsecureSkipVerify: !verifyTLS} //nolint:gosec // user opted in
	host := ""
	if u, err := url.Parse(target); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	for _, cert := range certs {
		if !certMatchesHost(cert.Host, host) {
			continue
		}
		pair, err := tls.X509KeyPair([]byte(cert.CertPEM), []byte(cert.KeyPEM))
		if err != nil {
			return nil, nil, fmt.Errorf("加载主机 %s 的客户端证书失败: %w", cert.Host, err)
		}
		tlsConfig.Certificates = []tls.Certificate{pair}
		break
	}
	transport.TLSClientConfig = tlsConfig
	client := &http.Client{Transport: transport}
	followRedirects := settings.FollowRedirects
	switch req.Options().FollowRedirects {
	case store.OptionOn:
		followRedirects = true
	case store.OptionOff:
		followRedirects = false
	}
	apiKeyHeader := ""
	if req.Auth.Type == store.AuthAPIKey && req.Auth.Key != "" && req.Auth.In != "query" {
		apiKeyHeader = req.Auth.Key
	}
	if !followRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	} else {
		client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if len(via) > 0 && !sameOrigin(via[len(via)-1].URL, next.URL) {
				// Never forward credentials to another origin.
				next.Header.Del("Authorization")
				if apiKeyHeader != "" {
					next.Header.Del(apiKeyHeader)
				}
			}
			return nil
		}
	}
	return httpReq, client, nil
}

// certMatchesHost reports whether a configured certificate host applies to
// the request host: exact host, a leading-dot or plain domain suffix, or "*".
func certMatchesHost(pattern, host string) bool {
	p := strings.ToLower(strings.TrimSpace(pattern))
	if p == "" || host == "" {
		return false
	}
	if p == "*" {
		return true
	}
	p = strings.TrimPrefix(p, ".")
	return host == p || strings.HasSuffix(host, "."+p)
}

// sameOrigin reports whether two URLs share scheme, host and port.
func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	if !strings.EqualFold(a.Scheme, b.Scheme) || !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if strings.EqualFold(u.Scheme, "https") {
			return "443"
		}
		return "80"
	}
	return port(a) == port(b)
}

// proxyFromURL routes requests through proxy except the hosts listed in
// noProxy (comma separated; "*" bypasses everything, a leading dot or plain
// domain matches subdomains, host:port matches that exact port).
func proxyFromURL(proxy *url.URL, noProxy string) func(*http.Request) (*url.URL, error) {
	var entries []string
	for _, item := range strings.Split(noProxy, ",") {
		if item = strings.ToLower(strings.TrimSpace(item)); item != "" {
			entries = append(entries, item)
		}
	}
	return func(r *http.Request) (*url.URL, error) {
		if r == nil || r.URL == nil {
			return proxy, nil
		}
		host := strings.ToLower(r.URL.Hostname())
		port := r.URL.Port()
		for _, entry := range entries {
			if entry == "*" {
				return nil, nil
			}
			if h, p, ok := strings.Cut(entry, ":"); ok && p != "" {
				if strings.TrimPrefix(h, ".") == host && p == port {
					return nil, nil
				}
				continue
			}
			entry = strings.TrimPrefix(entry, ".")
			if host == entry || strings.HasSuffix(host, "."+entry) {
				return nil, nil
			}
		}
		return proxy, nil
	}
}

// Send runs one request. The caller's ctx controls cancellation; the settings'
// timeout is applied on top.
func (c *Client) Send(ctx context.Context, req store.Request, settings store.Settings) Response {
	var timeout time.Duration
	if ms := req.Options().TimeoutMs; ms > 0 {
		timeout = time.Duration(ms) * time.Millisecond
	} else {
		seconds := settings.TimeoutSeconds
		if seconds < 1 {
			seconds = store.DefaultSettings().TimeoutSeconds
		}
		timeout = time.Duration(seconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	resp := Response{}
	var certs []TLSCert
	if c != nil {
		certs = c.certs
	}
	httpReq, client, err := buildRequest(ctx, req, settings, certs)
	if err != nil {
		resp.Duration = time.Since(start)
		resp.Error = err.Error()
		return resp
	}
	resp.Actual = captureActual(httpReq, req)
	if req.Options().CookieSession && c != nil && c.jar != nil {
		client.Jar = c.jar
	}

	// Trace the final connection and redirect chain.
	var dnsStart, dnsDone, connStart, connDone, tlsStart, tlsDone, wroteAt, firstByte time.Time
	var gotConn httptrace.GotConnInfo
	trace := &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) {
			if dnsStart.IsZero() {
				dnsStart = time.Now()
			}
		},
		DNSDone: func(httptrace.DNSDoneInfo) { dnsDone = time.Now() },
		ConnectStart: func(string, string) {
			if connStart.IsZero() {
				connStart = time.Now()
			}
		},
		ConnectDone: func(string, string, error) { connDone = time.Now() },
		TLSHandshakeStart: func() {
			if tlsStart.IsZero() {
				tlsStart = time.Now()
			}
		},
		TLSHandshakeDone: func(tls.ConnectionState, error) { tlsDone = time.Now() },
		WroteRequest: func(httptrace.WroteRequestInfo) {
			if wroteAt.IsZero() {
				wroteAt = time.Now()
			}
		},
		GotFirstResponseByte: func() {
			if firstByte.IsZero() {
				firstByte = time.Now()
			}
		},
		GotConn: func(info httptrace.GotConnInfo) { gotConn = info },
	}
	httpReq = httpReq.WithContext(httptrace.WithClientTrace(httpReq.Context(), trace))

	var hops []ResponseHop
	hopStart := start
	prevRedirect := client.CheckRedirect
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if prevRedirect != nil {
			if err := prevRedirect(next, via); err != nil {
				return err
			}
		} else if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		var method string
		var reqHeaders [][2]string
		if len(via) > 0 {
			last := via[len(via)-1]
			method = last.Method
			reqHeaders = flattenHeaders(last.Header)
		}
		if next.Response != nil {
			hop := ResponseHop{
				Method:          method,
				Status:          next.Response.Status,
				StatusCode:      next.Response.StatusCode,
				RequestHeaders:  reqHeaders,
				ResponseHeaders: flattenHeaders(next.Response.Header),
				Duration:        time.Since(hopStart),
			}
			if next.Response.Request != nil && next.Response.Request.URL != nil {
				hop.URL = next.Response.Request.URL.String()
			}
			hops = append(hops, hop)
		}
		hopStart = time.Now()
		return nil
	}

	httpResp, err := client.Do(httpReq)
	headersAt := time.Now()
	if err != nil {
		resp.Duration = time.Since(start)
		resp.Error = describeError(ctx, err)
		resp.Hops = hops
		resp.Timeline = buildTimeline(start, headersAt, dnsStart, dnsDone, connStart, connDone, tlsStart, tlsDone, wroteAt, firstByte)
		fillConnectionInfo(&resp, gotConn, httpReq, req, settings)
		return resp
	}
	defer httpResp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(httpResp.Body, MaxBodyBytes+1))
	end := time.Now()
	resp.Duration = end.Sub(start)
	if len(data) > MaxBodyBytes {
		resp.Truncated = true
		data = data[:MaxBodyBytes]
	}
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		resp.Status = httpResp.Status
		resp.StatusCode = httpResp.StatusCode
		resp.Error = "读取响应失败: " + readErr.Error()
	}
	resp.Status = httpResp.Status
	resp.StatusCode = httpResp.StatusCode
	resp.Body = data
	resp.Size = len(data)
	resp.ContentType = httpResp.Header.Get("Content-Type")
	resp.Headers = flattenHeaders(httpResp.Header)
	for _, ck := range httpResp.Cookies() {
		rc := ResponseCookie{Name: ck.Name, Value: ck.Value, Domain: ck.Domain, Path: ck.Path, Secure: ck.Secure, HTTPOnly: ck.HttpOnly}
		if !ck.Expires.IsZero() {
			rc.Expires = ck.Expires.Local().Format("2006-01-02 15:04:05")
		}
		resp.Cookies = append(resp.Cookies, rc)
	}
	resp.HTTPVersion = httpResp.Proto
	finalReq := httpResp.Request
	if finalReq == nil {
		finalReq = httpReq
	}
	finalHop := ResponseHop{
		Method:          finalReq.Method,
		Status:          httpResp.Status,
		StatusCode:      httpResp.StatusCode,
		RequestHeaders:  flattenHeaders(finalReq.Header),
		ResponseHeaders: resp.Headers,
		Duration:        headersAt.Sub(hopStart),
	}
	if finalReq.URL != nil {
		finalHop.URL = finalReq.URL.String()
	}
	hops = append(hops, finalHop)
	resp.Hops = hops
	resp.Timeline = buildTimeline(start, end, dnsStart, dnsDone, connStart, connDone, tlsStart, tlsDone, wroteAt, firstByte)
	fillConnectionInfo(&resp, gotConn, finalReq, req, settings)
	return resp
}

// flattenHeaders turns a header map into sorted key/value pairs, joining
// repeated keys with a comma as the response header table shows them.
func flattenHeaders(h http.Header) [][2]string {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][2]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, [2]string{k, strings.Join(h[k], ", ")})
	}
	return out
}

// buildTimeline turns the httptrace timestamps into contiguous phase timings.
func buildTimeline(start, end, dnsStart, dnsDone, connStart, connDone, tlsStart, tlsDone, wroteAt, firstByte time.Time) []ResponsePhase {
	var phases []ResponsePhase
	add := func(name string, from, to time.Time) {
		if from.IsZero() || to.IsZero() || !to.After(from) {
			return
		}
		phases = append(phases, ResponsePhase{Name: name, Start: from.Sub(start), Duration: to.Sub(from)})
	}
	add("DNS 解析", dnsStart, dnsDone)
	add("TCP 连接", connStart, connDone)
	add("TLS 握手", tlsStart, tlsDone)
	waitFrom := wroteAt
	if waitFrom.IsZero() {
		waitFrom = connDone
	}
	if waitFrom.IsZero() {
		waitFrom = tlsDone
	}
	if waitFrom.IsZero() {
		waitFrom = start
	}
	waitTo := firstByte
	if waitTo.IsZero() {
		waitTo = end
	}
	add("等待响应 (TTFB)", waitFrom, waitTo)
	readFrom := firstByte
	if readFrom.IsZero() {
		readFrom = waitFrom
	}
	add("读取响应", readFrom, end)
	if len(phases) == 0 {
		phases = append(phases, ResponsePhase{Name: "总耗时", Duration: end.Sub(start)})
	}
	return phases
}

func fillConnectionInfo(resp *Response, gotConn httptrace.GotConnInfo, req *http.Request, original store.Request, settings store.Settings) {
	if req != nil && resp.HTTPVersion == "" {
		resp.HTTPVersion = req.Proto
	}
	resp.ReusedConn = gotConn.Reused
	if gotConn.Conn != nil {
		resp.RemoteAddr = gotConn.Conn.RemoteAddr().String()
		if tlsConn, ok := gotConn.Conn.(*tls.Conn); ok {
			state := tlsConn.ConnectionState()
			resp.TLSVersion = tls.VersionName(state.Version)
			resp.TLSCipher = tls.CipherSuiteName(state.CipherSuite)
			resp.TLSServerName = state.ServerName
			resp.TLSVerified = len(state.VerifiedChains) > 0
		}
	}
	resp.FollowRedirects = settings.FollowRedirects
	switch original.Options().FollowRedirects {
	case store.OptionOn:
		resp.FollowRedirects = true
	case store.OptionOff:
		resp.FollowRedirects = false
	}
	resp.VerifyTLS = !settings.SkipTLSVerify
	switch original.Options().VerifyTLS {
	case store.OptionOn:
		resp.VerifyTLS = true
	case store.OptionOff:
		resp.VerifyTLS = false
	}
	resp.Proxy = describeProxy(original, settings)
}

func describeProxy(req store.Request, settings store.Settings) string {
	if raw := strings.TrimSpace(req.Options().ProxyURL); raw != "" {
		switch strings.ToLower(raw) {
		case "direct", "none":
			return "直连（不使用代理）"
		default:
			if u, err := url.Parse(raw); err == nil && u.Host != "" {
				u.User = nil
				if noProxy := strings.TrimSpace(req.Options().NoProxy); noProxy != "" {
					return u.String() + "（不代理：" + noProxy + "）"
				}
				return u.String()
			}
			return raw
		}
	}
	if settings.UseSystemProxy {
		return "系统代理"
	}
	return "直连"
}

func describeError(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.Canceled) {
		return "请求已取消"
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "请求超时"
	}
	return err.Error()
}

func methodOf(m string) string {
	m = strings.ToUpper(strings.TrimSpace(m))
	if m == "" {
		return http.MethodGet
	}
	return m
}

func rawContentType(t string) string {
	switch t {
	case store.BodyJSON:
		return "application/json"
	case store.BodyXML:
		return "application/xml"
	case store.BodyHTML:
		return "text/html"
	default:
		return "text/plain"
	}
}

var methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

// Methods lists the HTTP methods offered in the method picker.
func Methods() []string { return methods }

func normalizeURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("请输入请求 URL")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("不支持的协议 %q（只支持 http / https）", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("URL 缺少主机名")
	}
	return s, nil
}

// PrettyJSON formats a JSON body with two-space indentation.
func PrettyJSON(body []byte) ([]byte, bool) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, false
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, trimmed, "", "  "); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

// MaxActualBody caps how much of the sent body is kept for the 实际请求 view.
const MaxActualBody = 1 << 20

// captureActual records the concrete request BuildRequest produced so the UI
// can show it alongside a resolved cURL command.
func captureActual(httpReq *http.Request, req store.Request) *ActualRequest {
	a := &ActualRequest{Method: httpReq.Method, URL: httpReq.URL.String()}
	keys := make([]string, 0, len(httpReq.Header))
	for k := range httpReq.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		a.Headers = append(a.Headers, [2]string{k, strings.Join(httpReq.Header[k], ", ")})
	}
	multipartBody := req.Body.Type == store.BodyMultipart
	switch {
	case req.Body.Type == store.BodyBinary:
		a.BodyFile = req.Body.File
	case req.Body.Type == store.BodyNone || req.Body.Type == "":
	default:
		if httpReq.GetBody != nil {
			if rc, err := httpReq.GetBody(); err == nil {
				data, _ := io.ReadAll(io.LimitReader(rc, MaxActualBody+1))
				_ = rc.Close()
				if len(data) > MaxActualBody {
					a.BodyTruncated = true
					data = data[:MaxActualBody]
				}
				a.Body = string(data)
			}
		}
	}
	a.Curl = actualCurl(a, req, multipartBody)
	return a
}

// actualCurl renders the captured request as a cURL command. Multipart bodies
// use -F fields so curl builds its own boundary; every other request keeps the
// exact headers and body that BuildRequest produced.
func actualCurl(a *ActualRequest, req store.Request, multipartBody bool) string {
	var headers [][2]string
	for _, h := range a.Headers {
		if multipartBody && strings.EqualFold(h[0], "Content-Type") {
			continue
		}
		headers = append(headers, h)
	}
	var bodyArgs [][2]string
	switch {
	case multipartBody:
		for _, kv := range req.Body.Form {
			if !kv.Enabled || kv.Key == "" {
				continue
			}
			if kv.IsFile {
				bodyArgs = append(bodyArgs, [2]string{"--form", kv.Key + "=@" + kv.Value})
			} else {
				bodyArgs = append(bodyArgs, [2]string{"--form-string", kv.Key + "=" + kv.Value})
			}
		}
	case req.Body.Type == store.BodyBinary:
		if a.BodyFile != "" {
			bodyArgs = append(bodyArgs, [2]string{"--data-binary", "@" + a.BodyFile})
		}
	case a.Body != "":
		body := a.Body
		if a.BodyTruncated {
			body = body + "\n…（请求体过长，已截断）"
		}
		bodyArgs = append(bodyArgs, [2]string{"--data-raw", body})
	}
	sortHeaderPairs(headers)
	return formatCurl(runtime.GOOS, a.Method, a.URL, headers, bodyArgs)
}
