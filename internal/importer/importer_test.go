package importer

import (
	"encoding/json"
	"strings"
	"testing"

	"toolpocket/internal/store"
)

const samplePostman = `{
  "info": {"name": "Demo API", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "item": [
    {
      "name": "Users",
      "item": [
        {
          "name": "List users",
          "request": {
            "method": "GET",
            "header": [{"key": "Accept", "value": "application/json", "disabled": false}],
            "url": {"raw": "https://api.example.com/users?page=1&size=20", "query": [{"key": "page", "value": "1"}, {"key": "size", "value": "20"}]}
          }
        },
        {
          "name": "Create user",
          "request": {
            "method": "POST",
            "header": [{"key": "Content-Type", "value": "application/json"}],
            "body": {"mode": "raw", "raw": "{\"name\":\"a\"}", "options": {"raw": {"language": "json"}}},
            "url": "https://api.example.com/users",
            "auth": {"type": "bearer", "bearer": [{"key": "token", "value": "tok123"}]}
          }
        }
      ]
    },
    {
      "name": "Upload",
      "request": {
        "method": "POST",
        "header": [],
        "body": {"mode": "formdata", "formdata": [{"key": "note", "value": "hi", "type": "text"}, {"key": "file", "type": "file", "src": "/tmp/a.txt"}]},
        "url": {"raw": "https://api.example.com/upload"}
      }
    }
  ]
}`

func TestImportPostman(t *testing.T) {
	mod, err := ImportPostman([]byte(samplePostman))
	if err != nil {
		t.Fatal(err)
	}
	if mod.Name != "Demo API" {
		t.Fatalf("name=%q", mod.Name)
	}
	var folderID string
	for _, it := range mod.Items {
		if it.Kind == store.KindFolder && it.Name == "Users" {
			folderID = it.ID
		}
	}
	if folderID == "" {
		t.Fatalf("folder not imported: %+v", mod.Items)
	}
	children := mod.Children(folderID)
	if len(children) != 2 {
		t.Fatalf("folder children = %d", len(children))
	}
	list := children[0].Request
	if list.Method != "GET" || list.URL != "https://api.example.com/users?page=1&size=20" {
		t.Fatalf("list request=%+v", list)
	}
	if len(list.Params) != 2 || list.Params[0].Key != "page" {
		t.Fatalf("list params=%+v", list.Params)
	}
	if len(list.Headers) != 1 || list.Headers[0].Key != "Accept" {
		t.Fatalf("list headers=%+v", list.Headers)
	}
	create := children[1].Request
	if create.Body.Type != store.BodyJSON || create.Body.Raw != `{"name":"a"}` {
		t.Fatalf("create body=%+v", create.Body)
	}
	if create.Auth.Type != store.AuthBearer || create.Auth.Token != "tok123" {
		t.Fatalf("create auth=%+v", create.Auth)
	}
	upload := mod.Children("")[1]
	if upload.Request.Body.Type != store.BodyMultipart || len(upload.Request.Body.Form) != 2 {
		t.Fatalf("upload body=%+v", upload.Request.Body)
	}
	if !upload.Request.Body.Form[1].IsFile || upload.Request.Body.Form[1].Value != "/tmp/a.txt" {
		t.Fatalf("upload file row=%+v", upload.Request.Body.Form[1])
	}
}

func TestExportModuleRoundTrip(t *testing.T) {
	ws := store.New()
	mod := *ws.ActiveModule()
	req := mod.Items[0].Request
	req.Headers = append(req.Headers, store.KV{ID: "s1", Key: "X-Secret", Value: "topsecret", Enabled: true, Secret: true})
	req.Auth = store.Auth{Type: store.AuthBearer, Token: "SECRET_TOKEN_VALUE_XYZ", TokenSecret: true}
	mod.Items[0].Request = req
	// Put the second request in a folder to check nesting.
	folderID := store.NewID("fld")
	mod.Items = append(mod.Items, store.Item{Kind: store.KindFolder, ID: folderID, Name: "Nested"})
	mod.Items[1].ParentID = folderID

	data, err := ExportPostmanModule(mod)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "topsecret") || strings.Contains(string(data), "SECRET_TOKEN_VALUE_XYZ") {
		t.Fatalf("export leaked secrets:\n%s", data)
	}
	back, err := ImportPostman(data)
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if back.Name != mod.Name {
		t.Fatalf("name=%q", back.Name)
	}
	// Two top-level items: the GET request and the Nested folder.
	top := back.Children("")
	if len(top) != 2 {
		t.Fatalf("top items=%+v", back.Items)
	}
	post := back.Children(top[1].ID)[0].Request
	if post.Body.Type != store.BodyJSON || !strings.Contains(post.Body.Raw, "VivaAPI") || post.Method != "POST" {
		t.Fatalf("post request=%+v", post)
	}
}

func TestExportSingleRequestAndAuthTypes(t *testing.T) {
	req := store.Request{
		Method: "PUT",
		URL:    "https://x.test/item",
		Body:   store.Body{Type: store.BodyForm, Form: []store.KV{{ID: "1", Key: "a", Value: "1", Enabled: true}}},
		Auth:   store.Auth{Type: store.AuthAPIKey, Key: "X-Key", Value: "v", In: "header"},
	}
	data, err := ExportPostmanRequest("my req", req)
	if err != nil {
		t.Fatal(err)
	}
	var col map[string]any
	if err := json.Unmarshal(data, &col); err != nil {
		t.Fatal(err)
	}
	mod, err := ImportPostman(data)
	if err != nil {
		t.Fatal(err)
	}
	got := mod.Items[0].Request
	if got.Method != "PUT" || got.Auth.Type != store.AuthAPIKey || got.Auth.Key != "X-Key" || got.Auth.In != "header" {
		t.Fatalf("got=%+v", got)
	}
	if got.Body.Type != store.BodyForm || len(got.Body.Form) != 1 || got.Body.Form[0].Value != "1" {
		t.Fatalf("body=%+v", got.Body)
	}
}

func TestNativeImportRemapsIDs(t *testing.T) {
	ws := store.New()
	mod := *ws.ActiveModule()
	data, err := ExportNativeModule(mod)
	if err != nil {
		t.Fatal(err)
	}
	mods, err := ImportNative(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 || mods[0].ID == mod.ID {
		t.Fatalf("module ID not remapped: %s vs %s", mods[0].ID, mod.ID)
	}
	orig := map[string]bool{}
	for _, it := range mod.Items {
		orig[it.ID] = true
	}
	for _, it := range mods[0].Items {
		if orig[it.ID] || it.Request == nil {
			t.Fatalf("item ID not remapped or request lost: %+v", it)
		}
	}
	// Workspace files are accepted too.
	wsData, err := json.Marshal(ws)
	if err != nil {
		t.Fatal(err)
	}
	mods, err = ImportNative(wsData)
	if err != nil || len(mods) != 1 {
		t.Fatalf("workspace import: %v %d", err, len(mods))
	}
	if _, err := ImportNative([]byte(`{"hello":1}`)); err == nil {
		t.Fatal("garbage should fail")
	}
}

func TestImportPostmanRejectsGarbage(t *testing.T) {
	if _, err := ImportPostman([]byte("not json")); err == nil {
		t.Fatal("garbage should fail")
	}
	if _, err := ImportPostman([]byte(`{"info":{"name":""},"item":[]}`)); err == nil {
		t.Fatal("empty collection should fail")
	}
}

func TestExportImportProjectRoundTrip(t *testing.T) {
	proj := store.Project{
		ID: "prj_old", Name: "示例项目", ActiveTab: "req_old",
		Tabs: []store.Tab{{ID: "req_old", ItemID: "req_old", Pinned: true}},
		Modules: []store.Module{{
			ID: "mod_old", Name: "模块",
			Auth: store.Auth{Type: store.AuthBearer, Token: "module-secret", TokenSecret: true},
			Items: []store.Item{
				{Kind: store.KindFolder, ID: "fld_old", Name: "文件夹", Auth: &store.Auth{Type: store.AuthInherit}},
				{Kind: store.KindRequest, ID: "req_old", ParentID: "fld_old", Name: "接口",
					Request: &store.Request{
						Method: "GET", URL: "https://example.com/x",
						Headers: []store.KV{{ID: "kv_old", Key: "X-Key", Value: "header-secret", Enabled: true, Secret: true}},
						Body:    store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthInherit},
					},
					Cases: []store.Case{{
						ID: "case_old", Name: "成功",
						Request: store.Request{Method: "POST", URL: "https://example.com/case", Body: store.Body{Type: store.BodyJSON, Raw: `{"a":1}`}, Auth: store.Auth{Type: store.AuthInherit}},
					}},
				},
			},
		}},
	}
	envs := []store.Environment{{ID: "env_old", Name: "测试", Vars: []store.Var{
		{ID: "v1", Key: "TOKEN", Value: "env-secret", Enabled: true, Secret: true},
		{ID: "v2", Key: "host", Value: "https://example.com", Enabled: true},
	}}}
	globals := []store.Var{{ID: "g1", Key: "g", Value: "global-secret", Enabled: true, Secret: true}}

	data, err := ExportProject(proj, envs, globals)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"module-secret", "header-secret", "env-secret", "global-secret"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("project export leaked secret %q", secret)
		}
	}
	got, gotEnvs, gotGlobals, err := ImportProject(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == "prj_old" || got.Name != "示例项目" || len(got.Modules) != 1 || len(got.Tabs) != 0 || got.OpenTabs != nil {
		t.Fatalf("imported project = %+v", got)
	}
	mod := got.Modules[0]
	if mod.ID == "mod_old" || mod.Auth.Type != store.AuthBearer || mod.Auth.Token != "" || !mod.Auth.TokenSecret || len(mod.Items) != 2 {
		t.Fatalf("imported module = %+v", mod)
	}
	var req *store.Item
	for i := range mod.Items {
		if mod.Items[i].Kind == store.KindRequest {
			req = &mod.Items[i]
		}
	}
	if req == nil || req.ID == "req_old" || req.ParentID == "fld_old" || len(req.Cases) != 1 || req.Cases[0].ID == "case_old" || req.Cases[0].Name != "成功" {
		t.Fatalf("imported request = %+v", req)
	}
	if len(req.Request.Headers) != 1 || req.Request.Headers[0].Value != "" || !req.Request.Headers[0].Secret {
		t.Fatalf("secret header after import = %+v", req.Request.Headers)
	}
	if len(gotEnvs) != 1 || gotEnvs[0].ID == "env_old" || gotEnvs[0].Vars[1].Value != "https://example.com" || gotEnvs[0].Vars[0].Value != "" {
		t.Fatalf("imported envs = %+v", gotEnvs)
	}
	if len(gotGlobals) != 1 || gotGlobals[0].Value != "" {
		t.Fatalf("imported globals = %+v", gotGlobals)
	}
}
