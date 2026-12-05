// Package apierr builds ClearML-compatible API errors (code, subcode, message, data).
package apierr

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

// Error is an API error that maps one-to-one to a ClearML error response.
type Error struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *Error) Error() string { return e.Msg }

// Response converts the error to an API response.
func (e *Error) Response() *model.Response {
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	return model.Error(e.Code, e.Subcode, e.Msg, data)
}

// New formats the message like the Python BaseError: "default (extra): k=v, k2=v2".
// kv is a flat list of key, value pairs.
func New(code, subcode int, defaultMsg, extra string, kv ...any) *Error {
	msg := defaultMsg
	if extra != "" {
		msg += " (" + extra + ")"
	}
	data := map[string]any{}
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		key := fmt.Sprint(kv[i])
		data[key] = kv[i+1]
		parts = append(parts, key+"="+formatValue(kv[i+1]))
	}
	if len(parts) > 0 {
		msg += ": " + strings.Join(parts, ", ")
	}
	return &Error{Code: code, Subcode: subcode, Msg: msg, Data: data}
}

func formatValue(value any) string {
	switch v := value.(type) {
	case nil:
		return "None"
	case string:
		return v
	case bool:
		if v {
			return "True"
		}
		return "False"
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		items := make([]string, rv.Len())
		for i := range items {
			items[i] = fmt.Sprint(rv.Index(i).Interface())
		}
		return "(" + strings.Join(items, ", ") + ")"
	}
	return fmt.Sprint(value)
}

// Coded is implemented by errors of other packages that carry a ClearML code and subcode.
type Coded interface {
	error
	APICode() (code, subcode int, msg string, data map[string]any)
}

// As extracts an API error from err, converting Coded errors of other packages.
func As(err error) (*Error, bool) {
	if apiErr, ok := errors.AsType[*Error](err); ok {
		return apiErr, true
	}
	if coded, ok := errors.AsType[Coded](err); ok {
		code, subcode, msg, data := coded.APICode()
		return &Error{Code: code, Subcode: subcode, Msg: msg, Data: data}, true
	}
	return nil, false
}

// Respond converts any error to a response; unknown errors become a general 500.
func Respond(err error) *model.Response {
	if apiErr, ok := As(err); ok {
		return apiErr.Response()
	}
	return General(err.Error()).Response()
}

func bad(subcode int, msg, extra string, kv ...any) *Error {
	return New(http.StatusBadRequest, subcode, msg, extra, kv...)
}

func server(subcode int, msg, extra string, kv ...any) *Error {
	return New(http.StatusInternalServerError, subcode, msg, extra, kv...)
}

func InvalidID(extra string, kv ...any) *Error { return bad(10, "invalid object id", extra, kv...) }

func MissingRequiredFields(kv ...any) *Error {
	return bad(11, "missing required fields", "", kv...)
}

func Validation(extra string, kv ...any) *Error { return bad(12, "validation error", extra, kv...) }

func FieldsValue(extra string, kv ...any) *Error {
	return bad(16, "invalid value for fields", extra, kv...)
}

func CannotRemoveAllRuns(kv ...any) *Error {
	return bad(160, "at least one pipeline run should be left", "", kv...)
}

func InvalidTaskID(kv ...any) *Error { return bad(101, "invalid task id", "", kv...) }

func InvalidUserID(kv ...any) *Error { return bad(301, "invalid user id", "", kv...) }

func InvalidQueueID(kv ...any) *Error { return bad(701, "invalid queue id", "", kv...) }

func InvalidWorkerID(kv ...any) *Error { return bad(1001, "invalid worker id", "", kv...) }

func WorkerRegistrationFailed(extra string, kv ...any) *Error {
	return bad(1002, "worker registration failed", extra, kv...)
}

func WorkerNotRegistered(kv ...any) *Error {
	return bad(1004, "worker is not registered", "", kv...)
}

func WorkerStatsNotFound(extra string, kv ...any) *Error {
	return bad(1005, "worker stats not found", extra, kv...)
}

func ContainerNotRegistered(kv ...any) *Error {
	return bad(1051, "container is not registered", "", kv...)
}

func NoContainersForURL(kv ...any) *Error {
	return bad(1052, "no container instances found for service url", "", kv...)
}

func General(extra string, kv ...any) *Error { return server(0, "general server error", extra, kv...) }

func Internal(extra string, kv ...any) *Error {
	return server(1, "internal server error", extra, kv...)
}

func DataError(extra string, kv ...any) *Error {
	return server(100, "general data error", extra, kv...)
}

func NotImplemented(extra string, kv ...any) *Error {
	return server(9999, "action is not yet implemented", extra, kv...)
}
