package eventingest

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

// apiError mirrors apierrors.BaseError message and error_data formatting.
type apiError struct {
	code, subcode int
	defaultMsg    string
	replacement   string
	extra         string
	kwargs        map[string]any
	kwargsMsg     map[string]string
	keyOrder      []string
}

func (e *apiError) Error() string { return e.message() }

func (e *apiError) message() string {
	msg := e.defaultMsg
	if e.replacement != "" {
		msg = e.replacement
	}
	if e.extra != "" {
		msg += " (" + e.extra + ")"
	}
	if len(e.keyOrder) > 0 {
		parts := make([]string, 0, len(e.keyOrder))
		for _, k := range e.keyOrder {
			val := formatKwarg(e.kwargs[k])
			if m, ok := e.kwargsMsg[k]; ok {
				val = m
			}
			parts = append(parts, k+"="+val)
		}
		msg += ": " + strings.Join(parts, ", ")
	}
	return msg
}

func (e *apiError) response() *model.Response {
	data := map[string]any{}
	for k, v := range e.kwargs {
		data[k] = v
	}
	return model.Error(e.code, e.subcode, e.message(), data)
}

func formatKwarg(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []string:
		return "(" + strings.Join(t, ", ") + ")"
	case map[string]int:
		return fmt.Sprint(t)
	default:
		return fmt.Sprint(v)
	}
}

func newError(code, subcode int, msg string, kwargs map[string]any) *apiError {
	keys := make([]string, 0, len(kwargs))
	for k := range kwargs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return &apiError{code: code, subcode: subcode, defaultMsg: msg, kwargs: kwargs, keyOrder: keys}
}

func errValidation(msg string) *apiError {
	e := newError(http.StatusBadRequest, 12, "validation error", nil)
	e.extra = msg
	return e
}

func errMissingFields(msg string) *apiError {
	e := newError(http.StatusBadRequest, 11, "missing required fields", nil)
	e.extra = msg
	return e
}

func errFieldsValue(msg string, kwargs map[string]any) *apiError {
	e := newError(http.StatusBadRequest, 16, "invalid value for fields", kwargs)
	e.extra = msg
	return e
}

func errBatchNoItems() *apiError {
	return newError(http.StatusBadRequest, 17, "batch request contains no items", nil)
}

func errInvalidTaskID(replacement string, kwargs map[string]any) *apiError {
	e := newError(http.StatusBadRequest, 101, "invalid task id", kwargs)
	e.replacement = replacement
	return e
}

func errInvalidModelID(replacement string, kwargs map[string]any) *apiError {
	e := newError(http.StatusBadRequest, 201, "invalid model id", kwargs)
	e.replacement = replacement
	return e
}

func errEventsNotAdded(perType map[string]int) *apiError {
	kwargs := make(map[string]any, len(perType))
	for k, v := range perType {
		kwargs[k] = v
	}
	return newError(http.StatusBadRequest, 131, "events not added", kwargs)
}

func errNoWritePermission(msg string) *apiError {
	e := newError(http.StatusForbidden, 21, "forbidden (modification not allowed)", nil)
	e.extra = msg
	return e
}

func errDataError(msg string) *apiError {
	e := newError(http.StatusInternalServerError, 100, "general data error", nil)
	e.extra = msg
	return e
}

func errInternal(msg string) *apiError {
	e := newError(http.StatusInternalServerError, 1, "internal server error", nil)
	e.extra = msg
	return e
}
