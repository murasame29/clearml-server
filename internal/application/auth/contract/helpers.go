package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/clearml/clearml-server/internal/model"
)

// ErrorResponse converts any error into an API error response.
func ErrorResponse(err error) *model.Response {
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return model.Error(apiErr.Code, apiErr.Subcode, apiErr.Msg, apiErr.Data)
	}
	g := GeneralError("", "ex", err.Error())
	return model.Error(g.Code, g.Subcode, err.Error(), g.Data)
}

// String reads an optional string field; a non-string value is a validation error.
func String(data map[string]any, key string) (string, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return "", false, nil
	}
	s, isStr := v.(string)
	if !isStr {
		return "", false, ValidationError(fmt.Sprintf("%s: must be a string", key))
	}
	return s, true, nil
}

// RequiredString reads a mandatory string field.
func RequiredString(data map[string]any, key string) (string, error) {
	s, ok, err := String(data, key)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ValidationError(fmt.Sprintf("%s is a required property", key))
	}
	return s, nil
}

// Int reads an optional integer field.
func Int(data map[string]any, key string) (int64, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false, ValidationError(fmt.Sprintf("%s: must be an integer", key))
		}
		return i, true, nil
	case int:
		return int64(n), true, nil
	case int64:
		return n, true, nil
	case float64:
		if n != math.Trunc(n) {
			return 0, false, ValidationError(fmt.Sprintf("%s: must be an integer", key))
		}
		return int64(n), true, nil
	}
	return 0, false, ValidationError(fmt.Sprintf("%s: must be an integer", key))
}

// StringList reads an optional list of strings.
func StringList(data map[string]any, key string) ([]string, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return nil, false, nil
	}
	items, isList := v.([]any)
	if !isList {
		if s, isStr := v.(string); isStr {
			return []string{s}, true, nil
		}
		return nil, false, ValidationError(fmt.Sprintf("%s: must be an array", key))
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, isStr := item.(string)
		if !isStr {
			return nil, false, ValidationError(fmt.Sprintf("%s: items must be strings", key))
		}
		out = append(out, s)
	}
	return out, true, nil
}
