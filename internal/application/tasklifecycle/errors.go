package tasklifecycle

import (
	"errors"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"net/http"

	"github.com/clearml/clearml-server/internal/model"
)

// APIError is the ClearML API error (code, subcode, message and error_data).
type APIError = apierr.Error

func errInvalidTaskID(args ...any) *APIError {
	return apierr.InvalidTaskID.New("", args...)
}

func errInvalidTaskIDExtra(extra string, args ...any) *APIError {
	return apierr.InvalidTaskID.New(extra, args...)
}

func errInvalidTaskStatus(extra string, args ...any) *APIError {
	return apierr.InvalidTaskStatus.New(extra, args...)
}

func errFailedChangingStatus(args ...any) *APIError {
	return apierr.FailedChangingTaskStatus.New("", args...)
}

func errValidation(extra string, args ...any) *APIError {
	return apierr.ValidationError.New(extra, args...)
}

func errInvalidID(args ...any) *APIError {
	return apierr.InvalidID.New("", args...)
}

func errMissingRequiredFields(extra string, args ...any) *APIError {
	return apierr.MissingRequiredFields.New(extra, args...)
}

func errNoWritePermission(extra string) *APIError {
	return apierr.NoWritePermission.New(extra)
}

func errInvalidQueueID(args ...any) *APIError {
	return apierr.InvalidQueueID.New("", args...)
}

func errInvalidQueueOrTaskNotQueued(args ...any) *APIError {
	return apierr.InvalidQueueOrTaskNotQueued.New("", args...)
}

func errTaskAlreadyQueued(args ...any) *APIError {
	return apierr.TaskAlreadyQueued.New("", args...)
}

func errNoDefaultQueue() *APIError {
	return apierr.NoDefaultQueue.New("")
}

func errMultipleDefaultQueues(queues []string) *APIError {
	return apierr.MultipleDefaultQueues.New("", "queues", queues)
}

func errTaskCannotBeDeleted(extra string, args ...any) *APIError {
	return apierr.TaskCannotBeDeleted.New(extra, args...)
}

func errInvalidProjectID(args ...any) *APIError {
	return apierr.InvalidProjectID.New("", args...)
}

func errInvalidModelID(args ...any) *APIError {
	return apierr.InvalidModelID.New("", args...)
}

func errModelIsReady(args ...any) *APIError {
	return apierr.ModelIsReady.New("", args...)
}

func errDataValidation(extra string) *APIError {
	return apierr.DataValidationError.New(extra)
}

func errInternal(extra string) *APIError {
	return apierr.InternalError.New(extra)
}

func errUnauthorized() *APIError {
	return apierr.NotAuthorized.New("")
}

func errNotConfigured(what string) *APIError {
	return apierr.ConfigError.New(what + " is not configured")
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
