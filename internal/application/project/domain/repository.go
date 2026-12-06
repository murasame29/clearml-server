package domain

import (
	"context"
	"errors"
	"time"
)

// ErrDuplicate is returned by Insert when a unique index is violated.
var ErrDuplicate = errors.New("duplicate")

// Kind identifies a collection.
type Kind string

const (
	KindProject Kind = "project"
	KindTask    Kind = "task"
	KindModel   Kind = "model"
	KindUser    Kind = "user"
	KindCompany Kind = "company"
)

// Sort is one ordering key. TextScore sorts by the $text relevance score.
type Sort struct {
	Field     string
	Desc      bool
	TextScore bool
}

// FindQuery describes a document search. Limit 0 means no limit.
type FindQuery struct {
	Cond       Cond
	Sort       []Sort
	Skip       int64
	Limit      int64
	Include    []string
	Exclude    []string
	SearchText string
}

// Update is a partial document update; nil values in Set are treated as unset by repositories.
type Update struct {
	Set   map[string]any
	Unset []string
	// Now lists fields the repository sets to the current time.
	Now []string
}

// Scope selects the tasks or models a query runs on.
type Scope struct {
	Company     string
	AllowPublic bool
	// NoProjectFilter disables project filtering (Projects and NullProject are ignored).
	NoProjectFilter bool
	Projects        []string
	NullProject     bool
}

// StatusStats holds per-project task aggregation results.
type StatusStats struct {
	StatusCount       map[string]int64
	TotalRuntime      int64
	RecentlyDone      int64
	MaxTaskStarted    time.Time
	HasMaxTaskStarted bool
}

// DatasetRuntime is the last task runtime dataset info of a project.
type DatasetRuntime struct {
	FileCount int64
	TotalSize int64
}

// ChildStats is the per-parent aggregation of child projects.
type ChildStats struct {
	Count int64
	Tags  []string
}

// KeyPair is a section/name pair of a hyperparameter.
type KeyPair struct {
	Section string
	Name    string
}

// DetachModelsParams describes how references to deleted models are cleaned in tasks of other projects.
type DetachModelsParams struct {
	Projects  []string
	ModelIDs  []string
	TaskIDs   []string
	User      string
	Tombstone string
}

// Repository is the storage port of the projects service.
type Repository interface {
	Find(ctx context.Context, kind Kind, q FindQuery) ([]Doc, error)
	Count(ctx context.Context, kind Kind, cond Cond) (int64, error)
	Distinct(ctx context.Context, kind Kind, cond Cond, field string) ([]any, error)
	Insert(ctx context.Context, kind Kind, doc Doc) error
	// Update applies upd to all matching documents and returns the matched count.
	Update(ctx context.Context, kind Kind, cond Cond, upd Update) (int64, error)
	Delete(ctx context.Context, kind Kind, cond Cond) (int64, error)

	// TaskStatsByProject aggregates tasks selected by the raw match document grouped by project.
	TaskStatsByProject(ctx context.Context, match map[string]any, since time.Time) (map[string]StatusStats, error)
	DatasetRuntimeByProject(ctx context.Context, match map[string]any) (map[string]DatasetRuntime, error)
	CountByField(ctx context.Context, kind Kind, match map[string]any, field string) (map[string]int64, error)
	ChildProjectStats(ctx context.Context, match map[string]any, field string) (map[string]ChildStats, error)

	HyperparamKeys(ctx context.Context, scope Scope, skip, limit int64) (int64, []KeyPair, error)
	ModelMetadataKeys(ctx context.Context, scope Scope, skip, limit int64) (int64, []string, error)
	MetricVariants(ctx context.Context, kind Kind, scope Scope, ids []string) ([]map[string]any, error)
	// LastUpdate returns the newest last_update among entities that have keyPath set.
	LastUpdate(ctx context.Context, kind Kind, scope Scope, keyPath string) (time.Time, bool, error)
	DistinctValues(ctx context.Context, kind Kind, scope Scope, keyPath, pattern string, skip, limit int64) (int64, []any, error)

	DetachDeletedModels(ctx context.Context, p DetachModelsParams) error
}

// ContentCleaner removes the data stored outside of Mongo for deleted tasks and models.
type ContentCleaner interface {
	DeleteEvents(ctx context.Context, company string, ids []string, model bool) error
}

// URLEventCollector optionally collects external event URLs before deletion.
type URLEventCollector interface {
	CollectURLs(ctx context.Context, company string, ids []string) ([]string, error)
}

// URLScheduler schedules external files for asynchronous deletion.
type URLScheduler interface {
	Schedule(ctx context.Context, company, user, taskID string, urls []string, canDeleteFolders bool) ([]string, error)
}

// ErrInvalidRegex is returned when a pattern query cannot be compiled by the storage.
var ErrInvalidRegex = errors.New("invalid regular expression")
