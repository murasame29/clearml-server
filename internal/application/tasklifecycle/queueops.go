package tasklifecycle

import (
	"context"
)

// dequeueFromQueue withdraws the launch request of a queued task. A nil result with a nil error means a silent no-op.
func (s *Service) dequeueFromQueue(ctx context.Context, task *Task, silent bool) (*int, error) {
	if task.Status != StatusQueued {
		if silent {
			return nil, nil
		}
		return nil, errInvalidTaskID("status", task.Status, "expected", StatusQueued)
	}
	if task.Queue == "" {
		if silent {
			return nil, nil
		}
		return nil, errMissingRequiredFields("task has no queue value", "field", "execution.queue")
	}
	removed := 0
	cancelled, err := s.launches.Cancel(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	if cancelled {
		removed = 1
	}
	return &removed, nil
}

// dequeueAndChangeStatus mirrors TaskBLL.dequeue_and_change_status.
func (s *Service) dequeueAndChangeStatus(ctx context.Context, a Actor, task *Task, message, reason string, removeFromAll bool, newStatus, newStatusForAborted string) (*statusResult, error) {
	// clearml-agent dequeues its own task with new_status=in_progress right after it starts inside the Job,
	// so that call must not remove the Job it runs in.
	if newStatus != StatusInProgress {
		if _, err := s.dequeueFromQueue(ctx, task, true); err != nil && !isAPIError(err) {
			return nil, err
		}
		if removeFromAll || task.Status == StatusInProgress {
			if _, err := s.launches.Cancel(ctx, task.ID); err != nil {
				return nil, err
			}
		}
	}
	if task.Status != StatusQueued && task.Status != StatusInProgress {
		return &statusResult{Updated: 0, Fields: map[string]any{}}, nil
	}
	if newStatusForAborted != "" && task.Status == StatusInProgress {
		newStatus = newStatusForAborted
	}
	if newStatus == "" {
		newStatus = task.EnqueueStatus
	}
	if newStatus == "" {
		newStatus = StatusCreated
	}
	return s.changeStatus(ctx, statusChange{
		task: task, newStatus: newStatus, reason: reason, message: message,
		userID: a.UserID, force: true,
	}, extras{Fields: map[string]any{"enqueue_status": nil}})
}

// DequeueResult is the outcome of tasks.dequeue for one task.
type DequeueResult struct {
	Dequeued int
	Res      statusResult
}

// dequeueTask mirrors task_operations.dequeue_task.
func (s *Service) dequeueTask(ctx context.Context, a Actor, taskID, message, reason string, removeFromAll bool, newStatus string) (*DequeueResult, error) {
	if newStatus != "" && !validStatuses[newStatus] {
		return nil, errValidation("Invalid task status: " + newStatus)
	}
	exists, err := s.tasks.ExistsIncludingPublic(ctx, a.Company, taskID)
	if err != nil {
		return nil, err
	}
	if !exists {
		if _, err := s.launches.Cancel(ctx, taskID); err != nil {
			return nil, err
		}
		return &DequeueResult{Dequeued: 1, Res: statusResult{Fields: map[string]any{}}}, nil
	}
	task, err := s.getTaskForWriting(ctx, a.Company, taskID)
	if err != nil {
		return nil, err
	}
	res, err := s.dequeueAndChangeStatus(ctx, a, task, message, reason, removeFromAll, newStatus, "")
	if err != nil {
		return nil, err
	}
	return &DequeueResult{Dequeued: 1, Res: *res}, nil
}

// EnqueueResult is the outcome of tasks.enqueue for one task.
type EnqueueResult struct {
	Queued int
	Res    statusResult
}

type enqueueParams struct {
	QueueID              string
	QueueName            string
	Message              string
	Reason               string
	Validate             bool
	Force                bool
	UpdateExecutionQueue bool
}

// enqueueTask mirrors task_operations.enqueue_task.
func (s *Service) enqueueTask(ctx context.Context, a Actor, taskID string, p enqueueParams) (*EnqueueResult, error) {
	if p.QueueID != "" && p.QueueName != "" {
		return nil, errValidation("Either queue id or queue name should be provided")
	}
	task, err := s.getTaskForWriting(ctx, a.Company, taskID)
	if err != nil {
		return nil, err
	}
	if !p.UpdateExecutionQueue {
		if !(task.Status == StatusQueued && task.Queue != "") {
			return nil, errValidation("Cannot skip setting execution queue for a task that is not enqueued or does not have execution queue set")
		}
	}

	queueID, err := s.resolveQueue(ctx, p)
	if err != nil {
		return nil, err
	}
	if task.Status == StatusQueued && task.Queue == queueID {
		return nil, errTaskAlreadyQueued("task", task.ID)
	}

	if p.Validate {
		if err := s.validateTask(ctx, task); err != nil {
			return nil, err
		}
	}

	before := task.Status
	if task.Status == StatusQueued && task.EnqueueStatus != "" {
		before = task.EnqueueStatus
	}
	res, err := s.changeStatus(ctx, statusChange{
		task: task, newStatus: StatusQueued, reason: p.Reason, message: p.Message,
		force: p.Force, userID: a.UserID,
	}, extras{Fields: map[string]any{"enqueue_status": before}})
	if err != nil {
		return nil, err
	}

	if err := s.launches.Request(ctx, a.Company, task.ID, queueID); err != nil {
		_, revertErr := s.changeStatus(ctx, statusChange{
			task: task, currentOverride: StatusQueued, newStatus: task.Status, force: true,
			reason: "failed enqueueing", userID: a.UserID,
		}, extras{Fields: map[string]any{"enqueue_status": nil}})
		if revertErr != nil {
			s.log.Error("revert failed enqueue", "task", task.ID, "error", revertErr)
		}
		return nil, err
	}

	if p.UpdateExecutionQueue {
		if _, err := s.tasks.Update(ctx, task.ID, Update{Set: map[string]any{"execution.queue": queueID}}); err != nil {
			return nil, err
		}
		res.Fields["execution.queue"] = queueID
	}

	return &EnqueueResult{Queued: 1, Res: *res}, nil
}

// validateTask mirrors TaskBLL.validate with all checks enabled.
func (s *Service) validateTask(ctx context.Context, task *Task) error {
	if task.Parent != "" && !hasDeletedPrefix(task.Parent) {
		ok, err := s.tasks.ExistsIncludingPublic(ctx, task.Company, task.Parent)
		if err != nil {
			return err
		}
		if !ok {
			return errInvalidTaskIDExtra("invalid parent", "parent", task.Parent)
		}
	}
	if task.Project != "" {
		project, err := s.projects.Get(ctx, task.Company, task.Project)
		if err != nil {
			return err
		}
		if project == nil {
			return errInvalidProjectID("id", task.Project)
		}
		if project.Company == "" {
			return errNoWritePermission("cannot modify public project(s), ids=('" + project.ID + "',)")
		}
	}
	if len(task.InputModels) > 0 {
		existing, err := s.models.ExistingIDs(ctx, task.Company, task.InputModels)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, id := range existing {
			have[id] = true
		}
		var missing []string
		seen := map[string]bool{}
		for _, id := range task.InputModels {
			if !have[id] && !seen[id] {
				missing = append(missing, id)
				seen[id] = true
			}
		}
		if len(missing) > 0 {
			return errInvalidModelID("models", missing)
		}
	}
	return nil
}

const deletedPrefix = "__DELETED__"

func hasDeletedPrefix(id string) bool {
	return len(id) >= len(deletedPrefix) && id[:len(deletedPrefix)] == deletedPrefix
}

// resolveQueue picks the target queue by id, by name or the default one. Queues map to LocalQueues, so none is created on demand.
func (s *Service) resolveQueue(ctx context.Context, p enqueueParams) (string, error) {
	switch {
	case p.QueueID != "":
		q, err := s.queues.GetByID(ctx, p.QueueID)
		if err != nil {
			return "", err
		}
		if q == nil {
			return "", errInvalidQueueID("id", p.QueueID)
		}
		return q.ID, nil
	case p.QueueName != "":
		q, err := s.queues.GetByName(ctx, p.QueueName)
		if err != nil {
			return "", err
		}
		if q == nil {
			return "", errInvalidQueueID("name", p.QueueName)
		}
		return q.ID, nil
	}
	queues, err := s.queues.FindDefaults(ctx)
	if err != nil {
		return "", err
	}
	switch len(queues) {
	case 0:
		return "", errNoDefaultQueue()
	case 1:
		return queues[0].ID, nil
	}
	ids := make([]string, len(queues))
	for i, q := range queues {
		ids[i] = q.ID
	}
	return "", errMultipleDefaultQueues(ids)
}

// FailActive marks a queued or running task as failed; it reports false when the task already left those states.
func (s *Service) FailActive(ctx context.Context, a Actor, taskID, reason, message string) (bool, error) {
	task, err := s.tasks.GetByID(ctx, taskID)
	if err != nil {
		return false, err
	}
	if task == nil || (task.Status != StatusQueued && task.Status != StatusInProgress) {
		return false, nil
	}
	_, err = s.changeStatus(ctx, statusChange{
		task: task, newStatus: StatusFailed, reason: reason, message: message, force: true, userID: a.UserID,
	}, extras{Now: []string{"completed"}})
	if isAPIError(err) {
		return false, nil
	}
	return err == nil, err
}
