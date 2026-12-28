package vivaapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"toolpocket/internal/httpclient"
)

// jsonFold is one collapsible multi-line container in a formatted body.
type jsonFold struct {
	Header int
	End    int
}

// foldTrail describes the fold button drawn after a visible line.
type foldTrail struct {
	Header    int
	Collapsed bool
	Hidden    int
}

// computeJSONFolds finds multi-line objects and arrays in formatted JSON.
func computeJSONFolds(value string) []jsonFold {
	var (
		folds   []jsonFold
		stack   []int // header line of each open container
		line    int
		inStr   bool
		escaped bool
	)
	for i := 0; i < len(value); i++ {
		c := value[i]
		if inStr {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inStr = false
			case c == '\n':
				line++
			}
			continue
		}
		switch c {
		case '\n':
			line++
		case '"':
			inStr = true
		case '{', '[':
			stack = append(stack, line)
		case '}', ']':
			if n := len(stack); n > 0 {
				header := stack[n-1]
				stack = stack[:n-1]
				if line > header {
					folds = append(folds, jsonFold{Header: header, End: line})
				}
			}
		}
	}
	sort.Slice(folds, func(i, j int) bool {
		if folds[i].Header != folds[j].Header {
			return folds[i].Header < folds[j].Header
		}
		return folds[i].End > folds[j].End
	})
	if len(folds) > 4000 {
		folds = folds[:4000]
	}
	return folds
}

// computeXMLFolds finds multi-line XML elements.
func computeXMLFolds(value string) []jsonFold {
	type frame struct {
		name string
		line int
	}
	var folds []jsonFold
	var stack []frame
	line := 0
	for i := 0; i < len(value); {
		c := value[i]
		if c == '\n' {
			line++
			i++
			continue
		}
		if c != '<' {
			i++
			continue
		}
		end := -1
		var quote byte
		for j := i + 1; j < len(value); j++ {
			ch := value[j]
			if quote != 0 {
				if ch == quote {
					quote = 0
				}
				continue
			}
			if ch == '"' || ch == '\'' {
				quote = ch
				continue
			}
			if ch == '>' {
				end = j
				break
			}
			if ch == '\n' {
				line++
			}
		}
		if end < 0 {
			break
		}
		tag := strings.TrimSpace(value[i+1 : end])
		i = end + 1
		if tag == "" || strings.HasPrefix(tag, "?") || strings.HasPrefix(tag, "!") {
			continue
		}
		if strings.HasPrefix(tag, "/") {
			name := strings.TrimSpace(strings.TrimPrefix(tag, "/"))
			if k := strings.IndexFunc(name, unicode.IsSpace); k >= 0 {
				name = name[:k]
			}
			for s := len(stack) - 1; s >= 0; s-- {
				if stack[s].name == name {
					if line > stack[s].line {
						folds = append(folds, jsonFold{Header: stack[s].line, End: line})
					}
					stack = stack[:s]
					break
				}
			}
			continue
		}
		if strings.HasSuffix(tag, "/") {
			continue
		}
		name := tag
		if k := strings.IndexFunc(name, unicode.IsSpace); k >= 0 {
			name = name[:k]
		}
		stack = append(stack, frame{name: name, line: line})
	}
	sort.Slice(folds, func(i, j int) bool {
		if folds[i].Header != folds[j].Header {
			return folds[i].Header < folds[j].Header
		}
		return folds[i].End > folds[j].End
	})
	if len(folds) > 4000 {
		folds = folds[:4000]
	}
	return folds
}

// foldBody hides the lines of collapsed folds and returns the visible lines
// plus the fold buttons to draw on their header lines.
func foldBody(lines []string, folds []jsonFold, collapsed map[int]bool) (visible []string, trails map[int]foldTrail, headers map[int]int) {
	trails = map[int]foldTrail{}
	headers = map[int]int{}
	byHeader := make(map[int]jsonFold, len(folds))
	for _, f := range folds {
		if _, exists := byHeader[f.Header]; !exists {
			byHeader[f.Header] = f
		}
	}
	for i := 0; i < len(lines); {
		f, ok := byHeader[i]
		if !ok {
			visible = append(visible, lines[i])
			i++
			continue
		}
		vis := len(visible)
		visible = append(visible, lines[i])
		c := collapsed[i]
		trails[vis] = foldTrail{Header: i, Collapsed: c, Hidden: f.End - i}
		headers[vis] = i
		if c {
			i = f.End + 1
		} else {
			i++
		}
	}
	return visible, trails, headers
}

// respMatch is one find hit in the visible response lines.
type respMatch struct {
	Line  int
	Start int
	End   int
}

const maxRespMatches = 2000

// computeMatches finds query in lines, case-insensitively where the folded
// form keeps byte offsets aligned.
func computeMatches(lines []string, query string) []respMatch {
	if query == "" {
		return nil
	}
	lowerQuery := strings.ToLower(query)
	var out []respMatch
	for i, line := range lines {
		haystack, needle := line, query
		if lowered := strings.ToLower(line); len(lowered) == len(line) {
			haystack, needle = lowered, lowerQuery
		}
		for from := 0; from <= len(haystack) && needle != ""; {
			at := strings.Index(haystack[from:], needle)
			if at < 0 {
				break
			}
			start := from + at
			out = append(out, respMatch{Line: i, Start: start, End: start + len(needle)})
			if len(out) >= maxRespMatches {
				return out
			}
			from = start + len(needle)
		}
	}
	return out
}

// ---------- JSONPath filter ----------

type filterStep struct {
	kind     byte // 'c' child, 'w' wildcard, 'i' index, 'r' recursive descent
	name     string
	index    int
	hasIndex bool
}

const (
	filterMaxMatches    = 256
	filterMaxResultSize = 64 * 1024
)

// filterJSONPath evaluates a restricted JSONPath over body and returns the
// matches as an indented JSON array.
func filterJSONPath(body []byte, query string) (string, int, error) {
	steps, err := parseFilterPath(query)
	if err != nil {
		return "", 0, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return "", 0, fmt.Errorf("响应不是有效的 JSON")
	}
	nodes := []any{root}
	for _, step := range steps {
		var next []any
		for _, n := range nodes {
			switch step.kind {
			case 'c':
				if m, ok := n.(map[string]any); ok {
					if v, exists := m[step.name]; exists {
						next = append(next, v)
					}
				}
			case 'i':
				if arr, ok := n.([]any); ok {
					idx := step.index
					if idx < 0 {
						idx += len(arr)
					}
					if idx >= 0 && idx < len(arr) {
						next = append(next, arr[idx])
					}
				}
			case 'w':
				switch v := n.(type) {
				case []any:
					next = append(next, v...)
				case map[string]any:
					keys := make([]string, 0, len(v))
					for k := range v {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						next = append(next, v[k])
					}
				}
			case 'r':
				collectRecursive(n, step.name, &next)
			}
		}
		nodes = next
		if len(nodes) > filterMaxMatches {
			return "", 0, fmt.Errorf("筛选结果超过 %d 条，请缩小查询范围", filterMaxMatches)
		}
	}
	out, err := json.MarshalIndent(nodes, "", "  ")
	if err != nil {
		return "", len(nodes), err
	}
	if len(out) > filterMaxResultSize {
		return "", len(nodes), fmt.Errorf("筛选结果超过 64 KB，请缩小查询范围")
	}
	return string(out), len(nodes), nil
}

func collectRecursive(node any, name string, out *[]any) {
	if name == "*" {
		*out = append(*out, node)
		return
	}
	switch v := node.(type) {
	case map[string]any:
		if child, ok := v[name]; ok {
			*out = append(*out, child)
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			collectRecursive(v[k], name, out)
		}
	case []any:
		for _, item := range v {
			collectRecursive(item, name, out)
		}
	}
}

func parseFilterPath(query string) ([]filterStep, error) {
	s := strings.TrimSpace(query)
	if s == "" {
		return nil, fmt.Errorf("请输入 JSONPath 查询")
	}
	if !strings.HasPrefix(s, "$") {
		return nil, fmt.Errorf("JSONPath 需要以 $ 开头")
	}
	var steps []filterStep
	i := 1
	for i < len(s) {
		switch {
		case strings.HasPrefix(s[i:], ".."):
			i += 2
			if i >= len(s) {
				return nil, fmt.Errorf("不支持的 JSONPath 语法")
			}
			if s[i] == '*' {
				steps = append(steps, filterStep{kind: 'r', name: "*"})
				i++
				continue
			}
			name, next := readPathName(s, i)
			if name == "" {
				return nil, fmt.Errorf("不支持的 JSONPath 语法")
			}
			steps = append(steps, filterStep{kind: 'r', name: name})
			i = next
		case s[i] == '.':
			i++
			if i >= len(s) {
				return nil, fmt.Errorf("不支持的 JSONPath 语法")
			}
			if s[i] == '*' {
				steps = append(steps, filterStep{kind: 'w'})
				i++
				continue
			}
			name, next := readPathName(s, i)
			if name == "" {
				return nil, fmt.Errorf("不支持的 JSONPath 语法")
			}
			steps = append(steps, filterStep{kind: 'c', name: name})
			i = next
		case s[i] == '[':
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return nil, fmt.Errorf("不支持的 JSONPath 语法")
			}
			inner := strings.TrimSpace(s[i+1 : i+end])
			i += end + 1
			switch {
			case inner == "*":
				steps = append(steps, filterStep{kind: 'w'})
			case len(inner) >= 2 && (inner[0] == '\'' || inner[0] == '"') && inner[len(inner)-1] == inner[0]:
				steps = append(steps, filterStep{kind: 'c', name: inner[1 : len(inner)-1]})
			default:
				idx, err := strconv.Atoi(inner)
				if err != nil {
					return nil, fmt.Errorf("不支持的 JSONPath 语法")
				}
				steps = append(steps, filterStep{kind: 'i', index: idx})
			}
		default:
			return nil, fmt.Errorf("不支持的 JSONPath 语法")
		}
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("JSONPath 至少需要指定一个字段或索引")
	}
	return steps, nil
}

func readPathName(s string, i int) (string, int) {
	start := i
	for i < len(s) {
		r := rune(s[i])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '$' {
			i++
			continue
		}
		break
	}
	if i == start {
		return "", i
	}
	return s[start:i], i
}

// ---------- response compare ----------

// responseBaseline is the pinned response a later response is compared with.
type responseBaseline struct {
	Body        []byte
	Status      string
	StatusCode  int
	Truncated   bool
	ContentType string
}

type responseDiffChange struct {
	Pointer string
	Kind    string // 变更 / 新增 / 删除
	Old     string
	New     string
}

type responseDiff struct {
	JSON      bool
	Changes   []responseDiffChange
	TextLines []string
	Added     int
	Removed   int
	Summary   string
	Error     string
}

const compareBaselineLimit = 1 << 20

// diffResponseBodies compares the current body against the pinned baseline,
// structurally for JSON and line by line for text.
func diffResponseBodies(base, cur []byte) responseDiff {
	var vb, vc any
	errB := decodeJSONUseNumber(base, &vb)
	errC := decodeJSONUseNumber(cur, &vc)
	if errB == nil && errC == nil {
		out := responseDiff{JSON: true}
		diffJSONValues(vb, vc, "", &out.Changes)
		if len(out.Changes) > 1000 {
			out.Changes = out.Changes[:1000]
		}
		return out
	}
	return diffTextBodies(string(base), string(cur))
}

func decodeJSONUseNumber(data []byte, out *any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(out)
}

func diffJSONValues(a, b any, pointer string, out *[]responseDiffChange) {
	if len(*out) >= 1000 {
		return
	}
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok {
			*out = append(*out, responseDiffChange{Pointer: pointerOrRoot(pointer), Kind: "变更", Old: shortJSON(a), New: shortJSON(b)})
			return
		}
		keys := map[string]bool{}
		for k := range av {
			keys[k] = true
		}
		for k := range bv {
			keys[k] = true
		}
		ordered := make([]string, 0, len(keys))
		for k := range keys {
			ordered = append(ordered, k)
		}
		sort.Strings(ordered)
		for _, k := range ordered {
			child := pointer + "/" + strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
			x, inA := av[k]
			y, inB := bv[k]
			switch {
			case inA && !inB:
				*out = append(*out, responseDiffChange{Pointer: pointerOrRoot(child), Kind: "删除", Old: shortJSON(x)})
			case !inA && inB:
				*out = append(*out, responseDiffChange{Pointer: pointerOrRoot(child), Kind: "新增", New: shortJSON(y)})
			default:
				diffJSONValues(x, y, child, out)
			}
		}
	case []any:
		bv, ok := b.([]any)
		if !ok {
			*out = append(*out, responseDiffChange{Pointer: pointerOrRoot(pointer), Kind: "变更", Old: shortJSON(a), New: shortJSON(b)})
			return
		}
		n := len(av)
		if len(bv) > n {
			n = len(bv)
		}
		for i := 0; i < n; i++ {
			child := pointer + "/" + strconv.Itoa(i)
			switch {
			case i >= len(av):
				*out = append(*out, responseDiffChange{Pointer: pointerOrRoot(child), Kind: "新增", New: shortJSON(bv[i])})
			case i >= len(bv):
				*out = append(*out, responseDiffChange{Pointer: pointerOrRoot(child), Kind: "删除", Old: shortJSON(av[i])})
			default:
				diffJSONValues(av[i], bv[i], child, out)
			}
		}
	default:
		if shortJSON(a) != shortJSON(b) {
			*out = append(*out, responseDiffChange{Pointer: pointerOrRoot(pointer), Kind: "变更", Old: shortJSON(a), New: shortJSON(b)})
		}
	}
}

func pointerOrRoot(p string) string {
	if p == "" || strings.HasPrefix(p, "$") {
		return p
	}
	return "$" + p
}

func shortJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	s := string(data)
	runes := []rune(s)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return s
}

func diffTextBodies(base, cur string) responseDiff {
	a := strings.Split(base, "\n")
	b := strings.Split(cur, "\n")
	out := responseDiff{JSON: false}
	if len(a) <= 400 && len(b) <= 400 {
		// LCS table over lines.
		n, m := len(a), len(b)
		lcs := make([][]int, n+1)
		for i := range lcs {
			lcs[i] = make([]int, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if a[i] == b[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else if lcs[i+1][j] >= lcs[i][j+1] {
					lcs[i][j] = lcs[i+1][j]
				} else {
					lcs[i][j] = lcs[i][j+1]
				}
			}
		}
		var lines []string
		i, j := 0, 0
		for i < n && j < m && len(lines) < 500 {
			switch {
			case a[i] == b[j]:
				lines = append(lines, "  "+a[i])
				i++
				j++
			case lcs[i+1][j] >= lcs[i][j+1]:
				lines = append(lines, "- "+a[i])
				out.Removed++
				i++
			default:
				lines = append(lines, "+ "+b[j])
				out.Added++
				j++
			}
		}
		for ; i < n && len(lines) < 500; i++ {
			lines = append(lines, "- "+a[i])
			out.Removed++
		}
		for ; j < m && len(lines) < 500; j++ {
			lines = append(lines, "+ "+b[j])
			out.Added++
		}
		out.TextLines = lines
		if out.Added == 0 && out.Removed == 0 {
			out.Summary = "两次响应内容一致"
		} else {
			out.Summary = fmt.Sprintf("文本差异：新增 %d 行，删除 %d 行", out.Added, out.Removed)
		}
		return out
	}
	// Very large texts: compare line by line for the common length.
	maxN := len(a)
	if len(b) > maxN {
		maxN = len(b)
	}
	for i := 0; i < maxN && len(out.TextLines) < 500; i++ {
		switch {
		case i >= len(a):
			out.TextLines = append(out.TextLines, "+ "+b[i])
			out.Added++
		case i >= len(b):
			out.TextLines = append(out.TextLines, "- "+a[i])
			out.Removed++
		case a[i] != b[i]:
			out.TextLines = append(out.TextLines, "- "+a[i])
			out.TextLines = append(out.TextLines, "+ "+b[i])
			out.Added++
			out.Removed++
		default:
			out.TextLines = append(out.TextLines, "  "+a[i])
		}
	}
	if out.Added == 0 && out.Removed == 0 {
		out.Summary = "两次响应内容一致"
	} else {
		out.Summary = fmt.Sprintf("文本差异：变更 %d 行", out.Added)
	}
	return out
}

// ---------- preview & diagnostics ----------

// htmlToText turns an HTML response into readable plain text.
func htmlToText(body string) string {
	var b strings.Builder
	lowered := strings.ToLower(body)
	lineBreak := func() {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteString("\n")
		}
	}
	for i := 0; i < len(body); {
		if body[i] != '<' {
			b.WriteByte(body[i])
			i++
			continue
		}
		end := strings.IndexByte(body[i:], '>')
		if end < 0 {
			break
		}
		tag := body[i+1 : i+end]
		i += end + 1
		lower := strings.ToLower(strings.TrimSpace(tag))
		name := lower
		if k := strings.IndexAny(name, " \n\r\t/"); k >= 0 {
			name = name[:k]
		}
		if strings.HasPrefix(lower, "!") || strings.HasPrefix(lower, "?") {
			continue
		}
		if strings.HasPrefix(lower, "/") {
			switch strings.TrimPrefix(name, "/") {
			case "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "table", "section", "article":
				lineBreak()
			}
			continue
		}
		switch name {
		case "script", "style":
			closeTag := "</" + name
			if at := strings.Index(lowered[i:], closeTag); at >= 0 {
				i += at
				if gt := strings.IndexByte(body[i:], '>'); gt >= 0 {
					i += gt + 1
				} else {
					i = len(body)
				}
			} else {
				i = len(body)
			}
		case "br":
			b.WriteString("\n")
		case "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "table", "section", "article":
			lineBreak()
		}
	}
	text := html.UnescapeString(b.String())
	lines := strings.Split(text, "\n")
	var out []string
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		out = append(out, strings.Join(fields, " "))
	}
	return strings.Join(out, "\n")
}

// classifyResponseError turns a transport error into a title and an
// actionable hint for the diagnostics banner.
func classifyResponseError(errText string) (title, hint string) {
	lower := strings.ToLower(errText)
	switch {
	case strings.Contains(lower, "x509") || strings.Contains(lower, "certificate") || strings.Contains(lower, "tls") && strings.Contains(lower, "handshake"):
		return "TLS 证书校验失败", "目标站点使用了自签名或不受信任的证书；可在请求的「设置」页签关闭「校验 TLS 证书」，或配置客户端证书。"
	case strings.Contains(errText, "请求超时") || strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return "请求超时", "可在请求的「设置」页签调大超时时间，或检查目标服务是否响应缓慢。"
	case strings.Contains(errText, "请求已取消") || strings.Contains(lower, "context canceled"):
		return "请求已取消", "请求被手动取消，可重新发送。"
	case strings.Contains(lower, "no such host") || strings.Contains(lower, "server misbehaving"):
		return "域名解析失败", "请检查 URL 中的主机名是否正确，以及网络或代理设置是否可用。"
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "connect:") || strings.Contains(lower, "no route to host"):
		return "无法连接到服务器", "请确认服务已启动、地址与端口正确；如经代理访问，请检查请求的代理设置。"
	case strings.Contains(lower, "proxyconnect") || strings.Contains(lower, "proxy"):
		return "代理连接失败", "请检查请求或全局的代理设置，或改用 direct 直连。"
	case strings.Contains(lower, "eof") || strings.Contains(lower, "connection reset"):
		return "连接被中断", "服务端提前关闭了连接，可重试或检查服务端日志。"
	default:
		_ = httpclient.Response{}
		return "请求失败", "请查看下方错误详情，或切换到 Trace 页签查看连接信息。"
	}
}
