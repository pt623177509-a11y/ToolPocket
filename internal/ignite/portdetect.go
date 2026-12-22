package ignite

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	reYamlInlinePort = regexp.MustCompile(`^server\.port\s*:\s*(.+)$`)
	reYamlPortChild  = regexp.MustCompile(`^\s+port\s*:\s*(.+)$`)
	rePropPort       = regexp.MustCompile(`(?m)^\s*server\.port\s*[=:]\s*(.+?)\s*$`)
	rePlaceholder    = regexp.MustCompile(`^\$\{[^:}]+:([^}]+)\}$`)
)

// portValue parses a port or a ${VAR:default} placeholder; 0 when unknown.
func portValue(v string) int {
	v = strings.TrimSpace(v)
	if i := strings.Index(v, "#"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	v = strings.Trim(v, `"'`)
	if m := rePlaceholder.FindStringSubmatch(v); m != nil {
		v = strings.TrimSpace(m[1])
	}
	p, err := strconv.Atoi(v)
	if err == nil && p > 0 && p < 65536 {
		return p
	}
	return 0
}

// parseSpringPortFile reads server.port from a Spring yml/yaml/properties file.
// Only a top-level `server:` block counts, so nacos' discovery.port is ignored.
func parseSpringPortFile(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	s := string(b)
	if strings.HasSuffix(path, ".properties") {
		if m := rePropPort.FindStringSubmatch(s); m != nil {
			return portValue(m[1])
		}
		return 0
	}
	inServer := false
	for _, raw := range strings.Split(s, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			inServer = false
			if m := reYamlInlinePort.FindStringSubmatch(trimmed); m != nil {
				if p := portValue(m[1]); p > 0 {
					return p
				}
			}
			key := trimmed
			if i := strings.Index(key, "#"); i >= 0 {
				key = strings.TrimSpace(key[:i])
			}
			if key == "server:" {
				inServer = true
			}
			continue
		}
		if inServer {
			if m := reYamlPortChild.FindStringSubmatch(line); m != nil {
				if p := portValue(m[1]); p > 0 {
					return p
				}
			}
		}
	}
	return 0
}

// detectSpringPort reads the service's port from its Spring config files: the
// active profile's application file first, then the shared ones.
func detectSpringPort(moduleDir, profile string) int {
	res := filepath.Join(moduleDir, "src", "main", "resources")
	var names []string
	if profile != "" {
		names = append(names,
			"application-"+profile+".yml", "application-"+profile+".yaml", "application-"+profile+".properties",
		)
	}
	names = append(names, "application.yml", "application.yaml", "application.properties")
	if profile != "" {
		names = append(names,
			"bootstrap-"+profile+".yml", "bootstrap-"+profile+".yaml", "bootstrap-"+profile+".properties",
		)
	}
	names = append(names, "bootstrap.yml", "bootstrap.yaml", "bootstrap.properties")
	for _, name := range names {
		if p := parseSpringPortFile(filepath.Join(res, name)); p > 0 {
			return p
		}
	}
	return 0
}

var (
	reNpmPortArg   = regexp.MustCompile(`--port[= ](\d+)`)
	reNpmPortEnv   = regexp.MustCompile(`(?:^|\s)PORT=(\d+)`)
	reNpmPortBlock = regexp.MustCompile(`(?:devServer|server)\s*:\s*\{[\s\S]{0,600}?port\s*:\s*(\d+)`)
	reNpmPortVar   = regexp.MustCompile(`(?:const|let|var)\s+port\s*=\s*[^;\n]*?(\d{2,5})`)
	reEnvPort      = regexp.MustCompile(`(?m)^\s*(?:VUE_APP_|VITE_|NUXT_)?PORT\s*=\s*(\d+)`)
)

// detectNpmPort reads the dev-server port of a frontend package: the script
// command first (--port / PORT=), then config files and .env files.
func detectNpmPort(dir, script string) int {
	if script != "" {
		if names, cmds, err := readPackageScripts(dir); err == nil {
			for _, n := range names {
				if n == script {
					cmd := cmds[n]
					if m := reNpmPortArg.FindStringSubmatch(cmd); m != nil {
						if p, err := strconv.Atoi(m[1]); err == nil && p > 0 {
							return p
						}
					}
					if m := reNpmPortEnv.FindStringSubmatch(cmd); m != nil {
						if p, err := strconv.Atoi(m[1]); err == nil && p > 0 {
							return p
						}
					}
					break
				}
			}
		}
	}
	for _, cfg := range []string{"vue.config.js", "vue.config.ts", "vite.config.js", "vite.config.ts", "vite.config.mjs"} {
		b, err := os.ReadFile(filepath.Join(dir, cfg))
		if err != nil {
			continue
		}
		s := string(b)
		if m := reNpmPortBlock.FindStringSubmatch(s); m != nil {
			if p, err := strconv.Atoi(m[1]); err == nil && p > 0 {
				return p
			}
		}
		if m := reNpmPortVar.FindStringSubmatch(s); m != nil {
			if p, err := strconv.Atoi(m[1]); err == nil && p > 0 {
				return p
			}
		}
	}
	for _, env := range []string{".env.development.local", ".env.development", ".env.local", ".env"} {
		b, err := os.ReadFile(filepath.Join(dir, env))
		if err != nil {
			continue
		}
		if m := reEnvPort.FindSubmatch(b); m != nil {
			if p, err := strconv.Atoi(string(m[1])); err == nil && p > 0 {
				return p
			}
		}
	}
	return 0
}
