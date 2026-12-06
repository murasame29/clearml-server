package modelfamily

import (
	"errors"

	"github.com/clearml/clearml-server/internal/model/apierr"
)

// ErrNotFound is returned by stores when a requested document does not exist.
var ErrNotFound = errors.New("not found")

// APIError is the ClearML API error (code, subcode, message and error_data).
type APIError = apierr.Error

func InvalidModelID(extra string, kv ...any) *APIError {
	return apierr.InvalidModelID.New(extra, kv...)
}

func InvalidTaskID(extra string, kv ...any) *APIError {
	return apierr.InvalidTaskID.New(extra, kv...)
}

func InvalidProjectID(extra string, kv ...any) *APIError {
	return apierr.InvalidProjectID.New(extra, kv...)
}

func MissingTaskFields(extra string, kv ...any) *APIError {
	return apierr.MissingTaskFields.New(extra, kv...)
}

func InvalidTaskStatus(extra string, kv ...any) *APIError {
	return apierr.InvalidTaskStatus.New(extra, kv...)
}

func MissingRequiredFields(extra string, kv ...any) *APIError {
	return apierr.MissingRequiredFields.New(extra, kv...)
}

func ValidationError(extra string, kv ...any) *APIError {
	return apierr.ValidationError.New(extra, kv...)
}

func InvalidFields(extra string, kv ...any) *APIError {
	return apierr.InvalidFields.New(extra, kv...)
}

func FieldsValueError(extra string, kv ...any) *APIError {
	return apierr.FieldsValueError.New(extra, kv...)
}

func InvalidRegex(extra string, kv ...any) *APIError {
	return apierr.InvalidRegexError.New(extra, kv...)
}

func ModelIsReady(extra string, kv ...any) *APIError {
	return apierr.ModelIsReady.New(extra, kv...)
}

func ModelInUse(extra string, kv ...any) *APIError {
	return apierr.ModelInUse.New(extra, kv...)
}

func ModelCreatingTaskExists(extra string, kv ...any) *APIError {
	return apierr.ModelCreatingTaskExists.New(extra, kv...)
}

func NotSupportedMoved(extra string, kv ...any) *APIError {
	return apierr.MovedPermanentlyNotSupported.New(extra, kv...)
}

func NoWritePermission(extra string, kv ...any) *APIError {
	return apierr.NoWritePermission.New(extra, kv...)
}

func InternalError(extra string, kv ...any) *APIError {
	return apierr.GeneralError.New(extra, kv...)
}
