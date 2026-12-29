// Package elk is ToolPocket's native ELK log viewer: it talks to Kibana's
// REST API (data views and the search endpoint) and paints a Discover-like
// page with Viva's own UI instead of embedding Kibana's web page.
//
// The connection settings (one or more ELK connections, the active one,
// default search field and filters, per-index notes and groups) live in
// elk.json under the shared iCloud ToolPocket folder; credentials are never
// compiled into the program.
package elk

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Filter is one filter condition. Op is "=", "!=", "contains" or "exists".
type Filter struct {
	Field    string `json:"field"`
	Op       string `json:"op"`
	Value    string `json:"value,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Connection is one ELK/Kibana connection in elk.json. The password is
// stored encrypted with the Java project's PasswordEncryptUtil algorithm
// (SM4/ECB/PKCS7, hex) in PasswordEnc; the plain Password field is only read
// from older files and is encrypted on the next save.
type Connection struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Username    string `json:"username,omitempty"`
	PasswordEnc string `json:"passwordEnc,omitempty"`
	Password    string `json:"password,omitempty"`
	InsecureTLS bool   `json:"insecureTLS,omitempty"`
}

// Config is the elk.json document stored in the iCloud ToolPocket folder.
type Config struct {
	ActiveConnection string       `json:"activeConnection,omitempty"`
	Connections      []Connection `json:"connections,omitempty"`

	// Legacy single-connection fields from the first elk.json format. They
	// are read and folded into Connections by Normalize, then left empty.
	URL         string `json:"url,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	InsecureTLS bool   `json:"insecureTLS,omitempty"`

	// PasswordKey is the PasswordEncryptUtil default key (16 bytes UTF-8);
	// it lives in elk.json, never in the program.
	PasswordKey string `json:"passwordKey,omitempty"`
	// RepoDir is the epur repository root; data views are grouped by the
	// grandchild project folder whose spring.application.name matches the
	// index, and unmatched ones go to the 未定义 group.
	RepoDir          string              `json:"repoDir,omitempty"`
	SidebarWidth     float32             `json:"sidebarWidth,omitempty"`
	DefaultField     string              `json:"defaultField,omitempty"`
	DefaultDataView  string              `json:"defaultDataView,omitempty"`
	DefaultTimeRange string              `json:"defaultTimeRange,omitempty"`
	DefaultFilters   []Filter            `json:"defaultFilters,omitempty"`
	ViewNotes        map[string]string   `json:"viewNotes,omitempty"`    // data view title -> note shown instead of the title
	ViewGroups       map[string]string   `json:"viewGroups,omitempty"`   // data view title -> manual group name
	GroupAliases     map[string]string   `json:"groupAliases,omitempty"` // auto group (project folder) -> renamed display name
	GroupOrder       []string            `json:"groupOrder,omitempty"`   // dragged order of group keys ("" is 未定义)
	ViewOrder        map[string][]string `json:"viewOrder,omitempty"`    // group key -> dragged order of data view titles
}

const (
	// DefaultField is the field searched when the config names none.
	DefaultField = "message"
	// DefaultTimeRange is the time range used when the config names none.
	DefaultTimeRange = "15m"
)

// Normalize fills defaults, folds the legacy flat connection into
// Connections and keeps the active connection name valid.
func (c Config) Normalize() Config {
	conns := make([]Connection, 0, len(c.Connections)+1)
	names := map[string]bool{}
	for _, conn := range c.Connections {
		conn = cleanConnection(conn)
		if conn.URL == "" {
			continue
		}
		if conn.Name == "" {
			conn.Name = connectionName(conn.URL)
		}
		base := conn.Name
		for n := 2; names[conn.Name]; n++ {
			conn.Name = base + " " + itoa(n)
		}
		names[conn.Name] = true
		conns = append(conns, conn)
	}
	if len(conns) == 0 && strings.TrimSpace(c.URL) != "" {
		conn := cleanConnection(Connection{URL: c.URL, Username: c.Username, Password: c.Password, InsecureTLS: c.InsecureTLS})
		if conn.URL != "" {
			conn.Name = connectionName(conn.URL)
			conns = append(conns, conn)
		}
	}
	c.Connections = conns
	c.URL, c.Username, c.Password, c.InsecureTLS = "", "", "", false
	if !c.hasConnection(c.ActiveConnection) {
		c.ActiveConnection = ""
		if len(conns) > 0 {
			c.ActiveConnection = conns[0].Name
		}
	}
	if strings.TrimSpace(c.DefaultField) == "" {
		c.DefaultField = DefaultField
	} else {
		c.DefaultField = strings.TrimSpace(c.DefaultField)
	}
	c.DefaultTimeRange = strings.TrimSpace(c.DefaultTimeRange)
	if !validTimeRange(c.DefaultTimeRange) {
		c.DefaultTimeRange = DefaultTimeRange
	}
	kept := make([]Filter, 0, len(c.DefaultFilters))
	for _, f := range c.DefaultFilters {
		f.Field = strings.TrimSpace(f.Field)
		f.Op = normalizeOp(f.Op)
		if f.Field == "" {
			continue
		}
		kept = append(kept, f)
	}
	c.DefaultFilters = kept
	c.RepoDir = strings.TrimSpace(c.RepoDir)
	c.ViewNotes = cleanMap(c.ViewNotes)
	c.ViewGroups = cleanMap(c.ViewGroups)
	c.GroupAliases = cleanMap(c.GroupAliases)
	c.GroupOrder = cleanStrings(c.GroupOrder)
	c.ViewOrder = cleanOrderMap(c.ViewOrder)
	return c
}

func cleanConnection(conn Connection) Connection {
	conn.Name = strings.TrimSpace(conn.Name)
	conn.URL = strings.TrimRight(strings.TrimSpace(conn.URL), "/")
	conn.Username = strings.TrimSpace(conn.Username)
	return conn
}

func cleanStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func cleanOrderMap(m map[string][]string) map[string][]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string][]string, len(m))
	for k, v := range m {
		order := cleanStrings(v)
		if len(order) > 0 {
			out[strings.TrimSpace(k)] = order
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cleanMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (c Config) hasConnection(name string) bool {
	if name == "" {
		return false
	}
	for _, conn := range c.Connections {
		if conn.Name == name && conn.URL != "" {
			return true
		}
	}
	return false
}

func connectionName(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		return u.Hostname()
	}
	return "ELK"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// ActiveConn returns the connection the user is viewing; an empty Connection
// when none is configured.
func (c Config) ActiveConn() Connection {
	for _, conn := range c.Connections {
		if conn.Name == c.ActiveConnection {
			return conn
		}
	}
	if len(c.Connections) > 0 {
		return c.Connections[0]
	}
	return Connection{}
}

// ConnNames returns the connection names in config order.
func (c Config) ConnNames() []string {
	names := make([]string, 0, len(c.Connections))
	for _, conn := range c.Connections {
		names = append(names, conn.Name)
	}
	return names
}

// ViewNote returns the note of a data view, or "".
func (c Config) ViewNote(title string) string { return strings.TrimSpace(c.ViewNotes[title]) }

// ViewGroup returns the group of a data view, or "".
func (c Config) ViewGroup(title string) string { return strings.TrimSpace(c.ViewGroups[title]) }

// ConnectionPassword returns the plaintext password of a connection: the
// stored SM4 ciphertext decrypted with PasswordKey, or the legacy plaintext.
func (c Config) ConnectionPassword(conn Connection) (string, error) {
	if conn.PasswordEnc != "" {
		if c.PasswordKey == "" {
			return "", errors.New("elk.json 缺少 passwordKey，无法解密连接密码")
		}
		return SM4DecryptHex(conn.PasswordEnc, []byte(c.PasswordKey))
	}
	return conn.Password, nil
}

// SealConfig normalizes the config and encrypts every plaintext password
// into PasswordEnc with PasswordKey (PasswordEncryptUtil.encrypt compatible).
func SealConfig(c Config) (Config, error) {
	c = c.Normalize()
	for i := range c.Connections {
		conn := &c.Connections[i]
		if conn.Password == "" {
			continue
		}
		if c.PasswordKey == "" {
			return c, errors.New("elk.json 缺少 passwordKey，无法加密保存连接密码")
		}
		enc, err := SM4EncryptHex(conn.Password, []byte(c.PasswordKey))
		if err != nil {
			return c, err
		}
		conn.PasswordEnc = enc
		conn.Password = ""
	}
	return c, nil
}

// LoadConfig reads elk.json. A missing file returns an empty config and no
// error, so a fresh install shows the setup form instead of failing.
func LoadConfig(path string) (Config, error) {
	var c Config
	if path == "" {
		return c.Normalize(), nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return c.Normalize(), nil
		}
		return c.Normalize(), err
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return Config{}.Normalize(), err
	}
	return c.Normalize(), nil
}

// SaveConfig writes elk.json atomically with owner-only permissions.
func SaveConfig(path string, c Config) error {
	if path == "" {
		return errors.New("未配置 elk.json 路径")
	}
	sealed, err := SealConfig(c)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(sealed, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	return os.Rename(tmp, path)
}

func normalizeOp(op string) string {
	switch strings.TrimSpace(op) {
	case "", "=", "等于", "eq", "term":
		return "="
	case "!=", "不等于", "ne":
		return "!="
	case "contains", "包含":
		return "contains"
	case "exists", "存在":
		return "exists"
	}
	return "="
}

// validTimeRange reports whether key is one of the offered ranges.
func validTimeRange(key string) bool {
	for _, r := range timeRanges {
		if r == key {
			return true
		}
	}
	return false
}
