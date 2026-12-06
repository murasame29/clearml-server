package taskedit

import (
	"context"
	"maps"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/model/taskstatus"
)

const (
	statusCreated    = "created"
	statusQueued     = "queued"
	statusInProgress = "in_progress"
	statusStopped    = "stopped"
	statusPublishing = "publishing"
	statusPublished  = "published"
	statusClosed     = "closed"
	statusFailed     = "failed"
	statusCompleted  = "completed"

	systemTagDevelopment = "development"
	systemTagArchived    = "archived"
	taskTypeController   = "controller"
)

func validateStatusChange(current, next string) error {
	if !taskstatus.Known(current) {
		return domain.InternalError("Current status " + current + " not supported by state machine")
	}
	if !taskstatus.Known(next) {
		return domain.InternalError("Status " + next + " not supported by state machine")
	}
	if !taskstatus.CanChange(current, next) {
		return domain.InvalidTaskStatus("Invalid status change", domain.A("current_status", current), domain.A("new_status", next))
	}
	return nil
}

type statusChange struct {
	task            domain.Doc
	newStatus       string
	reason          string
	message         string
	force           bool
	currentOverride string
	user            string
}

// changeStatus atomically moves a task to a new status and returns the updated fields.
func (s *Service) changeStatus(ctx context.Context, sc statusChange, extraSet map[string]any, extraNow, extraUnset []string) (map[string]any, error) {
	current := sc.currentOverride
	if current == "" {
		current = docString(sc.task, "status")
	}
	if !sc.force && sc.newStatus != current {
		if err := validateStatusChange(current, sc.newStatus); err != nil {
			return nil, err
		}
	}
	fields := map[string]any{
		"status":          sc.newStatus,
		"status_reason":   sc.reason,
		"status_message":  sc.message,
		"last_changed_by": sc.user,
	}
	maps.Copy(fields, extraSet)
	stamped := append([]string{"status_changed", "last_update", "last_change"}, extraNow...)
	update := domain.Update{Set: copyFields(fields), Now: stamped, Unset: extraUnset}
	if sc.newStatus == statusQueued {
		update.PullIn = map[string][]any{"system_tags": {systemTagDevelopment}}
	}
	id := docString(sc.task, "_id")
	updated, at, err := s.Tasks.Update(ctx, domain.Filter{IDs: []string{id}, Equals: map[string]any{"status": current}}, update)
	if err != nil {
		return nil, err
	}
	fields = stampFields(fields, stamped, at)
	if updated == 0 {
		return nil, domain.FailedChangingTaskStatus("", domain.A("task_id", id),
			domain.A("current_status", current), domain.A("new_status", sc.newStatus))
	}
	if err := s.touchProjects(ctx, docString(sc.task, "project")); err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated, "fields": fields}, nil
}

func copyFields(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	maps.Copy(out, m)
	return out
}

// dequeue removes a queued task from its queue; silent mode returns nil when nothing applies.
func (s *Service) dequeue(ctx context.Context, company, user string, task domain.Doc, silent bool) (map[string]any, error) {
	status := docString(task, "status")
	if status != statusQueued {
		if silent {
			return nil, nil
		}
		return nil, domain.InvalidTaskID("", domain.A("status", status), domain.A("expected", statusQueued))
	}
	queue := ""
	if q, ok := nestedGet(task, "execution", "queue"); ok {
		queue, _ = q.(string)
	}
	if queue == "" {
		if silent {
			return nil, nil
		}
		return nil, domain.MissingRequiredFields("task has no queue value", domain.A("field", "execution.queue"))
	}
	removed, err := s.Queues.RemoveTask(ctx, company, queue, docString(task, "_id"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"removed": removed}, nil
}

// dequeueAndChangeStatus dequeues the task and moves a queued or running task out of that state.
func (s *Service) dequeueAndChangeStatus(ctx context.Context, company, user string, task domain.Doc, message, reason string, removeFromAll bool, newStatus, newStatusForAborted string) (map[string]any, error) {
	if _, err := s.dequeue(ctx, company, user, task, true); err != nil && !isAPIError(err) {
		return nil, err
	}
	if removeFromAll {
		if _, err := s.Queues.RemoveTaskFromAll(ctx, company, docString(task, "_id"), ""); err != nil {
			return nil, err
		}
	}
	status := docString(task, "status")
	if status != statusQueued && status != statusInProgress {
		return map[string]any{"updated": int64(0)}, nil
	}
	if newStatusForAborted != "" && status == statusInProgress {
		newStatus = newStatusForAborted
	}
	if newStatus == "" {
		newStatus = docString(task, "enqueue_status")
	}
	if newStatus == "" {
		newStatus = statusCreated
	}
	return s.changeStatus(ctx, statusChange{
		task: task, newStatus: newStatus, reason: reason, message: message, force: true, user: user,
	}, nil, nil, []string{"enqueue_status"})
}
