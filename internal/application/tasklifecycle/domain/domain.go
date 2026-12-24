// Package domain holds the task lifecycle entities and repository ports.
package domain

import (
	"context"
	"time"
)

// Task status values stored in the task collection.
const (
	StatusCreated    = "created"
	StatusQueued     = "queued"
	StatusInProgress = "in_progress"
	StatusStopped    = "stopped"
	StatusPublishing = "publishing"
	StatusPublished  = "published"
	StatusClosed     = "closed"
	StatusFailed     = "failed"
	StatusCompleted  = "completed"
	StatusUnknown    = "unknown"
)

// ValidStatuses lists the known task statuses.
var ValidStatuses = map[string]bool{
	StatusCreated: true, StatusQueued: true, StatusInProgress: true, StatusStopped: true,
	StatusPublishing: true, StatusPublished: true, StatusClosed: true, StatusFailed: true,
	StatusCompleted: true, StatusUnknown: true,
}

// Artifact is a task execution artifact; Raw is the stored document.
type Artifact struct {
	Mode string
	URI  string
	Raw  any
}

// Task holds the task fields used by the lifecycle endpoints.
type Task struct {
	ID            string
	Company       string
	Status        string
	Project       string
	Parent        string
	Type          string
	SystemTags    []string
	Started       *time.Time
	LastWorker    string
	LastUpdate    *time.Time
	EnqueueStatus string
	Queue         string
	Artifacts     map[string]Artifact
	OutputModels  []string
	InputModels   []string
	Output        map[string]any
}

// Update describes a Mongo update using dotted field paths.
type Update struct {
	Set   map[string]any
	Unset []string
	Pull  map[string]any
	Min   map[string]any
	// Now and MinNow name fields the repository sets (or $min's) to its own current time in ChangeStatus.
	Now    []string
	MinNow []string
}

// Queue is a ClearML queue backed by a Kueue LocalQueue.
type Queue struct {
	ID   string
	Name string
}

// ModelRef is a model referenced by a task.
type ModelRef struct {
	ID    string
	Ready bool
	URI   string
}

// ProjectRef is a project document reference.
type ProjectRef struct {
	ID      string
	Company string
}

// TaskRepository accesses the task collection.
type TaskRepository interface {
	// GetByID returns the task without any company filter, or nil.
	GetByID(ctx context.Context, id string) (*Task, error)
	// GetForWriting returns a company or public task, or nil.
	GetForWriting(ctx context.Context, company, id string) (*Task, error)
	// ChangeStatus applies the update only if the task has the expected status.
	// It returns the match count and the time stamped into the Now and MinNow fields.
	ChangeStatus(ctx context.Context, id, expectedStatus string, update Update) (int64, time.Time, error)
	// Update applies the update to the task without any condition.
	Update(ctx context.Context, id string, update Update) (int64, error)
	// SetStatus unconditionally stores the status.
	SetStatus(ctx context.Context, id, status string) error
	// Touch updates last_update, last_change and last_changed_by of the company tasks.
	Touch(ctx context.Context, company string, ids []string, userID string) (int64, error)
	// ListPipelineSteps returns the company tasks whose parent is the controller.
	ListPipelineSteps(ctx context.Context, company, controllerID string) ([]Task, error)
	// ExistsIncludingPublic reports whether the task exists in the company or is public.
	ExistsIncludingPublic(ctx context.Context, company, id string) (bool, error)
	// CountPublishedChildren counts published tasks with the given parent.
	CountPublishedChildren(ctx context.Context, parentID string) (int64, error)
	// TasksUsingInputModels returns the subset of model IDs used as input by any task.
	TasksUsingInputModels(ctx context.Context, modelIDs []string) ([]string, error)
}

// QueueRepository reads the LocalQueue catalog kept up to date by the launcher.
type QueueRepository interface {
	GetByID(ctx context.Context, id string) (*Queue, error)
	GetByName(ctx context.Context, name string) (*Queue, error)
	FindDefaults(ctx context.Context) ([]Queue, error)
}

// LaunchRequests hands start and cancel requests over to the launcher.
type LaunchRequests interface {
	// Request asks the launcher to run the task on the queue; a newer call supersedes an earlier one.
	Request(ctx context.Context, company, taskID, queueID string) error
	// Cancel withdraws the active request and reports whether there was one.
	Cancel(ctx context.Context, company, taskID string) (bool, error)
}

// ModelRepository accesses the model collection.
type ModelRepository interface {
	ListByTask(ctx context.Context, taskID string) ([]ModelRef, error)
	ListByIDs(ctx context.Context, ids []string) ([]ModelRef, error)
	// ExistingIDs returns the IDs of company or public models.
	ExistingIDs(ctx context.Context, company string, ids []string) ([]string, error)
	// GetOwned returns the company model or nil.
	GetOwned(ctx context.Context, company, id string) (*ModelRef, error)
	MarkReady(ctx context.Context, id, userID string) error
	Delete(ctx context.Context, ids []string) (int64, error)
	// UnsetTask clears the task reference of the models.
	UnsetTask(ctx context.Context, ids []string, userID string) error
}

// ProjectRepository accesses the project collection.
type ProjectRepository interface {
	// Get returns a company or public project, or nil.
	Get(ctx context.Context, company, id string) (*ProjectRef, error)
	Touch(ctx context.Context, ids []string) error
}

// EventService deletes task events and collects their file URLs.
type EventService interface {
	CollectURLs(ctx context.Context, company string, ids []string) ([]string, error)
	DeleteEvents(ctx context.Context, company string, ids []string, model, wait bool) error
}

// URLScheduler schedules file URLs for asynchronous deletion.
type URLScheduler interface {
	Schedule(ctx context.Context, company, user, taskID string, urls []string, canDeleteFolders bool) ([]string, error)
}

// Config holds the service settings.
type Config struct {
	TaskUpdateTimeout time.Duration
	AsyncURLsDelete   bool
}

// DefaultConfig returns the defaults of apiserver.conf.
func DefaultConfig() Config {
	return Config{TaskUpdateTimeout: 600 * time.Second, AsyncURLsDelete: true}
}
