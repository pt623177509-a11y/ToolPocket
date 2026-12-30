// Package httpclient sends HTTP requests, resolves {{variables}} and parses
// cURL commands.
package httpclient

import (
	"crypto/rand"
	"encoding/hex"
	"math/big"
	"regexp"
	"strings"
	"time"

	"toolpocket/internal/store"
)

var varPattern = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// Resolver substitutes {{var}} placeholders from an environment and the global
// scope, plus the built-in dynamic variables.
type Resolver struct {
	Env    map[string]string
	Global map[string]string
	// Temp holds temporary variables set by pre-operations and scripts; they
	// take precedence over the environment and global scopes.
	Temp map[string]string
	Now  func() time.Time
	// Dynamic makes the built-in variables available (default true when built
	// with NewResolver).
	Dynamic bool
}

// NewResolver builds a resolver from variable rows. Only enabled rows with a
// non-empty key take part; the environment overrides the global scope.
func NewResolver(envVars, globalVars []store.Var) *Resolver {
	r := &Resolver{Env: map[string]string{}, Global: map[string]string{}, Now: time.Now, Dynamic: true}
	for _, v := range globalVars {
		if v.Enabled && v.Key != "" {
			r.Global[v.Key] = v.Value
		}
	}
	for _, v := range envVars {
		if v.Enabled && v.Key != "" {
			r.Env[v.Key] = v.Value
		}
	}
	return r
}

// Lookup finds a variable's value. Dynamic names ($timestamp, $uuid,
// $randomInt) are evaluated when they are not overridden by a user variable.
func (r *Resolver) Lookup(name string) (string, bool) {
	if v, ok := r.Temp[name]; ok {
		return v, true
	}
	if v, ok := r.Env[name]; ok {
		return v, true
	}
	if v, ok := r.Global[name]; ok {
		return v, true
	}
	if r.Dynamic {
		switch name {
		case "$timestamp":
			now := time.Now
			if r.Now != nil {
				now = r.Now
			}
			return itoa(now().Unix()), true
		case "$uuid":
			return uuidV4(), true
		case "$randomInt":
			n, err := rand.Int(rand.Reader, big.NewInt(1001))
			if err != nil {
				return "0", true
			}
			return itoa(n.Int64()), true
		}
	}
	return "", false
}

// Resolve replaces every {{var}} in s. Unknown variables are left as written.
func (r *Resolver) Resolve(s string) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	// Resolve nested references such as {{who}} -> {{token}}-x -> abc-x.
	for pass := 0; pass < 5; pass++ {
		next := varPattern.ReplaceAllStringFunc(s, func(match string) string {
			name := strings.TrimSpace(varPattern.FindStringSubmatch(match)[1])
			if v, ok := r.Lookup(name); ok {
				return v
			}
			return match
		})
		if next == s {
			break
		}
		s = next
		if !strings.Contains(s, "{{") {
			break
		}
	}
	return s
}

// Missing returns the distinct unresolved variable names in the given strings.
func (r *Resolver) Missing(values ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range values {
		for _, m := range varPattern.FindAllStringSubmatch(s, -1) {
			name := strings.TrimSpace(m[1])
			if seen[name] {
				continue
			}
			if _, ok := r.Lookup(name); !ok {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out
}

// RequestStrings lists every string of a request that is sent, so Missing can
// check them all.
func RequestStrings(req store.Request) []string {
	out := []string{store.ApplyPathParams(req.URL, req.PathParams)}
	for _, kv := range req.PathParams {
		if kv.Enabled && kv.Key != "" && strings.TrimSpace(kv.Value) != "" {
			out = append(out, kv.Value)
		}
	}
	for _, kv := range req.Params {
		if kv.Enabled {
			out = append(out, kv.Key, kv.Value)
		}
	}
	for _, kv := range req.Headers {
		if kv.Enabled {
			out = append(out, kv.Key, kv.Value)
		}
	}
	switch req.Body.Type {
	case store.BodyJSON, store.BodyText, store.BodyXML, store.BodyHTML:
		out = append(out, req.Body.Raw)
	case store.BodyForm, store.BodyMultipart:
		for _, kv := range req.Body.Form {
			if kv.Enabled {
				out = append(out, kv.Key, kv.Value)
			}
		}
	case store.BodyBinary:
		out = append(out, req.Body.File)
	}
	a := req.Auth
	switch a.Type {
	case store.AuthBearer:
		out = append(out, a.Token)
	case store.AuthBasic:
		out = append(out, a.Username, a.Password)
	case store.AuthAPIKey:
		out = append(out, a.Key, a.Value)
	}
	return out
}

// MissingInRequest returns the unresolved variables of a request.
func (r *Resolver) MissingInRequest(req store.Request) []string {
	return r.Missing(RequestStrings(req)...)
}

// ResolveRequest returns a copy of req with all strings resolved.
func (r *Resolver) ResolveRequest(req store.Request) store.Request {
	out := req
	out.URL = r.Resolve(store.ApplyPathParams(req.URL, req.PathParams))
	out.Params = resolveKVs(r, req.Params)
	out.PathParams = resolveKVs(r, req.PathParams)
	out.Headers = resolveKVs(r, req.Headers)
	out.Body = req.Body
	out.Body.Raw = r.Resolve(req.Body.Raw)
	out.Body.Form = resolveKVs(r, req.Body.Form)
	out.Body.File = r.Resolve(req.Body.File)
	out.Auth = req.Auth
	out.Auth.Token = r.Resolve(req.Auth.Token)
	out.Auth.Username = r.Resolve(req.Auth.Username)
	out.Auth.Password = r.Resolve(req.Auth.Password)
	out.Auth.Key = r.Resolve(req.Auth.Key)
	out.Auth.Value = r.Resolve(req.Auth.Value)
	return out
}

func resolveKVs(r *Resolver, in []store.KV) []store.KV {
	if in == nil {
		return nil
	}
	out := make([]store.KV, len(in))
	for i, kv := range in {
		kv.Key = r.Resolve(kv.Key)
		kv.Value = r.Resolve(kv.Value)
		out[i] = kv
	}
	return out
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func uuidV4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	s := hex.EncodeToString(b[:])
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
}
