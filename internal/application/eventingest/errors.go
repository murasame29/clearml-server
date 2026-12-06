package eventingest

import (
	"maps"
	"slices"

	"github.com/clearml/clearml-server/internal/model/apierr"
)

type apiError = apierr.Error

// pairs flattens kwargs in sorted key order, the order the Python server reports them in.
func pairs(kwargs map[string]any) []any {
	flat := make([]any, 0, 2*len(kwargs))
	for _, k := range slices.Sorted(maps.Keys(kwargs)) {
		flat = append(flat, k, kwargs[k])
	}
	return flat
}

func errValidation(msg string) *apiError { return apierr.ValidationError.New(msg) }

func errMissingFields(msg string) *apiError { return apierr.MissingRequiredFields.New(msg) }

func errFieldsValue(msg string, kwargs map[string]any) *apiError {
	return apierr.FieldsValueError.New(msg, pairs(kwargs)...)
}

func errBatchNoItems() *apiError { return apierr.BatchContainsNoItems.New("") }

func errInvalidTaskID(replacement string, kwargs map[string]any) *apiError {
	return apierr.InvalidTaskID.WithMessage(orDefault(replacement, apierr.InvalidTaskID.Msg), "", pairs(kwargs)...)
}

func errInvalidModelID(replacement string, kwargs map[string]any) *apiError {
	return apierr.InvalidModelID.WithMessage(orDefault(replacement, apierr.InvalidModelID.Msg), "", pairs(kwargs)...)
}

func orDefault(value, def string) string {
	if value == "" {
		return def
	}
	return value
}

func errEventsNotAdded(perType map[string]int) *apiError {
	kwargs := make(map[string]any, len(perType))
	for k, v := range perType {
		kwargs[k] = v
	}
	return apierr.EventsNotAdded.New("", pairs(kwargs)...)
}

func errNoWritePermission(msg string) *apiError { return apierr.NoWritePermission.New(msg) }

func errDataError(msg string) *apiError { return apierr.DataError.New(msg) }

func errInternal(msg string) *apiError { return apierr.InternalError.New(msg) }
