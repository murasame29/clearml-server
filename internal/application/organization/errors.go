// Package organization implements the organization.* API endpoints.
package organization

import (
	"errors"
	"fmt"

	"github.com/clearml/clearml-server/internal/model"
)

// APIErrorInfo is implemented by errors that carry a ClearML code and subcode.
type APIErrorInfo interface {
	APIErrorInfo() (code, subcode int, msg string, data map[string]any)
}

// ErrorResponse converts an error into a ClearML error response.
func ErrorResponse(err error) *model.Response {
	var info APIErrorInfo
	if errors.As(err, &info) {
		code, sub, msg, data := info.APIErrorInfo()
		return model.Error(code, sub, msg, data)
	}
	return model.Error(500, 0, "general server error ("+err.Error()+")", nil)
}

// StatusError is a plain API error used by this layer.
type StatusError struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *StatusError) Error() string { return e.Msg }

func (e *StatusError) APIErrorInfo() (int, int, string, map[string]any) {
	return e.Code, e.Subcode, e.Msg, e.Data
}

// ValidationError is the bad_request.ValidationError (400/12) error.
func ValidationError(extra string, kv ...any) error {
	return newErr(400, 12, "validation error", extra, kv...)
}

// InvalidID is the bad_request.InvalidId (400/10) error.
func InvalidID(extra string, kv ...any) error {
	return newErr(400, 10, "invalid object id", extra, kv...)
}

// MissingRequiredFields is the bad_request.MissingRequiredFields (400/11) error.
func MissingRequiredFields(extra string, kv ...any) error {
	return newErr(400, 11, "missing required fields", extra, kv...)
}

// DataError is the server_error.DataError (500/100) error.
func DataError(extra string, kv ...any) error {
	return newErr(500, 100, "general data error", extra, kv...)
}

// Unauthorized is returned when the request has no identity.
func Unauthorized() error {
	return &StatusError{Code: 401, Subcode: 22, Msg: "unauthorized (invalid credentials)", Data: map[string]any{}}
}

func newErr(code, sub int, def, extra string, kv ...any) error {
	msg := def
	if extra != "" {
		msg += " (" + extra + ")"
	}
	data := map[string]any{}
	suffix := ""
	for i := 0; i+1 < len(kv); i += 2 {
		key := fmt.Sprint(kv[i])
		data[key] = kv[i+1]
		if suffix == "" {
			suffix = ": "
		} else {
			suffix += ", "
		}
		suffix += key + "=" + fmt.Sprint(kv[i+1])
	}
	return &StatusError{Code: code, Subcode: sub, Msg: msg + suffix, Data: data}
}

// NewError builds an API error with the Python BaseError message layout (shared with sibling packages).
func NewError(code, subcode int, defaultMsg, extra string, kv ...any) error {
	return newErr(code, subcode, defaultMsg, extra, kv...)
}
