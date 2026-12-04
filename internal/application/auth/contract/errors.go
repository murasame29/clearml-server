package contract

import (
	"fmt"
	"strings"
)

// APIError mirrors the Python BaseError code/subcode/message format.
type APIError struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *APIError) Error() string { return e.Msg }

// APICode exposes the ClearML error tuple to the HTTP layer.
func (e *APIError) APICode() (int, int, string, map[string]any) {
	return e.Code, e.Subcode, e.Msg, e.Data
}

func newError(code, subcode int, defaultMsg, extra string, kv []any) *APIError {
	msg := defaultMsg
	if extra != "" {
		msg += " (" + extra + ")"
	}
	data := map[string]any{}
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		key := fmt.Sprint(kv[i])
		data[key] = kv[i+1]
		parts = append(parts, fmt.Sprintf("%s=%s", key, formatValue(kv[i+1])))
	}
	if len(parts) > 0 {
		msg += ": " + strings.Join(parts, ", ")
	}
	return &APIError{Code: code, Subcode: subcode, Msg: msg, Data: data}
}

func formatValue(v any) string {
	switch t := v.(type) {
	case []string:
		return "(" + strings.Join(t, ", ") + ")"
	case nil:
		return "None"
	}
	return fmt.Sprint(v)
}

func InvalidID(extra string, kv ...any) *APIError {
	return newError(400, 10, "invalid object id", extra, kv)
}

func ValidationError(extra string, kv ...any) *APIError {
	return newError(400, 12, "validation error", extra, kv)
}

func FieldsNotAllowedForRole(extra string, kv ...any) *APIError {
	return newError(400, 13, "fields not allowed for role", extra, kv)
}

func FieldsValueError(extra string, kv ...any) *APIError {
	return newError(400, 16, "invalid value for fields", extra, kv)
}

func ImpersonationError(extra string, kv ...any) *APIError {
	return newError(400, 6, "impersonation error", extra, kv)
}

func InvalidHeaders(extra string, kv ...any) *APIError {
	return newError(400, 5, "invalid headers", extra, kv)
}

func InvalidAccessKey(extra string, kv ...any) *APIError {
	return newError(400, 75, "access key not found", extra, kv)
}

func InvalidUser(extra string, kv ...any) *APIError {
	return newError(400, 300, "invalid user", extra, kv)
}

func InvalidUserID(extra string, kv ...any) *APIError {
	return newError(400, 301, "invalid user id", extra, kv)
}

func UserIDExists(extra string, kv ...any) *APIError {
	return newError(400, 302, "user id already exists", extra, kv)
}

func InvalidPreferencesUpdate(extra string, kv ...any) *APIError {
	return newError(400, 305, "Malformed key and/or value", extra, kv)
}

func BadAuthType(extra string, kv ...any) *APIError {
	return newError(401, 10, "unauthorized (bad authentication header type)", extra, kv)
}

func NoCredentials(extra string, kv ...any) *APIError {
	return newError(401, 20, "unauthorized (missing credentials)", extra, kv)
}

func BadCredentials(extra string, kv ...any) *APIError {
	return newError(401, 21, "unauthorized (malformed credentials)", extra, kv)
}

func InvalidCredentials(extra string, kv ...any) *APIError {
	return newError(401, 22, "unauthorized (invalid credentials)", extra, kv)
}

func InvalidToken(extra string, kv ...any) *APIError {
	return newError(401, 30, "invalid token", extra, kv)
}

func GeneralError(extra string, kv ...any) *APIError {
	return newError(500, 0, "general server error", extra, kv)
}

func ExpectedUniqueData(extra string, kv ...any) *APIError {
	return newError(400, 801, "value combination already exists (unique field already contains this value)", extra, kv)
}
