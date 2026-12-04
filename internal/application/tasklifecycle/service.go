package tasklifecycle

import (
	"context"
	"log/slog"
	"time"
)

// Deps are the collaborators of Service. Events, Workers, URLs and Metrics may be nil.
type Deps struct {
	Tasks    TaskRepository
	Queues   QueueRepository
	Models   ModelRepository
	Projects ProjectRepository
	Events   EventService
	Workers  WorkerService
	URLs     URLScheduler
	Metrics  QueueMetrics
	Config   Config
	Clock    func() time.Time
	Logger   *slog.Logger
}

// Service implements the task lifecycle operations of apiserver/services/tasks.py.
type Service struct {
	tasks    TaskRepository
	queues   QueueRepository
	models   ModelRepository
	projects ProjectRepository
	events   EventService
	workers  WorkerService
	urls     URLScheduler
	metrics  QueueMetrics
	cfg      Config
	clock    func() time.Time
	log      *slog.Logger
}

// NewService builds a Service.
func NewService(d Deps) *Service {
	cfg := d.Config
	if cfg.TaskUpdateTimeout == 0 {
		cfg.TaskUpdateTimeout = DefaultConfig().TaskUpdateTimeout
	}
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		tasks: d.Tasks, queues: d.Queues, models: d.Models, projects: d.Projects,
		events: d.Events, workers: d.Workers, urls: d.URLs, metrics: d.Metrics,
		cfg: cfg, clock: d.Clock, log: logger,
	}
}

// Actor identifies the caller.
type Actor struct {
	Company  string
	UserID   string
	UserName string
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// setStatusFromCall mirrors services.tasks.set_task_status_from_call.
func (s *Service) setStatusFromCall(ctx context.Context, a Actor, req updateRequest, newStatus string, ex extras) (*statusResult, error) {
	task, err := s.getTaskForWriting(ctx, a.Company, req.Task)
	if err != nil {
		return nil, err
	}
	if newStatus == "" {
		newStatus = task.Status
	}
	return s.changeStatus(ctx, statusChange{
		task: task, newStatus: newStatus, reason: req.StatusReason, message: req.StatusMessage,
		force: req.Force, userID: a.UserID,
	}, ex)
}

// Stopped implements tasks.stopped.
func (s *Service) Stopped(ctx context.Context, a Actor, req updateRequest) (*statusResult, error) {
	return s.setStatusFromCall(ctx, a, req, StatusStopped, extras{Fields: map[string]any{"completed": s.now()}})
}

// Failed implements tasks.failed.
func (s *Service) Failed(ctx context.Context, a Actor, req updateRequest) (*statusResult, error) {
	return s.setStatusFromCall(ctx, a, req, StatusFailed, extras{Fields: map[string]any{"completed": s.now()}})
}

// Close implements tasks.close.
func (s *Service) Close(ctx context.Context, a Actor, req updateRequest) (*statusResult, error) {
	return s.setStatusFromCall(ctx, a, req, StatusClosed, extras{})
}

// Started implements tasks.started.
func (s *Service) Started(ctx context.Context, a Actor, req updateRequest) (*statusResult, error) {
	task, err := s.tasks.GetByID(ctx, req.Task)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, errInvalidID("task", nil)
	}

	now := s.now()
	var ex extras
	if task.Status == StatusInProgress && task.Started != nil {
		ex.Raw.Min = map[string]any{"started": now}
	} else {
		ex.Fields = map[string]any{"started": now}
		ex.Raw.Unset = []string{"completed", "active_duration"}
	}
	return s.setStatusFromCall(ctx, a, req, StatusInProgress, ex)
}

// Completed implements tasks.completed; the result carries the published count.
func (s *Service) Completed(ctx context.Context, a Actor, req completedRequest) (*statusResult, int64, error) {
	res, err := s.setStatusFromCall(ctx, a, req.updateRequest, StatusCompleted, extras{Fields: map[string]any{"completed": s.now()}})
	if err != nil {
		return nil, 0, err
	}
	if res.Updated == 0 || !req.Publish {
		return res, 0, nil
	}
	pub, err := s.publishTask(ctx, a, req.Task, req.Force, req.StatusMessage, req.StatusReason)
	if err != nil {
		return nil, 0, err
	}
	if status, ok := pub.Fields["status"]; ok && status != nil && status != "" {
		res.Fields["status"] = status
	}
	return res, pub.Updated, nil
}

// Ping implements tasks.ping.
func (s *Service) Ping(ctx context.Context, a Actor, taskID string) error {
	_, err := s.tasks.Touch(ctx, a.Company, []string{taskID}, a.UserID, s.now())
	return err
}

// publishTask mirrors bll.task.task_operations.publish_task with model publishing.
func (s *Service) publishTask(ctx context.Context, a Actor, taskID string, force bool, message, reason string) (*statusResult, error) {
	task, err := s.getTaskForWriting(ctx, a.Company, taskID)
	if err != nil {
		return nil, err
	}
	if !force {
		if err := validateStatusChange(task.Status, StatusPublished); err != nil {
			return nil, err
		}
	}

	previous := task.Status
	output := task.Output
	if output == nil {
		output = map[string]any{}
	}

	res, err := s.doPublish(ctx, a, task, output, force, message, reason)
	if err != nil {
		if restoreErr := s.tasks.SetStatus(ctx, task.ID, previous); restoreErr != nil {
			s.log.Error("restore task status after failed publish", "task", task.ID, "error", restoreErr)
		}
		return nil, err
	}
	return res, nil
}

func (s *Service) doPublish(ctx context.Context, a Actor, task *Task, output map[string]any, force bool, message, reason string) (*statusResult, error) {
	if err := s.tasks.SetStatus(ctx, task.ID, StatusPublishing); err != nil {
		return nil, err
	}
	task.Status = StatusPublishing

	if n := len(task.OutputModels); n > 0 {
		modelRef, err := s.models.GetOwned(ctx, a.Company, task.OutputModels[n-1])
		if err != nil {
			return nil, err
		}
		if modelRef != nil && !modelRef.Ready {
			if err := s.publishModel(ctx, a, modelRef.ID); err != nil {
				return nil, err
			}
		}
	}

	return s.changeStatus(ctx, statusChange{
		task: task, newStatus: StatusPublished, reason: reason, message: message,
		force: force, userID: a.UserID,
	}, extras{Fields: map[string]any{"published": s.now(), "output": output}})
}

// publishModel mirrors ModelBLL.publish_model without task publishing.
func (s *Service) publishModel(ctx context.Context, a Actor, modelID string) error {
	m, err := s.models.GetOwned(ctx, a.Company, modelID)
	if err != nil {
		return err
	}
	if m == nil {
		return errInvalidModelID("company", a.Company, "id", modelID)
	}
	if m.Ready {
		return errModelIsReady("company", a.Company, "model", modelID)
	}
	return s.models.MarkReady(ctx, modelID, a.UserID, s.now())
}
