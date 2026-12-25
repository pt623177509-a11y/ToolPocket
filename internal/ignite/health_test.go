package ignite

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeHealthActuatorUP(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"UP"}`))
	}))
	defer ts.Close()
	h := probeHealth(context.Background(), ts.URL, true, false)
	if h.State != HealthOK || h.Code != 200 {
		t.Fatalf("health = %+v, want ok/200", h)
	}
}

func TestProbeHealthActuatorDown(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"DOWN"}`))
	}))
	defer ts.Close()
	h := probeHealth(context.Background(), ts.URL, true, false)
	if h.State != HealthFail || !strings.Contains(h.Message, "DOWN") {
		t.Fatalf("health = %+v, want fail mentioning DOWN", h)
	}
}

func TestProbeHealthZuulError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"id":"573e215c","message":["服务器端出现异常，请联系维护人员进行处理"],"date":"2026-12-25 09:56:03","exception":"com.netflix.zuul.exception.ZuulException","bizError":false}`))
	}))
	defer ts.Close()
	h := probeHealth(context.Background(), ts.URL, false, true)
	if h.State != HealthFail || h.Code != 500 {
		t.Fatalf("health = %+v, want fail/500", h)
	}
	for _, want := range []string{"HTTP 500", "ZuulException", "服务器端出现异常"} {
		if !strings.Contains(h.Message, want) {
			t.Fatalf("message %q missing %q", h.Message, want)
		}
	}
}

func TestProbeHealthNoActuator(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	defer ts.Close()
	h := probeHealth(context.Background(), ts.URL, true, false)
	if h.State != HealthNoEndpoint {
		t.Fatalf("default actuator 404 should be no_endpoint, got %+v", h)
	}
	h = probeHealth(context.Background(), ts.URL, false, true)
	if h.State != HealthFail || !strings.Contains(h.Message, "HTTP 404") {
		t.Fatalf("custom URL 404 should fail, got %+v", h)
	}
}

func TestProbeHealthConnectionRefused(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	addr := ts.URL
	ts.Close()
	h := probeHealth(context.Background(), addr, false, true)
	if h.State != HealthFail || h.Message == "" {
		t.Fatalf("connection failure should fail, got %+v", h)
	}
}

func TestCleanHealthURL(t *testing.T) {
	cases := map[string]string{
		"":                        "",
		"/actuator/health":        "/actuator/health",
		"gateway.local/health":    "http://gateway.local/health",
		"https://gw.example/heal": "https://gw.example/heal",
		"http://":                 "",
		"ftp://gw.example/health": "",
		"   /api/health   ":       "/api/health",
	}
	for in, want := range cases {
		if got := cleanHealthURL(in); got != want {
			t.Fatalf("cleanHealthURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWatchHealthTransitions(t *testing.T) {
	var code atomic.Int32
	code.Store(http.StatusInternalServerError)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code.Load() == http.StatusOK {
			_, _ = w.Write([]byte(`{"status":"UP"}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"exception":"com.netflix.zuul.exception.ZuulException","message":["服务器端出现异常"]}`))
	}))
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(u.Port())
	e := &Engine{}
	rt := newRuntime()
	rt.setStatus(StatusRunning, "")
	pid := os.Getpid()
	rt.cmd = &exec.Cmd{Process: &os.Process{Pid: pid}}
	svc := Service{Port: port}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.watchHealth(ctx, rt, svc, pid)
	waitHealth := func(want string) HealthState {
		deadline := time.Now().Add(4 * time.Second)
		for {
			h := rt.Health()
			if h.State == want {
				return h
			}
			if time.Now().After(deadline) {
				t.Fatalf("health state = %+v, want %s", h, want)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	h := waitHealth(HealthFail)
	if !strings.Contains(h.Message, "ZuulException") {
		t.Fatalf("failure message = %q", h.Message)
	}
	code.Store(http.StatusOK)
	h = waitHealth(HealthOK)
	if h.Custom || h.Code != 200 {
		t.Fatalf("recovered health = %+v, want automatic ok", h)
	}
	cancel()
}

func TestHealthStatusShownInUI(t *testing.T) {
	m, _ := setupModel(t)
	rt := m.eng.Runtime("svc-aaa")
	rt.append("2026-12-18 18:14:18.673 INFO NacosServiceRegistry nacos registry, DEFAULT_GROUP order-service 127.0.0.1:8080 register finished")
	rt.setHealth(HealthState{State: HealthFail, URL: "http://127.0.0.1:8080/actuator/health", Code: 500, Custom: true, Message: "HTTP 500 · ZuulException · 服务器端出现异常，请联系维护人员进行处理"})
	driver := open(t, m)
	if !shows(driver, "Nacos 已注册") {
		t.Fatal("Nacos registration should still be shown")
	}
	if !shows(driver, "接口异常") || !shows(driver, "ZuulException") {
		t.Fatal("detail pane should show the failed availability probe")
	}
	if !shows(driver, "接口异常") {
		t.Fatal("service row should show the 接口异常 tag")
	}
	rt.setHealth(HealthState{State: HealthOK, URL: "http://127.0.0.1:8080/actuator/health", Code: 200, Custom: true})
	m.eng.invalidate()
	_ = driver.Advance(20 * time.Millisecond)
	if !shows(driver, "接口可用") {
		t.Fatal("detail pane should show 接口可用 after a passing probe")
	}
}

func TestDefaultActuatorNotReportedAsInterfaceAvailable(t *testing.T) {
	m, _ := setupModel(t)
	rt := m.eng.Runtime("svc-aaa")
	rt.setHealth(HealthState{State: HealthOK, URL: "http://127.0.0.1:8080/actuator/health", Code: 200})
	driver := open(t, m)
	if !shows(driver, "服务健康 · 未检测接口") {
		t.Fatal("default actuator probe should say the interface was not checked")
	}
	for _, label := range driver.Snapshot().Labels {
		if label.Value == "可用" || label.Value == "接口可用" {
			t.Fatalf("default actuator probe must not claim interface availability, got %q", label.Value)
		}
	}
	if !shows(driver, "健康") {
		t.Fatal("service row should show the neutral 健康 tag")
	}
}

func TestEditHealthURLSaved(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	click(t, driver, "编辑")
	m.editSvc.HealthURL = "gateway.local/health"
	click(t, driver, "保存")
	svc, ok := m.eng.Service("svc-aaa")
	if !ok || svc.HealthURL != "http://gateway.local/health" {
		t.Fatalf("saved HealthURL = %q, want http://gateway.local/health", svc.HealthURL)
	}
	click(t, driver, "编辑")
	m.editSvc.HealthURL = "ftp://gateway.local/health"
	click(t, driver, "保存")
	if !m.editOpen {
		t.Fatal("invalid health URL should keep the edit dialog open")
	}
	if got, _ := m.eng.Service("svc-aaa"); got.HealthURL != "http://gateway.local/health" {
		t.Fatalf("invalid URL must not overwrite saved value: %q", got.HealthURL)
	}
}
