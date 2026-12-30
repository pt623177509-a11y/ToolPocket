package vivaapi

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/vivaui/viva/ui"

	"toolpocket/internal/importer"
	"toolpocket/internal/store"
)

// exportRedactedModule saves a share-ready, variable-ized copy of the module:
// hosts and secrets become {{variables}}, credentials are removed and local
// file paths are cleared.
func (m *model) exportRedactedModule(id string) {
	mod := m.ws.FindModule(id)
	if mod == nil {
		return
	}
	safe := redactModuleForShare(*mod)
	data, err := importer.ExportNativeModule(safe)
	if err != nil {
		m.toaster.Show("导出失败", err.Error(), ui.ToastError)
		return
	}
	m.saveFileDialog("导出脱敏分享副本", safeFileName(mod.Name, "module")+".share.json", data)
}

// redactModuleForShare returns a deep copy of mod with hosts, credential
// values and local file paths replaced or removed.
func redactModuleForShare(mod store.Module) store.Module {
	out := mod
	out.Auth = store.Auth{Type: store.AuthNone}
	out.Items = make([]store.Item, len(mod.Items))
	for i := range mod.Items {
		it := mod.Items[i]
		if it.Auth != nil {
			it.Auth = &store.Auth{Type: store.AuthInherit}
		}
		if it.Request != nil {
			req := store.CloneRequest(*it.Request)
			redactRequest(&req)
			it.Request = &req
		}
		if len(it.Cases) > 0 {
			cases := make([]store.Case, len(it.Cases))
			for ci := range it.Cases {
				cs := it.Cases[ci]
				req := store.CloneRequest(cs.Request)
				redactRequest(&req)
				cs.Request = req
				cases[ci] = cs
			}
			it.Cases = cases
		}
		out.Items[i] = it
	}
	return out
}

func sanitizeVarName(key string) string {
	key = strings.TrimSpace(key)
	var b strings.Builder
	for _, r := range key {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
			b.WriteRune(r)
		}
	}
	name := b.String()
	if name == "" {
		return "value"
	}
	if name[0] >= '0' && name[0] <= '9' {
		return "v" + name
	}
	return name
}

func isSensitiveHeader(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "authorization" || lower == "proxy-authorization" || lower == "cookie" || lower == "set-cookie" {
		return true
	}
	return strings.Contains(lower, "token") || strings.Contains(lower, "secret") ||
		strings.Contains(lower, "password") || strings.Contains(lower, "api-key") ||
		strings.Contains(lower, "apikey") || strings.Contains(lower, "passwd")
}

func redactURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return raw
	}
	base := "{{baseUrl}}"
	path := u.Path
	if path == "" {
		path = "/"
	}
	if path != "/" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	var b strings.Builder
	b.WriteString(base)
	b.WriteString(path)
	query := u.Query()
	if len(query) > 0 {
		keys := make([]string, 0, len(query))
		for k := range query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			placeholder := "{{" + sanitizeVarName(k) + "}}"
			for range query[k] {
				parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(placeholder))
			}
		}
		if len(parts) > 0 {
			b.WriteString("?" + strings.Join(parts, "&"))
		}
	}
	if u.Fragment != "" {
		b.WriteString("#" + u.Fragment)
	}
	return b.String()
}

func redactRequest(req *store.Request) {
	if req == nil {
		return
	}
	req.URL = redactURL(req.URL)
	for i := range req.PathParams {
		kv := &req.PathParams[i]
		if kv.Secret {
			kv.Value = "{{" + sanitizeVarName(kv.Key) + "}}"
			kv.Secret = false
			continue
		}
		if strings.TrimSpace(kv.Key) != "" && !strings.Contains(kv.Value, "{{") {
			kv.Value = "{{" + sanitizeVarName(kv.Key) + "}}"
		}
	}
	for i := range req.Params {
		kv := &req.Params[i]
		if kv.Secret {
			kv.Value = "{{" + sanitizeVarName(kv.Key) + "}}"
			kv.Secret = false
			continue
		}
		if strings.TrimSpace(kv.Key) != "" && !strings.Contains(kv.Value, "{{") {
			kv.Value = "{{" + sanitizeVarName(kv.Key) + "}}"
		}
	}
	headers := make([]store.KV, 0, len(req.Headers))
	for _, kv := range req.Headers {
		if isSensitiveHeader(kv.Key) {
			continue
		}
		if kv.Secret {
			kv.Value = "{{" + sanitizeVarName(kv.Key) + "}}"
			kv.Secret = false
		}
		headers = append(headers, kv)
	}
	req.Headers = headers
	for i := range req.Body.Form {
		kv := &req.Body.Form[i]
		if kv.IsFile {
			kv.Value = ""
		} else if kv.Secret {
			kv.Value = "{{" + sanitizeVarName(kv.Key) + "}}"
			kv.Secret = false
		}
	}
	if req.Body.Type == store.BodyBinary {
		req.Body.File = ""
	}
	req.Auth = store.Auth{Type: store.AuthNone}
	// Scripts may embed credentials and local paths; omit them from the share.
	req.PreOps = nil
	kept := make([]store.PostOperation, 0, len(req.PostOps))
	for _, op := range req.PostOps {
		if op.Kind == store.PostOpScript {
			continue
		}
		kept = append(kept, op)
	}
	req.PostOps = kept
}

var _ = fmt.Sprintf
