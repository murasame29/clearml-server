package project

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// reader extracts typed request fields and reports the first schema violation.
type reader struct {
	data map[string]any
	err  *apiError
}

func newReader(data map[string]any) *reader {
	if data == nil {
		data = map[string]any{}
	}
	return &reader{data: data}
}

func (r *reader) fail(field, want string) {
	if r.err == nil {
		r.err = errValidation(fmt.Sprintf("data.%s must be %s", field, want))
	}
}

func (r *reader) require(fields ...string) {
	var missing []string
	for _, f := range fields {
		if _, ok := r.data[f]; !ok {
			missing = append(missing, f)
		}
	}
	if len(missing) > 0 && r.err == nil {
		quoted := make([]string, len(missing))
		for i, m := range missing {
			quoted[i] = "'" + m + "'"
		}
		r.err = errValidation(fmt.Sprintf("data must contain [%s] properties", join(quoted)))
	}
}

func join(items []string) string {
	var out strings.Builder
	for i, s := range items {
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString(s)
	}
	return out.String()
}

func (r *reader) str(field string) string {
	v, ok := r.data[field]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		r.fail(field, "string")
	}
	return s
}

func (r *reader) has(field string) bool {
	v, ok := r.data[field]
	return ok && v != nil
}

func (r *reader) boolean(field string, def bool) bool {
	v, ok := r.data[field]
	if !ok || v == nil {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		r.fail(field, "boolean")
		return def
	}
	return b
}

func (r *reader) integer(field string, def int) int {
	v, ok := r.data[field]
	if !ok || v == nil {
		return def
	}
	n, ok := toInt(v)
	if !ok {
		r.fail(field, "integer")
		return def
	}
	return n
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	}
	return 0, false
}

// strList reads a list of strings; nullable allows null items.
func (r *reader) strList(field string, nullable bool) ([]string, []bool) {
	v, ok := r.data[field]
	if !ok || v == nil {
		return nil, nil
	}
	items, ok := asAnySlice(v)
	if !ok {
		r.fail(field, "array")
		return nil, nil
	}
	out := make([]string, len(items))
	nulls := make([]bool, len(items))
	for i, item := range items {
		switch t := item.(type) {
		case string:
			out[i] = t
		case nil:
			if !nullable {
				r.fail(fmt.Sprintf("%s[%d]", field, i), "string")
				return nil, nil
			}
			nulls[i] = true
		default:
			r.fail(fmt.Sprintf("%s[%d]", field, i), "string")
			return nil, nil
		}
	}
	return out, nulls
}

func (r *reader) strings(field string) []string {
	out, _ := r.strList(field, false)
	return out
}

func (r *reader) dict(field string) map[string]any {
	v, ok := r.data[field]
	if !ok || v == nil {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		r.fail(field, "object")
		return nil
	}
	return m
}

func asAnySlice(v any) ([]any, bool) {
	switch t := v.(type) {
	case []any:
		return t, true
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (r *reader) enum(field string, allowed []string, def string) string {
	v, ok := r.data[field]
	if !ok || v == nil {
		return def
	}
	s, ok := v.(string)
	if ok {
		if slices.Contains(allowed, s) {
			return s
		}
	}
	if r.err == nil {
		r.err = errValidation(fmt.Sprintf("data.%s must be one of %v", field, allowed))
	}
	return def
}
