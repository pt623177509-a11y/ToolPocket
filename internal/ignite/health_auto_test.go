package ignite

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeFileAt(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFlattenYAMLSpringConfigs(t *testing.T) {
	zuul := flattenYAML(`
server:
  port: 8888
spring:
  application:
    name: crcc-gateway
zuul:
  routes:
    purchase:
      path: /api/purchase/**
      serviceId: crcc-purchase-manage
    stock: /stock/**
`)
	want := map[string]string{
		"server.port":                    "8888",
		"spring.application.name":        "crcc-gateway",
		"zuul.routes.purchase.path":      "/api/purchase/**",
		"zuul.routes.purchase.serviceid": "crcc-purchase-manage",
		"zuul.routes.stock":              "/stock/**",
	}
	for k, v := range want {
		if zuul[k] != v {
			t.Fatalf("zuul[%q] = %q, want %q\nall=%v", k, zuul[k], v, zuul)
		}
	}
	scg := flattenYAML(`
server:
  port: 9000
spring:
  cloud:
    gateway:
      routes:
        - id: purchase
          uri: lb://crcc-purchase-manage
          predicates:
            - Path=/api/purchase/**
          filters:
            - StripPrefix=1
`)
	wantSCG := map[string]string{
		"server.port":                                  "9000",
		"spring.cloud.gateway.routes[0].id":            "purchase",
		"spring.cloud.gateway.routes[0].uri":           "lb://crcc-purchase-manage",
		"spring.cloud.gateway.routes[0].predicates[0]": "Path=/api/purchase/**",
		"spring.cloud.gateway.routes[0].filters[0]":    "StripPrefix=1",
	}
	for k, v := range wantSCG {
		if scg[k] != v {
			t.Fatalf("scg[%q] = %q, want %q\nall=%v", k, scg[k], v, scg)
		}
	}
}

func TestDiscoverGETEndpoints(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src", "main", "java", "com", "demo")
	writeFileAt(t, filepath.Join(src, "OrderController.java"), `package com.demo;
@RestController
@RequestMapping("/order")
public class OrderController {
    @GetMapping("/list")
    public String list() { return ""; }

    @RequestMapping(value = "/info", method = RequestMethod.GET)
    public String info() { return ""; }

    @GetMapping
    public String root() { return ""; }

    @PostMapping("/save")
    public String save() { return ""; }

    @GetMapping("/detail/{id}")
    public String detail() { return ""; }
}
`)
	paths := discoverGETEndpoints(Service{ModuleDir: dir})
	has := map[string]bool{}
	for _, p := range paths {
		has[p] = true
	}
	for _, want := range []string{"/order/list", "/order/info", "/order"} {
		if !has[want] {
			t.Fatalf("endpoints %v missing %q", paths, want)
		}
	}
	for _, bad := range []string{"/order/save", "/order/detail/{id}"} {
		if has[bad] {
			t.Fatalf("endpoints %v must not include %q", paths, bad)
		}
	}
}

func writeGatewayFixture(t *testing.T, gatewayPort int) (root, targetDir, gatewayDir string) {
	t.Helper()
	root = t.TempDir()
	targetDir = filepath.Join(root, "crcc-purchase-manage", "crcc-purchase-manage.server")
	gatewayDir = filepath.Join(root, "crcc-purchase-gateway")
	writeFileAt(t, filepath.Join(targetDir, "pom.xml"), `<project><artifactId>crcc-purchase-manage.server</artifactId></project>`)
	writeFileAt(t, filepath.Join(targetDir, "src", "main", "resources", "application.yml"), `
spring:
  application:
    name: crcc-purchase-manage
server:
  port: 8081
`)
	writeFileAt(t, filepath.Join(targetDir, "src", "main", "java", "com", "crcc", "order", "OrderController.java"), `
@RestController
@RequestMapping("/order")
public class OrderController {
    @GetMapping("/list")
    public String list() { return ""; }
}
`)
	writeFileAt(t, filepath.Join(gatewayDir, "pom.xml"), `<project><artifactId>crcc-purchase-gateway</artifactId></project>`)
	writeFileAt(t, filepath.Join(gatewayDir, "src", "main", "resources", "application.yml"), fmt.Sprintf(`
server:
  port: %d
zuul:
  routes:
    purchase:
      path: /api/purchase/**
      serviceId: crcc-purchase-manage
`, gatewayPort))
	return root, targetDir, gatewayDir
}

func TestAutoDetectGatewayHealthTargets(t *testing.T) {
	root, targetDir, gatewayDir := writeGatewayFixture(t, 8089)
	e := &Engine{projectsRoot: root}
	svc := Service{ProjectDir: targetDir, ModuleDir: targetDir, MavenRoot: targetDir, Profile: "dev"}
	targets := e.healthTargets(svc, newRuntime())
	if len(targets) < 2 {
		t.Fatalf("targets = %+v, want gateway candidates plus actuator fallback", targets)
	}
	if !targets[0].Interface || !targets[0].Auto {
		t.Fatalf("first target should be an auto interface target: %+v", targets[0])
	}
	wantActuator := "http://127.0.0.1:8089/api/purchase/actuator/health"
	wantController := "http://127.0.0.1:8089/api/purchase/order/list"
	var urls []string
	for _, tg := range targets {
		urls = append(urls, tg.URL)
	}
	if !strings.Contains(strings.Join(urls, "\n"), wantActuator) {
		t.Fatalf("targets %v missing %s", urls, wantActuator)
	}
	if !strings.Contains(strings.Join(urls, "\n"), wantController) {
		t.Fatalf("targets %v missing %s", urls, wantController)
	}
	last := targets[len(targets)-1]
	if last.Interface || !last.Auto || last.URL != "http://127.0.0.1:8081/actuator/health" {
		t.Fatalf("fallback target = %+v, want neutral local actuator", last)
	}
	// The edit dialog hint should point at the auto-detected gateway URL.
	hint := e.autoHealthHint(svc)
	if !strings.Contains(hint, "自动识别接口检查") || !strings.Contains(hint, "http://127.0.0.1:8089/api/purchase/") {
		t.Fatalf("autoHealthHint = %q", hint)
	}
	_ = gatewayDir
}

func parseTestPort(t *testing.T, raw string) int {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func waitHealthState(t *testing.T, rt *Runtime, want string) HealthState {
	t.Helper()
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

func TestWatchHealthUsesGatewayControllerWhenActuator404(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/purchase/order/list":
			_, _ = w.Write([]byte("ok"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()
	root, targetDir, _ := writeGatewayFixture(t, parseTestPort(t, ts.URL))
	e := &Engine{projectsRoot: root}
	rt := newRuntime()
	rt.setStatus(StatusRunning, "")
	pid := os.Getpid()
	rt.cmd = &exec.Cmd{Process: &os.Process{Pid: pid}}
	svc := Service{ID: "svc-gw", ProjectDir: targetDir, ModuleDir: targetDir, MavenRoot: targetDir, Profile: "dev"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.watchHealth(ctx, rt, svc, pid)
	h := waitHealthState(t, rt, HealthOK)
	if h.URL != ts.URL+"/api/purchase/order/list" || !h.Custom || !h.Auto {
		t.Fatalf("health = %+v, want auto gateway controller URL", h)
	}
	cancel()
}

func TestWatchHealthAutoGatewayShowsZuulFailure(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"exception":"com.netflix.zuul.exception.ZuulException","message":["服务器端出现异常，请联系维护人员进行处理"]}`))
	}))
	defer ts.Close()
	root, targetDir, _ := writeGatewayFixture(t, parseTestPort(t, ts.URL))
	e := &Engine{projectsRoot: root}
	rt := newRuntime()
	rt.setStatus(StatusRunning, "")
	pid := os.Getpid()
	rt.cmd = &exec.Cmd{Process: &os.Process{Pid: pid}}
	svc := Service{ID: "svc-gw2", ProjectDir: targetDir, ModuleDir: targetDir, MavenRoot: targetDir, Profile: "dev"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.watchHealth(ctx, rt, svc, pid)
	h := waitHealthState(t, rt, HealthFail)
	if !strings.Contains(h.Message, "ZuulException") || !h.Custom || !h.Auto {
		t.Fatalf("health = %+v, want auto gateway Zuul failure", h)
	}
	cancel()
}

func TestParseSpringCloudGatewayRoute(t *testing.T) {
	cfg := springConfig(flattenYAML(`
server:
  port: 9000
spring:
  cloud:
    gateway:
      routes:
        - id: purchase
          uri: lb://crcc-purchase-manage
          predicates:
            - Path=/api/purchase/**
          filters:
            - StripPrefix=1
`))
	routes := parseSpringCloudGatewayRoutes(cfg, map[string]bool{"crcc-purchase-manage": true})
	if len(routes) != 1 {
		t.Fatalf("routes = %+v, want 1", routes)
	}
	r := routes[0]
	if r.prefix != "/api/purchase" || r.gatewayStrip != 1 {
		t.Fatalf("route = %+v, want prefix /api/purchase with StripPrefix=1", r)
	}
	paths := gatewayCandidatePaths(r, "/purchase/order/list")
	if len(paths) == 0 || paths[0] != "/api/purchase/order/list" {
		t.Fatalf("candidate paths = %v, want first /api/purchase/order/list", paths)
	}
}

func TestFlattenPropertiesZuul(t *testing.T) {
	cfg := springConfig(flattenProperties(`
server.port=8888
zuul.routes.purchase.path=/api/purchase/**
zuul.routes.purchase.serviceId=crcc-purchase-manage
`))
	routes := parseZuulRoutes(cfg, map[string]bool{"crcc-purchase-manage": true})
	if len(routes) != 1 || routes[0].prefix != "/api/purchase" || !routes[0].stripRoutePrefix {
		t.Fatalf("routes = %+v", routes)
	}
}

func TestEditDialogShowsAutoHealthHint(t *testing.T) {
	m, _ := setupModel(t)
	root, targetDir, _ := writeGatewayFixture(t, 8089)
	m.eng.projectsRoot = root
	m.eng.AddServices([]Service{{ID: "svc-auto-health", Name: "采购服务", ProjectDir: targetDir, ModuleDir: targetDir, MavenRoot: targetDir, CompileMode: "auto", Group: "demo"}})
	driver := open(t, m)
	click(t, driver, "选择 采购服务")
	click(t, driver, "编辑")
	if !strings.Contains(m.editAutoHealth, "自动识别接口检查") || !strings.Contains(m.editAutoHealth, "http://127.0.0.1:8089/api/purchase/") {
		t.Fatalf("editAutoHealth = %q", m.editAutoHealth)
	}
	var text strings.Builder
	for _, l := range driver.Snapshot().Labels {
		text.WriteString(l.Value)
	}
	if !strings.Contains(text.String(), "自动识别接口检查") {
		t.Fatalf("edit dialog should show the auto health hint, labels=%q", text.String())
	}
}
