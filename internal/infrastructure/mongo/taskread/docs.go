package taskread

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// normalize turns BSON values into plain JSON-friendly Go values. Maps and slices are converted in place,
// so callers must own v (freshly decoded documents).
func normalize(v any) any {
	switch t := v.(type) {
	case bson.M:
		return normalizeMap(t)
	case map[string]any:
		return normalizeMap(t)
	case bson.D:
		out := make(map[string]any, len(t))
		for _, e := range t {
			out[e.Key] = normalize(e.Value)
		}
		return out
	case bson.A:
		return normalizeSlice(t)
	case []any:
		return normalizeSlice(t)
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

func normalizeMap(m map[string]any) map[string]any {
	for k, val := range m {
		m[k] = normalize(val)
	}
	return m
}

func normalizeSlice(s []any) []any {
	for i, val := range s {
		s[i] = normalize(val)
	}
	return s
}

// decodeAll reads every document of the cursor. bson.Unmarshal reuses pooled readers, while Cursor.All
// allocates a 4 KiB bufio.Reader per document.
func decodeAll(ctx context.Context, cur *mongo.Cursor) ([]bson.M, error) {
	defer cur.Close(context.WithoutCancel(ctx))
	out := make([]bson.M, 0, cur.RemainingBatchLength())
	for cur.Next(ctx) {
		var doc bson.M
		if err := bson.Unmarshal(cur.Current, &doc); err != nil {
			return nil, fmt.Errorf("%w", err)
		}
		out = append(out, doc)
	}
	if err := cur.Err(); err != nil {
		// Same message as Cursor.All, which ends up in the error response.
		return nil, fmt.Errorf("%w", err)
	}
	return out, nil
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
