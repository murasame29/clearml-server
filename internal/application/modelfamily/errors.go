package modelfamily

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNotFound is returned by stores when a requested document does not exist.
var ErrNotFound = errors.New("not found")

// APIError carries a ClearML API error code, subcode, message and error data.
type APIError struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *APIError) Error() string { return e.Msg }

// NewAPIError builds an error with the ClearML "<default> (<extra>): k=v, ..." message format.
func NewAPIError(code, subcode int, defaultMsg, extra string, kv ...any) *APIError {
	msg := defaultMsg
	if extra != "" {
		msg += " (" + extra + ")"
	}
	data := map[string]any{}
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		key := fmt.Sprint(kv[i])
		data[key] = kv[i+1]
		parts = append(parts, key+"="+formatKwarg(kv[i+1]))
	}
	if len(parts) > 0 {
		msg += ": " + strings.Join(parts, ", ")
	}
	return &APIError{Code: code, Subcode: subcode, Msg: msg, Data: data}
}

func formatKwarg(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case string:
		return t
	case bool:
		if t {
			return "True"
		}
		return "False"
	case []string:
		items := make([]string, len(t))
		copy(items, t)
		return "(" + strings.Join(items, ", ") + ")"
	case []any:
		items := make([]string, len(t))
		for i, item := range t {
			items[i] = fmt.Sprint(item)
		}
		return "(" + strings.Join(items, ", ") + ")"
	}
	return fmt.Sprint(v)
}

func InvalidModelID(extra string, kv ...any) *APIError {
	return NewAPIError(400, 201, "invalid model id", extra, kv...)
}

func InvalidTaskID(extra string, kv ...any) *APIError {
	return NewAPIError(400, 101, "invalid task id", extra, kv...)
}

func InvalidProjectID(extra string, kv ...any) *APIError {
	return NewAPIError(400, 401, "invalid project id", extra, kv...)
}

func MissingTaskFields(extra string, kv ...any) *APIError {
	return NewAPIError(400, 122, "task is missing expected fields", extra, kv...)
}

func InvalidTaskStatus(extra string, kv ...any) *APIError {
	return NewAPIError(400, 110, "invalid task status", extra, kv...)
}

func MissingRequiredFields(extra string, kv ...any) *APIError {
	return NewAPIError(400, 11, "missing required fields", extra, kv...)
}

func ValidationError(extra string, kv ...any) *APIError {
	return NewAPIError(400, 12, "validation error", extra, kv...)
}

func InvalidFields(extra string, kv ...any) *APIError {
	return NewAPIError(400, 14, "fields not defined for object", extra, kv...)
}

func FieldsValueError(extra string, kv ...any) *APIError {
	return NewAPIError(400, 16, "invalid value for fields", extra, kv...)
}

func InvalidRegex(extra string, kv ...any) *APIError {
	return NewAPIError(400, 21, "malformed regular expression", extra, kv...)
}

func ModelIsReady(extra string, kv ...any) *APIError {
	return NewAPIError(400, 203, "model is ready", extra, kv...)
}

func ModelInUse(extra string, kv ...any) *APIError {
	return NewAPIError(400, 205, "model is used by tasks", extra, kv...)
}

func ModelCreatingTaskExists(extra string, kv ...any) *APIError {
	return NewAPIError(400, 206, "task that created this model exists", extra, kv...)
}

func NotSupportedMoved(extra string, kv ...any) *APIError {
	return NewAPIError(301, 1, "this endpoint is no longer supported for the requested API version", extra, kv...)
}

func NoWritePermission(extra string, kv ...any) *APIError {
	return NewAPIError(403, 21, "forbidden (modification not allowed)", extra, kv...)
}

func InternalError(extra string, kv ...any) *APIError {
	return NewAPIError(500, 0, "general server error", extra, kv...)
}
