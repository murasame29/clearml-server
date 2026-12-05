package domain

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
)

// Error is an API error carrying the ClearML code, subcode and error data.
type Error struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *Error) Error() string { return e.Msg }

// Arg is one ordered key/value pair of an error message.
type Arg struct {
	Key   string
	Value any
}

// A builds an error argument.
func A(key string, value any) Arg { return Arg{Key: key, Value: value} }

func newError(code, subcode int, def, extra string, args []Arg) *Error {
	msg := def
	if extra != "" {
		msg += " (" + extra + ")"
	}
	data := map[string]any{}
	if len(args) > 0 {
		parts := make([]string, 0, len(args))
		for _, arg := range args {
			parts = append(parts, arg.Key+"="+formatArg(arg.Value))
			data[arg.Key] = arg.Value
		}
		msg += ": " + strings.Join(parts, ", ")
	}
	return &Error{Code: code, Subcode: subcode, Msg: msg, Data: data}
}

func formatArg(value any) string {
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
		items := make([]string, 0, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			items = append(items, fmt.Sprint(rv.Index(i).Interface()))
		}
		return "(" + strings.Join(items, ", ") + ")"
	}
	return fmt.Sprint(value)
}

func bad(subcode int, def string) func(string, ...Arg) *Error {
	return func(extra string, args ...Arg) *Error {
		return newError(http.StatusBadRequest, subcode, def, extra, args)
	}
}

// Bad request errors (code 400).
var (
	InvalidID                   = bad(10, "invalid object id")
	MissingRequiredFields       = bad(11, "missing required fields")
	ValidationError             = bad(12, "validation error")
	FieldsConflict              = bad(15, "conflicting fields")
	FieldsValueError            = bad(16, "invalid value for fields")
	BatchContainsNoItems        = bad(17, "batch request contains no items")
	InvalidTaskID               = bad(101, "invalid task id")
	InvalidTaskStatus           = bad(110, "invalid task status")
	FailedChangingTaskStatus    = bad(121, "failed changing task status. probably someone changed it before you")
	MissingTaskFields           = bad(122, "task is missing expected fields")
	TaskCannotBeDeleted         = bad(123, "task cannot be deleted")
	InvalidModelID              = bad(201, "invalid model id")
	ModelIsReady                = bad(203, "model is ready")
	InvalidProjectID            = bad(401, "invalid project id")
	InvalidProjectName          = bad(407, "invalid project name")
	ProjectPathExceedsMax       = bad(409, "Project path exceed the maximum allowed depth")
	PublicProjectExists         = bad(414, "Cannot create project. Public project with the same name already exists")
	InvalidQueueOrTaskNotQueued = bad(703, "invalid queue id or task not in queue")
	DataValidationError         = bad(800, "data validation error")
	ExpectedUniqueData          = bad(801, "value combination already exists (unique field already contains this value)")
)

// NoWritePermission is the 403 error for modifying public entities.
func NoWritePermission(extra string, args ...Arg) *Error {
	return newError(http.StatusForbidden, 21, "forbidden (modification not allowed)", extra, args)
}

// InternalError is the 500 error for unexpected failures.
func InternalError(extra string, args ...Arg) *Error {
	return newError(http.StatusInternalServerError, 1, "internal server error", extra, args)
}

// WithReplacement overrides the default message while keeping code and data.
func (e *Error) WithReplacement(msg string) *Error {
	copied := *e
	copied.Msg = msg
	return &copied
}
