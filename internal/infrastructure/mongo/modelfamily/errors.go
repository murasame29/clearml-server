package modelfamily

import (
	app "github.com/clearml/clearml-server/internal/application/modelfamily"
)

var ErrNotFound = app.ErrNotFound

type APIError = app.APIError

func NewAPIError(code, subcode int, defaultMsg, extra string, kv ...any) *APIError {
	return app.NewAPIError(code, subcode, defaultMsg, extra, kv...)
}

func InvalidModelID(extra string, kv ...any) *APIError {
	return app.InvalidModelID(extra, kv...)
}

func InvalidTaskID(extra string, kv ...any) *APIError {
	return app.InvalidTaskID(extra, kv...)
}

func InvalidProjectID(extra string, kv ...any) *APIError {
	return app.InvalidProjectID(extra, kv...)
}

func MissingTaskFields(extra string, kv ...any) *APIError {
	return app.MissingTaskFields(extra, kv...)
}

func InvalidTaskStatus(extra string, kv ...any) *APIError {
	return app.InvalidTaskStatus(extra, kv...)
}

func MissingRequiredFields(extra string, kv ...any) *APIError {
	return app.MissingRequiredFields(extra, kv...)
}

func ValidationError(extra string, kv ...any) *APIError {
	return app.ValidationError(extra, kv...)
}

func InvalidFields(extra string, kv ...any) *APIError {
	return app.InvalidFields(extra, kv...)
}

func FieldsValueError(extra string, kv ...any) *APIError {
	return app.FieldsValueError(extra, kv...)
}

func InvalidRegex(extra string, kv ...any) *APIError {
	return app.InvalidRegex(extra, kv...)
}

func ModelIsReady(extra string, kv ...any) *APIError {
	return app.ModelIsReady(extra, kv...)
}

func ModelInUse(extra string, kv ...any) *APIError {
	return app.ModelInUse(extra, kv...)
}

func ModelCreatingTaskExists(extra string, kv ...any) *APIError {
	return app.ModelCreatingTaskExists(extra, kv...)
}

func NotSupportedMoved(extra string, kv ...any) *APIError {
	return app.NotSupportedMoved(extra, kv...)
}

func NoWritePermission(extra string, kv ...any) *APIError {
	return app.NoWritePermission(extra, kv...)
}

func InternalError(extra string, kv ...any) *APIError {
	return app.InternalError(extra, kv...)
}
