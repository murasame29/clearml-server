package auth

import (
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
)

type APIError = contract.APIError

func InvalidID(extra string, kv ...any) *APIError {
	return contract.InvalidID(extra, kv...)
}

func ValidationError(extra string, kv ...any) *APIError {
	return contract.ValidationError(extra, kv...)
}

func FieldsNotAllowedForRole(extra string, kv ...any) *APIError {
	return contract.FieldsNotAllowedForRole(extra, kv...)
}

func FieldsValueError(extra string, kv ...any) *APIError {
	return contract.FieldsValueError(extra, kv...)
}

func ImpersonationError(extra string, kv ...any) *APIError {
	return contract.ImpersonationError(extra, kv...)
}

func InvalidHeaders(extra string, kv ...any) *APIError {
	return contract.InvalidHeaders(extra, kv...)
}

func InvalidAccessKey(extra string, kv ...any) *APIError {
	return contract.InvalidAccessKey(extra, kv...)
}

func InvalidUser(extra string, kv ...any) *APIError {
	return contract.InvalidUser(extra, kv...)
}

func InvalidUserID(extra string, kv ...any) *APIError {
	return contract.InvalidUserID(extra, kv...)
}

func UserIDExists(extra string, kv ...any) *APIError {
	return contract.UserIDExists(extra, kv...)
}

func InvalidPreferencesUpdate(extra string, kv ...any) *APIError {
	return contract.InvalidPreferencesUpdate(extra, kv...)
}

func BadAuthType(extra string, kv ...any) *APIError {
	return contract.BadAuthType(extra, kv...)
}

func NoCredentials(extra string, kv ...any) *APIError {
	return contract.NoCredentials(extra, kv...)
}

func BadCredentials(extra string, kv ...any) *APIError {
	return contract.BadCredentials(extra, kv...)
}

func InvalidCredentials(extra string, kv ...any) *APIError {
	return contract.InvalidCredentials(extra, kv...)
}

func InvalidToken(extra string, kv ...any) *APIError {
	return contract.InvalidToken(extra, kv...)
}

func GeneralError(extra string, kv ...any) *APIError {
	return contract.GeneralError(extra, kv...)
}

func ExpectedUniqueData(extra string, kv ...any) *APIError {
	return contract.ExpectedUniqueData(extra, kv...)
}
