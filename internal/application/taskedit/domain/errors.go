package domain

import "github.com/clearml/clearml-server/internal/model/apierr"

// Error is the ClearML API error (code, subcode, message and error_data).
type Error = apierr.Error

// Arg is one ordered key/value pair of an error message.
type Arg struct {
	Key   string
	Value any
}

// A builds an error argument.
func A(key string, value any) Arg { return Arg{Key: key, Value: value} }

func build(def apierr.Def) func(string, ...Arg) *Error {
	return func(extra string, args ...Arg) *Error {
		flat := make([]any, 0, 2*len(args))
		for _, arg := range args {
			flat = append(flat, arg.Key, arg.Value)
		}
		return def.New(extra, flat...)
	}
}

// API errors of apiserver/apierrors/errors.conf used by the task editing use case.
var (
	InvalidID                   = build(apierr.InvalidID)
	MissingRequiredFields       = build(apierr.MissingRequiredFields)
	ValidationError             = build(apierr.ValidationError)
	FieldsConflict              = build(apierr.FieldsConflict)
	FieldsValueError            = build(apierr.FieldsValueError)
	BatchContainsNoItems        = build(apierr.BatchContainsNoItems)
	InvalidTaskID               = build(apierr.InvalidTaskID)
	InvalidTaskStatus           = build(apierr.InvalidTaskStatus)
	FailedChangingTaskStatus    = build(apierr.FailedChangingTaskStatus)
	MissingTaskFields           = build(apierr.MissingTaskFields)
	TaskCannotBeDeleted         = build(apierr.TaskCannotBeDeleted)
	InvalidModelID              = build(apierr.InvalidModelID)
	ModelIsReady                = build(apierr.ModelIsReady)
	InvalidProjectID            = build(apierr.InvalidProjectID)
	InvalidProjectName          = build(apierr.InvalidProjectName)
	ProjectPathExceedsMax       = build(apierr.ProjectPathExceedsMax)
	PublicProjectExists         = build(apierr.PublicProjectExists)
	InvalidQueueOrTaskNotQueued = build(apierr.InvalidQueueOrTaskNotQueued)
	DataValidationError         = build(apierr.DataValidationError)
	ExpectedUniqueData          = build(apierr.ExpectedUniqueData)
	NoWritePermission           = build(apierr.NoWritePermission)
	InternalError               = build(apierr.InternalError)
)
