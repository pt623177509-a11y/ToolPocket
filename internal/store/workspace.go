// Package store holds VivaAPI's workspace data model and its JSON persistence.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// Version is the workspace file format version.
const Version = 3

// NewID returns a short random identifier with the given prefix.
func NewID(prefix string) string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + "_" + time.Now().Format("150405.000000")
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

// Workspace is everything the application persists.
type Workspace struct {
	Version         int       `json:"version"`
	Projects        []Project `json:"projects"`
	ActiveProjectID string    `json:"activeProjectId"`
	// Modules is the version 1 layout, kept only so older workspace files load;
	// Normalize migrates them into a project and clears the field.
	Modules        []Module       `json:"modules,omitempty"`
	ActiveModuleID string         `json:"activeModuleId"`
	Environments   []Environment  `json:"environments"`
	ActiveEnvID    string         `json:"activeEnvId"`
	Globals        []Var          `json:"globals"`
	History        []HistoryEntry `json:"history"`
	Settings       Settings       `json:"settings"`
	// OpenTabs and ActiveTab are the version 1 / early version 2 layout; each
	// project now keeps its own tabs and Normalize moves these into them.
	OpenTabs  []string `json:"openTabs,omitempty"`
	ActiveTab string   `json:"activeTab,omitempty"`
	// UI remembers the selected sub-tabs so a restart reopens the same view.
	UI UIState `json:"ui,omitempty"`
}

// UIState is the remembered selection of the request, response, JSON view and
// sidebar tabs.
type UIState struct {
	ReqTab       string            `json:"reqTab,omitempty"`
	ReqTabs      map[string]string `json:"reqTabs,omitempty"`
	RespTab      string            `json:"respTab,omitempty"`
	RespMode     string            `json:"respMode,omitempty"`
	JSONView     string            `json:"jsonView,omitempty"`
	SideTab      string            `json:"sideTab,omitempty"`
	SidebarWidth float32           `json:"sidebarWidth,omitempty"`
	RespHeight   float32           `json:"respHeight,omitempty"`
	// ReqLayout is "horizontal" (request left of response) or "vertical"
	// (request above response); empty keeps the default horizontal layout.
	ReqLayout    string  `json:"reqLayout,omitempty"`
	RespWidth    float32 `json:"respWidth,omitempty"`
	WindowWidth  int     `json:"windowWidth,omitempty"`
	WindowHeight int     `json:"windowHeight,omitempty"`
}

// Project groups the modules of one system or product; switching projects
// switches the modules in the leftmost bar and the open tabs.
type Project struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Modules []Module `json:"modules"`
	// Tabs are the open tab instances; the same interface or case can be open
	// several times, and each tab has its own pin state.
	Tabs []Tab `json:"tabs,omitempty"`
	// OpenTabs is the version 3 layout of request IDs; Normalize migrates it
	// into Tabs and clears it.
	OpenTabs  []string `json:"openTabs,omitempty"`
	ActiveTab string   `json:"activeTab,omitempty"`
	// Quick is the 快捷调用 bench: requests saved on the fly, kept out of the
	// project's Modules until the user moves one into a module with
	// PromoteRequest. Nil until the bench is first used.
	Quick *Module `json:"quick,omitempty"`
}

// QuickModuleName is the display name of the quick-call bench.
const QuickModuleName = "快捷调用"

// EnsureQuickModule returns the project's quick-call bench, creating an empty
// one when the project has none.
func (p *Project) EnsureQuickModule() *Module {
	if p == nil {
		return nil
	}
	if p.Quick == nil {
		p.Quick = &Module{ID: NewID("mod"), Name: QuickModuleName, Auth: Auth{Type: AuthNone}}
	}
	return p.Quick
}

// ModulesWithQuick returns a pointer to every module of the project plus the
// quick-call bench when it exists, for read-only walks that should see both.
func (p *Project) ModulesWithQuick() []*Module {
	if p == nil {
		return nil
	}
	out := make([]*Module, 0, len(p.Modules)+1)
	for i := range p.Modules {
		out = append(out, &p.Modules[i])
	}
	if p.Quick != nil {
		out = append(out, p.Quick)
	}
	return out
}

// ModuleByID returns the project's module with the given ID, or the quick
// bench when the ID names it. It is nil when the ID is neither.
func (p *Project) ModuleByID(id string) *Module {
	if p == nil || id == "" {
		return nil
	}
	for i := range p.Modules {
		if p.Modules[i].ID == id {
			return &p.Modules[i]
		}
	}
	if p.Quick != nil && p.Quick.ID == id {
		return p.Quick
	}
	return nil
}

// PromoteRequest moves a request out of the quick bench into the module
// moduleID, appended to that module's root. parentID is ignored unless it
// names a folder of the destination module (empty means the module root). It
// returns the moved item, or nil when the request or the destination is
// missing.
func (w *Workspace) PromoteRequest(quickModuleID, requestID, moduleID, parentID string) *Item {
	src := w.FindModule(quickModuleID)
	if src == nil || moduleID == "" || moduleID == quickModuleID {
		return nil
	}
	dst := w.FindModule(moduleID)
	if dst == nil {
		return nil
	}
	idx := -1
	for i := range src.Items {
		if src.Items[i].ID == requestID && src.Items[i].Kind == KindRequest {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}
	it := src.Items[idx]
	src.Items = append(src.Items[:idx], src.Items[idx+1:]...)
	if parentID != "" && !dst.isFolder(parentID) {
		parentID = ""
	}
	it.ParentID = parentID
	dst.Items = append(dst.Items, it)
	return &dst.Items[len(dst.Items)-1]
}

// Tab is one open tab instance. CaseID is empty for an interface tab.
type Tab struct {
	ID     string `json:"id"`
	ItemID string `json:"itemId"`
	CaseID string `json:"caseId,omitempty"`
	Pinned bool   `json:"pinned,omitempty"`
}

// FindTab looks up a tab of the project by its instance ID.
func (p *Project) FindTab(id string) *Tab {
	if p == nil {
		return nil
	}
	for i := range p.Tabs {
		if p.Tabs[i].ID == id {
			return &p.Tabs[i]
		}
	}
	return nil
}

// FindTabFor finds the first tab showing an interface (caseID empty) or a case.
func (p *Project) FindTabFor(itemID, caseID string) *Tab {
	if p == nil {
		return nil
	}
	for i := range p.Tabs {
		if p.Tabs[i].ItemID == itemID && p.Tabs[i].CaseID == caseID {
			return &p.Tabs[i]
		}
	}
	return nil
}

// Module is one system module: a named group containing folders and requests.
type Module struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Auth is the authentication inherited by the module's folders and
	// requests unless they override it.
	Auth Auth `json:"auth"`
	// URLPrefix names the base URL variable (baseUrl, base_xxx) used as the
	// URL prefix for relative request addresses in this module.
	URLPrefix string `json:"urlPrefix,omitempty"`
	// Items is a flat list; an item belongs to the folder named by ParentID
	// (empty means the module root).
	Items []Item `json:"items"`
}

// Item kinds.
const (
	KindFolder  = "folder"
	KindRequest = "request"
)

// Item is a folder or a request inside a module.
type Item struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	ParentID string `json:"parentId,omitempty"`
	Name     string `json:"name"`
	// Auth configures a folder's authentication: AuthInherit uses the parent
	// folder or module, another type overrides it for the folder's requests.
	Auth *Auth `json:"auth,omitempty"`
	// URLPrefix selects the URL prefix variable for a folder or interface:
	// URLPrefixInherit follows the parent, URLPrefixNone disables it, and a
	// variable name overrides it.
	URLPrefix string   `json:"urlPrefix,omitempty"`
	Request   *Request `json:"request,omitempty"`
	// Cases are saved variations of this request (Apifox-style 接口用例): each
	// keeps a full snapshot of the URL, parameters, headers, body, auth and
	// operations so different parameter sets can be applied with one click.
	Cases []Case `json:"cases,omitempty"`
}

// Case is one saved request variation belonging to a request item.
type Case struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Request Request `json:"request"`
}

// FindCase looks up a case of this item by ID.
func (it *Item) FindCase(id string) *Case {
	if it == nil {
		return nil
	}
	for i := range it.Cases {
		if it.Cases[i].ID == id {
			return &it.Cases[i]
		}
	}
	return nil
}

// CloneRequest returns a deep copy of a request, so editing the working
// request or a saved case never changes the other.
func CloneRequest(in Request) Request {
	out := in
	out.Params = append([]KV(nil), in.Params...)
	out.PathParams = append([]KV(nil), in.PathParams...)
	out.Headers = append([]KV(nil), in.Headers...)
	out.Body = in.Body
	out.Body.Form = append([]KV(nil), in.Body.Form...)
	out.PreOps = make([]PreOperation, len(in.PreOps))
	for i := range in.PreOps {
		out.PreOps[i] = in.PreOps[i]
		out.PreOps[i].Vars = append([]KV(nil), in.PreOps[i].Vars...)
	}
	out.PostOps = append([]PostOperation(nil), in.PostOps...)
	if in.Settings != nil {
		settings := *in.Settings
		out.Settings = &settings
	}
	return out
}

// Request describes one HTTP request.
type Request struct {
	Method string `json:"method"`
	URL    string `json:"url"`
	Params []KV   `json:"params,omitempty"`
	// PathParams are the values for {{name}} placeholders in the URL path.
	PathParams []KV `json:"pathParams,omitempty"`
	Headers    []KV `json:"headers,omitempty"`
	Body       Body `json:"body"`
	Auth       Auth `json:"auth"`
	// PreOps run before the request is sent; PostOps run after the response.
	PreOps  []PreOperation  `json:"preOps,omitempty"`
	PostOps []PostOperation `json:"postOps,omitempty"`
	// Settings overrides the application's transport defaults for this
	// request; nil inherits every value.
	Settings *RequestSettings `json:"settings,omitempty"`
	// Protocol selects the request kind: empty or "http" for a normal HTTP
	// request, "sse" for a Server-Sent Events stream and "websocket" for a
	// long-lived WebSocket connection.
	Protocol string `json:"protocol,omitempty"`
}

// Request protocols.
const (
	ProtocolHTTP      = "http"
	ProtocolSSE       = "sse"
	ProtocolWebSocket = "websocket"
)

// RequestProtocol returns the normalized protocol of the request.
func (r *Request) RequestProtocol() string {
	if r == nil {
		return ProtocolHTTP
	}
	switch r.Protocol {
	case ProtocolSSE, ProtocolWebSocket:
		return r.Protocol
	default:
		return ProtocolHTTP
	}
}

// Three-state values for per-request options that inherit the global setting.
const (
	OptionInherit = ""
	OptionOn      = "on"
	OptionOff     = "off"
)

// RequestSettings are per-request overrides of the send settings. Empty or
// zero fields inherit the application settings.
type RequestSettings struct {
	// TimeoutMs bounds the whole send in milliseconds; 0 inherits
	// Settings.TimeoutSeconds.
	TimeoutMs int `json:"timeoutMs,omitempty"`
	// FollowRedirects is "", "on" or "off".
	FollowRedirects string `json:"followRedirects,omitempty"`
	// VerifyTLS is "", "on" or "off" (off skips certificate verification).
	VerifyTLS string `json:"verifyTls,omitempty"`
	// ProxyURL overrides the proxy: empty inherits the global proxy switch,
	// "direct" or "none" bypasses any proxy, otherwise an http(s) proxy URL.
	ProxyURL string `json:"proxyUrl,omitempty"`
	// NoProxy lists hosts that bypass ProxyURL, separated by commas, "*" for all.
	NoProxy string `json:"noProxy,omitempty"`
	// CookieSession shares cookies between sends in memory.
	CookieSession bool `json:"cookieSession,omitempty"`
}

// Options returns the request's settings, or the inheriting zero value.
func (r *Request) Options() RequestSettings {
	if r == nil || r.Settings == nil {
		return RequestSettings{}
	}
	return *r.Settings
}

// EnsureOptions returns the request's settings, allocating them when missing.
func (r *Request) EnsureOptions() *RequestSettings {
	if r.Settings == nil {
		r.Settings = &RequestSettings{}
	}
	return r.Settings
}

// Pre-operation kinds (Apifox-like 前置操作).
const (
	PreOpScript = "script" // JavaScript with the pm API
	PreOpSetVar = "setVar" // set temporary runtime variables
)

// PreOperation is one step executed before sending the request.
type PreOperation struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	Name    string `json:"name,omitempty"`
	Script  string `json:"script,omitempty"`
	Vars    []KV   `json:"vars,omitempty"`
}

// Post-operation kinds (Apifox-like 后置操作).
const (
	PostOpAssert  = "assert"
	PostOpExtract = "extract"
	PostOpScript  = "script"
)

// PostOperation is one step executed after the response arrives: an assertion,
// a variable extraction, or a JavaScript script with pm.response / pm.test.
type PostOperation struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	Name    string `json:"name,omitempty"`

	// Extract
	Source     string `json:"source,omitempty"`     // json, header, status, regex
	Expression string `json:"expression,omitempty"` // JSON path, header name or regular expression
	VarName    string `json:"varName,omitempty"`
	Scope      string `json:"scope,omitempty"` // environment, globals, temporary

	// Assert
	Subject  string `json:"subject,omitempty"`  // status, json, header, body, responseTime
	Operator string `json:"operator,omitempty"` // equals, notEquals, contains, notContains, exists, notExists, lessThan, greaterThan
	Expected string `json:"expected,omitempty"`

	// Script
	Script string `json:"script,omitempty"`
}

// Parameter value types, following Apifox's parameter types.
const (
	ParamString  = "string"
	ParamInteger = "integer"
	ParamNumber  = "number"
	ParamBoolean = "boolean"
	ParamObject  = "object"
	ParamArray   = "array"
)

// KV is one key/value row with an enabled toggle and a secret flag.
type KV struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	Value   string `json:"value,omitempty"`
	Type    string `json:"type,omitempty"` // string, integer, number, boolean, object, array; empty = string
	Enabled bool   `json:"enabled"`
	Secret  bool   `json:"secret,omitempty"`
	IsFile  bool   `json:"isFile,omitempty"` // form-data row whose value is a local file path
}

// TypeName returns the parameter type, treating an empty type as string.
func (kv KV) TypeName() string {
	if kv.Type == "" {
		return ParamString
	}
	return kv.Type
}

// Body types.
const (
	BodyNone      = "none"
	BodyJSON      = "json"
	BodyText      = "text"
	BodyXML       = "xml"
	BodyHTML      = "html"
	BodyForm      = "urlencoded"
	BodyMultipart = "formdata"
	BodyBinary    = "binary"
	BodyGraphQL   = "graphql"
)

// Body is the request body.
type Body struct {
	Type string `json:"type"`
	Raw  string `json:"raw,omitempty"`
	Form []KV   `json:"form,omitempty"`
	File string `json:"file,omitempty"`
	// GraphQL edits (Body.Type == BodyGraphQL).
	Query     string `json:"query,omitempty"`
	Variables string `json:"variables,omitempty"`
	// DisabledJSON lists JSON Pointers (RFC 6901) of body fields the user
	// unchecked in the structure view; they are left out when the request is
	// sent. Raw keeps the document as written.
	DisabledJSON []string `json:"disabledJson,omitempty"`
}

// Auth types.
const (
	AuthInherit = "inherit" // use the parent folder's or module's auth
	AuthNone    = "none"
	AuthBearer  = "bearer"
	AuthBasic   = "basic"
	AuthAPIKey  = "apikey"
)

// Auth is the request authentication.
type Auth struct {
	Type           string `json:"type"`
	Token          string `json:"token,omitempty"`
	TokenSecret    bool   `json:"tokenSecret,omitempty"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	PasswordSecret bool   `json:"passwordSecret,omitempty"`
	Key            string `json:"key,omitempty"`   // API key name
	Value          string `json:"value,omitempty"` // API key value
	ValueSecret    bool   `json:"valueSecret,omitempty"`
	In             string `json:"in,omitempty"` // header | query
}

// Var is one variable of an environment or the global scope.
type Var struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	Value   string `json:"value,omitempty"`
	Enabled bool   `json:"enabled"`
	Secret  bool   `json:"secret,omitempty"`
}

// Environment is one named set of variables.
type Environment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Vars []Var  `json:"vars"`
}

// HistoryEntry is one sent request summary. Response bodies are not stored.
type HistoryEntry struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	Method     string    `json:"method"`
	URL        string    `json:"url"`
	Status     int       `json:"status"`
	DurationMs int64     `json:"durationMs"`
	Error      string    `json:"error,omitempty"`
}

// Theme settings.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Settings are the application's persisted preferences.
type Settings struct {
	Theme           string `json:"theme"`
	TimeoutSeconds  int    `json:"timeoutSeconds"`
	UserAgent       string `json:"userAgent"`
	FollowRedirects bool   `json:"followRedirects"`
	SkipTLSVerify   bool   `json:"skipTlsVerify"`
	UseSystemProxy  bool   `json:"useSystemProxy"`
	HistoryLimit    int    `json:"historyLimit"`
	// UndoSteps is how many undo steps are kept (default 20).
	UndoSteps int `json:"undoSteps,omitempty"`
	// ErrorInfoEnabled shows a copyable error-info query link under a 500
	// response whose body carries an id.
	ErrorInfoEnabled bool `json:"errorInfoEnabled"`
	// ErrorInfoPath sits between the request's origin and the error id,
	// e.g. "/error-info/query?id=".
	ErrorInfoPath string `json:"errorInfoPath,omitempty"`
}

// DefaultSettings returns the built-in defaults.
func DefaultSettings() Settings {
	return Settings{
		Theme:            ThemeSystem,
		TimeoutSeconds:   30,
		UserAgent:        "VivaAPI/1.0",
		FollowRedirects:  true,
		SkipTLSVerify:    false,
		UseSystemProxy:   false,
		HistoryLimit:     500,
		UndoSteps:        20,
		ErrorInfoEnabled: false,
		ErrorInfoPath:    "/error-info/query?id=",
	}
}

// Normalize fills in missing or out-of-range settings.
func (s *Settings) Normalize() {
	d := DefaultSettings()
	if s.Theme != ThemeSystem && s.Theme != ThemeLight && s.Theme != ThemeDark {
		s.Theme = d.Theme
	}
	if s.TimeoutSeconds < 1 {
		s.TimeoutSeconds = d.TimeoutSeconds
	}
	if s.HistoryLimit < 1 {
		s.HistoryLimit = d.HistoryLimit
	}
	if s.UndoSteps < 1 {
		s.UndoSteps = d.UndoSteps
	}
	if s.UndoSteps > 200 {
		s.UndoSteps = 200
	}
	if s.UserAgent == "" {
		s.UserAgent = d.UserAgent
	}
	if s.ErrorInfoPath == "" {
		s.ErrorInfoPath = d.ErrorInfoPath
	}
}

// Normalize repairs settings, migrates version 1 workspaces into the default
// project, and fixes the active project and module selections.
func (w *Workspace) Normalize() {
	oldVersion := w.Version
	w.Settings.Normalize()
	if len(w.Projects) == 0 {
		name := "默认项目"
		mods := w.Modules
		w.Projects = []Project{{ID: NewID("prj"), Name: name, Modules: mods}}
	}
	w.Modules = nil
	for i := range w.Projects {
		if w.Projects[i].ID == "" {
			w.Projects[i].ID = NewID("prj")
		}
		if w.Projects[i].Name == "" {
			w.Projects[i].Name = "未命名项目"
		}
		for mi := range w.Projects[i].Modules {
			normalizeModule(&w.Projects[i].Modules[mi], oldVersion)
		}
		if q := w.Projects[i].Quick; q != nil {
			// A hand-edited or older bench may miss its ID or name; keep it
			// addressable. Its ID never clashes with a module of the project.
			if q.ID == "" {
				q.ID = NewID("mod")
			}
			if q.Name == "" {
				q.Name = QuickModuleName
			}
			for mi := range w.Projects[i].Modules {
				if w.Projects[i].Modules[mi].ID == q.ID {
					q.ID = NewID("mod")
					break
				}
			}
			normalizeModule(q, oldVersion)
		}
	}
	if w.FindProject(w.ActiveProjectID) == nil {
		w.ActiveProjectID = w.Projects[0].ID
	}
	// Migrate legacy workspace-level tabs into the project that owns each request.
	if len(w.OpenTabs) > 0 || w.ActiveTab != "" {
		for _, id := range w.OpenTabs {
			for pi := range w.Projects {
				if requestInProject(&w.Projects[pi], id) {
					w.Projects[pi].OpenTabs = appendUnique(w.Projects[pi].OpenTabs, id)
					break
				}
			}
		}
		if w.ActiveTab != "" {
			for pi := range w.Projects {
				for _, id := range w.Projects[pi].OpenTabs {
					if id == w.ActiveTab {
						w.Projects[pi].ActiveTab = id
						break
					}
				}
			}
		}
		w.OpenTabs = nil
		w.ActiveTab = ""
	}
	// Migrate each project's old request-ID tabs into tab instances, then keep
	// only tabs whose interface (and case) still exists.
	for pi := range w.Projects {
		p := &w.Projects[pi]
		if len(p.Tabs) == 0 && len(p.OpenTabs) > 0 {
			for _, id := range p.OpenTabs {
				if requestInProject(p, id) {
					p.Tabs = append(p.Tabs, Tab{ID: id, ItemID: id})
				}
			}
		}
		p.OpenTabs = nil
		kept := p.Tabs[:0]
		seen := map[string]bool{}
		for _, tab := range p.Tabs {
			it := requestItemInProject(p, tab.ItemID)
			if it == nil {
				continue
			}
			if tab.CaseID != "" && it.FindCase(tab.CaseID) == nil {
				continue
			}
			if tab.ID == "" || seen[tab.ID] {
				tab.ID = NewID("tab")
			}
			seen[tab.ID] = true
			kept = append(kept, tab)
		}
		p.Tabs = kept
		activeOK := false
		for i := range p.Tabs {
			if p.Tabs[i].ID == p.ActiveTab {
				activeOK = true
				break
			}
		}
		if !activeOK {
			p.ActiveTab = ""
			if len(p.Tabs) > 0 {
				p.ActiveTab = p.Tabs[0].ID
			}
		}
	}
	w.EnsureActiveModule()
	w.Version = Version
}

// normalizeModule repairs one module's auth, items, cases and path params so a
// workspace written by an older version loads whole.
func normalizeModule(mod *Module, oldVersion int) {
	if mod.Auth.Type == "" {
		mod.Auth.Type = AuthNone
	}
	for ii := range mod.Items {
		it := &mod.Items[ii]
		switch it.Kind {
		case KindFolder:
			if it.Auth == nil {
				it.Auth = &Auth{Type: AuthInherit}
			} else if it.Auth.Type == "" {
				it.Auth.Type = AuthInherit
			}
		case KindRequest:
			if it.Request != nil {
				// Authentication inherits by default (from folder chain or
				// module). Workspaces written before version 3 stored the
				// old default "none"; migrate those to inherit as well.
				if it.Request.Auth.Type == "" || (oldVersion < 3 && it.Request.Auth.Type == AuthNone) {
					it.Request.Auth.Type = AuthInherit
				}
				// Older workspaces did not store path parameters; pick
				// them up from the {{name}} placeholders in the path.
				ParseURLIntoPathParams(it.Request)
			}
			for ci := range it.Cases {
				cs := &it.Cases[ci]
				if cs.ID == "" {
					cs.ID = NewID("case")
				}
				if cs.Name == "" {
					cs.Name = "用例"
				}
				if cs.Request.Auth.Type == "" {
					cs.Request.Auth.Type = AuthInherit
				}
				if cs.Request.Body.Type == "" {
					cs.Request.Body.Type = BodyNone
				}
				ParseURLIntoPathParams(&cs.Request)
			}
		}
	}
}

func appendUnique(list []string, id string) []string {
	for _, existing := range list {
		if existing == id {
			return list
		}
	}
	return append(list, id)
}

func requestInProject(p *Project, requestID string) bool {
	return requestItemInProject(p, requestID) != nil
}

func requestItemInProject(p *Project, requestID string) *Item {
	for _, mod := range p.ModulesWithQuick() {
		for ii := range mod.Items {
			it := &mod.Items[ii]
			if it.Kind == KindRequest && it.ID == requestID {
				return it
			}
		}
	}
	return nil
}

// New returns a fresh workspace seeded with the sample project and module.
func New() *Workspace {
	ws := &Workspace{Version: Version, Settings: DefaultSettings()}
	seedSample(ws)
	ws.Normalize()
	return ws
}

func seedSample(ws *Workspace) {
	mod := Module{ID: NewID("mod"), Name: "示例", Auth: Auth{Type: AuthNone}}
	get := Item{
		Kind: KindRequest, ID: NewID("req"), Name: "GET 示例",
		Request: &Request{
			Method: "GET",
			URL:    "https://httpbin.org/get",
			Params: []KV{{ID: NewID("kv"), Key: "a", Value: "1", Enabled: false}},
			Body:   Body{Type: BodyNone},
			Auth:   Auth{Type: AuthInherit},
		},
	}
	post := Item{
		Kind: KindRequest, ID: NewID("req"), Name: "POST 示例",
		Request: &Request{
			Method:  "POST",
			URL:     "https://httpbin.org/post",
			Headers: []KV{{ID: NewID("kv"), Key: "Content-Type", Value: "application/json", Enabled: true}},
			Body:    Body{Type: BodyJSON, Raw: "{\n  \"name\": \"VivaAPI\",\n  \"ok\": true\n}"},
			Auth:    Auth{Type: AuthInherit},
		},
	}
	mod.Items = []Item{get, post}
	proj := Project{ID: NewID("prj"), Name: "默认项目", Modules: []Module{mod}, Tabs: []Tab{{ID: get.ID, ItemID: get.ID}}, ActiveTab: get.ID}
	ws.Projects = []Project{proj}
	ws.ActiveProjectID = proj.ID
	ws.ActiveModuleID = mod.ID
	env := Environment{ID: NewID("env"), Name: "默认环境", Vars: []Var{
		{ID: NewID("var"), Key: "baseUrl", Value: "https://httpbin.org", Enabled: true},
	}}
	ws.Environments = []Environment{env}
	ws.ActiveEnvID = env.ID
}

// FindProject returns the project with the given ID.
func (w *Workspace) FindProject(id string) *Project {
	if id == "" {
		return nil
	}
	for i := range w.Projects {
		if w.Projects[i].ID == id {
			return &w.Projects[i]
		}
	}
	return nil
}

// ActiveProject returns the currently selected project, or nil.
func (w *Workspace) ActiveProject() *Project {
	if p := w.FindProject(w.ActiveProjectID); p != nil {
		return p
	}
	if len(w.Projects) > 0 {
		return &w.Projects[0]
	}
	return nil
}

// AddProject appends an empty project.
func (w *Workspace) AddProject(name string) *Project {
	w.Projects = append(w.Projects, Project{ID: NewID("prj"), Name: name, Modules: []Module{}})
	p := &w.Projects[len(w.Projects)-1]
	if w.ActiveProjectID == "" {
		w.ActiveProjectID = p.ID
	}
	return p
}

// RemoveProject deletes a project, closing tabs of its requests. The last
// project is never removed: it is kept so a workspace always has one.
func (w *Workspace) RemoveProject(id string) bool {
	if len(w.Projects) <= 1 {
		return false
	}
	for i := range w.Projects {
		if w.Projects[i].ID == id {
			w.Projects = append(w.Projects[:i], w.Projects[i+1:]...)
			if w.ActiveProjectID == id {
				w.ActiveProjectID = ""
				if len(w.Projects) > 0 {
					w.ActiveProjectID = w.Projects[0].ID
				}
				w.ActiveModuleID = ""
			}
			w.EnsureActiveModule()
			return true
		}
	}
	return false
}

// MoveProject swaps a project with its previous or next sibling.
func (w *Workspace) MoveProject(id string, dir int) bool {
	idx := -1
	for i := range w.Projects {
		if w.Projects[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	other := idx + dir
	if other < 0 || other >= len(w.Projects) {
		return false
	}
	w.Projects[idx], w.Projects[other] = w.Projects[other], w.Projects[idx]
	return true
}

// FindModule returns the module with the given ID in any project. The quick
// bench of a project answers too: it behaves as a module while it is open.
func (w *Workspace) FindModule(id string) *Module {
	if id == "" {
		return nil
	}
	for pi := range w.Projects {
		if mod := w.Projects[pi].ModuleByID(id); mod != nil {
			return mod
		}
	}
	return nil
}

// ProjectOfModule returns the project that owns a module or a quick bench.
func (w *Workspace) ProjectOfModule(moduleID string) *Project {
	if moduleID == "" {
		return nil
	}
	for pi := range w.Projects {
		if w.Projects[pi].ModuleByID(moduleID) != nil {
			return &w.Projects[pi]
		}
	}
	return nil
}

// IsQuickModule reports whether moduleID names the quick bench of a project.
func (w *Workspace) IsQuickModule(moduleID string) bool {
	if moduleID == "" {
		return false
	}
	for pi := range w.Projects {
		if q := w.Projects[pi].Quick; q != nil && q.ID == moduleID {
			return true
		}
	}
	return false
}

// EnsureActiveModule picks the first module of the active project when none is
// selected or the selected one no longer exists there. The quick bench counts
// as a selection of the active project while it is open.
func (w *Workspace) EnsureActiveModule() {
	p := w.ActiveProject()
	if p == nil {
		w.ActiveModuleID = ""
		return
	}
	if p.ModuleByID(w.ActiveModuleID) != nil {
		return
	}
	w.ActiveModuleID = ""
	if len(p.Modules) > 0 {
		w.ActiveModuleID = p.Modules[0].ID
	}
}

// ActiveModule returns the currently selected module of the active project;
// while the quick bench is open it is that bench.
func (w *Workspace) ActiveModule() *Module {
	p := w.ActiveProject()
	if p == nil || w.ActiveModuleID == "" {
		return nil
	}
	return p.ModuleByID(w.ActiveModuleID)
}

// FindRequest returns the request item with the given ID across all projects,
// the quick benches included.
func (w *Workspace) FindRequest(id string) *Item {
	for pi := range w.Projects {
		for _, mod := range w.Projects[pi].ModulesWithQuick() {
			items := mod.Items
			for i := range items {
				if items[i].Kind == KindRequest && items[i].ID == id {
					return &items[i]
				}
			}
		}
	}
	return nil
}

// FindItem returns any item (folder or request) with the given ID and its
// module; a quick bench item answers with the bench as its module.
func (w *Workspace) FindItem(id string) (*Module, *Item) {
	for pi := range w.Projects {
		for _, mod := range w.Projects[pi].ModulesWithQuick() {
			if it := mod.FindItem(id); it != nil {
				return mod, it
			}
		}
	}
	return nil, nil
}

// AddModule appends an empty module to the active project.
func (w *Workspace) AddModule(name string) *Module {
	p := w.ActiveProject()
	if p == nil {
		p = w.AddProject("默认项目")
		w.ActiveProjectID = p.ID
	}
	p.Modules = append(p.Modules, Module{ID: NewID("mod"), Name: name, Auth: Auth{Type: AuthNone}})
	m := &p.Modules[len(p.Modules)-1]
	if w.ActiveModuleID == "" {
		w.ActiveModuleID = m.ID
	}
	return m
}

// RemoveModule deletes a module (from whichever project holds it) and any open
// tabs that point into it.
func (w *Workspace) RemoveModule(id string) bool {
	for pi := range w.Projects {
		mods := w.Projects[pi].Modules
		for mi := range mods {
			if mods[mi].ID != id {
				continue
			}
			for _, it := range mods[mi].Items {
				if it.Kind == KindRequest {
					w.CloseTab(it.ID)
				}
			}
			proj := &w.Projects[pi]
			proj.Modules = append(proj.Modules[:mi], proj.Modules[mi+1:]...)
			w.EnsureActiveModule()
			return true
		}
	}
	return false
}

// MoveModule swaps a module with its previous or next sibling (dir = -1 or +1)
// inside the project that holds it.
func (w *Workspace) MoveModule(id string, dir int) bool {
	for pi := range w.Projects {
		mods := w.Projects[pi].Modules
		idx := -1
		for i := range mods {
			if mods[i].ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue
		}
		other := idx + dir
		if other < 0 || other >= len(mods) {
			return false
		}
		mods[idx], mods[other] = mods[other], mods[idx]
		return true
	}
	return false
}

// MoveModuleTo moves srcID before or after dstID inside the same project.
func (w *Workspace) MoveModuleTo(srcID, dstID string, after bool) bool {
	for pi := range w.Projects {
		mods := w.Projects[pi].Modules
		srcIdx, dstIdx := -1, -1
		for i := range mods {
			if mods[i].ID == srcID {
				srcIdx = i
			}
			if mods[i].ID == dstID {
				dstIdx = i
			}
		}
		if srcIdx < 0 {
			continue
		}
		if dstIdx < 0 || srcIdx == dstIdx {
			return false
		}
		item := mods[srcIdx]
		rest := make([]Module, 0, len(mods)-1)
		for i := range mods {
			if i != srcIdx {
				rest = append(rest, mods[i])
			}
		}
		insertAt := -1
		for i := range rest {
			if rest[i].ID == dstID {
				insertAt = i
				break
			}
		}
		if insertAt < 0 {
			return false
		}
		if after {
			insertAt++
		}
		out := make([]Module, 0, len(mods))
		out = append(out, rest[:insertAt]...)
		out = append(out, item)
		out = append(out, rest[insertAt:]...)
		w.Projects[pi].Modules = out
		return true
	}
	return false
}

// AddFolder appends a folder inside parentID (empty = module root).
func (w *Workspace) AddFolder(moduleID, parentID, name string) *Item {
	m := w.FindModule(moduleID)
	if m == nil {
		return nil
	}
	if parentID != "" && !m.isFolder(parentID) {
		parentID = ""
	}
	m.Items = append(m.Items, Item{Kind: KindFolder, ID: NewID("fld"), ParentID: parentID, Name: name, Auth: &Auth{Type: AuthInherit}})
	return &m.Items[len(m.Items)-1]
}

// AddRequest appends a new request inside parentID (empty = module root).
func (w *Workspace) AddRequest(moduleID, parentID, name string) *Item {
	m := w.FindModule(moduleID)
	if m == nil {
		return nil
	}
	if parentID != "" && !m.isFolder(parentID) {
		parentID = ""
	}
	m.Items = append(m.Items, Item{
		Kind: KindRequest, ID: NewID("req"), ParentID: parentID, Name: name,
		Request: &Request{Method: "GET", URL: "https://", Body: Body{Type: BodyNone}, Auth: Auth{Type: AuthInherit}},
	})
	return &m.Items[len(m.Items)-1]
}

func (m *Module) isFolder(id string) bool {
	for i := range m.Items {
		if m.Items[i].ID == id && m.Items[i].Kind == KindFolder {
			return true
		}
	}
	return false
}

// FindItem looks up an item inside the module.
func (m *Module) FindItem(id string) *Item {
	if m == nil {
		return nil
	}
	for i := range m.Items {
		if m.Items[i].ID == id {
			return &m.Items[i]
		}
	}
	return nil
}

// Children returns the direct children of parentID in slice order.
func (m *Module) Children(parentID string) []*Item {
	if m == nil {
		return nil
	}
	var out []*Item
	for i := range m.Items {
		if m.Items[i].ParentID == parentID {
			out = append(out, &m.Items[i])
		}
	}
	return out
}

// RemoveItem deletes an item and, for a folder, everything inside it. Requests
// that were open in tabs are closed.
func (w *Workspace) RemoveItem(moduleID, itemID string) bool {
	m := w.FindModule(moduleID)
	if m == nil {
		return false
	}
	victims := map[string]bool{itemID: true}
	for changed := true; changed; {
		changed = false
		for _, it := range m.Items {
			if victims[it.ParentID] && !victims[it.ID] {
				victims[it.ID] = true
				changed = true
			}
		}
	}
	kept := m.Items[:0]
	removed := false
	for _, it := range m.Items {
		if victims[it.ID] {
			removed = true
			if it.Kind == KindRequest {
				w.CloseTab(it.ID)
			}
			continue
		}
		kept = append(kept, it)
	}
	m.Items = kept
	return removed
}

// MoveItem swaps an item with its previous or next sibling (dir = -1 or +1).
func (m *Module) MoveItem(itemID string, dir int) bool {
	var siblings []int
	parent := ""
	for i := range m.Items {
		if m.Items[i].ID == itemID {
			parent = m.Items[i].ParentID
			break
		}
	}
	for i := range m.Items {
		if m.Items[i].ParentID == parent {
			siblings = append(siblings, i)
		}
	}
	pos := -1
	for k, idx := range siblings {
		if m.Items[idx].ID == itemID {
			pos = k
			break
		}
	}
	if pos < 0 {
		return false
	}
	other := pos + dir
	if other < 0 || other >= len(siblings) {
		return false
	}
	a, b := siblings[pos], siblings[other]
	m.Items[a], m.Items[b] = m.Items[b], m.Items[a]
	return true
}

func (w *Workspace) projectForRequest(requestID string) *Project {
	target := w.ActiveProject()
	for pi := range w.Projects {
		if requestInProject(&w.Projects[pi], requestID) {
			target = &w.Projects[pi]
			break
		}
	}
	return target
}

// OpenTab opens (or focuses) the interface tab of a request in the project
// that owns it. Opening extra instances of the same interface uses OpenNewTab.
func (w *Workspace) OpenTab(requestID string) *Tab {
	target := w.projectForRequest(requestID)
	if target == nil {
		return nil
	}
	if existing := target.FindTabFor(requestID, ""); existing != nil {
		target.ActiveTab = existing.ID
		return existing
	}
	id := requestID
	if target.FindTab(id) != nil {
		id = NewID("tab")
	}
	target.Tabs = append(target.Tabs, Tab{ID: id, ItemID: requestID})
	target.ActiveTab = id
	return &target.Tabs[len(target.Tabs)-1]
}

// ActivateTab makes the tab with this instance ID the active tab.
func (w *Workspace) ActivateTab(tabID string) bool {
	p := w.ActiveProject()
	if p == nil || p.FindTab(tabID) == nil {
		return false
	}
	p.ActiveTab = tabID
	return true
}

// OpenNewTab always opens a new unpinned tab instance for an interface
// (caseID empty) or a saved case, so the same target can be opened several times.
func (w *Workspace) OpenNewTab(requestID, caseID string) *Tab {
	target := w.projectForRequest(requestID)
	if target == nil {
		return nil
	}
	target.Tabs = append(target.Tabs, Tab{ID: NewID("tab"), ItemID: requestID, CaseID: caseID})
	target.ActiveTab = target.Tabs[len(target.Tabs)-1].ID
	return &target.Tabs[len(target.Tabs)-1]
}

// OpenCaseTab focuses an existing tab for this case or opens a new one.
func (w *Workspace) OpenCaseTab(requestID, caseID string) *Tab {
	target := w.projectForRequest(requestID)
	if target == nil {
		return nil
	}
	if existing := target.FindTabFor(requestID, caseID); existing != nil {
		target.ActiveTab = existing.ID
		return existing
	}
	return w.OpenNewTab(requestID, caseID)
}

// CloseTab force-closes every tab of a request (used when the request is
// deleted). User-initiated closes go through CloseTabByID and respect pins.
func (w *Workspace) CloseTab(requestID string) {
	for pi := range w.Projects {
		p := &w.Projects[pi]
		removed := p.pruneTabs(func(t Tab) bool { return t.ItemID == requestID })
		if removed > 0 {
			return
		}
	}
}

// CloseTabByID closes one tab unless it is pinned.
func (w *Workspace) CloseTabByID(tabID string) bool {
	p := w.ActiveProject()
	if p == nil {
		return false
	}
	t := p.FindTab(tabID)
	if t == nil || t.Pinned {
		return false
	}
	p.pruneTabs(func(x Tab) bool { return x.ID == tabID })
	return true
}

// SetTabPinned pins or unpins a tab of the active project.
func (w *Workspace) SetTabPinned(tabID string, pinned bool) bool {
	p := w.ActiveProject()
	if p == nil {
		return false
	}
	t := p.FindTab(tabID)
	if t == nil {
		return false
	}
	t.Pinned = pinned
	return true
}

// CloseOtherTabs closes every unpinned tab other than tabID.
func (w *Workspace) CloseOtherTabs(tabID string) int {
	p := w.ActiveProject()
	if p == nil {
		return 0
	}
	return p.pruneTabs(func(t Tab) bool { return t.ID != tabID && !t.Pinned })
}

// CloseTabsLeft closes every unpinned tab left of tabID.
func (w *Workspace) CloseTabsLeft(tabID string) int {
	p := w.ActiveProject()
	if p == nil {
		return 0
	}
	idx := -1
	for i := range p.Tabs {
		if p.Tabs[i].ID == tabID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return 0
	}
	return p.pruneTabs(func(t Tab) bool {
		for i := 0; i < idx; i++ {
			if p.Tabs[i].ID == t.ID {
				return !t.Pinned
			}
		}
		return false
	})
}

// CloseTabsRight closes every unpinned tab right of tabID.
func (w *Workspace) CloseTabsRight(tabID string) int {
	p := w.ActiveProject()
	if p == nil {
		return 0
	}
	idx := -1
	for i := range p.Tabs {
		if p.Tabs[i].ID == tabID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return 0
	}
	return p.pruneTabs(func(t Tab) bool {
		for i := idx + 1; i < len(p.Tabs); i++ {
			if p.Tabs[i].ID == t.ID {
				return !t.Pinned
			}
		}
		return false
	})
}

// CloseUnpinnedTabs closes every unpinned tab of the active project.
func (w *Workspace) CloseUnpinnedTabs() int {
	p := w.ActiveProject()
	if p == nil {
		return 0
	}
	return p.pruneTabs(func(t Tab) bool { return !t.Pinned })
}

// CloseTabsForCase force-closes tabs showing a deleted case.
func (w *Workspace) CloseTabsForCase(itemID, caseID string) int {
	for pi := range w.Projects {
		p := &w.Projects[pi]
		n := p.pruneTabs(func(t Tab) bool { return t.ItemID == itemID && t.CaseID == caseID })
		if n > 0 {
			return n
		}
	}
	return 0
}

// pruneTabs removes tabs matching remove and repairs the active tab selection.
func (p *Project) pruneTabs(remove func(Tab) bool) int {
	oldActiveIdx := -1
	for i := range p.Tabs {
		if p.Tabs[i].ID == p.ActiveTab {
			oldActiveIdx = i
			break
		}
	}
	kept := p.Tabs[:0]
	removed := 0
	for _, t := range p.Tabs {
		if remove(t) {
			removed++
			continue
		}
		kept = append(kept, t)
	}
	p.Tabs = kept
	if removed == 0 {
		return 0
	}
	if p.FindTab(p.ActiveTab) == nil {
		p.ActiveTab = ""
		if len(p.Tabs) > 0 {
			if oldActiveIdx < 0 {
				oldActiveIdx = 0
			}
			if oldActiveIdx >= len(p.Tabs) {
				oldActiveIdx = len(p.Tabs) - 1
			}
			p.ActiveTab = p.Tabs[oldActiveIdx].ID
		}
	}
	return removed
}

// TabList returns the open tab instances of the active project.
func (w *Workspace) TabList() []Tab {
	if p := w.ActiveProject(); p != nil {
		out := make([]Tab, len(p.Tabs))
		copy(out, p.Tabs)
		return out
	}
	return nil
}

// Tabs returns the request IDs shown by the open tabs of the active project,
// one entry per tab instance, for callers that work with request IDs.
func (w *Workspace) Tabs() []string {
	if p := w.ActiveProject(); p != nil {
		out := make([]string, 0, len(p.Tabs))
		for i := range p.Tabs {
			out = append(out, p.Tabs[i].ItemID)
		}
		return out
	}
	return nil
}

// ActiveTab returns the active tab instance of the active project, or nil.
func (w *Workspace) CurrentTab() *Tab {
	p := w.ActiveProject()
	if p == nil || p.ActiveTab == "" {
		return nil
	}
	return p.FindTab(p.ActiveTab)
}

// ActiveTabKey returns the active tab instance ID.
func (w *Workspace) ActiveTabKey() string {
	if p := w.ActiveProject(); p != nil {
		return p.ActiveTab
	}
	return ""
}

// ActiveTabID returns the request item ID of the active tab, or "".
func (w *Workspace) ActiveTabID() string {
	if t := w.CurrentTab(); t != nil {
		return t.ItemID
	}
	return ""
}

// ActiveCaseID returns the case ID of the active tab, or "" for an interface tab.
func (w *Workspace) ActiveCaseID() string {
	if t := w.CurrentTab(); t != nil {
		return t.CaseID
	}
	return ""
}

// ActiveRequest returns the request item of the active tab, or nil.
func (w *Workspace) ActiveRequest() *Item {
	if itemID := w.ActiveTabID(); itemID != "" {
		return w.FindRequest(itemID)
	}
	return nil
}

// AddHistory prepends an entry and trims to the configured limit.
func (w *Workspace) AddHistory(e HistoryEntry) {
	if e.ID == "" {
		e.ID = NewID("his")
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	w.History = append([]HistoryEntry{e}, w.History...)
	limit := w.Settings.HistoryLimit
	if limit < 1 {
		limit = DefaultSettings().HistoryLimit
	}
	if len(w.History) > limit {
		w.History = w.History[:limit]
	}
}

// ActiveEnvironment returns the selected environment, or nil.
func (w *Workspace) ActiveEnvironment() *Environment {
	if w.ActiveEnvID == "" {
		return nil
	}
	for i := range w.Environments {
		if w.Environments[i].ID == w.ActiveEnvID {
			return &w.Environments[i]
		}
	}
	return nil
}

// FindEnvironment returns the environment with the given ID.
func (w *Workspace) FindEnvironment(id string) *Environment {
	for i := range w.Environments {
		if w.Environments[i].ID == id {
			return &w.Environments[i]
		}
	}
	return nil
}

func authIsExplicit(t string) bool {
	return t != "" && t != AuthInherit
}

// URL prefix settings for folders and interfaces.
const (
	URLPrefixInherit = "inherit"
	URLPrefixNone    = "none"
)

// EffectiveURLPrefix resolves the base URL variable used as the prefix of a
// relative request address, following the item, its parent folders and the
// module. It returns the variable name (empty when no prefix is used) and
// where the setting came from.
func (m *Module) EffectiveURLPrefix(item *Item) (string, string) {
	if m == nil || item == nil {
		return "", "未配置"
	}
	visited := map[string]bool{}
	for cur := item; cur != nil && !visited[cur.ID]; {
		visited[cur.ID] = true
		switch cur.URLPrefix {
		case "", URLPrefixInherit:
		case URLPrefixNone:
			source := "接口"
			if cur.Kind == KindFolder {
				source = "文件夹「" + cur.Name + "」"
			}
			return "", source + "（不使用）"
		default:
			source := "接口"
			if cur.Kind == KindFolder {
				source = "文件夹「" + cur.Name + "」"
			}
			return cur.URLPrefix, source
		}
		if cur.ParentID == "" || cur.ParentID == cur.ID {
			break
		}
		cur = m.FindItem(cur.ParentID)
	}
	if m.URLPrefix != "" && m.URLPrefix != URLPrefixNone && m.URLPrefix != URLPrefixInherit {
		return m.URLPrefix, "模块「" + m.Name + "」"
	}
	return "", "未配置"
}

// EffectiveAuth resolves the authentication a request uses, following
// request → parent folders → module. It returns the effective auth and where
// it came from (接口 / 文件夹「…」 / 模块「…」 / 未配置).
func (m *Module) EffectiveAuth(item *Item) (Auth, string) {
	none := Auth{Type: AuthNone}
	if m == nil {
		return none, "未配置"
	}
	if item == nil || item.Request == nil {
		return none, "未配置"
	}
	if authIsExplicit(item.Request.Auth.Type) {
		a := item.Request.Auth
		return a, "接口"
	}
	visited := map[string]bool{}
	for parentID := item.ParentID; parentID != "" && !visited[parentID]; {
		visited[parentID] = true
		folder := m.FindItem(parentID)
		if folder == nil || folder.Kind != KindFolder {
			break
		}
		if folder.Auth != nil && authIsExplicit(folder.Auth.Type) {
			return *folder.Auth, "文件夹「" + folder.Name + "」"
		}
		parentID = folder.ParentID
	}
	if authIsExplicit(m.Auth.Type) {
		return m.Auth, "模块「" + m.Name + "」"
	}
	return none, "未配置"
}

// EffectiveFolderAuth resolves the authentication configured on a folder or
// inherited from its parent folders/module.
func (m *Module) EffectiveFolderAuth(folder *Item) (Auth, string) {
	none := Auth{Type: AuthNone}
	if m == nil || folder == nil || folder.Kind != KindFolder {
		return none, "未配置"
	}
	visited := map[string]bool{}
	for cur := folder; cur != nil && !visited[cur.ID]; {
		visited[cur.ID] = true
		if cur.Auth != nil && authIsExplicit(cur.Auth.Type) {
			return *cur.Auth, "文件夹「" + cur.Name + "」"
		}
		if cur.ParentID == "" {
			break
		}
		cur = m.FindItem(cur.ParentID)
	}
	if authIsExplicit(m.Auth.Type) {
		return m.Auth, "模块「" + m.Name + "」"
	}
	return none, "未配置"
}
