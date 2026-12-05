package tasklifecycle

import (
	"context"
)

func (s *Service) logQueueMetrics(ctx context.Context, company, queueID string) {
	if s.metrics == nil {
		return
	}
	if err := s.metrics.LogQueueMetrics(ctx, company, queueID); err != nil {
		s.log.Warn("log queue metrics", "queue", queueID, "error", err)
	}
}

// removeTaskFromQueue mirrors QueueBLL.remove_task.
func (s *Service) removeTaskFromQueue(ctx context.Context, company, queueID, taskID string) (int, error) {
	queue, err := s.queues.GetWithTask(ctx, company, queueID, taskID)
	if err != nil {
		return 0, err
	}
	if queue == nil {
		return 0, errInvalidQueueOrTaskNotQueued("task", taskID, "id", queueID, "company", company)
	}
	count := 0
	for _, e := range queue.Entries {
		if e.Task == taskID {
			count++
		}
	}
	matched, err := s.queues.PullEntries(ctx, company, queueID, taskID, s.now())
	if err != nil {
		return 0, err
	}
	s.logQueueMetrics(ctx, company, queueID)
	if matched == 0 {
		return 0, nil
	}
	return count, nil
}

// addTaskToQueue mirrors QueueBLL.add_task.
func (s *Service) addTaskToQueue(ctx context.Context, company, queueID, taskID string) error {
	queue, err := s.queues.GetByID(ctx, company, queueID)
	if err != nil {
		return err
	}
	if queue == nil {
		return errInvalidQueueID("id", queueID, "company", company)
	}
	for _, e := range queue.Entries {
		if e.Task == taskID {
			return errTaskAlreadyQueued("task", taskID)
		}
	}
	matched, err := s.queues.PushEntry(ctx, company, queueID, taskID, s.now())
	if err != nil {
		return err
	}
	s.logQueueMetrics(ctx, company, queueID)
	if matched == 0 {
		return errInvalidQueueOrTaskNotQueued("task", taskID, "id", queueID, "company", company)
	}
	return nil
}

func (s *Service) defaultQueue(ctx context.Context, company string) (*Queue, error) {
	queues, err := s.queues.FindDefaults(ctx, company)
	if err != nil {
		return nil, err
	}
	switch len(queues) {
	case 0:
		return nil, errNoDefaultQueue()
	case 1:
		return &queues[0], nil
	}
	ids := make([]string, len(queues))
	for i, q := range queues {
		ids[i] = q.ID
	}
	return nil, errMultipleDefaultQueues(ids)
}

func (s *Service) removeTaskFromAllQueues(ctx context.Context, company, taskID, exclude string) error {
	_, err := s.queues.PullFromAll(ctx, company, taskID, exclude, s.now())
	return err
}

// dequeueFromQueue mirrors TaskBLL.dequeue. A nil result with a nil error means a silent no-op.
func (s *Service) dequeueFromQueue(ctx context.Context, company string, task *Task, silent bool) (*int, error) {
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
	removed, err := s.removeTaskFromQueue(ctx, company, task.Queue, task.ID)
	if err != nil {
		return nil, err
	}
	return &removed, nil
}

// dequeueAndChangeStatus mirrors TaskBLL.dequeue_and_change_status.
func (s *Service) dequeueAndChangeStatus(ctx context.Context, a Actor, task *Task, message, reason string, removeFromAll bool, newStatus, newStatusForAborted string) (*statusResult, error) {
	if _, err := s.dequeueFromQueue(ctx, a.Company, task, true); err != nil && !isAPIError(err) {
		return nil, err
	}
	if removeFromAll {
		if err := s.removeTaskFromAllQueues(ctx, a.Company, task.ID, ""); err != nil {
			return nil, err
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
		if err := s.removeTaskFromAllQueues(ctx, a.Company, taskID, ""); err != nil {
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

	queueID := p.QueueID
	if p.QueueName != "" {
		queue, err := s.queues.GetByName(ctx, a.Company, p.QueueName)
		if err != nil {
			return nil, err
		}
		if queue == nil {
			if len(p.QueueName) < 3 {
				return nil, errDataValidation("name: String value is too short")
			}
			queue, err = s.queues.Create(ctx, a.Company, p.QueueName, s.now())
			if err != nil {
				return nil, err
			}
		}
		queueID = queue.ID
	}
	if queueID == "" {
		queue, err := s.defaultQueue(ctx, a.Company)
		if err != nil {
			return nil, err
		}
		queueID = queue.ID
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

	if err := s.addTaskToQueue(ctx, a.Company, queueID, task.ID); err != nil {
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

	if err := s.removeTaskFromAllQueues(ctx, a.Company, task.ID, queueID); err != nil {
		return nil, err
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
