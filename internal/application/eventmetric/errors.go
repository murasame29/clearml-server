package eventmetric

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

// apiError is an ClearML style API error (code, subcode, message, data).
type apiError struct {
	code    int
	subcode int
	message string
	data    map[string]any
}

func (e *apiError) Error() string { return e.message }

type kv struct {
	key   string
	value any
}

func newAPIError(code, subcode int, base, extra, replacement string, args ...kv) *apiError {
	message := base
	if replacement != "" {
		message = replacement
	}
	if extra != "" {
		message += " (" + extra + ")"
	}
	data := map[string]any{}
	if len(args) > 0 {
		parts := make([]string, 0, len(args))
		for _, arg := range args {
			parts = append(parts, arg.key+"="+formatKwarg(arg.value))
			data[arg.key] = arg.value
		}
		message += ": " + strings.Join(parts, ", ")
	}
	return &apiError{code: code, subcode: subcode, message: message, data: data}
}

func formatKwarg(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []string:
		return "(" + strings.Join(v, ", ") + ")"
	}
	return fmt.Sprint(value)
}

func validationError(extra string) *apiError {
	return newAPIError(http.StatusBadRequest, 12, "validation error", extra, "")
}

func missingFieldsError(extra string) *apiError {
	return newAPIError(http.StatusBadRequest, 11, "missing required fields", extra, "")
}

func invalidTaskIDError(args ...kv) *apiError {
	return newAPIError(http.StatusBadRequest, 101, "invalid task id", "", "", args...)
}

func invalidModelIDError(args ...kv) *apiError {
	return newAPIError(http.StatusBadRequest, 201, "invalid model id", "", "", args...)
}

func invalidScrollIDError(extra, scrollID string) *apiError {
	return newAPIError(http.StatusBadRequest, 1104, "Invalid scroll id", extra, "", kv{"scroll_id", scrollID})
}

func toResponse(err error) *model.Response {
	if apiErr, ok := errors.AsType[*apiError](err); ok {
		return model.Error(apiErr.code, apiErr.subcode, apiErr.message, apiErr.data)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return model.Error(http.StatusInternalServerError, 0, "request aborted: "+err.Error(), nil)
	}
	return model.Error(http.StatusInternalServerError, 0, "General data error: "+err.Error(), nil)
}
