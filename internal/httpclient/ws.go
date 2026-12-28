package httpclient

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"toolpocket/internal/store"
)

// WebSocket opcodes.
const (
	WSOpcodeText   = 1
	WSOpcodeBinary = 2
	WSOpcodeClose  = 8
	WSOpcodePing   = 9
	WSOpcodePong   = 10
)

// WSMessage is one received or sent frame.
type WSMessage struct {
	Opcode   int
	Data     []byte
	Outgoing bool
	At       time.Time
}

// WSConn is an established WebSocket connection.
type WSConn struct {
	conn   net.Conn
	br     *bufio.Reader
	mu     sync.Mutex
	closed bool
}

func hostPort(u *url.URL, defaultPort string) string {
	if p := u.Port(); p != "" {
		return u.Host
	}
	return net.JoinHostPort(u.Hostname(), defaultPort)
}

// DialWS opens a WebSocket connection (ws:// or wss://) using the request's
// URL, headers and authentication.
func (c *Client) DialWS(ctx context.Context, req store.Request, settings store.Settings) (*WSConn, *Response, error) {
	rawURL := strings.TrimSpace(req.URL)
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return nil, nil, errors.New("请输入 WebSocket 地址（ws:// 或 wss://）")
	}
	var secure bool
	switch strings.ToLower(u.Scheme) {
	case "ws":
	case "wss":
		secure = true
	default:
		return nil, nil, fmt.Errorf("WebSocket 地址需要以 ws:// 或 wss:// 开头")
	}
	if req.Auth.Type == store.AuthAPIKey && req.Auth.In == "query" && req.Auth.Key != "" {
		q := u.Query()
		q.Set(req.Auth.Key, req.Auth.Value)
		u.RawQuery = q.Encode()
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if secure {
		verify := !settings.SkipTLSVerify
		switch req.Options().VerifyTLS {
		case store.OptionOn:
			verify = true
		case store.OptionOff:
			verify = false
		}
		tlsConfig := &tls.Config{ServerName: u.Hostname(), InsecureSkipVerify: !verify} //nolint:gosec // user opted in
		if c != nil {
			for _, cert := range c.certs {
				if certMatchesHost(cert.Host, strings.ToLower(u.Hostname())) {
					pair, err := tls.X509KeyPair([]byte(cert.CertPEM), []byte(cert.KeyPEM))
					if err != nil {
						return nil, nil, fmt.Errorf("加载主机 %s 的客户端证书失败: %w", cert.Host, err)
					}
					tlsConfig.Certificates = []tls.Certificate{pair}
					break
				}
			}
		}
		raw, err := dialer.DialContext(ctx, "tcp", hostPort(u, "443"))
		if err != nil {
			return nil, nil, err
		}
		tlsConn := tls.Client(raw, tlsConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, nil, err
		}
		conn = tlsConn
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", hostPort(u, "80"))
		if err != nil {
			return nil, nil, err
		}
	}
	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)
	headers := make([][2]string, 0, len(req.Headers)+4)
	seen := map[string]bool{}
	for _, kv := range req.Headers {
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		lower := strings.ToLower(kv.Key)
		if lower == "upgrade" || lower == "connection" || lower == "sec-websocket-key" || lower == "sec-websocket-version" {
			continue
		}
		seen[kv.Key] = true
		headers = append(headers, [2]string{kv.Key, kv.Value})
	}
	if req.Auth.Type == store.AuthBearer && !seen["Authorization"] {
		headers = append(headers, [2]string{"Authorization", "Bearer " + req.Auth.Token})
	} else if req.Auth.Type == store.AuthBasic && !seen["Authorization"] {
		headers = append(headers, [2]string{"Authorization", "Basic " + basicToken(req.Auth.Username, req.Auth.Password)})
	} else if req.Auth.Type == store.AuthAPIKey && req.Auth.Key != "" && req.Auth.In != "query" {
		headers = append(headers, [2]string{req.Auth.Key, req.Auth.Value})
	}
	if settings.UserAgent != "" {
		headers = append(headers, [2]string{"User-Agent", settings.UserAgent})
	}
	var b strings.Builder
	fmt.Fprintf(&b, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", u.RequestURI(), u.Host, key)
	headers = append(headers, [2]string{"Upgrade", "websocket"}, [2]string{"Connection", "Upgrade"}, [2]string{"Sec-WebSocket-Key", key}, [2]string{"Sec-WebSocket-Version", "13"})
	sortHeaderPairs(headers)
	for _, h := range headers {
		fmt.Fprintf(&b, "%s: %s\r\n", h[0], h[1])
	}
	b.WriteString("\r\n")
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := io.WriteString(conn, b.String()); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	br := bufio.NewReader(conn)
	reqForResp := &http.Request{Method: "GET"}
	httpResp, err := http.ReadResponse(br, reqForResp)
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("读取 WebSocket 握手响应失败: %w", err)
	}
	if httpResp.StatusCode != http.StatusSwitchingProtocols {
		data, _ := io.ReadAll(io.LimitReader(httpResp.Body, 4096))
		_ = httpResp.Body.Close()
		_ = conn.Close()
		return nil, nil, fmt.Errorf("WebSocket 握手失败: %s %s", httpResp.Status, strings.TrimSpace(string(data)))
	}
	_ = conn.SetDeadline(time.Time{})
	resp := &Response{
		Status:      httpResp.Status,
		StatusCode:  httpResp.StatusCode,
		Headers:     flattenHeaders(httpResp.Header),
		ContentType: httpResp.Header.Get("Content-Type"),
		HTTPVersion: httpResp.Proto,
		Actual: &ActualRequest{
			Method: "GET", URL: u.String(), Headers: headers[:len(headers)-4],
		},
	}
	return &WSConn{conn: conn, br: br}, resp, nil
}

// SendText sends one text frame.
func (c *WSConn) SendText(text string) error {
	return c.writeFrame(WSOpcodeText, []byte(text))
}

// SendBinary sends one binary frame.
func (c *WSConn) SendBinary(data []byte) error {
	return c.writeFrame(WSOpcodeBinary, data)
}

// SendPing sends a ping control frame.
func (c *WSConn) SendPing() error {
	return c.writeFrame(WSOpcodePing, nil)
}

func (c *WSConn) writeFrame(opcode byte, payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("WebSocket 连接已关闭")
	}
	if len(payload) > 64<<20 {
		return errors.New("WebSocket 消息过大")
	}
	var header []byte
	header = append(header, 0x80|opcode)
	n := len(payload)
	switch {
	case n <= 125:
		header = append(header, 0x80|byte(n))
	case n <= 0xffff:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		header = append(header, 0x80|127)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		header = append(header, ext[:]...)
	}
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		return err
	}
	header = append(header, mask...)
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.conn.Write(masked); err != nil {
			return err
		}
	}
	return nil
}

// ReadMessage reads the next text or binary message, answering ping frames
// and treating a close frame as io.EOF. Fragmented messages are joined.
func (c *WSConn) ReadMessage() (int, []byte, error) {
	var msgOpcode int
	var data []byte
	for {
		fin, opcode, payload, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch opcode {
		case WSOpcodePing:
			_ = c.writeFrame(WSOpcodePong, payload)
			continue
		case WSOpcodePong:
			continue
		case WSOpcodeClose:
			_ = c.writeFrame(WSOpcodeClose, payload)
			c.mu.Lock()
			c.closed = true
			c.mu.Unlock()
			_ = c.conn.Close()
			return 0, nil, io.EOF
		case WSOpcodeText, WSOpcodeBinary:
			msgOpcode = int(opcode)
			data = append(data[:0], payload...)
		case 0: // continuation
			if msgOpcode == 0 {
				continue
			}
			data = append(data, payload...)
		default:
			continue
		}
		if fin {
			return msgOpcode, data, nil
		}
	}
}

func (c *WSConn) readFrame() (fin bool, opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err = io.ReadFull(c.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = hdr[0]&0x80 != 0
	opcode = hdr[0] & 0x0f
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err = io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err = io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > 64<<20 {
		return false, 0, nil, errors.New("WebSocket 帧过大")
	}
	var mask [4]byte
	if masked {
		if _, err = io.ReadFull(c.br, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload = make([]byte, length)
	if _, err = io.ReadFull(c.br, payload); err != nil {
		return false, 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return fin, opcode, payload, nil
}

// Close sends a close frame and closes the connection.
func (c *WSConn) Close() error {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
	}
	c.mu.Unlock()
	// Best-effort close frame; the connection may already be gone.
	_ = c.writeRawClose()
	return c.conn.Close()
}

func (c *WSConn) writeRawClose() error {
	var header []byte
	header = append(header, 0x80|WSOpcodeClose, 0x80|0)
	mask := []byte{0, 0, 0, 0}
	header = append(header, mask...)
	_, err := c.conn.Write(header)
	return err
}
