package httpclient

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"toolpocket/internal/store"
)

func TestOpenSSEParsesEventsAndStops(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "event: tick\ndata: hello\nid: 7\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = io.WriteString(w, "data: line1\ndata: line2\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer srv.Close()

	req := store.Request{
		Method: "GET", URL: srv.URL + "/events",
		Settings: &store.RequestSettings{}, Protocol: store.ProtocolSSE,
	}
	var events []SSEEvent
	var startResp *Response
	err := NewClient().OpenSSE(context.Background(), req, store.DefaultSettings(), func(resp *Response) {
		startResp = resp
	}, func(ev SSEEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("OpenSSE: %v", err)
	}
	if startResp == nil || startResp.StatusCode != 200 {
		t.Fatalf("start response = %+v", startResp)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	if events[0].Event != "tick" || events[0].Data != "hello" || events[0].ID != "7" {
		t.Fatalf("first event = %+v", events[0])
	}
	if events[1].Event != "message" || events[1].Data != "line1\nline2" {
		t.Fatalf("second event = %+v", events[1])
	}
}

func TestOpenSSEStopsOnCancel(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		close(release)
		srv.Close()
	}()
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan SSEEvent, 4)
	done := make(chan error, 1)
	go func() {
		done <- NewClient().OpenSSE(ctx, store.Request{Method: "GET", URL: srv.URL, Protocol: store.ProtocolSSE}, store.DefaultSettings(), nil, func(ev SSEEvent) {
			got <- ev
			cancel()
		})
	}()
	select {
	case ev := <-got:
		if ev.Data != "first" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event received")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("OpenSSE did not stop after cancel")
	}
}

func wsTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Key") == "" {
			http.Error(w, "not a websocket handshake", http.StatusBadRequest)
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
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
			payload, opcode, err := readClientFrame(rw.Reader)
			if err != nil {
				return
			}
			if opcode == WSOpcodeClose {
				_, _ = conn.Write([]byte{0x80 | WSOpcodeClose, 0})
				return
			}
			if opcode == WSOpcodeText {
				// Echo the text frame back unmasked.
				frame := []byte{0x80 | WSOpcodeText}
				n := len(payload)
				switch {
				case n <= 125:
					frame = append(frame, byte(n))
				case n <= 0xffff:
					frame = append(frame, 126, byte(n>>8), byte(n))
				}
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

func readClientFrame(br *bufio.Reader) (payload []byte, opcode byte, err error) {
	var hdr [2]byte
	if _, err = io.ReadFull(br, hdr[:]); err != nil {
		return nil, 0, err
	}
	opcode = hdr[0] & 0x0f
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err = io.ReadFull(br, ext[:]); err != nil {
			return nil, 0, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err = io.ReadFull(br, ext[:]); err != nil {
			return nil, 0, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	var mask [4]byte
	if masked {
		if _, err = io.ReadFull(br, mask[:]); err != nil {
			return nil, 0, err
		}
	}
	payload = make([]byte, length)
	if _, err = io.ReadFull(br, payload); err != nil {
		return nil, 0, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return payload, opcode, nil
}

func TestDialWSSendAndReceive(t *testing.T) {
	srv := wsTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, resp, err := NewClient().DialWS(context.Background(), store.Request{Method: "GET", URL: wsURL + "/ws"}, store.DefaultSettings())
	if err != nil {
		t.Fatalf("DialWS: %v", err)
	}
	defer conn.Close()
	if resp == nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake response = %+v", resp)
	}
	if err := conn.SendText("hello ws"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	opcode, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if opcode != WSOpcodeText || string(data) != "hello ws" {
		t.Fatalf("echo = opcode %d data %q", opcode, data)
	}
	// Dialing a non-ws URL fails clearly.
	if _, _, err := NewClient().DialWS(context.Background(), store.Request{URL: "http://example.com"}, store.DefaultSettings()); err == nil {
		t.Fatal("http URL should not be accepted as WebSocket")
	}
}

func TestGraphQLPayloadAndRequestBuilding(t *testing.T) {
	if _, err := GraphQLPayload("", ""); err == nil {
		t.Fatal("empty query should fail")
	}
	if _, err := GraphQLPayload("query { a }", "{bad json"); err == nil {
		t.Fatal("invalid variables should fail")
	}
	payload, err := GraphQLPayload("query Q($id: ID!) { user(id: $id) { name } }", `{"id":1}`)
	if err != nil {
		t.Fatal(err)
	}
	body := string(payload)
	if !strings.Contains(body, `"query"`) || !strings.Contains(body, `"variables":{"id":1}`) {
		t.Fatalf("payload = %s", body)
	}
	noVars, err := GraphQLPayload("query { a }", "")
	if err != nil || strings.Contains(string(noVars), "variables") {
		t.Fatalf("no-vars payload = %s err=%v", noVars, err)
	}

	req := store.Request{
		Method: "POST", URL: "https://api.test/graphql",
		Body: store.Body{Type: store.BodyGraphQL, Query: "query { ping }", Variables: `{"n":1}`},
	}
	httpReq, _, err := BuildRequest(context.Background(), req, store.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if httpReq.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("content-type = %q", httpReq.Header.Get("Content-Type"))
	}
	got, _ := io.ReadAll(httpReq.Body)
	if !strings.Contains(string(got), `"query":"query { ping }"`) || !strings.Contains(string(got), `"variables":{"n":1}`) {
		t.Fatalf("request body = %s", got)
	}
	curl := ExportCurl(req, nil)
	if !strings.Contains(curl, `--data-raw`) || !strings.Contains(curl, `"query":"query { ping }"`) {
		t.Fatalf("graphql curl = %s", curl)
	}
	preview, err := PreviewRequest(req, store.DefaultSettings())
	if err != nil || !strings.Contains(preview.Body, `"query":"query { ping }"`) || preview.Curl == "" {
		t.Fatalf("preview = %+v err=%v", preview, err)
	}
}
