package elk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadConfigMissingUsesDefaults(t *testing.T) {
	cfg, err := LoadConfig(filepath.Join(t.TempDir(), "elk.json"))
	if err != nil {
		t.Fatalf("missing config error = %v, want nil", err)
	}
	if len(cfg.Connections) != 0 {
		t.Fatalf("missing config must not invent connections: %+v", cfg)
	}
	if cfg.DefaultField != "message" {
		t.Fatalf("default field = %q, want message", cfg.DefaultField)
	}
	if cfg.DefaultTimeRange != "15m" {
		t.Fatalf("default time range = %q, want 15m", cfg.DefaultTimeRange)
	}
}

func TestSaveConfigRoundTripAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "elk.json")
	const testKey = "0123456789abcdef"
	in := Config{
		PasswordKey:      testKey,
		ActiveConnection: "fat",
		Connections: []Connection{
			{Name: "fat", URL: "https://felk.example:8019/", Username: "reader", Password: "secret"},
			{Name: "uat", URL: "https://uelk.example:8019", Username: "reader2", Password: "secret2", InsecureTLS: true},
		},
		DefaultField:     "message",
		DefaultDataView:  "*log",
		DefaultTimeRange: "15m",
		DefaultFilters: []Filter{
			{Field: "level", Op: "等于", Value: "ERROR"},
			{Field: "traceId", Op: "存在"},
			{Field: "  ", Op: "=", Value: "dropped"},
		},
		ViewNotes:  map[string]string{"*log": "全部日志", "empty": "  "},
		ViewGroups: map[string]string{"*log": "公共", "empty": ""},
	}
	if err := SaveConfig(path, in); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 600", perm)
	}
	out, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if out.ActiveConnection != "fat" || len(out.Connections) != 2 {
		t.Fatalf("connections not round-tripped: %+v", out)
	}
	active := out.ActiveConn()
	if active.URL != "https://felk.example:8019" || active.Username != "reader" {
		t.Fatalf("active connection = %+v", active)
	}
	if active.Password != "" || active.PasswordEnc == "" {
		t.Fatalf("password must be stored encrypted, not plaintext: %+v", active)
	}
	plain, err := out.ConnectionPassword(active)
	if err != nil || plain != "secret" {
		t.Fatalf("ConnectionPassword(active) = %q, %v", plain, err)
	}
	plain2, err := out.ConnectionPassword(out.Connections[1])
	if err != nil || plain2 != "secret2" {
		t.Fatalf("ConnectionPassword(second) = %q, %v", plain2, err)
	}
	rawJSON, _ := os.ReadFile(path)
	if strings.Contains(string(rawJSON), `"password": "secret"`) {
		t.Fatalf("plaintext password leaked into elk.json: %s", rawJSON)
	}
	if !out.Connections[1].InsecureTLS {
		t.Fatalf("insecure flag not kept: %+v", out.Connections[1])
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "\n  \"url\"") {
		t.Fatalf("legacy flat fields should not be written next to connections: %s", raw)
	}
	if out.DefaultDataView != "*log" || out.DefaultTimeRange != "15m" || out.DefaultField != "message" {
		t.Fatalf("defaults not round-tripped: %+v", out)
	}
	if len(out.DefaultFilters) != 2 {
		t.Fatalf("filters = %+v, want 2 kept", out.DefaultFilters)
	}
	if out.DefaultFilters[0].Op != "=" || out.DefaultFilters[1].Op != "exists" {
		t.Fatalf("ops not normalized: %+v", out.DefaultFilters)
	}
	if out.ViewNote("*log") != "全部日志" || out.ViewGroup("*log") != "公共" {
		t.Fatalf("notes/groups = %+v %+v", out.ViewNotes, out.ViewGroups)
	}
	if _, ok := out.ViewNotes["empty"]; ok {
		t.Fatalf("empty notes must be dropped: %+v", out.ViewNotes)
	}
	if len(out.ConnNames()) != 2 || out.ConnNames()[0] != "fat" || out.ConnNames()[1] != "uat" {
		t.Fatalf("conn names = %v", out.ConnNames())
	}
}

func TestLegacyFlatConfigIsMigrated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "elk.json")
	legacy := `{
		"url": "https://felk.panguzd.com:8019/",
		"username": "reader",
		"password": "secret",
		"defaultField": "message",
		"defaultTimeRange": "24h"
	}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Connections) != 1 {
		t.Fatalf("legacy connection not migrated: %+v", cfg)
	}
	conn := cfg.ActiveConn()
	if conn.Name != "felk.panguzd.com" || conn.URL != "https://felk.panguzd.com:8019" || conn.Username != "reader" || conn.Password != "secret" {
		t.Fatalf("migrated connection = %+v", conn)
	}
	cfg.PasswordKey = "0123456789abcdef"
	if cfg.ActiveConnection != conn.Name {
		t.Fatalf("active = %q, want %q", cfg.ActiveConnection, conn.Name)
	}
	// An explicit valid time range from the old file is respected.
	if cfg.DefaultTimeRange != "24h" {
		t.Fatalf("time range = %q, want 24h", cfg.DefaultTimeRange)
	}
	// Saving writes the new format.
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"connections"`) || strings.Contains(string(raw), `"url": "https://felk.panguzd.com:8019/"`) {
		t.Fatalf("saved file should use connections format: %s", raw)
	}
}

func TestConfigNormalizeFixesUnknownTimeRangeAndDuplicateNames(t *testing.T) {
	cfg := Config{
		DefaultTimeRange: "forever",
		DefaultField:     "  ",
		Connections: []Connection{
			{Name: "same", URL: "https://a.example"},
			{Name: "same", URL: "https://b.example"},
			{URL: "https://c.example"},
			{Name: "empty", URL: "  "},
		},
	}.Normalize()
	if cfg.DefaultTimeRange != DefaultTimeRange || cfg.DefaultField != DefaultField {
		t.Fatalf("normalize = %+v", cfg)
	}
	if len(cfg.Connections) != 3 {
		t.Fatalf("connections = %+v, want 3 (empty URL dropped)", cfg.Connections)
	}
	names := cfg.ConnNames()
	want := []string{"same", "same 2", "c.example"}
	for i, n := range want {
		if names[i] != n {
			t.Fatalf("names = %v, want %v", names, want)
		}
	}
	for _, key := range timeRanges {
		if !validTimeRange(key) {
			t.Fatalf("time range %q should be valid", key)
		}
	}
	now := time.Date(2026, time.December, 29, 3, 1, 2, 0, time.FixedZone("UTC+8", 8*60*60))
	if timeRangeFrom("all", now) != "" || timeRangeFrom("15m", now) != "now-15m" {
		t.Fatal("原有时间范围的下限不应改变")
	}
	if got := timeRangeFrom("today", now); got != "2026-12-29T00:00:00+08:00" {
		t.Fatalf("当日起点 = %q，预期为本地时区的当天零点", got)
	}
}
