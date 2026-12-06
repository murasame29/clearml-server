package contract

import "github.com/clearml/clearml-server/internal/model/apierr"

// APIError is the ClearML API error (code, subcode, message and error_data).
type APIError = apierr.Error

func InvalidID(extra string, kv ...any) *APIError {
	return apierr.InvalidID.New(extra, kv...)
}

func ValidationError(extra string, kv ...any) *APIError {
	return apierr.ValidationError.New(extra, kv...)
}

func FieldsNotAllowedForRole(extra string, kv ...any) *APIError {
	return apierr.FieldsNotAllowedForRole.New(extra, kv...)
}

func FieldsValueError(extra string, kv ...any) *APIError {
	return apierr.FieldsValueError.New(extra, kv...)
}

func ImpersonationError(extra string, kv ...any) *APIError {
	return apierr.ImpersonationError.New(extra, kv...)
}

func InvalidHeaders(extra string, kv ...any) *APIError {
	return apierr.InvalidHeaders.New(extra, kv...)
}

func InvalidAccessKey(extra string, kv ...any) *APIError {
	return apierr.InvalidAccessKey.New(extra, kv...)
}

func InvalidUser(extra string, kv ...any) *APIError {
	return apierr.InvalidUser.New(extra, kv...)
}

func InvalidUserID(extra string, kv ...any) *APIError {
	return apierr.InvalidUserID.New(extra, kv...)
}

func UserIDExists(extra string, kv ...any) *APIError {
	return apierr.UserIDExists.New(extra, kv...)
}

func InvalidPreferencesUpdate(extra string, kv ...any) *APIError {
	return apierr.InvalidPreferencesUpdate.New(extra, kv...)
}

func BadAuthType(extra string, kv ...any) *APIError {
	return apierr.BadAuthType.New(extra, kv...)
}

func NoCredentials(extra string, kv ...any) *APIError {
	return apierr.NoCredentials.New(extra, kv...)
}

func BadCredentials(extra string, kv ...any) *APIError {
	return apierr.BadCredentials.New(extra, kv...)
}

func InvalidCredentials(extra string, kv ...any) *APIError {
	return apierr.InvalidCredentials.New(extra, kv...)
}

func InvalidToken(extra string, kv ...any) *APIError {
	return apierr.InvalidToken.New(extra, kv...)
}

func GeneralError(extra string, kv ...any) *APIError {
	return apierr.GeneralError.New(extra, kv...)
}

func ExpectedUniqueData(extra string, kv ...any) *APIError {
	return apierr.ExpectedUniqueData.New(extra, kv...)
}
