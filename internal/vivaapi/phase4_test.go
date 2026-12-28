package vivaapi

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"toolpocket/internal/store"
)

func TestSSEProtocolRequestAndStreamUI(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/quick" {
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			_, _ = io.WriteString(w, "event: tick\ndata: hello\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			_, _ = io.WriteString(w, "data: line1\ndata: line2\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: first\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
		srv.Close()
	}()

	m, driver := openApp(t)
	item := m.ws.ActiveRequest()

	// Selecting SSE sets GET and Accept: text/event-stream.
	clickLabel(t, driver, "协议")
	clickLabel(t, driver, "SSE (事件流)")
	if item.Request.RequestProtocol() != store.ProtocolSSE {
		t.Fatalf("protocol = %q", item.Request.Protocol)
	}
	if item.Request.Method != "GET" {
		t.Fatalf("method = %q, want GET", item.Request.Method)
	}
	if !hasHeader(item.Request.Headers, "Accept", "text/event-stream") {
		t.Fatalf("Accept header not added: %+v", item.Request.Headers)
	}

	// Quick stream: both events are shown in the 事件流 tab.
	item.Request.URL = srv.URL + "/quick"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.isSSE && run.sseDone && len(run.sseEvents) == 2
	}, "sse stream finished", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.respTab != "事件流" {
		t.Fatalf("respTab = %q, want 事件流", m.respTab)
	}
	for _, want := range []string{"事件流（2 个事件）", "tick", "hello", "line1", "line2", "连接已结束"} {
		if !shows(driver, want) {
			t.Fatalf("event stream view missing %q: %v", want, driver.Snapshot().Labels)
		}
	}
	run := m.runs[item.ID]
	if run.sseEvents[0].Event != "tick" || run.sseEvents[0].Data != "hello" || run.sseEvents[1].Data != "line1\nline2" {
		t.Fatalf("events = %+v", run.sseEvents)
	}
	if run.resp == nil || run.resp.StatusCode != 200 {
		t.Fatalf("stream response = %+v", run.resp)
	}

	// Long stream: disconnect button stops it.
	item.Request.URL = srv.URL + "/live"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "发送")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.isSSE && run.streaming && len(run.sseEvents) == 1
	}, "live stream receiving", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "断开连接") {
		t.Fatalf("disconnect button missing while streaming: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "断开连接")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.sseDone && !run.streaming
	}, "stream disconnected", 3*time.Second)
}

func hasHeader(rows []store.KV, key, value string) bool {
	for _, kv := range rows {
		if kv.Enabled && strings.EqualFold(kv.Key, key) && kv.Value == value {
			return true
		}
	}
	return false
}

// wsEchoServer upgrades to WebSocket and echoes text frames.
func wsEchoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/reject" {
			http.Error(w, "no upgrade", http.StatusBadRequest)
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+accept+"\r\n\r\n")
		for {
			payload, opcode, err := readTestClientFrame(rw.Reader)
			if err != nil {
				return
			}
			if opcode == 8 {
				_, _ = conn.Write([]byte{0x88, 0})
				return
			}
			if opcode == 1 {
				frame := []byte{0x81, byte(len(payload))}
				frame = append(frame, payload...)
				if _, err := conn.Write(frame); err != nil {
					return
				}
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func readTestClientFrame(br *bufio.Reader) ([]byte, byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return nil, 0, err
	}
	opcode := hdr[0] & 0x0f
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, 0, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, 0, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(br, mask[:]); err != nil {
			return nil, 0, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(br, payload); err != nil {
		return nil, 0, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return payload, opcode, nil
}

func TestWebSocketRequestPaneConnectSendAndDisconnect(t *testing.T) {
	srv := wsEchoServer(t)
	m, driver := openApp(t)
	item := m.ws.ActiveRequest()

	clickLabel(t, driver, "协议")
	clickLabel(t, driver, "WebSocket")
	if item.Request.RequestProtocol() != store.ProtocolWebSocket {
		t.Fatalf("protocol = %q", item.Request.Protocol)
	}
	item.Request.URL = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "WebSocket 会话") {
		t.Fatalf("ws summary pane missing: %v", driver.Snapshot().Labels)
	}
	if !shows(driver, "未连接") {
		t.Fatalf("ws initial status missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "连接")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.isWS && run.wsConnected
	}, "ws connected", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "已连接") {
		t.Fatalf("ws connected status missing: %v", driver.Snapshot().Labels)
	}
	typeInto(t, driver, "WebSocket 消息", "ping")
	clickLabel(t, driver, "发送消息")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && len(run.wsMessages) == 2
	}, "ws echo received", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	run := m.runs[item.ID]
	if !run.wsMessages[0].Outgoing || run.wsMessages[1].Outgoing || run.wsMessages[1].Data != "ping" {
		t.Fatalf("ws messages = %+v", run.wsMessages)
	}
	if !shows(driver, "→ 发送") || !shows(driver, "← 收到") {
		t.Fatalf("ws message directions missing: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "断开")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && !run.wsConnected
	}, "ws disconnected", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "连接已断开") && !shows(driver, "未连接") {
		t.Fatalf("ws disconnected status missing: %v", driver.Snapshot().Labels)
	}

	// A failed handshake reports the error in the message panel.
	item.Request.URL = "ws" + strings.TrimPrefix(srv.URL, "http") + "/reject"
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, driver, "连接")
	waitUntil(t, driver, func() bool {
		run := m.runs[item.ID]
		return run != nil && run.isWS && !run.wsConnecting && run.wsErr != ""
	}, "ws handshake failed", 3*time.Second)
}

func TestGraphQLBodySchemaAndSend(t *testing.T) {
	var received map[string]any
	var receivedCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		receivedCT = r.Header.Get("Content-Type")
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		if q, _ := payload["query"].(string); strings.Contains(q, "__schema") {
			_, _ = io.WriteString(w, `{"data":{"__schema":{"queryType":{"name":"Query"},"mutationType":null,"subscriptionType":null,"types":[{"name":"Query","kind":"OBJECT","fields":[{"name":"user","description":"","type":{"kind":"OBJECT","name":"User","ofType":null},"args":[]}]},{"name":"User","kind":"OBJECT","fields":[{"name":"id","description":"","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"SCALAR","name":"ID","ofType":null}},"args":[]},{"name":"name","description":"","type":{"kind":"SCALAR","name":"String","ofType":null},"args":[]}]},{"name":"__Schema","kind":"OBJECT","fields":[]}]}}}`)
			return
		}
		received = payload
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"echo": payload}})
	}))
	defer srv.Close()

	m, driver := openApp(t)
	item := m.ws.ActiveRequest()
	item.Request.Method = "POST"
	item.Request.URL = srv.URL + "/graphql"
	clickLabel(t, driver, "请求体")
	clickLabel(t, driver, "请求体类型")
	clickLabel(t, driver, "GraphQL")
	if item.Request.Body.Type != store.BodyGraphQL {
		t.Fatalf("body type = %q", item.Request.Body.Type)
	}
	query := `query Q($id: ID!) { user(id: $id) { name } }`
	typeInto(t, driver, "GraphQL Query", query)
	typeInto(t, driver, "GraphQL Variables", `{"id": 7}`)
	if item.Request.Body.Query != query || item.Request.Body.Variables != `{"id": 7}` {
		t.Fatalf("graphql body = %+v", item.Request.Body)
	}

	// Load schema and browse types.
	clickLabel(t, driver, "加载 Schema")
	waitUntil(t, driver, func() bool { return !m.gqlLoading && m.gqlSchema != nil }, "schema loaded", 3*time.Second)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"GraphQL Schema", "Query", "User", "name: String"} {
		if !shows(driver, want) {
			t.Fatalf("schema dialog missing %q: %v", want, driver.Snapshot().Labels)
		}
	}
	typeInto(t, driver, "搜索 Schema", "id")
	if shows(driver, "user: User") {
		t.Fatalf("schema filter did not filter out Query.user: %v", driver.Snapshot().Labels)
	}
	if !shows(driver, "id: ID!") {
		t.Fatalf("schema filter did not keep matching User field: %v", driver.Snapshot().Labels)
	}
	clickLabel(t, driver, "关闭")
	if m.gqlOpen {
		t.Fatal("schema dialog did not close")
	}

	// Send the GraphQL request.
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	resp := sendAndWaitNewResponse(t, driver, m, item.ID)
	if resp.Error != "" {
		t.Fatalf("graphql send error: %s", resp.Error)
	}
	if receivedCT != "application/json" {
		t.Fatalf("content-type = %q", receivedCT)
	}
	if q, _ := received["query"].(string); q != query {
		t.Fatalf("server query = %v", received["query"])
	}
	vars, _ := received["variables"].(map[string]any)
	if len(vars) != 1 || vars["id"] != float64(7) {
		t.Fatalf("server variables = %v", received["variables"])
	}
}
