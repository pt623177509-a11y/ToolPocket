package ignite

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Health states shown for a running service. Registration in Nacos only says
// the process reached the registry; an active probe tells whether the service
// answers requests.
const (
	HealthChecking   = "checking"
	HealthOK         = "ok"
	HealthFail       = "fail"
	HealthNoEndpoint = "no_endpoint"
)

// HealthState is the latest result of the service's availability probe.
type HealthState struct {
	State   string
	URL     string
	Code    int
	Message string
	Custom  bool
	At      time.Time
}

// Health returns the latest availability probe result.
func (r *Runtime) Health() HealthState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.health
}

// setHealth stores the probe result and reports whether the displayed state
// changed (the timestamp alone does not need a repaint).
func (r *Runtime) setHealth(h HealthState) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	h.At = time.Now()
	old := r.health
	r.health = h
	return old.State != h.State || old.URL != h.URL || old.Code != h.Code ||
		old.Message != h.Message || old.Custom != h.Custom
}

// cleanHealthURL normalizes the per-service health URL setting. A bare path
// ("/health") is resolved against the service's own port when probing; a URL
// without a scheme gets http://. It returns "" for an invalid value.
func cleanHealthURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "/") {
		return u
	}
	if !strings.Contains(u, "://") {
		u = "http://" + u
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	return u
}

// healthCheckTarget resolves what URL to probe: the configured HealthURL, or
// the service's own Spring Boot actuator health endpoint.
func healthCheckTarget(svc Service, rt *Runtime) (target string, custom, ok bool) {
	port := svc.Port
	if port <= 0 {
		if ports := rt.Ports(); len(ports) > 0 {
			port = ports[0]
		}
	}
	raw := strings.TrimSpace(svc.HealthURL)
	if raw != "" {
		if strings.HasPrefix(raw, "/") {
			if port <= 0 {
				return "", true, false
			}
			return "http://127.0.0.1:" + strconv.Itoa(port) + raw, true, true
		}
		if cleaned := cleanHealthURL(raw); cleaned != "" {
			return cleaned, true, true
		}
		return "", true, false
	}
	if svc.isNPM() || port <= 0 {
		return "", false, false
	}
	return "http://127.0.0.1:" + strconv.Itoa(port) + "/actuator/health", false, true
}

// watchHealth probes a running service until its process stops. While the
// service is still starting, connection failures keep the state "checking";
// once it reports running, a failure is shown as unavailable.
func (e *Engine) watchHealth(ctx context.Context, rt *Runtime, svc Service, pid int) {
	if svc.isNPM() && strings.TrimSpace(svc.HealthURL) == "" {
		return
	}
	var target string
	var custom bool
	reportedChecking := false
	wait := 700 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		rt.mu.Lock()
		active := rt.cmd != nil && rt.cmd.Process != nil && rt.cmd.Process.Pid == pid && rt.status != StatusStopping
		rt.mu.Unlock()
		if !active {
			return
		}
		if target == "" {
			t, isCustom, ok := healthCheckTarget(svc, rt)
			if !ok {
				wait = 500 * time.Millisecond
				continue
			}
			target, custom = t, isCustom
		}
		if !reportedChecking {
			reportedChecking = true
			if rt.setHealth(HealthState{State: HealthChecking, URL: target, Custom: custom}) {
				e.invalidate()
			}
		}
		h := probeHealth(ctx, target, !custom, custom)
		if ctx.Err() != nil {
			return
		}
		rt.mu.Lock()
		stillActive := rt.cmd != nil && rt.cmd.Process != nil && rt.cmd.Process.Pid == pid && rt.status != StatusStopping
		rt.mu.Unlock()
		if !stillActive {
			return
		}
		if h.State == HealthFail && h.Code == 0 {
			if st, _ := rt.Status(); st == StatusStarting {
				h = HealthState{State: HealthChecking, URL: target, Custom: custom}
			}
		}
		if rt.setHealth(h) {
			e.invalidate()
		}
		switch h.State {
		case HealthOK:
			wait = 3 * time.Second
		case HealthNoEndpoint:
			wait = 10 * time.Second
		default:
			wait = 2 * time.Second
		}
	}
}

// probeHealth performs one HTTP GET against target and classifies the answer.
func probeHealth(ctx context.Context, target string, defaultEndpoint, custom bool) HealthState {
	st := HealthState{URL: target, Custom: custom}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		st.State, st.Message = HealthFail, "地址无效"
		return st
	}
	client := &http.Client{Timeout: 2500 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		st.State = HealthFail
		if ctx.Err() == nil && (strings.Contains(strings.ToLower(err.Error()), "timeout") || strings.Contains(err.Error(), "deadline exceeded")) {
			st.Message = "请求超时"
		} else if ctx.Err() == nil {
			st.Message = "无法连接"
		}
		return st
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	st.Code = resp.StatusCode
	if defaultEndpoint && resp.StatusCode == http.StatusNotFound {
		st.State = HealthNoEndpoint
		st.Message = "未找到 /actuator/health，可在编辑服务中填写可用性检查 URL"
		return st
	}
	status, exception, detail := describeHealthBody(body)
	if status != "" {
		if strings.EqualFold(status, "UP") && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			st.State = HealthOK
			return st
		}
		if !strings.EqualFold(status, "UP") {
			st.State = HealthFail
			st.Message = "健康状态 " + status
			return st
		}
	}
	if exception != "" || detail != "" {
		st.State = HealthFail
		st.Message = formatHealthFailure(resp.StatusCode, exception, detail)
		return st
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		st.State = HealthOK
		return st
	}
	st.State = HealthFail
	st.Message = "HTTP " + strconv.Itoa(resp.StatusCode)
	return st
}

// describeHealthBody extracts the fields a health or error JSON commonly
// carries: status, exception and a message (string or first string of an array).
func describeHealthBody(body []byte) (status, exception, detail string) {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return "", "", ""
	}
	if raw, ok := m["status"]; ok {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			status = strings.TrimSpace(s)
		}
	}
	if raw, ok := m["exception"]; ok {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			exception = strings.TrimSpace(s)
		}
	}
	for _, key := range []string{"message", "msg", "error"} {
		raw, ok := m[key]
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
			detail = strings.TrimSpace(s)
			break
		}
		var arr []string
		if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 && strings.TrimSpace(arr[0]) != "" {
			detail = strings.TrimSpace(arr[0])
			break
		}
	}
	return status, exception, detail
}

func formatHealthFailure(code int, exception, detail string) string {
	parts := make([]string, 0, 3)
	if code > 0 {
		parts = append(parts, "HTTP "+strconv.Itoa(code))
	}
	if exception != "" {
		short := exception
		if i := strings.LastIndexByte(short, '.'); i >= 0 && i+1 < len(short) {
			short = short[i+1:]
		}
		parts = append(parts, short)
	}
	if detail != "" {
		parts = append(parts, truncateRunes(detail, 60))
	}
	return strings.Join(parts, " · ")
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
