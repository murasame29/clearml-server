package organization

import (
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"maps"
	"math"
)

// OptString reads an optional string field; present reports whether the key held a non-null value.
func OptString(data map[string]any, key string) (val string, present bool, err error) {
	v, ok := data[key]
	if !ok || v == nil {
		return "", false, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", false, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a string", key))
	}
	return s, true, nil
}

// ReqString reads a required non-empty-key string field.
func ReqString(data map[string]any, key string) (string, error) {
	s, present, err := OptString(data, key)
	if err != nil {
		return "", err
	}
	if !present {
		return "", apierr.ValidationError.New(fmt.Sprintf("Field '%s' is required", key))
	}
	return s, nil
}

// OptBool reads an optional bool with a default.
func OptBool(data map[string]any, key string, def bool) (bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return def, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a boolean", key))
	}
	return b, nil
}

// OptInt reads an optional integer field.
func OptInt(data map[string]any, key string) (val int, present bool, err error) {
	v, ok := data[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	switch t := v.(type) {
	case int:
		return t, true, nil
	case int64:
		return int(t), true, nil
	case float64:
		if t == math.Trunc(t) {
			return int(t), true, nil
		}
	}
	return 0, false, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be an integer", key))
}

// OptStringList reads an optional list of strings.
func OptStringList(data map[string]any, key string) (vals []string, present bool, err error) {
	v, ok := data[key]
	if !ok || v == nil {
		return nil, false, nil
	}
	switch t := v.(type) {
	case []string:
		return t, true, nil
	case []any:
		out := make([]string, len(t))
		for i, x := range t {
			s, ok := x.(string)
			if !ok {
				return nil, false, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a list of strings", key))
			}
			out[i] = s
		}
		return out, true, nil
	}
	return nil, false, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a list of strings", key))
}

// OptMap reads an optional object field.
func OptMap(data map[string]any, key string) (val map[string]any, present bool, err error) {
	v, ok := data[key]
	if !ok || v == nil {
		return nil, false, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be an object", key))
	}
	return m, true, nil
}

// CopyMap returns a shallow copy of m.
func CopyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	maps.Copy(out, m)
	return out
}
