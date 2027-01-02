package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// SecretStore keeps values the user marked secret out of the workspace file.
type SecretStore interface {
	Get(account string) (string, error)
	Put(account, value string) error
	Delete(account string) error
}

// MemorySecrets is an in-memory SecretStore for tests.
type MemorySecrets struct {
	Values map[string]string
}

// NewMemorySecrets returns an empty in-memory secret store.
func NewMemorySecrets() *MemorySecrets {
	return &MemorySecrets{Values: map[string]string{}}
}

// Get implements SecretStore.
func (m *MemorySecrets) Get(account string) (string, error) {
	v, ok := m.Values[account]
	if !ok {
		return "", errors.New("secret not found")
	}
	return v, nil
}

// Put implements SecretStore.
func (m *MemorySecrets) Put(account, value string) error {
	m.Values[account] = value
	return nil
}

// Delete implements SecretStore.
func (m *MemorySecrets) Delete(account string) error {
	delete(m.Values, account)
	return nil
}

// Load reads the workspace at path. A missing file returns the seeded default
// workspace. Values marked secret are restored from sec.
func Load(path string, sec SecretStore) (*Workspace, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		ws := New()
		ws.Normalize()
		return ws, nil
	}
	if err != nil {
		return nil, err
	}
	return Decode(data, sec)
}

// Decode reads a workspace snapshot from raw JSON, restoring the values marked
// secret from sec.
func Decode(raw []byte, sec SecretStore) (*Workspace, error) {
	var ws Workspace
	if err := json.Unmarshal(raw, &ws); err != nil {
		return nil, fmt.Errorf("read workspace: %w", err)
	}
	if ws.Version == 0 {
		ws.Version = Version
	}
	ws.Normalize()
	hydrate(&ws, sec)
	return &ws, nil
}

// Save writes the workspace atomically. Secret values are stored in sec and
// left out of the file.
func Save(path string, ws *Workspace, sec SecretStore) error {
	raw, err := json.Marshal(ws)
	if err != nil {
		return err
	}
	return SaveSnapshot(path, raw, sec)
}

// SnapshotBytes turns a JSON snapshot into the exact bytes SaveSnapshot writes:
// secret values moved to sec and the workspace indented. A caller that needs
// to recognise its own writes on disk compares against these bytes, not raw.
func SnapshotBytes(raw []byte, sec SecretStore) ([]byte, error) {
	var clone Workspace
	if err := json.Unmarshal(raw, &clone); err != nil {
		return nil, err
	}
	dehydrate(&clone, sec)
	return json.MarshalIndent(&clone, "", "  ")
}

// SaveSnapshot dehydrates and writes a JSON snapshot produced earlier on the
// window thread, so slow keychain and disk work can run on a saver goroutine.
func SaveSnapshot(path string, raw []byte, sec SecretStore) error {
	out, err := SnapshotBytes(raw, sec)
	if err != nil {
		return err
	}
	return WriteSnapshot(path, out)
}

// WriteSnapshot replaces the file at path with out, atomically.
func WriteSnapshot(path string, out []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".workspace-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(out); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// walkSecrets visits every secret field. put receives the account name and a
// pointer to the value, so a caller can read it (dehydrate) or write it
// (hydrate).
func walkSecrets(ws *Workspace, fn func(account string, secret bool, value *string, valueSet bool)) {
	visitKV := func(itemID, section string, kvs []KV) {
		for i := range kvs {
			kv := &kvs[i]
			if kv.Secret {
				fn(fmt.Sprintf("item:%s:%s:%s", itemID, section, kv.ID), true, &kv.Value, false)
			}
		}
	}
	visitAuth := func(prefix string, a *Auth) {
		if a.TokenSecret {
			fn(prefix+":auth:token", true, &a.Token, false)
		}
		if a.PasswordSecret {
			fn(prefix+":auth:password", true, &a.Password, false)
		}
		if a.ValueSecret {
			fn(prefix+":auth:value", true, &a.Value, false)
		}
	}
	for pi := range ws.Projects {
		// The quick bench holds requests too, so its secrets are visited the
		// same way as a module's.
		for _, mod := range ws.Projects[pi].ModulesWithQuick() {
			visitAuth("module:"+mod.ID, &mod.Auth)
			items := mod.Items
			for ii := range items {
				it := &items[ii]
				if it.Kind == KindFolder {
					if it.Auth != nil {
						visitAuth("folder:"+it.ID, it.Auth)
					}
					continue
				}
				if it.Kind != KindRequest || it.Request == nil {
					continue
				}
				req := it.Request
				visitKV(it.ID, "params", req.Params)
				visitKV(it.ID, "pathParams", req.PathParams)
				visitKV(it.ID, "headers", req.Headers)
				visitKV(it.ID, "form", req.Body.Form)
				visitAuth("item:"+it.ID, &req.Auth)
				for ci := range it.Cases {
					cs := &it.Cases[ci]
					visitKV("case:"+cs.ID, "params", cs.Request.Params)
					visitKV("case:"+cs.ID, "pathParams", cs.Request.PathParams)
					visitKV("case:"+cs.ID, "headers", cs.Request.Headers)
					visitKV("case:"+cs.ID, "form", cs.Request.Body.Form)
					visitAuth("case:"+cs.ID, &cs.Request.Auth)
				}
			}
		}
	}
	for ei := range ws.Environments {
		env := &ws.Environments[ei]
		for vi := range env.Vars {
			v := &env.Vars[vi]
			if v.Secret {
				fn(fmt.Sprintf("env:%s:var:%s", env.ID, v.ID), true, &v.Value, false)
			}
		}
	}
	for gi := range ws.Globals {
		v := &ws.Globals[gi]
		if v.Secret {
			fn(fmt.Sprintf("global:var:%s", v.ID), true, &v.Value, false)
		}
	}
}

// hydrate fills secret fields from sec, leaving the field empty when the
// keychain has no value (for example after importing a file).
func hydrate(ws *Workspace, sec SecretStore) {
	if sec == nil {
		return
	}
	walkSecrets(ws, func(account string, _ bool, value *string, _ bool) {
		v, err := sec.Get(account)
		if err == nil {
			*value = v
		}
	})
}

// dehydrate stores secret values in sec and clears them in the clone about to
// be written.
func dehydrate(ws *Workspace, sec SecretStore) {
	if sec == nil {
		return
	}
	walkSecrets(ws, func(account string, _ bool, value *string, _ bool) {
		if *value == "" {
			_ = sec.Delete(account)
			return
		}
		_ = sec.Put(account, *value)
		*value = ""
	})
}

// ScrubSecrets returns a deep copy of the workspace with secret values cleared,
// for exports and for dialogs that display data.
func ScrubSecrets(ws *Workspace) *Workspace {
	raw, err := json.Marshal(ws)
	if err != nil {
		return ws
	}
	var clone Workspace
	if err := json.Unmarshal(raw, &clone); err != nil {
		return ws
	}
	walkSecrets(&clone, func(_ string, _ bool, value *string, _ bool) {
		*value = ""
	})
	return &clone
}

// Clone deep-copies a module.
func CloneModule(m Module) Module {
	raw, err := json.Marshal(m)
	if err != nil {
		return m
	}
	var out Module
	if err := json.Unmarshal(raw, &out); err != nil {
		return m
	}
	return out
}

// RemapModuleIDs returns a copy of the module with fresh IDs for the module,
// its items (preserving folder parents) and every KV/var row.
func RemapModuleIDs(m Module) Module {
	out := CloneModule(m)
	out.ID = NewID("mod")
	parentMap := make(map[string]string, len(out.Items))
	for i := range out.Items {
		old := out.Items[i].ID
		if out.Items[i].Kind == KindFolder {
			out.Items[i].ID = NewID("fld")
		} else {
			out.Items[i].ID = NewID("req")
		}
		parentMap[old] = out.Items[i].ID
	}
	for i := range out.Items {
		if out.Items[i].ParentID != "" {
			out.Items[i].ParentID = parentMap[out.Items[i].ParentID]
		}
		remapRequestIDs(out.Items[i].Request)
		for ci := range out.Items[i].Cases {
			cs := &out.Items[i].Cases[ci]
			cs.ID = NewID("case")
			remapRequestIDs(&cs.Request)
		}
	}
	return out
}

// remapRequestIDs gives fresh IDs to every row, pre/post operation and nested
// variable of a request.
func remapRequestIDs(r *Request) {
	if r == nil {
		return
	}
	for k := range r.Params {
		r.Params[k].ID = NewID("kv")
	}
	for k := range r.PathParams {
		r.PathParams[k].ID = NewID("kv")
	}
	for k := range r.Headers {
		r.Headers[k].ID = NewID("kv")
	}
	for k := range r.Body.Form {
		r.Body.Form[k].ID = NewID("kv")
	}
	for k := range r.PreOps {
		r.PreOps[k].ID = NewID("pre")
		for j := range r.PreOps[k].Vars {
			r.PreOps[k].Vars[j].ID = NewID("kv")
		}
	}
	for k := range r.PostOps {
		r.PostOps[k].ID = NewID("post")
	}
}
