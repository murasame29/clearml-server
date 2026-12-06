package eventmetric

import (
	"context"
	"errors"
	"net/http"

	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

type apiError = apierr.Error

type kv struct {
	key   string
	value any
}

func flatten(args []kv) []any {
	flat := make([]any, 0, 2*len(args))
	for _, arg := range args {
		flat = append(flat, arg.key, arg.value)
	}
	return flat
}

func validationError(extra string) *apiError { return apierr.ValidationError.New(extra) }

func missingFieldsError(extra string) *apiError { return apierr.MissingRequiredFields.New(extra) }

func invalidTaskIDError(args ...kv) *apiError { return apierr.InvalidTaskID.New("", flatten(args)...) }

func invalidModelIDError(args ...kv) *apiError {
	return apierr.InvalidModelID.New("", flatten(args)...)
}

func invalidScrollIDError(extra, scrollID string) *apiError {
	return apierr.InvalidScrollID.New(extra, "scroll_id", scrollID)
}

func toResponse(err error) *model.Response {
	if apiErr, ok := errors.AsType[*apiError](err); ok {
		return apiErr.Response()
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return model.Error(http.StatusInternalServerError, 0, "request aborted: "+err.Error(), nil)
	}
	return model.Error(http.StatusInternalServerError, 0, "General data error: "+err.Error(), nil)
}
