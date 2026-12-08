package tasklifecycle

import "github.com/clearml/clearml-server/internal/application/tasklifecycle/domain"

const (
	StatusCreated    = domain.StatusCreated
	StatusQueued     = domain.StatusQueued
	StatusInProgress = domain.StatusInProgress
	StatusStopped    = domain.StatusStopped
	StatusPublishing = domain.StatusPublishing
	StatusPublished  = domain.StatusPublished
	StatusClosed     = domain.StatusClosed
	StatusFailed     = domain.StatusFailed
	StatusCompleted  = domain.StatusCompleted
	StatusUnknown    = domain.StatusUnknown

	statusMessageStopping = "stopping"
	systemTagDevelopment  = "development"
	taskTypeController    = "controller"
	artifactModeInput     = "input"
	artifactModeOutput    = "output"
	defaultLastIteration  = 0
)

var validStatuses = domain.ValidStatuses

type (
	Artifact          = domain.Artifact
	Task              = domain.Task
	Update            = domain.Update
	QueueEntry        = domain.QueueEntry
	Queue             = domain.Queue
	ModelRef          = domain.ModelRef
	ProjectRef        = domain.ProjectRef
	TaskRepository    = domain.TaskRepository
	QueueRepository   = domain.QueueRepository
	ModelRepository   = domain.ModelRepository
	ProjectRepository = domain.ProjectRepository
	EventService      = domain.EventService
	WorkerService     = domain.WorkerService
	URLScheduler      = domain.URLScheduler
	QueueMetrics      = domain.QueueMetrics
	Config            = domain.Config
)

// DefaultConfig returns the defaults of apiserver.conf.
func DefaultConfig() Config { return domain.DefaultConfig() }
