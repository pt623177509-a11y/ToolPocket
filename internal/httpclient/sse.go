package httpclient

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"toolpocket/internal/store"
)

// SSEEvent is one Server-Sent Events frame.
type SSEEvent struct {
	Index int
	Event string
	Data  string
	ID    string
	Retry string
	At    time.Time
}

// SSESession handles a live Server-Sent Events stream.
func (c *Client) OpenSSE(ctx context.Context, req store.Request, settings store.Settings, onStart func(*Response), onEvent func(SSEEvent)) error {
	var certs []TLSCert
	if c != nil {
		certs = c.certs
	}
	httpReq, client, err := buildRequest(ctx, req, settings, certs)
	if err != nil {
		return err
	}
	if req.Options().CookieSession && c != nil && c.jar != nil {
		client.Jar = c.jar
	}
	if httpReq.Header.Get("Accept") == "" {
		httpReq.Header.Set("Accept", "text/event-stream")
	}
	httpReq.Header.Set("Cache-Control", "no-cache")
	actual := captureActual(httpReq, req)
	start := time.Now()
	httpResp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("请求已取消")
		}
		return err
	}
	defer httpResp.Body.Close()
	resp := &Response{
		Status:      httpResp.Status,
		StatusCode:  httpResp.StatusCode,
		Headers:     flattenHeaders(httpResp.Header),
		ContentType: httpResp.Header.Get("Content-Type"),
		Duration:    time.Since(start),
		Actual:      actual,
	}
	for _, ck := range httpResp.Cookies() {
		rc := ResponseCookie{Name: ck.Name, Value: ck.Value, Domain: ck.Domain, Path: ck.Path, Secure: ck.Secure, HTTPOnly: ck.HttpOnly}
		if !ck.Expires.IsZero() {
			rc.Expires = ck.Expires.Local().Format("2006-01-02 15:04:05")
		}
		resp.Cookies = append(resp.Cookies, rc)
	}
	if onStart != nil {
		onStart(resp)
	}
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(httpResp.Body, MaxBodyBytes))
		resp.Body = data
		resp.Size = len(data)
		return errors.New("事件流请求失败：" + httpResp.Status)
	}
	reader := bufio.NewReader(httpResp.Body)
	var (
		event, id, retry string
		dataLines        []string
		index            int
	)
	dispatch := func() {
		if len(dataLines) == 0 && event == "" && id == "" {
			return
		}
		index++
		ev := SSEEvent{Index: index, Event: event, Data: strings.Join(dataLines, "\n"), ID: id, Retry: retry, At: time.Now()}
		if ev.Event == "" {
			ev.Event = "message"
		}
		if onEvent != nil {
			onEvent(ev)
		}
		event, id, retry = "", "", ""
		dataLines = dataLines[:0]
	}
	for {
		line, readErr := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			dispatch()
		} else if !strings.HasPrefix(line, ":") {
			field, value, hasColon := strings.Cut(line, ":")
			if hasColon {
				value = strings.TrimPrefix(value, " ")
			}
			switch field {
			case "event":
				event = value
			case "data":
				dataLines = append(dataLines, value)
			case "id":
				id = value
			case "retry":
				retry = value
			}
		}
		if readErr != nil {
			dispatch()
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			if ctx.Err() != nil {
				return nil
			}
			return readErr
		}
	}
}
