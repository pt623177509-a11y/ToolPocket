package store

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
)

// ChildKeyPointer returns the JSON Pointer (RFC 6901) of an object field at
// key inside the value at parent; parent "" is the document root.
func ChildKeyPointer(parent, key string) string {
	key = strings.ReplaceAll(key, "~", "~0")
	key = strings.ReplaceAll(key, "/", "~1")
	return parent + "/" + key
}

// ChildIndexPointer returns the JSON Pointer of the item at index inside the
// array at parent.
func ChildIndexPointer(parent string, index int) string {
	return parent + "/" + strconv.Itoa(index)
}

// orderedJSON is a JSON value that keeps field order for re-encoding.
type orderedJSON struct {
	kind   byte // '{', '[', or 'v' for a scalar
	scalar string
	keys   []string
	values []*orderedJSON
}

func decodeOrderedJSON(dec *json.Decoder) (*orderedJSON, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			n := &orderedJSON{kind: '{'}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := kt.(string)
				child, err := decodeOrderedJSON(dec)
				if err != nil {
					return nil, err
				}
				n.keys = append(n.keys, key)
				n.values = append(n.values, child)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return n, nil
		case '[':
			n := &orderedJSON{kind: '['}
			for dec.More() {
				child, err := decodeOrderedJSON(dec)
				if err != nil {
					return nil, err
				}
				n.values = append(n.values, child)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return n, nil
		}
		return &orderedJSON{kind: 'v', scalar: "null"}, nil
	case string:
		enc, _ := json.Marshal(t)
		return &orderedJSON{kind: 'v', scalar: string(enc)}, nil
	case json.Number:
		return &orderedJSON{kind: 'v', scalar: t.String()}, nil
	case bool:
		if t {
			return &orderedJSON{kind: 'v', scalar: "true"}, nil
		}
		return &orderedJSON{kind: 'v', scalar: "false"}, nil
	}
	return &orderedJSON{kind: 'v', scalar: "null"}, nil
}

func writeOrderedJSON(b *strings.Builder, n *orderedJSON, indent int) {
	pad := strings.Repeat("  ", indent)
	switch n.kind {
	case '{':
		if len(n.keys) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		inner := strings.Repeat("  ", indent+1)
		for i, key := range n.keys {
			b.WriteString(inner)
			name, _ := json.Marshal(key)
			b.Write(name)
			b.WriteString(": ")
			writeOrderedJSON(b, n.values[i], indent+1)
			if i < len(n.keys)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(pad)
		b.WriteByte('}')
	case '[':
		if len(n.values) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		inner := strings.Repeat("  ", indent+1)
		for i, v := range n.values {
			b.WriteString(inner)
			writeOrderedJSON(b, v, indent+1)
			if i < len(n.values)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(pad)
		b.WriteByte(']')
	default:
		b.WriteString(n.scalar)
	}
}

// filterOrderedJSON drops the values whose pointers are disabled.
func filterOrderedJSON(n *orderedJSON, path string, disabled map[string]bool) {
	switch n.kind {
	case '{':
		keptKeys := n.keys[:0]
		keptValues := n.values[:0]
		for i, key := range n.keys {
			childPath := ChildKeyPointer(path, key)
			if disabled[childPath] {
				continue
			}
			filterOrderedJSON(n.values[i], childPath, disabled)
			keptKeys = append(keptKeys, key)
			keptValues = append(keptValues, n.values[i])
		}
		n.keys, n.values = keptKeys, keptValues
	case '[':
		kept := n.values[:0]
		for i, v := range n.values {
			childPath := ChildIndexPointer(path, i)
			if disabled[childPath] {
				continue
			}
			filterOrderedJSON(v, childPath, disabled)
			kept = append(kept, v)
		}
		n.values = kept
	}
}

// FilterJSONBody returns the JSON document without the values at the disabled
// JSON Pointers, keeping field order and numbers as written. An empty list, or
// a document that does not parse, returns raw unchanged.
func FilterJSONBody(raw string, disabled []string) string {
	if len(disabled) == 0 || strings.TrimSpace(raw) == "" {
		return raw
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	root, err := decodeOrderedJSON(dec)
	if err != nil {
		return raw
	}
	if _, err := dec.Token(); err != io.EOF {
		return raw
	}
	set := make(map[string]bool, len(disabled))
	for _, p := range disabled {
		set[p] = true
	}
	filterOrderedJSON(root, "", set)
	var b strings.Builder
	writeOrderedJSON(&b, root, 0)
	return b.String()
}
