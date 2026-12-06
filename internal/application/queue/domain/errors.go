package domain

import (
	"errors"

	"github.com/clearml/clearml-server/internal/model/apierr"
)

// APIError is the ClearML API error (code, subcode, message and error_data).
type APIError = apierr.Error

// KV is an ordered error argument, rendered as "key=value" in the message.
type KV struct {
	Key   string
	Value any
}

func build(def apierr.Def, extra string, args []KV) *APIError {
	flat := make([]any, 0, 2*len(args))
	for _, a := range args {
		flat = append(flat, a.Key, a.Value)
	}
	return def.New(extra, flat...)
}

func ErrValidation(extra string, args ...KV) *APIError {
	return build(apierr.ValidationError, extra, args)
}

func ErrMissingRequiredFields(extra string, args ...KV) *APIError {
	return build(apierr.MissingRequiredFields, extra, args)
}

func ErrFieldsValue(extra string, args ...KV) *APIError {
	return build(apierr.FieldsValueError, extra, args)
}

func ErrInvalidFields(extra string, args ...KV) *APIError {
	return build(apierr.InvalidFields, extra, args)
}

func ErrInvalidRegex(extra string) *APIError { return apierr.InvalidRegexError.New(extra) }

func ErrDataValidation(args ...KV) *APIError { return build(apierr.DataValidationError, "", args) }

func ErrExpectedUnique(args ...KV) *APIError { return build(apierr.ExpectedUniqueData, "", args) }

func ErrInvalidQueueID(args ...KV) *APIError { return build(apierr.InvalidQueueID, "", args) }

func ErrQueueNotEmpty(extra string, args ...KV) *APIError {
	return build(apierr.QueueNotEmpty, extra, args)
}

func ErrInvalidQueueOrTaskNotQueued(args ...KV) *APIError {
	return build(apierr.InvalidQueueOrTaskNotQueued, "", args)
}

func ErrFailedAddingDuringReposition(args ...KV) *APIError {
	return build(apierr.FailedAddingDuringReposition, "", args)
}

func ErrTaskAlreadyQueued(args ...KV) *APIError { return build(apierr.TaskAlreadyQueued, "", args) }

func ErrNoDefaultQueue() *APIError { return apierr.NoDefaultQueue.New("") }

func ErrMultipleDefaultQueues(args ...KV) *APIError {
	return build(apierr.MultipleDefaultQueues, "", args)
}

func ErrInternal(err error) *APIError { return apierr.InternalError.New("", "err", err.Error()) }

func ErrUnauthorized() *APIError { return apierr.NotAuthorized.New("") }

// AsAPIError returns the APIError in the chain, or wraps err as an internal error.
func AsAPIError(err error) *APIError {
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return apiErr
	}
	return ErrInternal(err)
}
