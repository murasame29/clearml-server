// Package contract holds the types shared by the taskread use case and its Mongo adapter.
package contract

import (
	"context"
	"time"

	"github.com/clearml/clearml-server/internal/model/apierr"
)

// Document is a task (or joined entity) as returned to API clients.
type Document = map[string]any

// Error is the ClearML API error (code, subcode, message and error_data).
type Error = apierr.Error

// KV is an ordered error argument rendered as "key=value" in the message.
type KV struct {
	Key   string
	Value any
}

func flatten(args []KV) []any {
	flat := make([]any, 0, 2*len(args))
	for _, a := range args {
		flat = append(flat, a.Key, a.Value)
	}
	return flat
}

func InvalidTaskID(ids []string) *Error {
	return apierr.InvalidTaskID.New("", "ids", ids)
}

func ValidationError(extra string, args ...KV) *Error {
	return apierr.ValidationError.New(extra, flatten(args)...)
}

func MissingRequiredFields(missing []string) *Error {
	return apierr.MissingRequiredFields.New("", "missing", missing)
}

func InvalidFields(extra string, args ...KV) *Error {
	return apierr.InvalidFields.New(extra, flatten(args)...)
}

func FieldsValueError(extra string, args ...KV) *Error {
	return apierr.FieldsValueError.New(extra, flatten(args)...)
}

func InvalidRegexError(extra string) *Error {
	return apierr.InvalidRegexError.New(extra)
}

func InternalError(extra string, args ...KV) *Error {
	return apierr.InternalError.New(extra, flatten(args)...)
}

// JSONTime marshals like the Python server (ISO 8601, UTC offset, microseconds only when set).
type JSONTime time.Time

func (t JSONTime) MarshalJSON() ([]byte, error) {
	u := time.Time(t).UTC()
	layout := "2006-01-02T15:04:05+00:00"
	if u.Nanosecond()/1000 != 0 {
		layout = "2006-01-02T15:04:05.000000+00:00"
	}
	return []byte(`"` + u.Format(layout) + `"`), nil
}

// ListRequest describes a get_many / get_many_with_join call.
type ListRequest struct {
	Company string
	// Params is the (escaped) call data: filters, paging, ordering, projection, scroll.
	Params      map[string]any
	AllowPublic bool
	// ExcludeHidden adds the "not hidden" system tag constraint.
	ExcludeHidden bool
	// Join expands reference fields and joins referenced documents per projection.
	Join bool
	// DeniedProjects are project IDs the caller cannot read; empty leaves the filter unchanged.
	DeniedProjects []string
}

// ListResult is the list outcome; ScrollID is set only for scroll requests.
type ListResult struct {
	Tasks    []Document
	ScrollID string
}

// Repository is the data access port of the task read endpoints.
type Repository interface {
	// FindTasksByID returns the tasks or InvalidTaskID when any id is missing.
	// A non-empty only restricts the returned fields and keeps default-excluded ones.
	FindTasksByID(ctx context.Context, company string, denied []string, ids []string, allowPublic bool, only []string) ([]Document, error)
	ListTasks(ctx context.Context, req ListRequest) (ListResult, error)
	TaskTypes(ctx context.Context, company string, denied []string, projects []string) ([]string, error)
	// ConfigurationNames returns the escaped configuration item names per task id.
	ConfigurationNames(ctx context.Context, company string, denied []string, ids []string, skipEmpty bool) (map[string][]string, error)
	ProjectsWithChildren(ctx context.Context, ids []string) ([]string, error)
}
