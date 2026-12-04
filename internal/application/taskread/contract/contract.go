// Package contract holds the types shared by the taskread use case and its Mongo adapter.
package contract

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Document is a task (or joined entity) as returned to API clients.
type Document = map[string]any

// Error carries a ClearML error code, subcode, message and error_data.
type Error struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *Error) Error() string { return e.Msg }

// KV is an ordered error argument rendered as "key=value" in the message.
type KV struct {
	Key   string
	Value any
}

func formatKwarg(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case bool:
		if t {
			return "True"
		}
		return "False"
	case string:
		return t
	case []string:
		return "(" + strings.Join(t, ", ") + ")"
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			parts = append(parts, fmt.Sprint(item))
		}
		return "(" + strings.Join(parts, ", ") + ")"
	default:
		return fmt.Sprint(t)
	}
}

// NewError mirrors apierrors.BaseError message and error_data construction.
func NewError(code, subcode int, defaultMsg, extra string, args ...KV) *Error {
	msg := defaultMsg
	if extra != "" {
		msg += " (" + extra + ")"
	}
	data := map[string]any{}
	if len(args) > 0 {
		parts := make([]string, 0, len(args))
		for _, a := range args {
			parts = append(parts, a.Key+"="+formatKwarg(a.Value))
			data[a.Key] = a.Value
		}
		msg += ": " + strings.Join(parts, ", ")
	}
	return &Error{Code: code, Subcode: subcode, Msg: msg, Data: data}
}

func InvalidTaskID(ids []string) *Error {
	return NewError(400, 101, "invalid task id", "", KV{"ids", ids})
}

func ValidationError(extra string, args ...KV) *Error {
	return NewError(400, 12, "validation error", extra, args...)
}

func MissingRequiredFields(missing []string) *Error {
	return NewError(400, 11, "missing required fields", "", KV{"missing", missing})
}

func InvalidFields(extra string, args ...KV) *Error {
	return NewError(400, 14, "fields not defined for object", extra, args...)
}

func FieldsValueError(extra string, args ...KV) *Error {
	return NewError(400, 16, "invalid value for fields", extra, args...)
}

func InvalidRegexError(extra string) *Error {
	return NewError(400, 21, "malformed regular expression", extra)
}

func InternalError(extra string, args ...KV) *Error {
	return NewError(500, 1, "internal server error", extra, args...)
}

// JSONTime marshals like the Python server (ISO 8601, UTC offset, microseconds only when set).
type JSONTime time.Time

func (t JSONTime) MarshalJSON() ([]byte, error) {
	u := time.Time(t).UTC()
	layout := "2006-01-02T15:04:05+00:00"
	if u.Nanosecond()/1000 != 0 {
		layout = "2006-01-02T15:04:05.000000+00:00"
	}
	return []byte(`"` + u.Format(layout) + `"`), nil
}

// ListRequest describes a get_many / get_many_with_join call.
type ListRequest struct {
	Company string
	// Params is the (escaped) call data: filters, paging, ordering, projection, scroll.
	Params      map[string]any
	AllowPublic bool
	// ExcludeHidden adds the "not hidden" system tag constraint.
	ExcludeHidden bool
	// Join expands reference fields and joins referenced documents per projection.
	Join bool
}

// ListResult is the list outcome; ScrollID is set only for scroll requests.
type ListResult struct {
	Tasks    []Document
	ScrollID string
}

// Repository is the data access port of the task read endpoints.
type Repository interface {
	// FindTasksByID returns the tasks or InvalidTaskID when any id is missing.
	// A non-empty only restricts the returned fields and keeps default-excluded ones.
	FindTasksByID(ctx context.Context, company string, ids []string, allowPublic bool, only []string) ([]Document, error)
	ListTasks(ctx context.Context, req ListRequest) (ListResult, error)
	TaskTypes(ctx context.Context, company string, projects []string) ([]string, error)
	// ConfigurationNames returns the escaped configuration item names per task id.
	ConfigurationNames(ctx context.Context, company string, ids []string, skipEmpty bool) (map[string][]string, error)
	ProjectsWithChildren(ctx context.Context, ids []string) ([]string, error)
}
