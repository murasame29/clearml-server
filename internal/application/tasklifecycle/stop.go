package tasklifecycle

import (
	"context"
)

func (s *Service) isRunByWorker(t *Task) bool {
	if t.LastWorker == "" || t.LastUpdate == nil {
		return false
	}
	return s.now().Sub(*t.LastUpdate) < s.cfg.TaskUpdateTimeout
}

func (s *Service) stopCore(ctx context.Context, a Actor, task *Task, reason string, force bool) (*statusResult, error) {
	isQueued := task.Status == StatusQueued
	cancelled, err := s.launches.Cancel(ctx, a.Company, task.ID)
	if err != nil {
		return nil, err
	}
	setStopped := isQueued || cancelled || contains(task.SystemTags, systemTagDevelopment) || !s.isRunByWorker(task)

	var newStatus, message string
	if setStopped {
		newStatus = StatusStopped
		message = "Stopped by " + a.UserName
	} else {
		newStatus = task.Status
		message = statusMessageStopping
	}
	return s.changeStatus(ctx, statusChange{
		task: task, newStatus: newStatus, reason: reason, message: message,
		force: force, userID: a.UserID,
	}, extras{})
}

// stopTask mirrors task_operations.stop_task.
func (s *Service) stopTask(ctx context.Context, a Actor, taskID, reason string, force, includeSteps bool) (*statusResult, error) {
	task, err := s.getTaskForWriting(ctx, a.Company, taskID)
	if err != nil {
		return nil, err
	}
	if includeSteps && task.Type == taskTypeController {
		steps, err := s.tasks.ListPipelineSteps(ctx, a.Company, task.ID)
		if err != nil {
			return nil, err
		}
		for i := range steps {
			if _, err := s.stopCore(ctx, a, &steps[i], reason, true); err != nil {
				return nil, err
			}
		}
	}
	return s.stopCore(ctx, a, task, reason, force)
}

// Stop implements tasks.stop.
func (s *Service) Stop(ctx context.Context, a Actor, req stopRequest) (*statusResult, error) {
	return s.stopTask(ctx, a, req.Task, req.StatusReason, req.Force, req.IncludePipelineSteps)
}
