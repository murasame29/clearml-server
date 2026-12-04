package modelfamily

import (
	"context"
	"time"

	store "github.com/clearml/clearml-server/internal/infrastructure/mongo/modelfamily"
)

type (
	Doc             = store.Doc
	ListParams      = store.ListParams
	ListResult      = store.ListResult
	UpdateFilter    = store.UpdateFilter
	UpdateOps       = store.UpdateOps
	TaskStatsUpdate = store.TaskStatsUpdate
	APIError        = store.APIError
)

// ModelStore is the persistence port for the model collection.
type ModelStore interface {
	List(ctx context.Context, p ListParams) (ListResult, error)
	// Get returns a company-owned model and store.ErrNotFound when missing.
	Get(ctx context.Context, company, id string, only []string) (Doc, error)
	Insert(ctx context.Context, doc Doc) error
	Update(ctx context.Context, f UpdateFilter, ops UpdateOps) (int64, error)
	FindIDs(ctx context.Context, f UpdateFilter) ([]string, error)
	DistinctProjects(ctx context.Context, company string, ids []string) ([]string, error)
	Delete(ctx context.Context, company, id string) (int64, error)
	Frameworks(ctx context.Context, company string, projectIDs []string) ([]string, error)
	Stats(ctx context.Context, company string, ids []string) (map[string]Doc, error)
}

// TaskStore is the persistence port for the task collection.
type TaskStore interface {
	// GetTaskForWriting returns a company or public task including its company field.
	GetTaskForWriting(ctx context.Context, company, id string, only []string) (Doc, error)
	// GetTask finds a task by id, restricted to the company when it is not empty.
	GetTask(ctx context.Context, company, id string, only []string) (Doc, error)
	UpdateTaskStats(ctx context.Context, u TaskStatsUpdate) error
	TasksUsingInputModel(ctx context.Context, modelID string) ([]string, error)
	ReplaceTaskInputModel(ctx context.Context, taskIDs []string, modelID, newID string) error
	MarkTaskOutputModelDeleted(ctx context.Context, taskID, modelID, newID, user string) error
	PullTaskOutputModel(ctx context.Context, taskID, modelID, user string) error
	// PublishTask publishes a task and returns the {updated, fields} result.
	PublishTask(ctx context.Context, taskID, company, user string, force bool) (Doc, error)
}

// ProjectStore is the persistence port for the project collection.
type ProjectStore interface {
	MissingProjects(ctx context.Context, company string, ids []string) ([]string, error)
	ProjectsWithChildren(ctx context.Context, ids []string) ([]string, error)
	TouchProjects(ctx context.Context, ids []string) error
	FindOrCreateProject(ctx context.Context, user, company, id, name string) (string, error)
}

// TagsCache invalidates the cached model tags.
type TagsCache interface {
	InvalidateTags(ctx context.Context, company string, projects []string, fields []string) error
}

// EventCleaner removes model events and schedules the deletion of external artifacts.
type EventCleaner interface {
	// DeleteModelEvents deletes the events of the models.
	DeleteModelEvents(ctx context.Context, company string, ids []string, wait bool) error
	// CollectEventURLs deletes the events of the models and returns their external urls.
	CollectEventURLs(ctx context.Context, company string, ids []string, wait bool) ([]string, error)
	ScheduleURLDelete(ctx context.Context, taskID, company, user string, urls []string) error
}

// Stores groups the ports used by the Service.
type Stores struct {
	Models   ModelStore
	Tasks    TaskStore
	Projects ProjectStore
	Tags     TagsCache
	Events   EventCleaner
}

type nopEvents struct{}

func (nopEvents) DeleteModelEvents(context.Context, string, []string, bool) error { return nil }
func (nopEvents) CollectEventURLs(context.Context, string, []string, bool) ([]string, error) {
	return nil, nil
}
func (nopEvents) ScheduleURLDelete(context.Context, string, string, string, []string) error {
	return nil
}

// Options tunes the Service; zero values select the ClearML defaults.
type Options struct {
	Now   func() time.Time
	NewID func() string
	// AsyncURLsDelete mirrors services.async_urls_delete.enabled.
	DisableURLsDelete bool
}
