package ignite

import (
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// healthTarget is one URL the availability watcher can probe. Interface marks
// a business/gateway URL (green "可用" when it passes); otherwise it is the
// service's own actuator health endpoint (neutral "健康").
type healthTarget struct {
	URL       string
	Interface bool
	Auto      bool
	Manual    bool
}

// gatewayRoute is a gateway path discovered in a sibling project whose target
// is the service being probed.
type gatewayRoute struct {
	kind             string // "zuul" or "gateway"
	prefix           string // route path prefix, e.g. "/purchase"
	globalPrefix     string // zuul.prefix, usually empty
	stripRoutePrefix bool   // zuul route stripPrefix (default true)
	gatewayStrip     int    // Spring Cloud Gateway StripPrefix=n
	base             string // http://127.0.0.1:<port><context-path>
}

func targetServiceNames(svc Service, rt *Runtime) []string {
	var out []string
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(strings.TrimPrefix(name, "/"))
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, key)
	}
	cfg := readSpringConfig(svc.ModuleDir, svc.Profile)
	add(cfg.get("spring.application.name"))
	add(cfg.get("spring.cloud.nacos.discovery.service"))
	if svc.ModuleDir != "" {
		if p, ok := readPom(svc.ModuleDir); ok {
			add(p.ArtifactID)
		}
	}
	add(svc.ModuleName)
	if rt != nil {
		if n, _, ok := rt.NacosRegistration(); ok {
			add(n)
		}
	}
	return out
}

// serviceHTTPAddr returns where the service listens, falling back to the
// address reported by its Nacos registration when the port was not detected.
func serviceHTTPAddr(svc Service, rt *Runtime) (host string, port int, ok bool) {
	if svc.Port > 0 {
		return "127.0.0.1", svc.Port, true
	}
	if rt != nil {
		if ports := rt.Ports(); len(ports) > 0 {
			return "127.0.0.1", ports[0], true
		}
		if _, addr, registered := rt.NacosRegistration(); registered {
			if h, p, err := net.SplitHostPort(addr); err == nil {
				if n, err := strconv.Atoi(p); err == nil && n > 0 {
					if h == "" || h == "0.0.0.0" {
						h = "127.0.0.1"
					}
					return h, n, true
				}
			}
		}
	}
	return "", 0, false
}

func joinURLPaths(parts ...string) string {
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "/" {
			continue
		}
		p = "/" + strings.Trim(p, "/")
		out = append(out, p)
	}
	if len(out) == 0 {
		return "/"
	}
	return strings.Join(out, "")
}

// localActuatorTarget builds the service's own Spring Boot health URL,
// respecting server.servlet.context-path and the management base path/port.
func localActuatorTarget(svc Service, rt *Runtime) (healthTarget, bool) {
	cfg := readSpringConfig(svc.ModuleDir, svc.Profile)
	host, port, ok := serviceHTTPAddr(svc, rt)
	if !ok {
		if p := portValue(cfg.get("server.port")); p > 0 {
			host, port, ok = "127.0.0.1", p, true
		}
	}
	if !ok {
		return healthTarget{}, false
	}
	if mp := portValue(cfg.get("management.server.port")); mp > 0 {
		port = mp
		host = "127.0.0.1"
	}
	base := cfg.get("management.endpoints.web.base-path")
	if base == "" {
		base = "/actuator"
	}
	ctxPath := cfg.get("server.servlet.context-path")
	if ctxPath == "" {
		ctxPath = cfg.get("server.context-path")
	}
	path := joinURLPaths(ctxPath, base, "health")
	return healthTarget{
		URL:       "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + path,
		Interface: false,
		Auto:      true,
	}, true
}

func serviceContextPath(svc Service) string {
	cfg := readSpringConfig(svc.ModuleDir, svc.Profile)
	p := cfg.get("server.servlet.context-path")
	if p == "" {
		p = cfg.get("server.context-path")
	}
	return strings.TrimRight(p, "/")
}

func serviceHealthPath(svc Service) string {
	cfg := readSpringConfig(svc.ModuleDir, svc.Profile)
	base := cfg.get("management.endpoints.web.base-path")
	if base == "" {
		base = "/actuator"
	}
	return joinURLPaths(serviceContextPath(svc), base, "health")
}

// healthTargets returns the URLs to try for svc in priority order. A manually
// configured HealthURL is the only target; otherwise auto-detected gateway
// URLs (if any) are tried first and the built-in actuator check is the
// neutral fallback.
func (e *Engine) healthTargets(svc Service, rt *Runtime) []healthTarget {
	if raw := strings.TrimSpace(svc.HealthURL); raw != "" {
		if strings.HasPrefix(raw, "/") {
			host, port, ok := serviceHTTPAddr(svc, rt)
			if !ok {
				return nil
			}
			return []healthTarget{{
				URL: "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + raw, Interface: true, Manual: true,
			}}
		}
		cleaned := cleanHealthURL(raw)
		if cleaned == "" {
			return nil
		}
		return []healthTarget{{URL: cleaned, Interface: true, Manual: true}}
	}
	if svc.isNPM() {
		return nil
	}
	var out []healthTarget
	out = append(out, e.autoInterfaceTargets(svc, rt)...)
	if target, ok := localActuatorTarget(svc, rt); ok {
		out = append(out, target)
	}
	return out
}

// autoInterfaceTargets discovers a gateway route that forwards to svc and
// builds candidate probe URLs through the gateway. Having the routing problem
// show up in the probe is the point: a local actuator check alone would still
// report healthy when the gateway returns ZuulException.
func (e *Engine) autoInterfaceTargets(svc Service, rt *Runtime) []healthTarget {
	names := targetServiceNames(svc, rt)
	if len(names) == 0 {
		return nil
	}
	routes := e.findGatewayRoutes(svc, names)
	if len(routes) == 0 {
		return nil
	}
	endpoints := []string{serviceHealthPath(svc)}
	endpoints = append(endpoints, discoverGETEndpoints(svc)...)
	seen := map[string]bool{}
	var out []healthTarget
	add := func(url string) {
		if url == "" || seen[url] {
			return
		}
		seen[url] = true
		out = append(out, healthTarget{URL: url, Interface: true, Auto: true})
	}
	for _, route := range routes {
		for _, ep := range endpoints {
			for _, p := range gatewayCandidatePaths(route, ep) {
				add(route.base + p)
				if len(out) >= 12 {
					return out
				}
			}
		}
	}
	return out
}

func normalizeRoutePrefix(pattern string) string {
	p := strings.TrimSpace(pattern)
	if i := strings.IndexByte(p, ','); i >= 0 {
		p = strings.TrimSpace(p[:i])
	}
	for _, suffix := range []string{"/**", "/**/**", "/*", "**", "*"} {
		for strings.HasSuffix(p, suffix) {
			p = strings.TrimSuffix(p, suffix)
		}
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

func splitPathSegments(p string) []string {
	var out []string
	for _, s := range strings.Split(strings.Trim(p, "/"), "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// gatewayCandidatePaths lists possible request paths to the gateway that end
// up at endpoint, covering Zuul's default route-prefix stripping, Zuul routes
// with stripPrefix=false, and Spring Cloud Gateway's StripPrefix filter.
func gatewayCandidatePaths(route gatewayRoute, endpoint string) []string {
	ep := "/" + strings.TrimLeft(endpoint, "/")
	prefix := strings.TrimRight(route.prefix, "/")
	global := strings.TrimRight(route.globalPrefix, "/")
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = cleanURLPath(p)
		if seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	if route.kind == "zuul" {
		if route.stripRoutePrefix {
			add(global + prefix + ep)
		}
		if strings.HasPrefix(ep, prefix+"/") || ep == prefix {
			add(global + ep)
		}
		if global != "" {
			add(prefix + ep)
		}
		add(global + prefix + ep)
		return out
	}
	n := route.gatewayStrip
	if n > 0 {
		segs := splitPathSegments(prefix)
		if n > len(segs) {
			n = len(segs)
		}
		if n > 0 {
			firstN := "/" + strings.Join(segs[:n], "/")
			if n == len(segs) {
				add(prefix + ep)
			} else {
				add(firstN + ep)
				add(prefix + ep)
			}
		}
	}
	add(prefix + ep)
	if strings.HasPrefix(ep, prefix+"/") || ep == prefix {
		add(ep)
	}
	return out
}

func cleanURLPath(p string) string {
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

// findGatewayRoutes scans local Maven modules for Zuul or Spring Cloud Gateway
// config routing to one of names.
func (e *Engine) findGatewayRoutes(svc Service, names []string) []gatewayRoute {
	nameSet := map[string]bool{}
	for _, n := range names {
		nameSet[strings.ToLower(n)] = true
	}
	var out []gatewayRoute
	seenDir := map[string]bool{}
	for _, root := range e.dependencyScanRoots(svc) {
		rootDepth := len(strings.Split(root, string(filepath.Separator)))
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if path != root {
				name := d.Name()
				if skipDirs[name] || strings.HasPrefix(name, ".") || name == "src" {
					return fs.SkipDir
				}
				depth := len(strings.Split(path, string(filepath.Separator))) - rootDepth
				if depth > 5 {
					return fs.SkipDir
				}
			}
			if filepath.Clean(path) == filepath.Clean(svc.ModuleDir) || seenDir[filepath.Clean(path)] {
				return nil
			}
			if !fileExists(filepath.Join(path, "pom.xml")) {
				return nil
			}
			seenDir[filepath.Clean(path)] = true
			cfg := readSpringConfig(path, svc.Profile)
			if !springConfigMentionsGateway(cfg) {
				return nil
			}
			routes := append(parseZuulRoutes(cfg, nameSet), parseSpringCloudGatewayRoutes(cfg, nameSet)...)
			if len(routes) == 0 {
				return nil
			}
			base := e.gatewayBaseURL(path, cfg)
			if base == "" {
				return nil
			}
			for i := range routes {
				routes[i].base = base
				out = append(out, routes[i])
			}
			return nil
		})
	}
	return out
}

func springConfigMentionsGateway(cfg springConfig) bool {
	for k := range cfg {
		if strings.HasPrefix(k, "zuul.") || strings.HasPrefix(k, "spring.cloud.gateway.") {
			return true
		}
	}
	return false
}

func (e *Engine) gatewayBaseURL(gatewayDir string, cfg springConfig) string {
	port := portValue(cfg.get("server.port"))
	if port <= 0 {
		for _, s := range e.Services() {
			if filepath.Clean(s.ModuleDir) != filepath.Clean(gatewayDir) {
				continue
			}
			if s.Port > 0 {
				port = s.Port
			} else if ports := e.Runtime(s.ID).Ports(); len(ports) > 0 {
				port = ports[0]
			}
			break
		}
	}
	if port <= 0 {
		return ""
	}
	ctxPath := strings.TrimRight(cfg.get("server.servlet.context-path"), "/")
	return "http://127.0.0.1:" + strconv.Itoa(port) + ctxPath
}

func parseZuulRoutes(cfg springConfig, names map[string]bool) []gatewayRoute {
	type zuulRoute struct {
		props map[string]string
	}
	grouped := map[string]*zuulRoute{}
	scalars := map[string]string{}
	for k, v := range cfg {
		if !strings.HasPrefix(k, "zuul.routes.") {
			continue
		}
		rest := strings.TrimPrefix(k, "zuul.routes.")
		if dot := strings.IndexByte(rest, '.'); dot >= 0 {
			name, prop := rest[:dot], rest[dot+1:]
			if grouped[name] == nil {
				grouped[name] = &zuulRoute{props: map[string]string{}}
			}
			grouped[name].props[prop] = v
		} else {
			scalars[rest] = v
		}
	}
	globalPrefix := normalizeRoutePrefix(cfg.get("zuul.prefix"))
	if cfg.get("zuul.prefix") != "" && strings.TrimSpace(cfg.get("zuul.prefix")) == "/" {
		globalPrefix = ""
	}
	var out []gatewayRoute
	namesSorted := make([]string, 0, len(grouped))
	for name := range grouped {
		namesSorted = append(namesSorted, name)
	}
	sort.Strings(namesSorted)
	for _, name := range namesSorted {
		props := grouped[name].props
		path := props["path"]
		if path == "" {
			continue
		}
		target := props["serviceid"]
		if target == "" {
			target = props["service-id"]
		}
		if target == "" {
			if raw := props["url"]; raw != "" {
				target = serviceNameFromURI(raw)
			}
		}
		if target == "" {
			target = name
		}
		if !names[strings.ToLower(strings.TrimSpace(target))] {
			continue
		}
		strip := true
		if v, ok := props["strip-prefix"]; ok {
			strip = strings.ToLower(strings.TrimSpace(v)) != "false"
		}
		if v, ok := props["stripprefix"]; ok {
			strip = strings.ToLower(strings.TrimSpace(v)) != "false"
		}
		out = append(out, gatewayRoute{
			kind: "zuul", prefix: normalizeRoutePrefix(path), globalPrefix: globalPrefix,
			stripRoutePrefix: strip,
		})
	}
	scalarNames := make([]string, 0, len(scalars))
	for name := range scalars {
		scalarNames = append(scalarNames, name)
	}
	sort.Strings(scalarNames)
	for _, name := range scalarNames {
		if !names[strings.ToLower(name)] {
			continue
		}
		path := scalars[name]
		if path == "" {
			continue
		}
		out = append(out, gatewayRoute{
			kind: "zuul", prefix: normalizeRoutePrefix(path), globalPrefix: globalPrefix, stripRoutePrefix: true,
		})
	}
	return out
}

func parseSpringCloudGatewayRoutes(cfg springConfig, names map[string]bool) []gatewayRoute {
	type scgRoute struct {
		uri   string
		paths []string
		strip int
	}
	byIdx := map[int]*scgRoute{}
	get := func(i int) *scgRoute {
		if byIdx[i] == nil {
			byIdx[i] = &scgRoute{}
		}
		return byIdx[i]
	}
	const prefix = "spring.cloud.gateway.routes["
	for k, v := range cfg {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		rest := strings.TrimPrefix(k, prefix)
		end := strings.IndexByte(rest, ']')
		if end <= 0 {
			continue
		}
		idx, err := strconv.Atoi(rest[:end])
		if err != nil {
			continue
		}
		field := strings.TrimPrefix(rest[end+1:], ".")
		switch {
		case field == "uri":
			get(idx).uri = strings.TrimSpace(v)
		case strings.HasPrefix(field, "predicates["):
			vv := strings.TrimSpace(v)
			if strings.HasPrefix(strings.ToLower(vv), "path=") {
				parts := strings.Split(vv[len("path="):], ",")
				for _, p := range parts {
					if p = strings.TrimSpace(p); p != "" {
						get(idx).paths = append(get(idx).paths, p)
					}
				}
			}
		case strings.HasPrefix(field, "filters["):
			vv := strings.TrimSpace(v)
			if strings.HasPrefix(strings.ToLower(vv), "stripprefix=") {
				if n, err := strconv.Atoi(strings.TrimSpace(vv[len("stripprefix="):])); err == nil && n > 0 {
					get(idx).strip = n
				}
			}
		}
	}
	idxs := make([]int, 0, len(byIdx))
	for i := range byIdx {
		idxs = append(idxs, i)
	}
	sort.Ints(idxs)
	var out []gatewayRoute
	for _, i := range idxs {
		r := byIdx[i]
		target := serviceNameFromURI(r.uri)
		if target == "" || !names[strings.ToLower(target)] {
			continue
		}
		if len(r.paths) == 0 {
			continue
		}
		out = append(out, gatewayRoute{
			kind: "gateway", prefix: normalizeRoutePrefix(r.paths[0]), gatewayStrip: r.strip,
		})
	}
	if strings.EqualFold(cfg.get("spring.cloud.gateway.discovery.locator.enabled"), "true") {
		for _, name := range sortedKeys(names) {
			out = append(out, gatewayRoute{kind: "gateway", prefix: "/" + name})
		}
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func serviceNameFromURI(uri string) string {
	u := strings.TrimSpace(uri)
	if u == "" {
		return ""
	}
	for _, scheme := range []string{"lb://", "http://", "https://", "ws://", "wss://"} {
		if strings.HasPrefix(strings.ToLower(u), scheme) {
			u = u[len(scheme):]
			break
		}
	}
	if i := strings.IndexAny(u, "/?"); i >= 0 {
		u = u[:i]
	}
	if i := strings.IndexByte(u, ':'); i >= 0 {
		u = u[:i]
	}
	return strings.TrimSpace(u)
}

var (
	reClassDecl     = regexp.MustCompile(`\bclass\s+[A-Za-z_$][\w$]*`)
	reStringLiteral = regexp.MustCompile(`"([^"]*)"`)
)

// discoverGETEndpoints finds static GET mappings in the service's controllers,
// used as candidate paths through a gateway. It is best-effort: parameterized
// paths and non-GET mappings are skipped.
func discoverGETEndpoints(svc Service) []string {
	if strings.TrimSpace(svc.ModuleDir) == "" {
		return nil
	}
	srcRoot := filepath.Join(svc.ModuleDir, "src", "main", "java")
	if !isDir(srcRoot) {
		return nil
	}
	ctx := serviceContextPath(svc)
	seen := map[string]bool{}
	var paths []string
	addPath := func(rel string) {
		rel = strings.TrimSpace(rel)
		if rel == "" {
			rel = "/"
		}
		if strings.ContainsAny(rel, "{}*$:") {
			return
		}
		full := joinURLPaths(ctx, rel)
		if full == "/" || full == "/error" || strings.Contains(full, "/error/") {
			return
		}
		if !seen[full] {
			seen[full] = true
			paths = append(paths, full)
		}
	}
	_ = filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".java") {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 512*1024 {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text := string(raw)
		if !strings.Contains(text, "@RestController") && !strings.Contains(text, "@Controller") {
			return nil
		}
		classLoc := reClassDecl.FindStringIndex(text)
		if classLoc == nil {
			return nil
		}
		classText, methodText := text[:classLoc[0]], text[classLoc[1]:]
		classPaths := []string{""}
		if all := allAnnotationArgs(classText, "@RequestMapping"); len(all) > 0 {
			if vals := annotationPathsFromArgs(all[len(all)-1]); len(vals) > 0 {
				classPaths = vals
			}
		}
		addMappings := func(annotation string, getMapping bool) {
			for _, args := range allAnnotationArgs(methodText, annotation) {
				if !getMapping {
					upper := strings.ToUpper(args)
					if strings.Contains(upper, "REQUESTMETHOD.") && !strings.Contains(upper, "REQUESTMETHOD.GET") {
						continue
					}
				}
				vals := annotationPathsFromArgs(args)
				for _, cp := range classPaths {
					for _, v := range vals {
						addPath(joinURLPaths(cp, v))
					}
				}
			}
		}
		addMappings("@GetMapping", true)
		addMappings("@RequestMapping", false)
		return nil
	})
	sort.SliceStable(paths, func(i, j int) bool {
		si, sj := endpointScore(paths[i]), endpointScore(paths[j])
		if si != sj {
			return si < sj
		}
		if len(paths[i]) != len(paths[j]) {
			return len(paths[i]) < len(paths[j])
		}
		return paths[i] < paths[j]
	})
	if len(paths) > 6 {
		paths = paths[:6]
	}
	return paths
}

func endpointScore(p string) int {
	lower := strings.ToLower(p)
	for i, kw := range []string{"health", "ping", "status", "info", "index", "list", "page", "query", "test"} {
		if strings.Contains(lower, kw) {
			return i
		}
	}
	return 20
}

// annotationPathsFromArgs extracts the path value(s) from a mapping
// annotation's arguments, ignoring other attributes such as produces="...".
func annotationPathsFromArgs(args string) []string {
	value := firstAnnotationPathArg(args)
	if value == "" {
		return []string{""}
	}
	lits := stringLiterals(value)
	if len(lits) == 0 {
		return []string{""}
	}
	return lits
}

func firstAnnotationPathArg(args string) string {
	s := strings.TrimSpace(args)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	for _, name := range []string{"value", "path"} {
		if strings.HasPrefix(low, name) {
			after := strings.TrimSpace(s[len(name):])
			if strings.HasPrefix(after, "=") {
				return annotationArgValue(after[1:])
			}
		}
	}
	if strings.HasPrefix(s, "\"") || strings.HasPrefix(s, "{") {
		return annotationArgValue(s)
	}
	return ""
}

func annotationArgValue(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "{") {
		depth, inStr := 0, false
		for i := 0; i < len(s); i++ {
			ch := s[i]
			if ch == '"' && (i == 0 || s[i-1] != '\\') {
				inStr = !inStr
			}
			if inStr {
				continue
			}
			if ch == '{' {
				depth++
			} else if ch == '}' {
				depth--
				if depth == 0 {
					return s[:i+1]
				}
			}
		}
		return s
	}
	if strings.HasPrefix(s, "\"") {
		for i := 1; i < len(s); i++ {
			if s[i] == '"' && s[i-1] != '\\' {
				return s[:i+1]
			}
		}
		return s
	}
	if i := strings.IndexByte(s, ','); i >= 0 {
		return s[:i]
	}
	return s
}

// allAnnotationArgs returns the parenthesised argument text of every
// occurrence of annotation (like "@GetMapping"); a bare annotation yields "".
func allAnnotationArgs(text, annotation string) []string {
	var out []string
	idx := 0
	for idx < len(text) {
		rel := strings.Index(text[idx:], annotation)
		if rel < 0 {
			break
		}
		pos := idx + rel
		after := pos + len(annotation)
		if after < len(text) && isIdentByte(text[after]) {
			idx = after
			continue
		}
		j := after
		for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\r' || text[j] == '\n') {
			j++
		}
		if j < len(text) && text[j] == '(' {
			depth, inStr := 0, false
			start := j + 1
			end := len(text)
			for k := j; k < len(text); k++ {
				ch := text[k]
				if ch == '"' && (k == 0 || text[k-1] != '\\') {
					inStr = !inStr
				}
				if inStr {
					continue
				}
				if ch == '(' {
					depth++
				} else if ch == ')' {
					depth--
					if depth == 0 {
						end = k
						break
					}
				}
			}
			out = append(out, text[start:end])
			idx = end + 1
			continue
		}
		out = append(out, "")
		idx = after
	}
	return out
}

func isIdentByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func stringLiterals(s string) []string {
	var out []string
	for _, m := range reStringLiteral.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}
