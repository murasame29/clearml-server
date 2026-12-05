package queue

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
)

// requireFields reports every missing field in one validation error, like the JSON schema validator.
func requireFields(data map[string]any, names ...string) error {
	for _, name := range names {
		if v, ok := data[name]; !ok || v == nil {
			quoted := make([]string, len(names))
			for i, n := range names {
				quoted[i] = "'" + n + "'"
			}
			return domain.ErrValidation(fmt.Sprintf("data must contain [%s] properties", strings.Join(quoted, ", ")))
		}
	}
	return nil
}

func typeError(key, want string) error {
	return domain.ErrValidation(fmt.Sprintf("data.%s must be %s", key, want))
}

func optString(data map[string]any, key string) (string, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return "", false, nil
	}
	s, isStr := v.(string)
	if !isStr {
		return "", false, typeError(key, "string")
	}
	return s, true, nil
}

func optBool(data map[string]any, key string, def bool) (bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return def, nil
	}
	b, isBool := v.(bool)
	if !isBool {
		return false, typeError(key, "boolean")
	}
	return b, nil
}

func asFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int32:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	}
	return 0, false
}

func optInt(data map[string]any, key string, def int) (int, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return def, false, nil
	}
	f, isNum := asFloat(v)
	if !isNum || f != math.Trunc(f) {
		return 0, false, typeError(key, "integer")
	}
	return int(f), true, nil
}

func optFloat(data map[string]any, key string) (float64, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	f, isNum := asFloat(v)
	if !isNum {
		return 0, false, typeError(key, "number")
	}
	return f, true, nil
}

func optStringList(data map[string]any, key string) ([]string, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return nil, false, nil
	}
	switch list := v.(type) {
	case []string:
		return append([]string(nil), list...), true, nil
	case []any:
		out := make([]string, 0, len(list))
		for i, item := range list {
			s, isStr := item.(string)
			if !isStr {
				return nil, false, domain.ErrValidation(fmt.Sprintf("data.%s[%d] must be string", key, i))
			}
			out = append(out, s)
		}
		return out, true, nil
	}
	return nil, false, typeError(key, "array")
}

// parseMetadataItem reads {key, type, value}; all three are required strings.
func parseMetadataItem(path string, raw any) (domain.MetadataItem, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return domain.MetadataItem{}, domain.ErrValidation(fmt.Sprintf("data.%s must be object", path))
	}
	var item domain.MetadataItem
	fields := []struct {
		name string
		dst  *string
	}{{"key", &item.Key}, {"type", &item.Type}, {"value", &item.Value}}
	for _, f := range fields {
		v, ok := obj[f.name]
		if !ok || v == nil {
			return item, domain.ErrValidation(fmt.Sprintf("data.%s must contain ['key', 'type', 'value'] properties", path))
		}
		s, isStr := v.(string)
		if !isStr {
			return item, domain.ErrValidation(fmt.Sprintf("data.%s.%s must be string", path, f.name))
		}
		*f.dst = s
	}
	return item, nil
}

// parseMetadataMap reads a {key: item} metadata object.
func parseMetadataMap(data map[string]any, key string) (map[string]domain.MetadataItem, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return nil, false, nil
	}
	obj, isObj := v.(map[string]any)
	if !isObj {
		return nil, false, typeError(key, "object")
	}
	out := make(map[string]domain.MetadataItem, len(obj))
	for k, raw := range obj {
		item, err := parseMetadataItem(key+"."+k, raw)
		if err != nil {
			return nil, false, err
		}
		out[k] = item
	}
	return out, true, nil
}

// parseMetadataList reads a non-empty list of metadata items.
func parseMetadataList(data map[string]any, key string) ([]domain.MetadataItem, error) {
	raw, ok := data[key].([]any)
	if !ok {
		return nil, typeError(key, "array")
	}
	if len(raw) < 1 {
		return nil, domain.ErrValidation(fmt.Sprintf("data.%s must contain at least 1 items", key))
	}
	items := make([]domain.MetadataItem, 0, len(raw))
	for i, r := range raw {
		item, err := parseMetadataItem(fmt.Sprintf("%s[%d]", key, i), r)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}
