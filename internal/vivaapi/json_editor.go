package vivaapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

const (
	jsonTypeColumnWidth float32 = 96
	jsonIndexWidth      float32 = 36
	jsonDeleteWidth     float32 = 40
	jsonEnableWidth     float32 = 26
	jsonColumnGap       float32 = 4
	jsonRowPad          float32 = 4
	jsonIndent          float32 = 14
	jsonScrollPad       float32 = 6
	jsonMinValueWidth   float32 = 100
)

// jsonFieldRoom 返回扣除缩进、类型和操作列后，字段名与值可以共用的宽度。
func (m *model) jsonFieldRoom(depth int) float32 {
	return m.requestPaneWidth() - 2 - 24 - 2*jsonScrollPad -
		float32(depth)*jsonIndent - 2*jsonRowPad - jsonEnableWidth - jsonTypeColumnWidth - jsonDeleteWidth - 4*jsonColumnGap
}

// jsonKeyWidth 使用输入框实际的等宽字体测量同级字段名，并给值列留出空间。
func (m *model) jsonKeyWidth(children []*jsonTree, depth int) float32 {
	theme := ui.PageTheme()
	style := gfx.TextStyle{Size: theme.Metrics.FontSizeM}
	padding := 2*theme.Metrics.TextInsetX() + 6
	limit := max(84, m.jsonFieldRoom(depth)-jsonMinValueWidth)
	width := float32(84)
	for _, child := range children {
		width = max(width, ui.Canvas().TextWidthStyle(child.Key, style)+padding)
		if width >= limit {
			return limit
		}
	}
	return width
}

// jsonNodeTypes are the field types offered by the JSON structure editor.
var jsonNodeTypes = []string{"string", "integer", "number", "boolean", "object", "array", "null"}

func jsonKindLabel(kind string) string {
	switch kind {
	case "string":
		return "字符串"
	case "integer":
		return "整数"
	case "number":
		return "数字"
	case "boolean":
		return "布尔"
	case "object":
		return "对象"
	case "array":
		return "数组"
	case "null":
		return "null"
	default:
		return kind
	}
}

// jsonTree is one editable node of a JSON body: an object field, an array item
// or the root value. Children keep their order.
type jsonTree struct {
	ID       string
	Key      string
	Kind     string
	Value    string
	Children []*jsonTree
}

func newJSONNode(seq *int, kind string) *jsonTree {
	*seq = *seq + 1
	n := &jsonTree{ID: fmt.Sprintf("jn_%d", *seq), Kind: kind}
	switch kind {
	case "integer", "number":
		n.Value = "0"
	case "boolean":
		n.Value = "true"
	case "null":
		n.Value = ""
	}
	return n
}

func normalizeJSONNode(n *jsonTree) {
	switch n.Kind {
	case "boolean":
		if n.Value != "true" && n.Value != "false" {
			n.Value = "true"
		}
	case "null":
		n.Value = ""
	case "string", "integer", "number":
		if n.Kind == "integer" || n.Kind == "number" {
			if strings.TrimSpace(n.Value) == "" {
				n.Value = "0"
			}
		}
	case "object", "array":
	default:
		n.Kind = "string"
	}
}

func uniqueFieldName(parent *jsonTree) string {
	used := make(map[string]bool, len(parent.Children))
	for _, c := range parent.Children {
		used[c.Key] = true
	}
	for i := 1; ; i++ {
		name := fmt.Sprintf("field%d", i)
		if !used[name] {
			return name
		}
	}
}

func validJSONNumber(s string, integer bool) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return false
	}
	if integer && strings.ContainsAny(t, ".eE") {
		return false
	}
	if t[0] != '-' && (t[0] < '0' || t[0] > '9') {
		return false
	}
	return json.Valid([]byte(t))
}

// parseJSONTree parses JSON preserving field order. Empty text is an empty
// object root.
func parseJSONTree(raw string, seq *int) (*jsonTree, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return newJSONNode(seq, "object"), nil
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	root, err := decodeJSONValue(dec, seq)
	if err != nil {
		return nil, err
	}
	if tok, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("JSON 之后还有多余内容：%v", tok)
		}
		return nil, err
	}
	return root, nil
}

func decodeJSONValue(dec *json.Decoder, seq *int) (*jsonTree, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			n := newJSONNode(seq, "object")
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := kt.(string)
				if !ok {
					return nil, errors.New("对象的键必须是字符串")
				}
				child, err := decodeJSONValue(dec, seq)
				if err != nil {
					return nil, err
				}
				child.Key = key
				n.Children = append(n.Children, child)
			}
			if _, err := dec.Token(); err != nil { // closing '}'
				return nil, err
			}
			return n, nil
		case '[':
			n := newJSONNode(seq, "array")
			for dec.More() {
				child, err := decodeJSONValue(dec, seq)
				if err != nil {
					return nil, err
				}
				n.Children = append(n.Children, child)
			}
			if _, err := dec.Token(); err != nil { // closing ']'
				return nil, err
			}
			return n, nil
		}
		return nil, fmt.Errorf("意外的分隔符 %q", t)
	case string:
		n := newJSONNode(seq, "string")
		n.Value = t
		return n, nil
	case json.Number:
		s := t.String()
		if strings.ContainsAny(s, ".eE") {
			n := newJSONNode(seq, "number")
			n.Value = s
			return n, nil
		}
		n := newJSONNode(seq, "integer")
		n.Value = s
		return n, nil
	case bool:
		n := newJSONNode(seq, "boolean")
		if t {
			n.Value = "true"
		} else {
			n.Value = "false"
		}
		return n, nil
	case nil:
		return newJSONNode(seq, "null"), nil
	}
	return nil, fmt.Errorf("未知的 JSON 值 %v", tok)
}

// encodeJSONTree renders the tree as pretty-printed JSON with two-space
// indentation, keeping field order.
func encodeJSONTree(root *jsonTree) string {
	var b strings.Builder
	writeJSONNode(&b, root, 0)
	return b.String()
}

func writeJSONNode(b *strings.Builder, n *jsonTree, indent int) {
	pad := strings.Repeat("  ", indent)
	switch n.Kind {
	case "object":
		if len(n.Children) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		inner := strings.Repeat("  ", indent+1)
		for i, c := range n.Children {
			b.WriteString(inner)
			key, _ := json.Marshal(c.Key)
			b.Write(key)
			b.WriteString(": ")
			writeJSONNode(b, c, indent+1)
			if i < len(n.Children)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(pad)
		b.WriteByte('}')
	case "array":
		if len(n.Children) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		inner := strings.Repeat("  ", indent+1)
		for i, c := range n.Children {
			b.WriteString(inner)
			writeJSONNode(b, c, indent+1)
			if i < len(n.Children)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(pad)
		b.WriteByte(']')
	case "string":
		enc, _ := json.Marshal(n.Value)
		b.Write(enc)
	case "integer":
		trimmed := strings.TrimSpace(n.Value)
		if validJSONNumber(trimmed, true) {
			b.WriteString(trimmed)
		} else {
			b.WriteString("0")
		}
	case "number":
		trimmed := strings.TrimSpace(n.Value)
		if validJSONNumber(trimmed, false) {
			b.WriteString(trimmed)
		} else {
			b.WriteString("0")
		}
	case "boolean":
		if n.Value == "true" {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	default:
		b.WriteString("null")
	}
}

// ensureJSONTree keeps the editable tree in step with the request's raw JSON.
// Text changed in the source editor causes a re-parse; edits made in the tree
// keep the tree as the source of truth.
func (m *model) ensureJSONTree(item *store.Item, req *store.Request) {
	key := item.ID + "|" + req.Body.Type
	if m.jsonKey == key && m.jsonSyncedRaw == req.Body.Raw && (m.jsonRoot != nil || m.jsonErr != "") {
		return
	}
	root, err := parseJSONTree(req.Body.Raw, &m.jsonSeq)
	m.jsonKey = key
	m.jsonSyncedRaw = req.Body.Raw
	if err != nil {
		m.jsonRoot = nil
		m.jsonErr = err.Error()
		return
	}
	m.jsonRoot = root
	m.jsonErr = ""
}

func (m *model) applyJSONTree(req *store.Request) {
	if m.jsonRoot == nil {
		return
	}
	raw := encodeJSONTree(m.jsonRoot)
	req.Body.Raw = raw
	m.jsonSyncedRaw = raw
	// The source editor rebuilds from the new raw text next time it is shown.
	m.bodyKey = ""
	m.persist()
}

func (m *model) jsonStructureView(theme gfx.Theme, item *store.Item, req *store.Request) {
	m.ensureJSONTree(item, req)
	if m.jsonRoot == nil {
		ui.Column().Grow(1).Pad(12).Gap(8).Children(func() {
			ui.Text("当前请求体不是有效的 JSON，无法用结构视图编辑。").Color(theme.Danger)
			ui.Text(m.jsonErr).FontSize(12).Muted().Mono()
			ui.Text("请切换到「源码」修正后再回来。").Muted().FontSize(12)
		})
		return
	}
	ui.Scroll().Grow(1).FillWidth().PadSides(2, jsonScrollPad, jsonScrollPad, jsonScrollPad).Gap(2).Children(func() {
		ui.Column().Gap(2).Children(func() {
			muted := theme.MutedForeground
			if m.requestPaneWidth() >= 560 {
				switch m.jsonRoot.Kind {
				case "object":
					ui.Row().FillWidth().Gap(jsonColumnGap).Items(ui.Center).PadSides(2, jsonRowPad, 2, jsonRowPad).PadLeft(jsonIndent + jsonRowPad).Children(func() {
						ui.Text("启用").FontSize(10).Color(muted).Width(jsonEnableWidth).TextCenter()
						ui.Text("字段名").FontSize(11).Color(muted).Width(m.jsonKeyWidth(m.jsonRoot.Children, 1))
						ui.Text("类型").FontSize(11).Color(muted).Width(jsonTypeColumnWidth)
						ui.Text("值").FontSize(11).Color(muted).Grow(1)
						ui.Text("操作").FontSize(11).Color(muted).Width(jsonDeleteWidth).TextCenter()
					})
				case "array":
					ui.Row().FillWidth().Gap(jsonColumnGap).Items(ui.Center).PadSides(2, jsonRowPad, 2, jsonRowPad).PadLeft(jsonIndent + jsonRowPad).Children(func() {
						ui.Text("启用").FontSize(10).Color(muted).Width(jsonEnableWidth).TextCenter()
						ui.Text("索引").FontSize(11).Color(muted).Width(jsonIndexWidth)
						ui.Text("类型").FontSize(11).Color(muted).Width(jsonTypeColumnWidth)
						ui.Text("值").FontSize(11).Color(muted).Grow(1)
						ui.Text("操作").FontSize(11).Color(muted).Width(jsonDeleteWidth).TextCenter()
					})
				}
			}
			m.jsonNodeRows(theme, req, m.jsonRoot, 0, nil, -1, true, 0, "")
		})
	})
}

func jsonFieldEnabled(req *store.Request, path string) bool {
	for _, p := range req.Body.DisabledJSON {
		if p == path {
			return false
		}
	}
	return true
}

func setJSONFieldEnabled(req *store.Request, path string, on bool) {
	kept := req.Body.DisabledJSON[:0]
	for _, p := range req.Body.DisabledJSON {
		if p != path {
			kept = append(kept, p)
		}
	}
	req.Body.DisabledJSON = kept
	if !on {
		req.Body.DisabledJSON = append(req.Body.DisabledJSON, path)
	}
}

func (m *model) jsonNodeRows(theme gfx.Theme, req *store.Request, node *jsonTree, depth int, parent *jsonTree, index int, isRoot bool, keyWidth float32, path string) {
	ui.Key(node.ID)
	changed := false
	narrow := m.requestPaneWidth() < 560
	rowBg := gfx.Color{}
	if isRoot {
		rowBg = theme.Muted.WithAlpha(0.45)
	} else if parent != nil && index%2 == 1 {
		rowBg = theme.Muted.WithAlpha(0.28)
	}
	enabledControl := func() {
		ui.Row().Width(jsonEnableWidth).Justify(ui.Center).Children(func() {
			if isRoot || parent == nil {
				return
			}
			if toggleCheck(theme, jsonFieldEnabled(req, path), "字段启用").Tooltip("取消勾选后，发送请求时不带这个字段").Clicked() {
				setJSONFieldEnabled(req, path, !jsonFieldEnabled(req, path))
				m.persist()
			}
		})
	}
	keyControl := func() {
		if parent == nil {
			return
		}
		if parent.Kind == "array" {
			ui.Text(fmt.Sprintf("[%d]", index)).FontSize(11).Muted().Mono().Width(jsonIndexWidth)
		}
		if parent.Kind == "object" {
			keyField := ui.TextField(&node.Key, "字段名", "字段名").Small()
			if narrow {
				keyField = keyField.Grow(1)
			} else {
				keyField = keyField.Width(keyWidth)
			}
			if node.Key != "" {
				keyField.Tooltip(node.Key)
			}
			if keyField.Changed() {
				changed = true
			}
		}
	}
	typeControl := func() {
		width := jsonTypeColumnWidth
		if narrow {
			width = 84
		}
		typeSel := ui.Select(&node.Kind, jsonNodeTypes, jsonKindLabel).Width(width).Label("字段类型")
		if typeSel.Changed() {
			normalizeJSONNode(node)
			changed = true
		}
	}
	valueControl := func() {
		switch node.Kind {
		case "string":
			nameWidth := keyWidth
			if parent != nil && parent.Kind == "array" {
				nameWidth = jsonIndexWidth
			}
			valueRoom := m.jsonFieldRoom(depth) - nameWidth - 2*theme.Metrics.TextInsetX()
			if narrow {
				valueRoom = m.requestPaneWidth() - 2 - 24 - 2*jsonScrollPad - float32(depth)*jsonIndent - 2*jsonRowPad
			}
			style := gfx.TextStyle{Size: theme.Metrics.FontSizeM}
			if !strings.Contains(node.Value, "\n") && ui.Canvas().TextWidthStyle(node.Value, style) <= valueRoom {
				// A short single-line string is a normal one-row field; a
				// TextArea would take two rows even for a few characters.
				f := ui.TextField(&node.Value, "字段值", "文本值").Grow(1).Small()
				if f.Changed() {
					changed = true
				}
			} else {
				// Long or multi-line text shows the whole string, wrapped,
				// instead of clipping it to one line of the row.
				f := ui.TextArea(&node.Value, "字段值", "文本值").Grow(1).Small().AutoGrow(8).MaxHeight(160)
				if f.Changed() {
					changed = true
				}
			}
		case "integer":
			f := ui.TextField(&node.Value, "字段值", "整数，例如 1").Grow(1).Small()
			f = f.Invalid(node.Value != "" && !validJSONNumber(node.Value, true))
			if f.Changed() {
				changed = true
			}
		case "number":
			f := ui.TextField(&node.Value, "字段值", "数字，例如 1.5").Grow(1).Small()
			f = f.Invalid(node.Value != "" && !validJSONNumber(node.Value, false))
			if f.Changed() {
				changed = true
			}
		case "boolean":
			ui.Row().Grow(1).Children(func() {
				sel := ui.Select(&node.Value, []string{"true", "false"}, nil).Width(110).Label("字段值")
				if sel.Changed() {
					changed = true
				}
			})
		case "null":
			ui.Text("null").Muted().FontSize(12).Grow(1)
		case "object":
			ui.Text(fmt.Sprintf("%d 个字段", len(node.Children))).Muted().FontSize(12).Grow(1)
		case "array":
			ui.Text(fmt.Sprintf("%d 个元素", len(node.Children))).Muted().FontSize(12).Grow(1)
		}
	}
	deleteControl := func() {
		if !isRoot && parent != nil {
			p, idx := parent, index
			nodeID := node.ID
			m.deleteButton("json:"+nodeID, "删除该字段", func() {
				if idx >= 0 && idx < len(p.Children) {
					p.Children = append(p.Children[:idx], p.Children[idx+1:]...)
					m.applyJSONTree(req)
				}
			})
		}
	}
	if narrow {
		// Two lines: the value field keeps its own full-width line when the
		// pane is too narrow for the key, type and action columns beside it.
		ui.Column().FillWidth().Gap(4).PadSides(2, jsonRowPad, 2, jsonRowPad).PadLeft(float32(depth)*jsonIndent + jsonRowPad).Radius(skin.Radius(6)).Background(rowBg).Children(func() {
			ui.Row().FillWidth().Gap(jsonColumnGap).Items(ui.Center).Children(func() {
				enabledControl()
				keyControl()
				typeControl()
				deleteControl()
			})
			ui.Row().FillWidth().Gap(jsonColumnGap).Items(ui.Center).Children(func() {
				valueControl()
			})
		})
	} else {
		ui.Row().FillWidth().Gap(jsonColumnGap).Items(ui.Center).PadSides(2, jsonRowPad, 2, jsonRowPad).PadLeft(float32(depth)*jsonIndent + jsonRowPad).Radius(skin.Radius(6)).Background(rowBg).Children(func() {
			enabledControl()
			keyControl()
			typeControl()
			valueControl()
			deleteControl()
		})
	}
	if changed {
		m.applyJSONTree(req)
	}
	if node.Kind == "object" || node.Kind == "array" {
		var childKeyWidth float32
		if node.Kind == "object" {
			childKeyWidth = m.jsonKeyWidth(node.Children, depth+1)
		}
		for i := range node.Children {
			child := node.Children[i]
			childPath := store.ChildIndexPointer(path, i)
			if node.Kind == "object" {
				childPath = store.ChildKeyPointer(path, child.Key)
			}
			m.jsonNodeRows(theme, req, child, depth+1, node, i, false, childKeyWidth, childPath)
		}
		addLabel := "＋ 添加字段"
		if node.Kind == "array" {
			addLabel = "＋ 添加元素"
		}
		ui.Row().PadLeft(float32(depth+1)*16 + 6).Children(func() {
			if ui.Button(addLabel).XSmall().Ghost().Clicked() {
				target := node
				ui.After(func() {
					child := newJSONNode(&m.jsonSeq, "string")
					if target.Kind == "object" {
						child.Key = uniqueFieldName(target)
					}
					target.Children = append(target.Children, child)
					m.applyJSONTree(req)
				})
			}
		})
	}
}
