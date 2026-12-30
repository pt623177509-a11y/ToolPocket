package store

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewSeedsSampleModule(t *testing.T) {
	ws := New()
	if len(ws.Projects) != 1 || ws.ActiveProject() == nil || ws.ActiveProject().Name != "默认项目" {
		t.Fatalf("want one default project, got %+v", ws.Projects)
	}
	if len(ws.ActiveProject().Modules) != 1 {
		t.Fatalf("want 1 module, got %d", len(ws.ActiveProject().Modules))
	}
	m := ws.ActiveModule()
	if m == nil || len(m.Items) != 2 {
		t.Fatalf("sample module should have 2 requests")
	}
	if ws.ActiveRequest() == nil {
		t.Fatal("sample should open the first request tab")
	}
	if ws.ActiveEnvironment() == nil || len(ws.ActiveEnvironment().Vars) == 0 {
		t.Fatal("sample should have a default environment with baseUrl")
	}
}

func TestParamsAndURLRoundTrip(t *testing.T) {
	req := &Request{
		URL: "https://example.com/api?a=1&b=hello%20world",
		Params: []KV{
			{ID: "old", Key: "keep", Value: "", Enabled: false},
		},
	}
	ParseURLIntoParams(req)
	// Disabled row is kept, two enabled rows come from the URL.
	if len(req.Params) != 3 {
		t.Fatalf("want 3 params, got %d: %+v", len(req.Params), req.Params)
	}
	if req.Params[0].Key != "keep" || req.Params[0].Enabled {
		t.Fatalf("disabled row not preserved: %+v", req.Params[0])
	}
	if req.Params[1].Key != "a" || req.Params[1].Value != "1" || req.Params[2].Value != "hello world" {
		t.Fatalf("parsed params wrong: %+v", req.Params)
	}
	req.Params = append(req.Params, KV{ID: "new", Key: "c", Value: "3 & 4", Enabled: true})
	req.URL += "#frag"
	BuildURLFromParams(req)
	want := "https://example.com/api?a=1&b=hello%20world&c=3%20%26%204#frag"
	if req.URL != want {
		t.Fatalf("URL = %q, want %q", req.URL, want)
	}
}

func TestBuildURLFromParamsRemovesQueryWhenEmpty(t *testing.T) {
	req := &Request{URL: "https://example.com/x?old=1", Params: []KV{{ID: "1", Key: "old", Value: "1", Enabled: false}}}
	BuildURLFromParams(req)
	if req.URL != "https://example.com/x" {
		t.Fatalf("URL = %q", req.URL)
	}
}

func TestSaveLoadSecretsStayInKeychain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace.json")
	ws := New()
	ws.Globals = append(ws.Globals, Var{ID: "g1", Key: "token", Value: "global-secret", Enabled: true, Secret: true})
	ws.Environments[0].Vars = append(ws.Environments[0].Vars, Var{ID: "v1", Key: "pw", Value: "env-secret", Enabled: true, Secret: true})
	req := ws.ActiveRequest().Request
	req.Headers = append(req.Headers, KV{ID: "h1", Key: "X-Api-Key", Value: "hdr-secret", Enabled: true, Secret: true})
	req.Auth = Auth{Type: AuthBearer, Token: "bearer-secret", TokenSecret: true}
	plain := ws.ActiveModule().Items[1].Request
	plain.Body = Body{Type: BodyJSON, Raw: `{"k":"v"}`}

	sec := NewMemorySecrets()
	if err := Save(path, ws, sec); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"global-secret", "env-secret", "hdr-secret", "bearer-secret"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("workspace file leaked secret %q", secret)
		}
	}
	if len(sec.Values) != 4 {
		t.Fatalf("want 4 keychain entries, got %d: %v", len(sec.Values), sec.Values)
	}

	loaded, err := Load(path, sec)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Globals[0].Value != "global-secret" {
		t.Fatalf("global secret not restored: %q", loaded.Globals[0].Value)
	}
	if loaded.Environments[0].Vars[len(loaded.Environments[0].Vars)-1].Value != "env-secret" {
		t.Fatal("env secret not restored")
	}
	lreq := loaded.FindRequest(loaded.Tabs()[0]).Request
	found := false
	for _, h := range lreq.Headers {
		if h.ID == "h1" && h.Value == "hdr-secret" {
			found = true
		}
	}
	if !found {
		t.Fatalf("header secret not restored: %+v", lreq.Headers)
	}
	if lreq.Auth.Token != "bearer-secret" {
		t.Fatalf("auth token not restored: %q", lreq.Auth.Token)
	}
	// The request in the second sample item ("POST 示例") is not secret.
	if loaded.ActiveModule().Items[1].Request.Body.Raw != `{"k":"v"}` {
		t.Fatal("plain body lost")
	}
}

func TestScrubSecrets(t *testing.T) {
	ws := New()
	ws.FindRequest(ws.ActiveTabID()).Request.Auth = Auth{Type: AuthBearer, Token: "s", TokenSecret: true}
	scrubbed := ScrubSecrets(ws)
	if scrubbed.FindRequest(ws.ActiveTabID()).Request.Auth.Token != "" {
		t.Fatal("scrub did not clear token")
	}
	if ws.FindRequest(ws.ActiveTabID()).Request.Auth.Token != "s" {
		t.Fatal("scrub mutated the original")
	}
}

func TestHistoryLimit(t *testing.T) {
	ws := New()
	ws.Settings.HistoryLimit = 3
	for i := 0; i < 5; i++ {
		ws.AddHistory(HistoryEntry{Method: "GET", URL: "https://x"})
	}
	if len(ws.History) != 3 {
		t.Fatalf("want 3 entries, got %d", len(ws.History))
	}
	if ws.History[0].At.IsZero() || time.Since(ws.History[0].At) > time.Minute {
		t.Fatal("history entry should be timestamped when added")
	}
}

func TestRemoveItemClosesTabs(t *testing.T) {
	ws := New()
	mod := ws.ActiveModule()
	folder := ws.AddFolder(mod.ID, "", "文件夹")
	req := ws.AddRequest(mod.ID, folder.ID, "子接口")
	ws.OpenTab(req.ID)
	if ws.ActiveTabID() != req.ID {
		t.Fatal("new request should become active tab")
	}
	if !ws.RemoveItem(mod.ID, folder.ID) {
		t.Fatal("remove failed")
	}
	if len(ws.Tabs()) != 1 || ws.ActiveTabID() == req.ID {
		t.Fatalf("tab not closed: %v %q", ws.Tabs(), ws.ActiveTabID())
	}
}

func TestMoveItemStaysAmongSiblings(t *testing.T) {
	m := &Module{ID: "m", Items: []Item{
		{Kind: KindFolder, ID: "f1", Name: "f1"},
		{Kind: KindRequest, ID: "a", ParentID: "f1"},
		{Kind: KindRequest, ID: "b", ParentID: "f1"},
		{Kind: KindRequest, ID: "c", ParentID: ""},
	}}
	if !m.MoveItem("b", -1) {
		t.Fatal("move up failed")
	}
	if m.FindItem("b").ParentID != "f1" || m.Items[1].ID != "b" || m.Items[2].ID != "a" {
		t.Fatalf("unexpected order: %+v", m.Items)
	}
	if m.MoveItem("b", -1) {
		t.Fatal("b should not move past the folder")
	}
	if !m.MoveItem("c", -1) {
		t.Fatal("c should move above f1")
	}
	if m.Items[0].ID != "c" {
		t.Fatalf("unexpected order after moving c: %+v", m.Items)
	}
}

func TestLoadMissingFileReturnsSeededWorkspace(t *testing.T) {
	ws, err := Load(filepath.Join(t.TempDir(), "nope.json"), NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	if ws.ActiveProject() == nil || len(ws.ActiveProject().Modules) == 0 {
		t.Fatal("missing file should seed sample data")
	}
}

func TestCanonicalValueTypes(t *testing.T) {
	cases := []struct {
		kv      KV
		want    string
		wantErr bool
	}{
		{KV{Value: "abc"}, "abc", false},
		{KV{Type: ParamString, Value: "  keep  "}, "  keep  ", false},
		{KV{Type: ParamInteger, Value: " 42 "}, "42", false},
		{KV{Type: ParamInteger, Value: "4.2"}, "", true},
		{KV{Type: ParamNumber, Value: "1.5e2"}, "1.5e2", false},
		{KV{Type: ParamNumber, Value: "abc"}, "", true},
		{KV{Type: ParamBoolean, Value: "TRUE"}, "true", false},
		{KV{Type: ParamBoolean, Value: "yes"}, "", true},
		{KV{Type: ParamObject, Value: `{ "a" : 1 }`}, `{"a":1}`, false},
		{KV{Type: ParamObject, Value: `[1]`}, "", true},
		{KV{Type: ParamArray, Value: `[ 1, 2 ]`}, `[1,2]`, false},
		{KV{Type: ParamArray, Value: `{"a":1}`}, "", true},
		{KV{Type: ParamInteger, Value: ""}, "", false},
	}
	for _, c := range cases {
		got, err := CanonicalValue(c.kv)
		if c.wantErr {
			if err == nil {
				t.Errorf("%+v: expected error, got %q", c.kv, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%+v: got %q err=%v want %q", c.kv, got, err, c.want)
		}
	}
}

func TestBuildURLFromParamsUsesTypesAndKeepsThem(t *testing.T) {
	req := &Request{
		URL: "https://example.com/x?age=1",
		Params: []KV{
			{ID: "1", Key: "age", Value: "1", Type: ParamInteger, Enabled: true},
		},
	}
	ParseURLIntoParams(req)
	if len(req.Params) != 1 || req.Params[0].Type != ParamInteger {
		t.Fatalf("type not preserved by URL parse: %+v", req.Params)
	}
	req.Params = append(req.Params, KV{ID: "2", Key: "filter", Value: `{ "a": 1 }`, Type: ParamObject, Enabled: true})
	req.Params = append(req.Params, KV{ID: "3", Key: "on", Value: "TRUE", Type: ParamBoolean, Enabled: true})
	BuildURLFromParams(req)
	want := "https://example.com/x?age=1&filter=%7B%22a%22%3A1%7D&on=true"
	if req.URL != want {
		t.Fatalf("URL = %q, want %q", req.URL, want)
	}
	// An invalid typed value is left as typed so the user does not lose it;
	// sending reports the error.
	req.Params[0].Value = "abc"
	BuildURLFromParams(req)
	if !strings.Contains(req.URL, "age=abc") {
		t.Fatalf("invalid value should stay in URL: %q", req.URL)
	}
}

func TestMoveModule(t *testing.T) {
	ws := New()
	first := ws.ActiveModuleID
	second := ws.AddModule("第二个").ID
	if ws.MoveModule(first, -1) {
		t.Fatal("first module should not move up")
	}
	if !ws.MoveModule(second, -1) {
		t.Fatal("second module should move up")
	}
	mods := ws.ActiveProject().Modules
	if mods[0].ID != second || mods[1].ID != first {
		t.Fatalf("order after move: %+v", mods)
	}
	if ws.MoveModule(second, -1) {
		t.Fatal("second should stay first")
	}
}

func TestMoveModuleTo(t *testing.T) {
	ws := New()
	first := ws.ActiveModuleID
	second := ws.AddModule("第二个").ID
	third := ws.AddModule("第三个").ID
	if !ws.MoveModuleTo(first, second, true) {
		t.Fatal("move first after second failed")
	}
	if got := ws.ActiveProject().Modules; got[0].ID != second || got[1].ID != first || got[2].ID != third {
		t.Fatalf("order after downward move: %+v", got)
	}
	if !ws.MoveModuleTo(third, second, false) {
		t.Fatal("move third before second failed")
	}
	if got := ws.ActiveProject().Modules; got[0].ID != third || got[1].ID != second || got[2].ID != first {
		t.Fatalf("order after upward move: %+v", got)
	}
	if ws.MoveModuleTo(first, first, true) || ws.MoveModuleTo("missing", second, false) {
		t.Fatal("same or missing module should not move")
	}
}

func TestProjectsKeepModulesSeparate(t *testing.T) {
	ws := New()
	first := ws.ActiveProject()
	second := ws.AddProject("电商项目")
	ws.ActiveProjectID = second.ID
	ws.ActiveModuleID = ""
	mod := ws.AddModule("商品")
	if ws.ActiveModuleID != mod.ID {
		t.Fatal("first module of active project should be selected")
	}
	if len(second.Modules) != 1 || second.Modules[0].Name != "商品" {
		t.Fatalf("second project modules = %+v", second.Modules)
	}
	if len(first.Modules) != 1 || first.Modules[0].Name != "示例" {
		t.Fatalf("first project changed unexpectedly: %+v", first.Modules)
	}
	// Switching project selects that project's first module.
	ws.ActiveProjectID = first.ID
	ws.ActiveModuleID = mod.ID // stale module from the other project
	ws.EnsureActiveModule()
	if ws.ActiveModule() == nil || ws.ActiveModule().Name != "示例" {
		t.Fatalf("active module after switch = %+v", ws.ActiveModule())
	}
	// Removing the active project drops its tabs along with it and switches to
	// a remaining project.
	req := ws.AddRequest(mod.ID, "", "列表")
	ws.OpenTab(req.ID)
	ws.ActiveProjectID = second.ID
	ws.ActiveModuleID = mod.ID
	if len(second.Tabs) != 1 || second.Tabs[0].ItemID != req.ID || second.ActiveTab != req.ID {
		t.Fatalf("second project tabs = %v active=%q", second.Tabs, second.ActiveTab)
	}
	if !ws.RemoveProject(second.ID) {
		t.Fatal("remove project failed")
	}
	if ws.ActiveProject() == nil || ws.ActiveProject().ID != first.ID {
		t.Fatalf("active project after remove = %+v", ws.ActiveProject())
	}
	if ws.FindRequest(req.ID) != nil {
		t.Fatal("request of removed project still found")
	}
	if ws.RemoveProject(first.ID) {
		t.Fatal("the last project must not be removable")
	}
}

func TestMoveProject(t *testing.T) {
	ws := New()
	first := ws.ActiveProjectID
	second := ws.AddProject("第二个").ID
	if ws.MoveProject(first, -1) {
		t.Fatal("first project should not move up")
	}
	if !ws.MoveProject(second, -1) {
		t.Fatal("second project should move up")
	}
	if ws.Projects[0].ID != second || ws.Projects[1].ID != first {
		t.Fatalf("project order after move: %+v", ws.Projects)
	}
}

func TestLegacyWorkspaceMigratesToProject(t *testing.T) {
	legacy := `{
	  "version": 1,
	  "modules": [{"id":"mod_1","name":"旧模块","items":[{"kind":"request","id":"req_1","name":"旧接口","request":{"method":"GET","url":"https://example.com","body":{"type":"none"},"auth":{"type":"none"}}}]}],
	  "activeModuleId": "mod_1",
	  "environments": [],
	  "globals": [],
	  "history": [],
	  "settings": {"theme":"system","timeoutSeconds":30,"userAgent":"VivaAPI/1.0","followRedirects":true,"historyLimit":500},
	  "openTabs": ["req_1"],
	  "activeTab": "req_1"
	}`
	dir := t.TempDir()
	path := dir + "/workspace.json"
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	ws, err := Load(path, NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Projects) != 1 || ws.ActiveProject().Name != "默认项目" || len(ws.ActiveProject().Modules) != 1 {
		t.Fatalf("legacy modules not migrated: %+v", ws.Projects)
	}
	if ws.FindRequest("req_1") == nil || ws.ActiveModule() == nil || ws.ActiveModule().Name != "旧模块" {
		t.Fatalf("legacy request/module lost: active=%+v", ws.ActiveModule())
	}
	// Saving writes the new layout without the legacy top-level modules.
	if err := Save(path, ws, NewMemorySecrets()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), `"modules": [`) && !strings.Contains(string(raw), `"projects"`) {
		t.Fatalf("saved file still in legacy layout:\n%s", raw)
	}
	var saved map[string]any
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if _, legacyField := saved["modules"]; legacyField {
		t.Fatalf("saved file kept legacy modules field")
	}
}

func TestProjectTabsAreIndependent(t *testing.T) {
	ws := New()
	pA := ws.ActiveProject()
	a1 := ws.ActiveModule().Items[0].ID
	a2 := ws.ActiveModule().Items[1].ID
	pB := ws.AddProject("项目B")
	ws.ActiveProjectID = pB.ID
	ws.ActiveModuleID = ""
	modB := ws.AddModule("模块B")
	reqB := ws.AddRequest(modB.ID, "", "接口B")
	if ws.ActiveModuleID != modB.ID {
		t.Fatal("module selection failed")
	}

	// Opening a request in B adds a tab to B only.
	ws.OpenTab(reqB.ID)
	if ws.ActiveTabID() != reqB.ID || len(ws.Tabs()) != 1 {
		t.Fatalf("B tabs = %v active=%q", ws.Tabs(), ws.ActiveTabID())
	}

	// Switch to A: A keeps its own tab and active tab.
	ws.ActiveProjectID = pA.ID
	ws.EnsureActiveModule()
	if len(ws.Tabs()) != 1 || ws.Tabs()[0] != a1 || ws.ActiveTabID() != a1 {
		t.Fatalf("A tabs after switch = %v active=%q", ws.Tabs(), ws.ActiveTabID())
	}
	ws.OpenTab(a2)
	if ws.ActiveTabID() != a2 {
		t.Fatal("A active tab not updated")
	}

	// Switch back to B: only B's tab is visible and active.
	ws.ActiveProjectID = pB.ID
	ws.EnsureActiveModule()
	if len(ws.Tabs()) != 1 || ws.Tabs()[0] != reqB.ID || ws.ActiveTabID() != reqB.ID {
		t.Fatalf("B tabs after switch back = %v active=%q", ws.Tabs(), ws.ActiveTabID())
	}

	// The legacy migration distributes workspace-level tabs into projects.
	legacy := Workspace{
		Version: 1,
		Projects: []Project{
			{ID: "prj_a", Name: "A", Modules: []Module{{ID: "mod_a", Name: "MA", Items: []Item{{Kind: KindRequest, ID: "req_a", Name: "RA", Request: &Request{Method: "GET", URL: "https://a"}}}}}},
			{ID: "prj_b", Name: "B", Modules: []Module{{ID: "mod_b", Name: "MB", Items: []Item{{Kind: KindRequest, ID: "req_b", Name: "RB", Request: &Request{Method: "GET", URL: "https://b"}}}}}},
		},
		ActiveProjectID: "prj_a",
		ActiveModuleID:  "mod_a",
		OpenTabs:        []string{"req_a", "req_b"},
		ActiveTab:       "req_b",
	}
	legacy.Normalize()
	if len(legacy.Projects[0].Tabs) != 1 || legacy.Projects[0].Tabs[0].ItemID != "req_a" || legacy.Projects[0].ActiveTab != "req_a" {
		t.Fatalf("legacy A tabs = %+v active=%q", legacy.Projects[0].Tabs, legacy.Projects[0].ActiveTab)
	}
	if len(legacy.Projects[1].Tabs) != 1 || legacy.Projects[1].Tabs[0].ItemID != "req_b" || legacy.Projects[1].ActiveTab != "req_b" {
		t.Fatalf("legacy B tabs = %+v active=%q", legacy.Projects[1].Tabs, legacy.Projects[1].ActiveTab)
	}
	if legacy.OpenTabs != nil || legacy.ActiveTab != "" {
		t.Fatalf("legacy workspace tabs not cleared: %v %q", legacy.OpenTabs, legacy.ActiveTab)
	}
}

func TestEffectiveAuthInheritanceChain(t *testing.T) {
	ws := New()
	mod := ws.ActiveModule()
	mod.Auth = Auth{Type: AuthBearer, Token: "mod-token"}
	folderA := ws.AddFolder(mod.ID, "", "A")
	folderAID := folderA.ID
	folderA.Auth = &Auth{Type: AuthBasic, Username: "u", Password: "p"}
	folderB := ws.AddFolder(mod.ID, folderAID, "B") // inherits A
	reqInB := ws.AddRequest(mod.ID, folderB.ID, "in B")
	reqInB.Request.Auth.Type = AuthInherit
	reqExplicit := ws.AddRequest(mod.ID, folderB.ID, "explicit")
	reqExplicit.Request.Auth = Auth{Type: AuthAPIKey, Key: "X-Key", Value: "v", In: "header"}
	reqNone := ws.AddRequest(mod.ID, folderAID, "no auth")
	reqNone.Request.Auth = Auth{Type: AuthNone}
	reqRoot := ws.AddRequest(mod.ID, "", "root inherit")
	reqRoot.Request.Auth.Type = AuthInherit

	mod = ws.ActiveModule()
	// Nested folder B inherits folder A's Basic auth.
	eff, src := mod.EffectiveAuth(mod.FindItem(reqInB.ID))
	if eff.Type != AuthBasic || eff.Username != "u" || src != "文件夹「A」" {
		t.Fatalf("nested inherit = %+v from %q", eff, src)
	}
	// Explicit request auth overrides the chain.
	eff, src = mod.EffectiveAuth(mod.FindItem(reqExplicit.ID))
	if eff.Type != AuthAPIKey || eff.Key != "X-Key" || src != "接口" {
		t.Fatalf("explicit = %+v from %q", eff, src)
	}
	// Explicit none overrides too.
	eff, src = mod.EffectiveAuth(mod.FindItem(reqNone.ID))
	if eff.Type != AuthNone || src != "接口" {
		t.Fatalf("explicit none = %+v from %q", eff, src)
	}
	// A root request inherits the module auth.
	eff, src = mod.EffectiveAuth(mod.FindItem(reqRoot.ID))
	if eff.Type != AuthBearer || eff.Token != "mod-token" || src != "模块「示例」" {
		t.Fatalf("module inherit = %+v from %q", eff, src)
	}
	// EffectiveFolderAuth follows the folder chain.
	eff, src = mod.EffectiveFolderAuth(mod.FindItem(folderB.ID))
	if eff.Type != AuthBasic || src != "文件夹「A」" {
		t.Fatalf("folder effective = %+v from %q", eff, src)
	}
	// Module with no auth leaves inherited requests without auth.
	mod = ws.ActiveModule()
	mod.Auth = Auth{Type: AuthNone}
	mod.FindItem(folderAID).Auth = &Auth{Type: AuthInherit}
	eff, _ = mod.EffectiveAuth(mod.FindItem(reqInB.ID))
	if eff.Type != AuthNone {
		t.Fatalf("expected none, got %+v", eff)
	}
}

func TestModuleAndFolderAuthSecretsStayInKeychain(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/workspace.json"
	ws := New()
	mod := ws.ActiveModule()
	mod.Auth = Auth{Type: AuthBearer, Token: "module-secret-token", TokenSecret: true}
	folder := ws.AddFolder(mod.ID, "", "F")
	folder.Auth = &Auth{Type: AuthBasic, Username: "bob", Password: "folder-secret-pass", PasswordSecret: true}
	sec := NewMemorySecrets()
	if err := Save(path, ws, sec); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	for _, leaked := range []string{"module-secret-token", "folder-secret-pass"} {
		if strings.Contains(string(raw), leaked) {
			t.Fatalf("workspace leaked secret %q", leaked)
		}
	}
	loaded, err := Load(path, sec)
	if err != nil {
		t.Fatal(err)
	}
	lmod := loaded.ActiveModule()
	if lmod.Auth.Token != "module-secret-token" {
		t.Fatalf("module token not restored: %q", lmod.Auth.Token)
	}
	lfolder := lmod.FindItem(folder.ID)
	if lfolder == nil || lfolder.Auth == nil || lfolder.Auth.Password != "folder-secret-pass" {
		t.Fatalf("folder password not restored: %+v", lfolder)
	}
	if folder.ID == "" {
		t.Fatal("unreachable")
	}
}

func TestAuthDefaultsToInheritAndMigratesOldNone(t *testing.T) {
	ws := New()
	for _, mod := range ws.ActiveProject().Modules {
		for _, it := range mod.Items {
			if it.Kind == KindRequest && it.Request.Auth.Type != AuthInherit {
				t.Fatalf("new request %q auth = %q, want inherit", it.Name, it.Request.Auth.Type)
			}
		}
	}
	// A version 2 workspace stored requests with the old default "none".
	legacy := `{
	  "version": 2,
	  "projects": [{"id":"prj_1","name":"P","modules":[{"id":"mod_1","name":"M","auth":{"type":"none"},"items":[
	    {"kind":"request","id":"req_old","name":"old","request":{"method":"GET","url":"https://a","body":{"type":"none"},"auth":{"type":"none"}}},
	    {"kind":"request","id":"req_explicit","name":"explicit","request":{"method":"GET","url":"https://b","body":{"type":"none"},"auth":{"type":"bearer","token":"t"}}}
	  ]}]}],
	  "activeProjectId": "prj_1", "activeModuleId": "mod_1",
	  "environments": [], "globals": [], "history": [],
	  "settings": {"theme":"system","timeoutSeconds":30,"userAgent":"VivaAPI/1.0","followRedirects":true,"historyLimit":500}
	}`
	dir := t.TempDir()
	path := dir + "/workspace.json"
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path, NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != Version {
		t.Fatalf("version = %d", loaded.Version)
	}
	if got := loaded.FindRequest("req_old").Request.Auth.Type; got != AuthInherit {
		t.Fatalf("old none not migrated to inherit: %q", got)
	}
	if got := loaded.FindRequest("req_explicit").Request.Auth.Type; got != AuthBearer {
		t.Fatalf("explicit auth changed: %q", got)
	}
	// After the version bump an explicit "none" is preserved across reloads.
	old := loaded.FindRequest("req_old")
	old.Request.Auth.Type = AuthNone
	if err := Save(path, loaded, NewMemorySecrets()); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(path, NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.FindRequest("req_old").Request.Auth.Type; got != AuthNone {
		t.Fatalf("explicit none not preserved: %q", got)
	}
}

func TestRequestCasesPersistSecretsAndRemap(t *testing.T) {
	ws := New()
	item := ws.ActiveRequest()
	item.Request.Params = []KV{{ID: "p1", Key: "page", Value: "1", Enabled: true}}
	item.Request.PreOps = []PreOperation{{ID: "pre1", Kind: PreOpSetVar, Enabled: true, Vars: []KV{{ID: "pv1", Key: "who", Value: "a", Enabled: true}}}}
	item.Cases = []Case{{
		ID:   "case_1",
		Name: "成功",
		Request: Request{
			Method:  "POST",
			URL:     "https://example.com/case?page=2",
			Params:  []KV{{ID: "cp1", Key: "page", Value: "2", Enabled: true}},
			Headers: []KV{{ID: "ch1", Key: "Authorization", Value: "case-header-secret", Enabled: true, Secret: true}},
			Body:    Body{Type: BodyNone},
			Auth:    Auth{Type: AuthBearer, Token: "case-token-secret", TokenSecret: true},
			PreOps:  []PreOperation{{ID: "cpre1", Kind: PreOpSetVar, Enabled: true, Vars: []KV{{ID: "cpv1", Key: "who", Value: "b", Enabled: true}}}},
		},
	}}
	// CloneRequest must deep-copy nested slices.
	cloned := CloneRequest(item.Cases[0].Request)
	cloned.Params[0].Value = "changed"
	cloned.PreOps[0].Vars[0].Value = "changed"
	if item.Cases[0].Request.Params[0].Value != "2" || item.Cases[0].Request.PreOps[0].Vars[0].Value != "b" {
		t.Fatal("CloneRequest shares nested slices")
	}

	path := t.TempDir() + "/workspace.json"
	sec := NewMemorySecrets()
	if err := Save(path, ws, sec); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"case-header-secret", "case-token-secret"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("workspace leaked case secret %q", secret)
		}
	}
	loaded, err := Load(path, sec)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.ActiveRequest()
	if len(got.Cases) != 1 || got.Cases[0].Name != "成功" || got.Cases[0].Request.URL != "https://example.com/case?page=2" {
		t.Fatalf("case not restored: %+v", got.Cases)
	}
	if got.Cases[0].Request.Headers[0].Value != "case-header-secret" || got.Cases[0].Request.Auth.Token != "case-token-secret" {
		t.Fatalf("case secrets not restored: %+v", got.Cases[0].Request)
	}

	// Native import remaps case, row and operation IDs while keeping content.
	remapped := RemapModuleIDs(*loaded.ActiveModule())
	var rcase *Case
	for i := range remapped.Items {
		if len(remapped.Items[i].Cases) > 0 {
			rcase = &remapped.Items[i].Cases[0]
		}
	}
	if rcase == nil || rcase.ID == "case_1" || rcase.Request.Params[0].ID == "cp1" || rcase.Request.PreOps[0].ID == "cpre1" || rcase.Request.PreOps[0].Vars[0].ID == "cpv1" {
		t.Fatalf("case IDs not remapped: %+v", rcase)
	}
	if rcase.Request.URL != "https://example.com/case?page=2" {
		t.Fatalf("remap changed case content: %+v", rcase.Request)
	}
}

func TestCaseNormalizeFillsDefaults(t *testing.T) {
	ws := New()
	item := ws.ActiveRequest()
	item.Cases = []Case{{Name: "", Request: Request{Method: "GET", URL: "https://example.com"}}}
	ws.Normalize()
	cs := item.Cases[0]
	if cs.ID == "" || cs.Name != "用例" || cs.Request.Auth.Type != AuthInherit || cs.Request.Body.Type != BodyNone {
		t.Fatalf("case defaults not filled: %+v", cs)
	}
}

func TestTabPinningMultiOpenAndBulkClose(t *testing.T) {
	ws := New()
	mod := ws.ActiveModule()
	getID := mod.Items[0].ID
	postID := mod.Items[1].ID

	// Primary interface tabs keep the request ID as their tab ID.
	t1 := ws.CurrentTab()
	if t1 == nil || t1.ID != getID || t1.ItemID != getID || t1.Pinned {
		t.Fatalf("seed tab = %+v", t1)
	}
	t2 := ws.OpenTab(postID)
	if t2 == nil || t2.ItemID != postID || ws.CurrentTab().ID != t2.ID {
		t.Fatalf("open post tab = %+v active=%+v", t2, ws.CurrentTab())
	}
	// Opening the same interface again creates a separate tab instance.
	t3 := ws.OpenNewTab(postID, "")
	if t3 == nil || t3.ID == t2.ID || t3.ItemID != postID || len(ws.TabList()) != 3 {
		t.Fatalf("multi-open tabs = %+v", ws.TabList())
	}
	// Cases also get their own tabs and can be duplicated.
	item := ws.FindRequest(getID)
	item.Cases = []Case{{ID: "c1", Name: "成功", Request: Request{Method: "GET", URL: "https://a", Body: Body{Type: BodyNone}}}}
	ct := ws.OpenCaseTab(getID, "c1")
	if ct == nil || ct.CaseID != "c1" || ws.ActiveCaseID() != "c1" || ct.ID == getID {
		t.Fatalf("case tab = %+v", ct)
	}
	ct2 := ws.OpenNewTab(getID, "c1")
	if ct2 == nil || ct2.ID == ct.ID || len(ws.TabList()) != 5 {
		t.Fatalf("case multi-open = %+v", ws.TabList())
	}

	// Pinned tabs refuse single close and survive bulk closes.
	if !ws.SetTabPinned(getID, true) || !ws.SetTabPinned(t2.ID, true) {
		t.Fatal("pin failed")
	}
	if ws.CloseTabByID(getID) || ws.ActiveProject().FindTab(getID) == nil {
		t.Fatal("pinned tab was closed")
	}
	// Close tabs right of t2 (position 1): closes t3 and both case tabs.
	ws.CloseTabsRight(t2.ID)
	if len(ws.TabList()) != 2 || ws.TabList()[0].ItemID != getID || ws.TabList()[1].ID != t2.ID {
		t.Fatalf("close right tabs = %+v", ws.TabList())
	}
	// Close other from t2 keeps pinned GET but would close other unpinned tabs.
	tExtra := ws.OpenNewTab(getID, "c1")
	ws.CloseOtherTabs(t2.ID)
	ids := map[string]bool{}
	for _, tb := range ws.TabList() {
		ids[tb.ID] = true
	}
	if len(ws.TabList()) != 2 || !ids[getID] || !ids[t2.ID] || ids[tExtra.ID] {
		t.Fatalf("close other tabs = %+v", ws.TabList())
	}
	// Force close on request deletion still removes pinned tabs.
	ws.CloseTab(postID)
	for _, tb := range ws.TabList() {
		if tb.ItemID == postID {
			t.Fatalf("deleted request tab left: %+v", ws.TabList())
		}
	}
	// Deleting a case closes its tabs.
	ws.OpenCaseTab(getID, "c1")
	ws.CloseTabsForCase(getID, "c1")
	if len(ws.TabList()) != 1 || ws.TabList()[0].ID != getID {
		t.Fatalf("case tabs not closed: %+v", ws.TabList())
	}
	// Pin state and tab instances survive save/load; old openTabs migrate.
	path := t.TempDir() + "/workspace.json"
	if err := Save(path, ws, NewMemorySecrets()); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path, NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	lt := loaded.CurrentTab()
	if lt == nil || lt.ID != getID || !lt.Pinned || len(loaded.TabList()) != 1 {
		t.Fatalf("loaded tab = %+v", lt)
	}
}

// SnapshotBytes must be exactly what SaveSnapshot puts on disk, so a caller can
// recognise its own writes by hash.
func TestSnapshotBytesMatchFile(t *testing.T) {
	ws := New()
	ws.Globals = append(ws.Globals, Var{ID: "g1", Key: "token", Value: "secret-value", Enabled: true, Secret: true})
	raw, err := json.Marshal(ws)
	if err != nil {
		t.Fatal(err)
	}
	sec := NewMemorySecrets()
	path := filepath.Join(t.TempDir(), "workspace.json")
	if err := SaveSnapshot(path, raw, sec); err != nil {
		t.Fatal(err)
	}
	out, err := SnapshotBytes(raw, sec)
	if err != nil {
		t.Fatal(err)
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, onDisk) {
		t.Fatalf("SnapshotBytes differs from the file: %d vs %d bytes", len(out), len(onDisk))
	}
	if strings.Contains(string(onDisk), "secret-value") {
		t.Fatal("secret value stayed in the file")
	}
}

func TestPathParamsFromURLAndApply(t *testing.T) {
	req := &Request{
		URL: "{{baseUrl}}/api/supInfo/info/{{supId}}/items/{{itemId}}?q={{supId}}",
		PathParams: []KV{
			{ID: "p1", Key: "supId", Value: "S-1", Enabled: true, Secret: true},
			{ID: "p2", Key: "gone", Value: "x", Enabled: true},
		},
	}
	ParseURLIntoPathParams(req)
	if len(req.PathParams) != 2 {
		t.Fatalf("path params = %+v", req.PathParams)
	}
	if req.PathParams[0].Key != "supId" || req.PathParams[0].Value != "S-1" || req.PathParams[0].ID != "p1" || !req.PathParams[0].Secret {
		t.Fatalf("existing row not kept: %+v", req.PathParams[0])
	}
	if req.PathParams[1].Key != "itemId" || !req.PathParams[1].Enabled || req.PathParams[1].Value != "" {
		t.Fatalf("new row = %+v", req.PathParams[1])
	}
	// Path parameters are only replaced in the path, not in the query.
	got := ApplyPathParams(req.URL, req.PathParams)
	want := "{{baseUrl}}/api/supInfo/info/S-1/items/{{itemId}}?q={{supId}}"
	if got != want {
		t.Fatalf("ApplyPathParams = %q, want %q", got, want)
	}
	// Disabled and empty rows leave their placeholder alone.
	req.PathParams[0].Enabled = false
	if got := ApplyPathParams(req.URL, req.PathParams); !strings.Contains(got, "/info/{{supId}}/") {
		t.Fatalf("disabled row replaced: %q", got)
	}
	req.PathParams[0].Enabled = true
	req.PathParams[0].Value = ""
	if got := ApplyPathParams(req.URL, req.PathParams); !strings.Contains(got, "/info/{{supId}}/") {
		t.Fatalf("empty row replaced: %q", got)
	}
	// Removing a placeholder rewrites the path.
	if got := RemovePathParam("/api/supInfo/info/{{supId}}", "supId"); got != "/api/supInfo/info" {
		t.Fatalf("RemovePathParam = %q", got)
	}
}

func TestPathParamNamesSkipHostQueryAndDynamic(t *testing.T) {
	for _, raw := range []string{
		"https://example.com/api/{{supId}}",
		"http://{{host}}/api/{{supId}}?x={{y}}",
	} {
		names := PathParameterNames(raw)
		if len(names) != 1 || names[0] != "supId" {
			t.Fatalf("%q names = %v", raw, names)
		}
	}
	if names := PathParameterNames("/api/{{$timestamp}}/x"); len(names) != 0 {
		t.Fatalf("dynamic name parsed as path param: %v", names)
	}
}
