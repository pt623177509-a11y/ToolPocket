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
	HealthAuth       = "auth"
	HealthNoEndpoint = "no_endpoint"
)

// HealthState is the latest result of the service's availability probe.
type HealthState struct {
	State   string
	URL     string
	Code    int
	Message string
	Custom  bool // probes an interface/gateway URL instead of the service's own actuator
	Auto    bool // URL was auto-detected rather than typed by the user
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
		old.Message != h.Message || old.Custom != h.Custom || old.Auto != h.Auto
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

func (e *Engine) healthProcessActive(rt *Runtime, pid int) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.status == StatusStopping {
		return false
	}
	if rt.pid == pid {
		return true
	}
	return rt.pid == 0 && rt.cmd != nil && rt.cmd.Process != nil && rt.cmd.Process.Pid == pid
}

func probeTarget(ctx context.Context, t healthTarget) HealthState {
	h := probeHealth(ctx, t.URL, !t.Interface, t.Interface)
	h.Auto = t.Auto
	return h
}

func automaticInterfaceResult(h HealthState) bool {
	// Guessed endpoint paths produce 4xx when the guess is wrong; skip them so
	// the next candidate can be tried, but keep 401/403 (route exists, needs auth).
	return h.State == HealthFail && h.Code >= 400 && h.Code < 500 &&
		h.Code != http.StatusUnauthorized && h.Code != http.StatusForbidden && h.Code != http.StatusTooManyRequests
}

// chooseHealthTarget probes candidates in order until one gives a definitive
// answer. Auto-detected interface URLs that return 4xx are skipped in favour
// of the next candidate (likely the service's own actuator fallback).
func (e *Engine) chooseHealthTarget(ctx context.Context, rt *Runtime, targets []healthTarget, pid int, reportedChecking *bool) (int, HealthState, bool) {
	authIdx, authH := -1, HealthState{}
	for i, t := range targets {
		if !*reportedChecking {
			*reportedChecking = true
			if rt.setHealth(HealthState{State: HealthChecking, URL: t.URL, Custom: t.Interface, Auto: t.Auto}) {
				e.invalidate()
			}
		}
		h := probeTarget(ctx, t)
		if ctx.Err() != nil || !e.healthProcessActive(rt, pid) {
			return -1, HealthState{}, false
		}
		if h.State == HealthFail && h.Code == 0 {
			if st, _ := rt.Status(); st == StatusStarting {
				continue // wait until the web server and gateway are up
			}
		}
		if t.Interface && t.Auto && !t.Manual && automaticInterfaceResult(h) {
			continue
		}
		if h.State == HealthAuth {
			if authIdx < 0 {
				authIdx, authH = i, h
			}
			continue // prefer an endpoint that returns 2xx without auth
		}
		return i, h, true
	}
	if authIdx >= 0 {
		return authIdx, authH, true
	}
	return -1, HealthState{}, false
}

// watchHealth probes a running service until its process stops. While the
// service is still starting, failures stay "checking"; once running, a failure
// is shown as unavailable. Auto-detected gateway URLs are tried before the
// neutral actuator check, so a broken gateway path is not hidden by a healthy
// local service.
func (e *Engine) watchHealth(ctx context.Context, rt *Runtime, svc Service, pid int) {
	if svc.isNPM() && strings.TrimSpace(svc.HealthURL) == "" {
		return
	}
	var targets []healthTarget
	chosen := -1
	reportedChecking := false
	wait := 700 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if !e.healthProcessActive(rt, pid) {
			return
		}
		if len(targets) == 0 {
			targets = e.healthTargets(svc, rt)
			if len(targets) == 0 {
				wait = 500 * time.Millisecond
				continue
			}
		}
		if chosen < 0 {
			idx, h, ok := e.chooseHealthTarget(ctx, rt, targets, pid, &reportedChecking)
			if ctx.Err() != nil {
				return
			}
			if !ok {
				wait = 800 * time.Millisecond
				continue
			}
			chosen = idx
			if rt.setHealth(h) {
				e.invalidate()
			}
			wait = healthPollInterval(h.State)
			continue
		}
		t := targets[chosen]
		h := probeTarget(ctx, t)
		if ctx.Err() != nil || !e.healthProcessActive(rt, pid) {
			return
		}
		if h.State == HealthFail {
			if st, _ := rt.Status(); st == StatusStarting {
				h = HealthState{State: HealthChecking, URL: t.URL, Custom: t.Interface, Auto: t.Auto}
			}
		}
		if rt.setHealth(h) {
			e.invalidate()
		}
		wait = healthPollInterval(h.State)
	}
}

func healthPollInterval(state string) time.Duration {
	switch state {
	case HealthOK:
		return 3 * time.Second
	case HealthNoEndpoint:
		return 10 * time.Second
	case HealthAuth:
		return 5 * time.Second
	default:
		return 2 * time.Second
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
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		st.State = HealthAuth
		st.Message = "HTTP " + strconv.Itoa(resp.StatusCode)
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
