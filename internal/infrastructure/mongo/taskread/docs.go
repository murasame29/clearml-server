package taskread

import (
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// normalize turns BSON values into plain JSON-friendly Go values.
func normalize(v any) any {
	switch t := v.(type) {
	case bson.M:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalize(val)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalize(val)
		}
		return out
	case bson.D:
		out := make(map[string]any, len(t))
		for _, e := range t {
			out[e.Key] = normalize(e.Value)
		}
		return out
	case bson.A:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalize(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalize(val)
		}
		return out
	case bson.DateTime:
		return contract.JSONTime(t.Time())
	case time.Time:
		return contract.JSONTime(t)
	case bson.ObjectID:
		return t.Hex()
	case bson.Decimal128:
		return t.String()
	case bson.Null:
		return nil
	}
	return v
}

// projectDict ports utilities.dicts.project_dict.
func projectDict(data map[string]any, projection []string) map[string]any {
	result := map[string]any{}
	sorted := append([]string(nil), projection...)
	sort.Strings(sorted)
	for _, p := range sorted {
		copyPath(strings.Split(p, "."), data, result)
	}
	return result
}

func copyPath(parts []string, src, dst map[string]any) {
	for depth, part := range parts[:len(parts)-1] {
		srcPart, ok := src[part]
		if !ok {
			return
		}
		switch t := srcPart.(type) {
		case map[string]any:
			next, isMap := dst[part].(map[string]any)
			if !isMap {
				next = map[string]any{}
				dst[part] = next
			}
			src, dst = t, next
		case []any:
			existing, _ := dst[part].([]any)
			if existing == nil {
				existing = make([]any, len(t))
				for i := range existing {
					existing[i] = map[string]any{}
				}
				dst[part] = existing
			} else if len(existing) != len(t) {
				return
			}
			for i, item := range t {
				s, sOK := item.(map[string]any)
				d, dOK := existing[i].(map[string]any)
				if sOK && dOK {
					copyPath(parts[depth+1:], s, d)
				}
			}
			return
		default:
			return
		}
	}
	last := parts[len(parts)-1]
	if val, ok := src[last]; ok {
		dst[last] = val
	}
}

// excludeFields ports exclude_fields_from_dict (in place).
func excludeFields(data map[string]any, fields []string) {
	paths := make([]string, len(fields))
	copy(paths, fields)
	sort.Strings(paths)
	for _, p := range paths {
		parts := strings.Split(p, ".")
		node := data
		ok := true
		for _, part := range parts[:len(parts)-1] {
			next, isMap := node[part].(map[string]any)
			if !isMap || len(node) == 0 {
				ok = false
				break
			}
			node = next
		}
		if ok {
			delete(node, parts[len(parts)-1])
		}
	}
}
