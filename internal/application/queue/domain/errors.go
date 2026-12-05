package domain

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// APIError carries the ClearML error code, subcode, message and error_data.
type APIError struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *APIError) Error() string { return e.Msg }

// KV is an ordered error argument, rendered as "key=value" in the message.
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
	default:
		return fmt.Sprint(t)
	}
}

func newAPIError(code, subcode int, defaultMsg, extra string, args ...KV) *APIError {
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
	return &APIError{Code: code, Subcode: subcode, Msg: msg, Data: data}
}

func ErrValidation(extra string, args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 12, "validation error", extra, args...)
}

func ErrMissingRequiredFields(extra string, args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 11, "missing required fields", extra, args...)
}

func ErrFieldsValue(extra string, args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 16, "invalid value for fields", extra, args...)
}

func ErrInvalidFields(extra string, args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 14, "fields not defined for object", extra, args...)
}

func ErrInvalidRegex(extra string) *APIError {
	return newAPIError(http.StatusBadRequest, 21, "malformed regular expression", extra)
}

func ErrDataValidation(args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 800, "data validation error", "", args...)
}

func ErrExpectedUnique(args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 801,
		"value combination already exists (unique field already contains this value)", "", args...)
}

func ErrInvalidQueueID(args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 701, "invalid queue id", "", args...)
}

func ErrQueueNotEmpty(extra string, args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 702, "queue is not empty", extra, args...)
}

func ErrInvalidQueueOrTaskNotQueued(args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 703, "invalid queue id or task not in queue", "", args...)
}

func ErrFailedAddingDuringReposition(args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 705, "failed adding task back to queue during reposition", "", args...)
}

func ErrTaskAlreadyQueued(args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 706, "failed adding task to queue since task is already queued", "", args...)
}

func ErrNoDefaultQueue() *APIError {
	return newAPIError(http.StatusBadRequest, 707, "no queue is tagged as the default queue for this company", "")
}

func ErrMultipleDefaultQueues(args ...KV) *APIError {
	return newAPIError(http.StatusBadRequest, 708, "more than one queue is tagged as the default queue for this company", "", args...)
}

func ErrInternal(err error) *APIError {
	return newAPIError(http.StatusInternalServerError, 1, "internal server error", "", KV{"err", err.Error()})
}

func ErrUnauthorized() *APIError {
	return newAPIError(http.StatusUnauthorized, 1, "unauthorized (not authorized for endpoint)", "")
}

// AsAPIError returns the APIError in the chain, or wraps err as an internal error.
func AsAPIError(err error) *APIError {
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return apiErr
	}
	return ErrInternal(err)
}
