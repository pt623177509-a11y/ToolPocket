package store

import (
	"encoding/json"
	"reflect"
	"sort"
)

// JSONStringDiff lists the JSON Pointers of the values that differ between two
// JSON documents, comparing them by content. It reports false when a difference
// is not one string edited to another (an item added or removed, a flag
// toggled), so a caller can tell typing in a field from a structural change.
func JSONStringDiff(a, b []byte) ([]string, bool) {
	if len(a) == 0 || len(b) == 0 {
		return nil, false
	}
	var va, vb any
	if err := json.Unmarshal(a, &va); err != nil {
		return nil, false
	}
	if err := json.Unmarshal(b, &vb); err != nil {
		return nil, false
	}
	var out []string
	if !diffStrings(va, vb, "", &out) {
		return nil, false
	}
	sort.Strings(out)
	return out, true
}

func diffStrings(x, y any, path string, out *[]string) bool {
	switch xv := x.(type) {
	case string:
		yv, ok := y.(string)
		if !ok {
			return false
		}
		if xv != yv {
			*out = append(*out, path)
		}
		return true
	case map[string]any:
		yv, ok := y.(map[string]any)
		if !ok || len(yv) != len(xv) {
			return false
		}
		for k, xc := range xv {
			yc, exists := yv[k]
			if !exists {
				return false
			}
			if !diffStrings(xc, yc, ChildKeyPointer(path, k), out) {
				return false
			}
		}
		return true
	case []any:
		yv, ok := y.([]any)
		if !ok || len(yv) != len(xv) {
			return false
		}
		for i := range xv {
			if !diffStrings(xv[i], yv[i], ChildIndexPointer(path, i), out) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(x, y)
	}
}
