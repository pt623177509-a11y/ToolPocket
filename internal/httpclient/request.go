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
	"net/url"
	"os"
	"path/filepath"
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

// Client keeps the cookie jar across requests.
type Client struct {
	jar http.CookieJar
}

// NewClient returns a client with an empty cookie jar.
func NewClient() *Client {
	jar, _ := cookiejar.New(nil)
	// CookieJar never fails with nil options.
	return &Client{jar: jar}
}

// ClearCookies forgets every stored cookie.
func (c *Client) ClearCookies() {
	jar, _ := cookiejar.New(nil)
	c.jar = jar
}

// BuildRequest turns a resolved request specification into an *http.Request
// and the client options derived from settings.
func BuildRequest(ctx context.Context, req store.Request, settings store.Settings) (*http.Request, *http.Client, error) {
	target, err := normalizeURL(req.URL)
	if err != nil {
		return nil, nil, err
	}

	var body io.Reader
	contentType := ""
	switch req.Body.Type {
	case store.BodyJSON, store.BodyText, store.BodyXML, store.BodyHTML:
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
	if settings.UseSystemProxy {
		transport.Proxy = http.ProxyFromEnvironment
	}
	if settings.SkipTLSVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // user opted in
	}
	client := &http.Client{Transport: transport}
	if !settings.FollowRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return httpReq, client, nil
}

// Send runs one request. The caller's ctx controls cancellation; the settings'
// timeout is applied on top.
func (c *Client) Send(ctx context.Context, req store.Request, settings store.Settings) Response {
	timeout := settings.TimeoutSeconds
	if timeout < 1 {
		timeout = store.DefaultSettings().TimeoutSeconds
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	start := time.Now()
	resp := Response{}
	httpReq, client, err := BuildRequest(ctx, req, settings)
	if err != nil {
		resp.Duration = time.Since(start)
		resp.Error = err.Error()
		return resp
	}
	resp.Actual = captureActual(httpReq, req)
	if c != nil && c.jar != nil {
		client.Jar = c.jar
	}
	httpResp, err := client.Do(httpReq)
	if err != nil {
		resp.Duration = time.Since(start)
		resp.Error = describeError(ctx, err)
		return resp
	}
	defer httpResp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(httpResp.Body, MaxBodyBytes+1))
	resp.Duration = time.Since(start)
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
	keys := make([]string, 0, len(httpResp.Header))
	for k := range httpResp.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		resp.Headers = append(resp.Headers, [2]string{k, strings.Join(httpResp.Header[k], ", ")})
	}
	for _, ck := range httpResp.Cookies() {
		rc := ResponseCookie{Name: ck.Name, Value: ck.Value, Domain: ck.Domain, Path: ck.Path, Secure: ck.Secure, HTTPOnly: ck.HttpOnly}
		if !ck.Expires.IsZero() {
			rc.Expires = ck.Expires.Local().Format("2006-01-02 15:04:05")
		}
		resp.Cookies = append(resp.Cookies, rc)
	}
	return resp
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
	var b strings.Builder
	b.WriteString("curl -X ")
	b.WriteString(a.Method)
	b.WriteString(" ")
	b.WriteString(shellQuote(a.URL))
	for _, h := range a.Headers {
		if multipartBody && strings.EqualFold(h[0], "Content-Type") {
			continue
		}
		b.WriteString(" \\\n  -H ")
		b.WriteString(shellQuote(h[0] + ": " + h[1]))
	}
	var bodyArgs []string
	switch {
	case multipartBody:
		for _, kv := range req.Body.Form {
			if !kv.Enabled || kv.Key == "" {
				continue
			}
			if kv.IsFile {
				bodyArgs = append(bodyArgs, "-F "+shellQuote(kv.Key+"=@"+kv.Value))
			} else {
				bodyArgs = append(bodyArgs, "-F "+shellQuote(kv.Key+"="+kv.Value))
			}
		}
	case req.Body.Type == store.BodyBinary:
		if a.BodyFile != "" {
			bodyArgs = append(bodyArgs, "--data-binary "+shellQuote("@"+a.BodyFile))
		}
	case a.Body != "":
		body := a.Body
		if a.BodyTruncated {
			body = body + "\n…（请求体过长，已截断）"
		}
		bodyArgs = append(bodyArgs, "-d "+shellQuote(body))
	}
	for _, arg := range bodyArgs {
		b.WriteString(" \\\n  ")
		b.WriteString(arg)
	}
	return b.String()
}
