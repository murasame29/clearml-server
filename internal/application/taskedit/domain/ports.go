package domain

import (
	"context"
	"time"
)

// Doc is a stored document with plain Go values (maps, slices, time.Time).
type Doc = map[string]any

// Filter selects documents. Empty IDs and nil Companies match everything.
type Filter struct {
	IDs       []string
	Companies []string
	Equals    map[string]any
	// In matches documents where the dotted path (or any array item under it) holds one of the values.
	In map[string][]any
}

// Update lists field changes using dotted paths.
type Update struct {
	Set      map[string]any
	Unset    []string
	AddToSet map[string][]any
	PullAll  map[string][]any
	PullIn   map[string][]any
	Push     map[string]any
	Max      map[string]any
	// PullWhere removes array items whose field is in the given values: path -> field -> values.
	PullWhere map[string]map[string][]any
	// Now names fields the repository sets to its own current time.
	Now []string
	// ElapsedSince names fields set to the whole seconds between the given start and the repository time.
	ElapsedSince map[string]time.Time
}

// NowStamp marks a value inside Set, Push or inserted documents that the repository replaces with its current time.
type NowStamp struct{}

// ResolveNow returns v with every NowStamp replaced by at, copying the maps and slices it changes.
func ResolveNow(v any, at time.Time) any {
	switch t := v.(type) {
	case NowStamp:
		return at
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = ResolveNow(item, at)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = ResolveNow(item, at)
		}
		return out
	default:
		return v
	}
}

// SetOp is one bulk write of $set fields on a task of a company.
type SetOp struct {
	ID      string
	Company string
	Set     map[string]any
	// Now names fields the repository sets to its own current time.
	Now []string
}

// TaskRepository stores task documents.
type TaskRepository interface {
	Find(ctx context.Context, f Filter) ([]Doc, error)
	// Insert stores the task; the repository stamps created, last_update, last_change and any NowStamp.
	Insert(ctx context.Context, doc Doc) error
	// Update returns the match count and the time stamped into the Now fields.
	Update(ctx context.Context, f Filter, u Update) (int64, time.Time, error)
	// UpdateModelItem replaces the models.<kind> item named name, resolving NowStamp; returns matched count.
	UpdateModelItem(ctx context.Context, id, kind, name string, item Doc) (int64, error)
	BulkSet(ctx context.Context, ops []SetOp) (int64, error)
	Delete(ctx context.Context, ids []string) (int64, error)
	// MoveToTrash copies tasks to the trash collection and deletes them.
	MoveToTrash(ctx context.Context, ids []string) (int64, error)
	DistinctProjects(ctx context.Context, company string, ids []string) ([]string, error)
}

// ModelRepository stores model documents.
type ModelRepository interface {
	Find(ctx context.Context, f Filter) ([]Doc, error)
	// Update returns the match count and the time stamped into the Now fields.
	Update(ctx context.Context, f Filter, u Update) (int64, time.Time, error)
	Delete(ctx context.Context, ids []string) (int64, error)
}

// ProjectRepository stores project documents.
type ProjectRepository interface {
	Find(ctx context.Context, f Filter) ([]Doc, error)
	Touch(ctx context.Context, ids []string) error
	// FindOrCreate returns the id of the project with projectID or name, creating it by name.
	FindOrCreate(ctx context.Context, user, company, projectID, name string) (string, error)
}

// QueueRepository changes queue entries.
type QueueRepository interface {
	// RemoveTask removes the task from the queue; fails with InvalidQueueOrTaskNotQueued.
	RemoveTask(ctx context.Context, company, queueID, taskID string) (int, error)
	RemoveTaskFromAll(ctx context.Context, company, taskID, exclude string) (int64, error)
}

// TagsCache invalidates the cached tags of projects.
type TagsCache interface {
	UpdateTags(ctx context.Context, company string, projects []string, tags, systemTags bool) error
	ResetTags(ctx context.Context, company string, projects []string) error
}

// EventStore deletes task events and schedules external urls for deletion.
type EventStore interface {
	DeleteEvents(ctx context.Context, company string, ids []string, model, wait bool) error
	DeleteEventsAndCollectURLs(ctx context.Context, company string, ids []string, model, wait bool) ([]string, error)
	ScheduleForDelete(ctx context.Context, company, user, taskID string, urls []string) error
}
