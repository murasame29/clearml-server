// Package organization implements the Mongo/Redis backed repositories behind organization.* APIs.
package organization

import (
	"fmt"
	"reflect"
	"strings"
)

// APIError carries the ClearML error code, subcode and message of a failed call.
type APIError struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *APIError) Error() string { return e.Msg }

// APIErrorInfo lets other layers read the error without importing this package.
func (e *APIError) APIErrorInfo() (int, int, string, map[string]any) {
	return e.Code, e.Subcode, e.Msg, e.Data
}

// NewAPIError builds an error with the message layout used by the Python BaseError.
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
	if s, ok := v.(string); ok {
		return s
	}
	rv := reflect.ValueOf(v)
	if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
		items := make([]string, rv.Len())
		for i := range items {
			items[i] = fmt.Sprint(rv.Index(i).Interface())
		}
		return "(" + strings.Join(items, ", ") + ")"
	}
	if v == nil {
		return "None"
	}
	return fmt.Sprint(v)
}

func ValidationError(extra string, kv ...any) *APIError {
	return NewAPIError(400, 12, "validation error", extra, kv...)
}

func MissingRequiredFields(extra string, kv ...any) *APIError {
	return NewAPIError(400, 11, "missing required fields", extra, kv...)
}

func FieldsValueError(extra string, kv ...any) *APIError {
	return NewAPIError(400, 16, "invalid value for fields", extra, kv...)
}

func InvalidID(extra string, kv ...any) *APIError {
	return NewAPIError(400, 10, "invalid object id", extra, kv...)
}

func InvalidTaskID(kv ...any) *APIError {
	return NewAPIError(400, 101, "invalid task id", "", kv...)
}

func InvalidProjectID(kv ...any) *APIError {
	return NewAPIError(400, 401, "invalid project id", "", kv...)
}

func InvalidProjectName(kv ...any) *APIError {
	return NewAPIError(400, 407, "invalid project name", "", kv...)
}

func InvalidTaskStatus(extra string, kv ...any) *APIError {
	return NewAPIError(400, 110, "invalid task status", extra, kv...)
}

func FailedChangingTaskStatus(kv ...any) *APIError {
	return NewAPIError(400, 121, "failed changing task status. probably someone changed it before you", "", kv...)
}

func NoWritePermission(extra string, kv ...any) *APIError {
	return NewAPIError(403, 21, "forbidden (modification not allowed)", extra, kv...)
}

func DataError(extra string, kv ...any) *APIError {
	return NewAPIError(500, 100, "general data error", extra, kv...)
}
