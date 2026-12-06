// Package apierr builds the ClearML API errors (code, subcode, message, data) of apiserver/apierrors.
package apierr

//go:generate sh -c "python3 gen_codes.py && gofmt -w codes.go"

import (
	"errors"
	"fmt"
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

// Def is one entry of errors.conf: the error code, subcode and default message.
type Def struct {
	Code    int
	Subcode int
	Msg     string
}

// New builds the error like the Python BaseError: "default (extra): k=v, k2=v2".
// kv is a flat list of key, value pairs.
func (d Def) New(extra string, kv ...any) *Error {
	return build(d.Code, d.Subcode, d.Msg, extra, kv)
}

// WithMessage builds the error with a replacement message (BaseError replacement_msg).
func (d Def) WithMessage(msg, extra string, kv ...any) *Error {
	return build(d.Code, d.Subcode, msg, extra, kv)
}

// Is reports whether err is an API error with the code and subcode of d.
func (d Def) Is(err error) bool {
	apiErr, ok := errors.AsType[*Error](err)
	return ok && apiErr.Code == d.Code && apiErr.Subcode == d.Subcode
}

func build(code, subcode int, msg, extra string, kv []any) *Error {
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

// formatValue mirrors BaseError._format_kwarg.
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

// New builds an error from explicit code, subcode and default message.
func New(code, subcode int, defaultMsg, extra string, kv ...any) *Error {
	return build(code, subcode, defaultMsg, extra, kv)
}

// Respond converts any error to a response; unknown errors become a general 500.
func Respond(err error) *model.Response {
	if apiErr, ok := As(err); ok {
		return apiErr.Response()
	}
	return GeneralError.New(err.Error()).Response()
}
