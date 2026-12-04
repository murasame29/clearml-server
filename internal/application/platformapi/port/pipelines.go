package port

import (
	"context"

	"github.com/clearml/clearml-server/internal/model"
)

// PipelineRepository reads and updates the pipeline tasks in Mongo.
type PipelineRepository interface {
	ControllerRunIDs(ctx context.Context, projectID string) ([]string, error)
	// RenamePipelineTask numbers the task name among the pipeline tasks of its project.
	RenamePipelineTask(ctx context.Context, taskID, projectID string) error
}

// CleanupResult counts the objects modified by a task deletion.
type CleanupResult struct {
	UpdatedChildren int `json:"updated_children"`
	UpdatedModels   int `json:"updated_models"`
	DeletedModels   int `json:"deleted_models"`
}

type DeleteTaskOptions struct {
	MoveToTrash          bool
	Force                bool
	DeleteOutputModels   bool
	StatusMessage        string
	StatusReason         string
	IncludePipelineSteps bool
}

type DeleteOutcome struct {
	Deleted bool
	Cleanup CleanupResult
}

type ClonedTask struct {
	ID      string
	Project string
}

// TaskOperations is the task business logic required by the pipelines service.
type TaskOperations interface {
	CloneTask(ctx context.Context, companyID, userID, taskID string, hyperparamsOverrides map[string]any) (ClonedTask, error)
	EnqueueTask(ctx context.Context, companyID string, identity *model.Identity, taskID, queueID, statusMessage, statusReason string) (queued bool, fields map[string]any, err error)
	DeleteTask(ctx context.Context, companyID string, identity *model.Identity, taskID string, opts DeleteTaskOptions) (DeleteOutcome, error)
	DeleteTaskEvents(ctx context.Context, companyID, userID string, cleanups map[string]CleanupResult, deleteExternalArtifacts, syncDelete bool) error
}

// QueueWorkerChecker reports whether any registered worker listens to the queue.
type QueueWorkerChecker interface {
	QueueHasWorkers(ctx context.Context, companyID, queueID string) (bool, error)
}
