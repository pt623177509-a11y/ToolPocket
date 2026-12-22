// Package importer converts between VivaAPI data and Postman Collection v2.1
// JSON and VivaAPI native JSON.
package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"toolpocket/internal/store"
)

const postmanSchema = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

// NativeFormat marks a VivaAPI native module export.
const NativeFormat = "vivaapi.module"

// Postman structures (only the fields VivaAPI uses).

type pmCollection struct {
	Info struct {
		Name   string `json:"name"`
		Schema string `json:"schema"`
	} `json:"info"`
	Item []pmItem `json:"item"`
}

type pmItem struct {
	Name    string          `json:"name"`
	Item    []pmItem        `json:"item,omitempty"`
	Request json.RawMessage `json:"request,omitempty"`
}

type pmRequest struct {
	Method string     `json:"method"`
	Header []pmHeader `json:"header"`
	Body   *pmBody    `json:"body"`
	URL    pmURL      `json:"url"`
	Auth   *pmAuth    `json:"auth"`
}

type pmHeader struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled,omitempty"`
}

type pmBody struct {
	Mode       string        `json:"mode"`
	Raw        string        `json:"raw,omitempty"`
	Urlencoded []pmKV        `json:"urlencoded,omitempty"`
	Formdata   []pmFormField `json:"formdata,omitempty"`
	File       *pmFile       `json:"file,omitempty"`
	Options    *pmBodyOption `json:"options,omitempty"`
}

type pmBodyOption struct {
	Raw *struct {
		Language string `json:"language"`
	} `json:"raw,omitempty"`
}

type pmKV struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Type     string `json:"type,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

type pmFormField struct {
	Key      string `json:"key"`
	Value    string `json:"value,omitempty"`
	Type     string `json:"type,omitempty"`
	Src      string `json:"src,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

type pmFile struct {
	Src string `json:"src,omitempty"`
}

type pmAuth struct {
	Type   string `json:"type"`
	Bearer []pmKV `json:"bearer,omitempty"`
	Basic  []pmKV `json:"basic,omitempty"`
	Apikey []pmKV `json:"apikey,omitempty"`
}

// pmURL unmarshals Postman's URL, which is a string or an object.
type pmURL struct {
	Raw    string
	Query  []pmKV
	Parsed bool
}

type pmURLObject struct {
	Raw   string `json:"raw"`
	Query []pmKV `json:"query"`
}

func (u *pmURL) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if strings.HasPrefix(trimmed, "\"") {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		u.Raw = s
		u.Parsed = true
		return nil
	}
	var obj pmURLObject
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	u.Raw = obj.Raw
	u.Query = obj.Query
	u.Parsed = true
	return nil
}

func (u pmURL) MarshalJSON() ([]byte, error) {
	type urlOut struct {
		Raw   string `json:"raw"`
		Query []pmKV `json:"query,omitempty"`
	}
	return json.Marshal(urlOut{Raw: u.Raw, Query: u.Query})
}

// ImportPostman parses a Postman Collection v2.1 JSON document into a module.
func ImportPostman(data []byte) (store.Module, error) {
	var col pmCollection
	if err := json.Unmarshal(data, &col); err != nil {
		return store.Module{}, fmt.Errorf("不是有效的 Postman JSON: %w", err)
	}
	if len(col.Item) == 0 && col.Info.Name == "" {
		return store.Module{}, errors.New("Postman 文件里没有集合数据")
	}
	name := strings.TrimSpace(col.Info.Name)
	if name == "" {
		name = "导入的集合"
	}
	mod := store.Module{ID: store.NewID("mod"), Name: name}
	for _, it := range col.Item {
		importPMItem(&mod, it, "")
	}
	if len(mod.Items) == 0 {
		return store.Module{}, errors.New("Postman 集合里没有接口")
	}
	return mod, nil
}

func importPMItem(mod *store.Module, it pmItem, parentID string) {
	if len(it.Item) > 0 || len(it.Request) == 0 || string(it.Request) == "null" {
		// A folder (or an empty item): keep it so the structure survives.
		folder := store.Item{Kind: store.KindFolder, ID: store.NewID("fld"), ParentID: parentID, Name: it.Name}
		mod.Items = append(mod.Items, folder)
		for _, child := range it.Item {
			importPMItem(mod, child, folder.ID)
		}
		return
	}
	req, err := parsePMRequest(it.Request)
	if err != nil {
		req = store.Request{Method: "GET", Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthInherit}}
	}
	name := it.Name
	if name == "" {
		name = req.Method + " " + req.URL
	}
	mod.Items = append(mod.Items, store.Item{Kind: store.KindRequest, ID: store.NewID("req"), ParentID: parentID, Name: name, Request: &req})
}

func parsePMRequest(raw json.RawMessage) (store.Request, error) {
	req := store.Request{Method: "GET", Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthInherit}}
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "\"") {
		var u string
		if err := json.Unmarshal(raw, &u); err != nil {
			return req, err
		}
		req.URL = u
		store.ParseURLIntoParams(&req)
		return req, nil
	}
	var pm pmRequest
	if err := json.Unmarshal(raw, &pm); err != nil {
		return req, err
	}
	if pm.Method != "" {
		req.Method = strings.ToUpper(pm.Method)
	}
	req.URL = pm.URL.Raw
	if pm.URL.Parsed && req.URL == "" {
		var parts []string
		for _, q := range pm.URL.Query {
			parts = append(parts, url.QueryEscape(q.Key)+"="+url.QueryEscape(q.Value))
		}
		req.URL = strings.Join(parts, "&")
	}
	for _, h := range pm.Header {
		if h.Key == "" {
			continue
		}
		req.Headers = append(req.Headers, store.KV{ID: store.NewID("kv"), Key: h.Key, Value: h.Value, Enabled: !h.Disabled})
	}
	// Query rows come from the URL itself, so the Params table matches it.
	store.ParseURLIntoParams(&req)

	if pm.Body != nil {
		switch pm.Body.Mode {
		case "raw":
			lang := "text"
			if pm.Body.Options != nil && pm.Body.Options.Raw != nil {
				lang = strings.ToLower(pm.Body.Options.Raw.Language)
			}
			ct := ""
			for _, h := range req.Headers {
				if strings.EqualFold(h.Key, "Content-Type") {
					ct = strings.ToLower(h.Value)
				}
			}
			switch {
			case lang == "json" || strings.Contains(ct, "json"):
				req.Body.Type = store.BodyJSON
			case lang == "xml" || strings.Contains(ct, "xml"):
				req.Body.Type = store.BodyXML
			case lang == "html" || strings.Contains(ct, "html"):
				req.Body.Type = store.BodyHTML
			default:
				req.Body.Type = store.BodyText
			}
			req.Body.Raw = pm.Body.Raw
		case "urlencoded":
			req.Body.Type = store.BodyForm
			for _, kv := range pm.Body.Urlencoded {
				req.Body.Form = append(req.Body.Form, store.KV{ID: store.NewID("kv"), Key: kv.Key, Value: kv.Value, Enabled: !kv.Disabled})
			}
		case "formdata":
			req.Body.Type = store.BodyMultipart
			for _, f := range pm.Body.Formdata {
				kv := store.KV{ID: store.NewID("kv"), Key: f.Key, Enabled: !f.Disabled}
				if f.Type == "file" || f.Src != "" {
					kv.IsFile = true
					kv.Value = f.Src
				} else {
					kv.Value = f.Value
				}
				req.Body.Form = append(req.Body.Form, kv)
			}
		case "file":
			req.Body.Type = store.BodyBinary
			if pm.Body.File != nil {
				req.Body.File = pm.Body.File.Src
			}
		}
	}
	if pm.Auth != nil {
		find := func(pairs []pmKV, key string) string {
			for _, p := range pairs {
				if strings.EqualFold(p.Key, key) {
					return p.Value
				}
			}
			return ""
		}
		switch pm.Auth.Type {
		case "bearer":
			req.Auth.Type = store.AuthBearer
			req.Auth.Token = find(pm.Auth.Bearer, "token")
		case "basic":
			req.Auth.Type = store.AuthBasic
			req.Auth.Username = find(pm.Auth.Basic, "username")
			req.Auth.Password = find(pm.Auth.Basic, "password")
		case "apikey":
			req.Auth.Type = store.AuthAPIKey
			req.Auth.Key = find(pm.Auth.Apikey, "key")
			req.Auth.Value = find(pm.Auth.Apikey, "value")
			req.Auth.In = find(pm.Auth.Apikey, "in")
			if req.Auth.In == "" {
				req.Auth.In = "header"
			}
		}
	}
	return req, nil
}

// ExportPostmanModule renders a whole module as a Postman Collection v2.1
// document. Secret values are left blank.
func ExportPostmanModule(m store.Module) ([]byte, error) {
	col := pmCollection{}
	col.Info.Name = m.Name
	col.Info.Schema = postmanSchema
	col.Item = buildPMItems(m, "")
	if col.Item == nil {
		col.Item = []pmItem{}
	}
	return json.MarshalIndent(col, "", "  ")
}

// ExportPostmanRequest renders a single request as a one-item Postman
// Collection v2.1 document.
func ExportPostmanRequest(name string, req store.Request) ([]byte, error) {
	col := pmCollection{}
	col.Info.Name = name
	col.Info.Schema = postmanSchema
	item := pmItem{Name: name}
	raw, err := marshalPMRequest(req)
	if err != nil {
		return nil, err
	}
	item.Request = raw
	col.Item = []pmItem{item}
	return json.MarshalIndent(col, "", "  ")
}

func buildPMItems(m store.Module, parentID string) []pmItem {
	var out []pmItem
	for i := range m.Items {
		it := &m.Items[i]
		if it.ParentID != parentID {
			continue
		}
		if it.Kind == store.KindFolder {
			children := buildPMItems(m, it.ID)
			if children == nil {
				children = []pmItem{}
			}
			out = append(out, pmItem{Name: it.Name, Item: children})
			continue
		}
		if it.Request == nil {
			continue
		}
		// Bake the inherited folder/module auth into the exported request.
		req := *it.Request
		if eff, _ := m.EffectiveAuth(it); eff.Type != "" {
			req.Auth = eff
		}
		raw, err := marshalPMRequest(req)
		if err != nil {
			continue
		}
		out = append(out, pmItem{Name: it.Name, Request: raw})
	}
	return out
}

func marshalPMRequest(req store.Request) (json.RawMessage, error) {
	pm := pmRequest{Method: req.Method, URL: pmURL{Raw: req.URL}}
	if pm.Method == "" {
		pm.Method = "GET"
	}
	for _, kv := range req.Headers {
		if kv.Key == "" {
			continue
		}
		value := kv.Value
		if kv.Secret {
			value = ""
		}
		pm.Header = append(pm.Header, pmHeader{Key: kv.Key, Value: value, Disabled: !kv.Enabled})
	}
	for _, kv := range req.Params {
		if kv.Key == "" {
			continue
		}
		value := kv.Value
		if kv.Secret {
			value = ""
		}
		pm.URL.Query = append(pm.URL.Query, pmKV{Key: kv.Key, Value: value, Disabled: !kv.Enabled})
	}
	switch req.Body.Type {
	case store.BodyJSON, store.BodyText, store.BodyXML, store.BodyHTML:
		lang := "text"
		switch req.Body.Type {
		case store.BodyJSON:
			lang = "json"
		case store.BodyXML:
			lang = "xml"
		case store.BodyHTML:
			lang = "html"
		}
		pm.Body = &pmBody{Mode: "raw", Raw: req.Body.Raw, Options: &pmBodyOption{Raw: &struct {
			Language string `json:"language"`
		}{Language: lang}}}
	case store.BodyForm:
		pm.Body = &pmBody{Mode: "urlencoded"}
		for _, kv := range req.Body.Form {
			value := kv.Value
			if kv.Secret {
				value = ""
			}
			pm.Body.Urlencoded = append(pm.Body.Urlencoded, pmKV{Key: kv.Key, Value: value, Disabled: !kv.Enabled})
		}
	case store.BodyMultipart:
		pm.Body = &pmBody{Mode: "formdata"}
		for _, kv := range req.Body.Form {
			f := pmFormField{Key: kv.Key, Type: "text", Disabled: !kv.Enabled}
			if kv.IsFile {
				f.Type = "file"
				f.Src = kv.Value
			} else {
				f.Value = kv.Value
				if kv.Secret {
					f.Value = ""
				}
			}
			pm.Body.Formdata = append(pm.Body.Formdata, f)
		}
	case store.BodyBinary:
		pm.Body = &pmBody{Mode: "file", File: &pmFile{Src: req.Body.File}}
	}
	switch req.Auth.Type {
	case store.AuthBearer:
		token := req.Auth.Token
		if req.Auth.TokenSecret {
			token = ""
		}
		pm.Auth = &pmAuth{Type: "bearer", Bearer: []pmKV{{Key: "token", Value: token}}}
	case store.AuthBasic:
		password := req.Auth.Password
		if req.Auth.PasswordSecret {
			password = ""
		}
		pm.Auth = &pmAuth{Type: "basic", Basic: []pmKV{
			{Key: "username", Value: req.Auth.Username},
			{Key: "password", Value: password},
		}}
	case store.AuthAPIKey:
		value := req.Auth.Value
		if req.Auth.ValueSecret {
			value = ""
		}
		in := req.Auth.In
		if in == "" {
			in = "header"
		}
		pm.Auth = &pmAuth{Type: "apikey", Apikey: []pmKV{
			{Key: "key", Value: req.Auth.Key},
			{Key: "value", Value: value},
			{Key: "in", Value: in},
		}}
	}
	return json.Marshal(pm)
}

// ExportNativeModule renders a module as VivaAPI native JSON.
func ExportNativeModule(m store.Module) ([]byte, error) {
	doc := struct {
		VivaAPI string       `json:"vivaapi"`
		Module  store.Module `json:"module"`
	}{VivaAPI: NativeFormat, Module: m}
	return json.MarshalIndent(doc, "", "  ")
}

// ImportNative parses a VivaAPI native JSON document: either a module export
// or a whole workspace file. Returned modules have fresh IDs.
func ImportNative(data []byte) ([]store.Module, error) {
	var probe struct {
		VivaAPI  string          `json:"vivaapi"`
		Module   *store.Module   `json:"module"`
		Modules  []store.Module  `json:"modules"`
		Projects []store.Project `json:"projects"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("不是有效的 VivaAPI JSON: %w", err)
	}
	var mods []store.Module
	if probe.Module != nil {
		mods = append(mods, *probe.Module)
	} else if len(probe.Modules) > 0 {
		mods = append(mods, probe.Modules...)
	} else if len(probe.Projects) > 0 {
		for _, p := range probe.Projects {
			mods = append(mods, p.Modules...)
		}
	}
	if len(mods) == 0 {
		return nil, errors.New("VivaAPI 文件里没有模块数据")
	}
	out := make([]store.Module, 0, len(mods))
	for _, m := range mods {
		out = append(out, store.RemapModuleIDs(m))
	}
	return out, nil
}
