package ignite

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectSpringPort(t *testing.T) {
	mod := t.TempDir()
	res := filepath.Join(mod, "src", "main", "resources")
	writeFile(t, filepath.Join(res, "application.yml"), "spring:\n  application:\n    name: demo\nserver:\n  port: 8081\n")
	writeFile(t, filepath.Join(res, "application-dev.yml"), `spring:
  cloud:
    nacos:
      discovery:
        port: 8848
server:
  port: ${SERVER_PORT:9095}
mybatis:
  datasource:
    jdbcUrl: x
`)
	if got := detectSpringPort(mod, "dev"); got != 9095 {
		t.Fatalf("dev port = %d, want 9095", got)
	}
	if got := detectSpringPort(mod, "uat"); got != 8081 {
		t.Fatalf("fallback port = %d, want 8081", got)
	}
	// properties and inline forms
	mod2 := t.TempDir()
	res2 := filepath.Join(mod2, "src", "main", "resources")
	writeFile(t, filepath.Join(res2, "application-test.properties"), "server.port=8070\n")
	if got := detectSpringPort(mod2, "test"); got != 8070 {
		t.Fatalf("properties port = %d, want 8070", got)
	}
	mod3 := t.TempDir()
	res3 := filepath.Join(mod3, "src", "main", "resources")
	writeFile(t, filepath.Join(res3, "application.yml"), "server.port: 8060\n")
	if got := detectSpringPort(mod3, "dev"); got != 8060 {
		t.Fatalf("inline yaml port = %d, want 8060", got)
	}
	// bootstrap nacos discovery port must not be taken as the app port
	mod4 := t.TempDir()
	res4 := filepath.Join(mod4, "src", "main", "resources")
	writeFile(t, filepath.Join(res4, "bootstrap.yml"), "spring:\n  cloud:\n    nacos:\n      discovery:\n        port: 8848\n")
	if got := detectSpringPort(mod4, "dev"); got != 0 {
		t.Fatalf("bootstrap-only port = %d, want 0", got)
	}
}

func TestDetectNpmPort(t *testing.T) {
	// --port in the script
	d1 := t.TempDir()
	writeFile(t, filepath.Join(d1, "package.json"), `{"scripts":{"dev":"vite --port 5173"}}`)
	if got := detectNpmPort(d1, "dev"); got != 5173 {
		t.Fatalf("script --port = %d, want 5173", got)
	}
	// PORT= in the script
	d2 := t.TempDir()
	writeFile(t, filepath.Join(d2, "package.json"), `{"scripts":{"start":"PORT=3100 node server.js"}}`)
	if got := detectNpmPort(d2, "start"); got != 3100 {
		t.Fatalf("script PORT= = %d, want 3100", got)
	}
	// vue.config.js variable
	d3 := t.TempDir()
	writeFile(t, filepath.Join(d3, "package.json"), `{"scripts":{"dev":"vue-cli-service serve"}}`)
	writeFile(t, filepath.Join(d3, "vue.config.js"), "const port = process.env.port || process.env.npm_config_port || 9527 // dev port\nmodule.exports = {\n  devServer: {\n    port: port,\n  }\n}\n")
	if got := detectNpmPort(d3, "dev"); got != 9527 {
		t.Fatalf("vue.config.js variable = %d, want 9527", got)
	}
	// vite.config.ts direct
	d4 := t.TempDir()
	writeFile(t, filepath.Join(d4, "package.json"), `{"scripts":{"dev":"vite"}}`)
	writeFile(t, filepath.Join(d4, "vite.config.ts"), "export default defineConfig({\n  server: { port: 4000, host: true },\n})\n")
	if got := detectNpmPort(d4, "dev"); got != 4000 {
		t.Fatalf("vite.config = %d, want 4000", got)
	}
	// .env fallback
	d5 := t.TempDir()
	writeFile(t, filepath.Join(d5, "package.json"), `{"scripts":{"dev":"umi dev"}}`)
	writeFile(t, filepath.Join(d5, ".env.development"), "PORT=8000\n")
	if got := detectNpmPort(d5, "dev"); got != 8000 {
		t.Fatalf(".env port = %d, want 8000", got)
	}
	// nothing configured
	d6 := t.TempDir()
	writeFile(t, filepath.Join(d6, "package.json"), `{"scripts":{"dev":"vue-cli-service serve"}}`)
	if got := detectNpmPort(d6, "dev"); got != 0 {
		t.Fatalf("unconfigured = %d, want 0", got)
	}
}
