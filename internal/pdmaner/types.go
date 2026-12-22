package pdmaner

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// JSONText accepts either a JSON string or a JSON number (PDManer stores
// lengths and scales as both) and writes numbers back as numbers.
type JSONText string

func (t *JSONText) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*t = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = JSONText(s)
		return nil
	}
	*t = JSONText(strings.TrimSpace(string(b)))
	return nil
}

func (t JSONText) MarshalJSON() ([]byte, error) {
	s := string(t)
	if s == "" {
		return []byte(`""`), nil
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return []byte(s), nil
	}
	return json.Marshal(s)
}

func captureExtra(data []byte, known []string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	for _, k := range known {
		delete(m, k)
	}
	if len(m) == 0 {
		return nil, nil
	}
	return m, nil
}

func marshalMerged(v any, extra map[string]json.RawMessage) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(extra) == 0 {
		return raw, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	for k, val := range extra {
		if _, exists := m[k]; !exists {
			m[k] = val
		}
	}
	return json.Marshal(m)
}

// Project is a PDManer 4.x .pdma.json document. Sections the editor does not
// change are kept as raw JSON so opening and saving a file never loses data.
type Project struct {
	Name             string          `json:"name"`
	Describe         string          `json:"describe"`
	Avatar           string          `json:"avatar"`
	Version          string          `json:"version"`
	CreatedTime      string          `json:"createdTime"`
	UpdatedTime      string          `json:"updatedTime"`
	DbConns          json.RawMessage `json:"dbConns"`
	Profile          json.RawMessage `json:"profile"`
	Entities         []*Entity       `json:"entities"`
	Views            json.RawMessage `json:"views"`
	Dicts            []*Dict         `json:"dicts"`
	ViewGroups       json.RawMessage `json:"viewGroups,omitempty"`
	DataTypeMapping  json.RawMessage `json:"dataTypeMapping"`
	Domains          []*Domain       `json:"domains"`
	Diagrams         json.RawMessage `json:"diagrams"`
	StandardFields   json.RawMessage `json:"standardFields,omitempty"`
	DbConn           json.RawMessage `json:"dbConn,omitempty"`
	LogicEntities    json.RawMessage `json:"logicEntities,omitempty"`
	NamingRules      json.RawMessage `json:"namingRules,omitempty"`
	HomeCoverDiagram json.RawMessage `json:"homeCoverDiagram,omitempty"`

	Extra map[string]json.RawMessage `json:"-"`
}

var projectKnown = []string{
	"name", "describe", "avatar", "version", "createdTime", "updatedTime",
	"dbConns", "profile", "entities", "views", "dicts", "viewGroups",
	"dataTypeMapping", "domains", "diagrams", "standardFields", "dbConn",
	"logicEntities", "namingRules", "homeCoverDiagram",
}

func (p *Project) UnmarshalJSON(data []byte) error {
	type alias Project
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	extra, err := captureExtra(data, projectKnown)
	if err != nil {
		return err
	}
	*p = Project(a)
	p.Extra = extra
	return nil
}

func (p Project) MarshalJSON() ([]byte, error) {
	type alias Project
	return marshalMerged(alias(p), p.Extra)
}

// Entity is one physical table of the model.
type Entity struct {
	DefKey       string          `json:"defKey"`
	DefName      string          `json:"defName"`
	Comment      string          `json:"comment"`
	Properties   json.RawMessage `json:"properties,omitempty"`
	Headers      json.RawMessage `json:"headers,omitempty"`
	Fields       []*Field        `json:"fields"`
	Correlations json.RawMessage `json:"correlations,omitempty"`
	Indexes      json.RawMessage `json:"indexes,omitempty"`
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	SysProps     json.RawMessage `json:"sysProps,omitempty"`

	Extra map[string]json.RawMessage `json:"-"`
}

var entityKnown = []string{
	"defKey", "defName", "comment", "properties", "headers", "fields",
	"correlations", "indexes", "id", "type", "sysProps",
}

func (e *Entity) UnmarshalJSON(data []byte) error {
	type alias Entity
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	extra, err := captureExtra(data, entityKnown)
	if err != nil {
		return err
	}
	*e = Entity(a)
	e.Extra = extra
	return nil
}

func (e Entity) MarshalJSON() ([]byte, error) {
	type alias Entity
	return marshalMerged(alias(e), e.Extra)
}

// Field is one column of an entity.
type Field struct {
	DefKey        string   `json:"defKey"`
	DefName       string   `json:"defName"`
	Comment       string   `json:"comment"`
	Type          string   `json:"type"`
	Len           JSONText `json:"len"`
	Scale         JSONText `json:"scale"`
	PrimaryKey    bool     `json:"primaryKey"`
	NotNull       bool     `json:"notNull"`
	AutoIncrement bool     `json:"autoIncrement"`
	DefaultValue  string   `json:"defaultValue"`
	HideInGraph   bool     `json:"hideInGraph"`
	RefDict       string   `json:"refDict"`
	Domain        string   `json:"domain"`
	UiHint        string   `json:"uiHint"`
	ID            string   `json:"id"`
	BaseType      string   `json:"baseType"`

	Extra map[string]json.RawMessage `json:"-"`
}

var fieldKnown = []string{
	"defKey", "defName", "comment", "type", "len", "scale", "primaryKey",
	"notNull", "autoIncrement", "defaultValue", "hideInGraph", "refDict",
	"domain", "uiHint", "id", "baseType",
}

func (f *Field) UnmarshalJSON(data []byte) error {
	type alias Field
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	extra, err := captureExtra(data, fieldKnown)
	if err != nil {
		return err
	}
	*f = Field(a)
	f.Extra = extra
	return nil
}

func (f Field) MarshalJSON() ([]byte, error) {
	type alias Field
	return marshalMerged(alias(f), f.Extra)
}

// Dict is a data dictionary.
type Dict struct {
	DefKey  string      `json:"defKey"`
	DefName string      `json:"defName"`
	Sort    JSONText    `json:"sort"`
	Intro   string      `json:"intro"`
	Items   []*DictItem `json:"items"`
	ID      string      `json:"id"`

	Extra map[string]json.RawMessage `json:"-"`
}

var dictKnown = []string{"defKey", "defName", "sort", "intro", "items", "id"}

func (d *Dict) UnmarshalJSON(data []byte) error {
	type alias Dict
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	extra, err := captureExtra(data, dictKnown)
	if err != nil {
		return err
	}
	*d = Dict(a)
	d.Extra = extra
	return nil
}

func (d Dict) MarshalJSON() ([]byte, error) {
	type alias Dict
	return marshalMerged(alias(d), d.Extra)
}

// DictItem is one entry of a data dictionary.
type DictItem struct {
	DefKey    string   `json:"defKey"`
	DefName   string   `json:"defName"`
	Sort      JSONText `json:"sort"`
	ParentKey string   `json:"parentKey"`
	Intro     string   `json:"intro"`
	Enabled   bool     `json:"enabled"`
	Attr1     string   `json:"attr1"`
	Attr2     string   `json:"attr2"`
	Attr3     string   `json:"attr3"`
	ID        string   `json:"id"`

	Extra map[string]json.RawMessage `json:"-"`
}

var dictItemKnown = []string{
	"defKey", "defName", "sort", "parentKey", "intro", "enabled",
	"attr1", "attr2", "attr3", "id",
}

func (it *DictItem) UnmarshalJSON(data []byte) error {
	type alias DictItem
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	extra, err := captureExtra(data, dictItemKnown)
	if err != nil {
		return err
	}
	*it = DictItem(a)
	it.Extra = extra
	return nil
}

func (it DictItem) MarshalJSON() ([]byte, error) {
	type alias DictItem
	return marshalMerged(alias(it), it.Extra)
}

// Domain is a reusable field template.
type Domain struct {
	DefKey   string   `json:"defKey"`
	DefName  string   `json:"defName"`
	ApplyFor string   `json:"applyFor"`
	Len      JSONText `json:"len"`
	Scale    JSONText `json:"scale"`
	UiHint   string   `json:"uiHint"`
	ID       string   `json:"id"`

	Extra map[string]json.RawMessage `json:"-"`
}

var domainKnown = []string{"defKey", "defName", "applyFor", "len", "scale", "uiHint", "id"}

func (d *Domain) UnmarshalJSON(data []byte) error {
	type alias Domain
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	extra, err := captureExtra(data, domainKnown)
	if err != nil {
		return err
	}
	*d = Domain(a)
	d.Extra = extra
	return nil
}

func (d Domain) MarshalJSON() ([]byte, error) {
	type alias Domain
	return marshalMerged(alias(d), d.Extra)
}

// fieldFromRaw decodes one raw field (used for profile.default.entityInitFields).
func fieldFromRaw(raw json.RawMessage) (*Field, error) {
	var f Field
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// encodeProject writes the document as 2-space indented JSON, like PDManer.
func encodeProject(p *Project) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func cloneRaw(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}
