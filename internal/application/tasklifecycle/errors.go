package tasklifecycle

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

// APIError mirrors apiserver.apierrors.BaseError (code, subcode, message and data).
type APIError struct {
	Code    int
	Subcode int
	Msg     string
	Data    map[string]any
}

func (e *APIError) Error() string { return e.Msg }

type kv struct {
	Key   string
	Value any
}

func kvs(pairs ...any) []kv {
	out := make([]kv, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, kv{Key: pairs[i].(string), Value: pairs[i+1]})
	}
	return out
}

func newError(code, subcode int, defaultMsg, extra string, args []kv) *APIError {
	msg := defaultMsg
	if extra != "" {
		msg += " (" + extra + ")"
	}
	data := map[string]any{}
	if len(args) > 0 {
		parts := make([]string, 0, len(args))
		for _, a := range args {
			parts = append(parts, a.Key+"="+formatKwarg(a.Value))
			data[a.Key] = safeJSON(a.Value)
		}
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
		parts := make([]string, len(t))
		copy(parts, t)
		return "(" + strings.Join(parts, ", ") + ")"
	default:
		return fmt.Sprint(v)
	}
}

func safeJSON(v any) any {
	switch t := v.(type) {
	case nil, string, bool, int, int32, int64, float64:
		return t
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out
	default:
		return fmt.Sprint(v)
	}
}

func errInvalidTaskID(args ...any) *APIError {
	return newError(400, 101, "invalid task id", "", kvs(args...))
}

func errInvalidTaskIDExtra(extra string, args ...any) *APIError {
	return newError(400, 101, "invalid task id", extra, kvs(args...))
}

func errInvalidTaskStatus(extra string, args ...any) *APIError {
	return newError(400, 110, "invalid task status", extra, kvs(args...))
}

func errFailedChangingStatus(args ...any) *APIError {
	return newError(400, 121, "failed changing task status. probably someone changed it before you", "", kvs(args...))
}

func errValidation(extra string, args ...any) *APIError {
	return newError(400, 12, "validation error", extra, kvs(args...))
}

func errInvalidID(args ...any) *APIError {
	return newError(400, 10, "invalid object id", "", kvs(args...))
}

func errMissingRequiredFields(extra string, args ...any) *APIError {
	return newError(400, 11, "missing required fields", extra, kvs(args...))
}

func errNoWritePermission(extra string) *APIError {
	return newError(403, 21, "forbidden (modification not allowed)", extra, nil)
}

func errInvalidQueueID(args ...any) *APIError {
	return newError(400, 701, "invalid queue id", "", kvs(args...))
}

func errInvalidQueueOrTaskNotQueued(args ...any) *APIError {
	return newError(400, 703, "invalid queue id or task not in queue", "", kvs(args...))
}

func errTaskAlreadyQueued(args ...any) *APIError {
	return newError(400, 706, "failed adding task to queue since task is already queued", "", kvs(args...))
}

func errNoDefaultQueue() *APIError {
	return newError(400, 707, "no queue is tagged as the default queue for this company", "", nil)
}

func errMultipleDefaultQueues(queues []string) *APIError {
	return newError(400, 708, "more than one queue is tagged as the default queue for this company", "", kvs("queues", queues))
}

func errTaskCannotBeDeleted(extra string, args ...any) *APIError {
	return newError(400, 123, "task cannot be deleted", extra, kvs(args...))
}

func errInvalidProjectID(args ...any) *APIError {
	return newError(400, 401, "invalid project id", "", kvs(args...))
}

func errInvalidModelID(args ...any) *APIError {
	return newError(400, 201, "invalid model id", "", kvs(args...))
}

func errModelIsReady(args ...any) *APIError {
	return newError(400, 203, "model is ready", "", kvs(args...))
}

func errDataValidation(extra string) *APIError {
	return newError(400, 800, "data validation error", extra, nil)
}

func errInternal(extra string) *APIError {
	return newError(500, 1, "internal server error", extra, nil)
}

func errUnauthorized() *APIError {
	return newError(401, 0, "unauthorized", "", nil)
}

func errNotConfigured(what string) *APIError {
	return newError(500, 2, "configuration error", what+" is not configured", nil)
}

// toResponse converts a service error into an API error response.
func toResponse(err error) *model.Response {
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		data := apiErr.Data
		if data == nil {
			data = map[string]any{}
		}
		return model.Error(apiErr.Code, apiErr.Subcode, apiErr.Msg, data)
	}
	return model.Error(http.StatusInternalServerError, 0, "general server error: "+err.Error(), map[string]any{})
}

func isAPIError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr)
}

func asAPIError(err error, target **APIError) bool {
	return errors.As(err, target)
}
