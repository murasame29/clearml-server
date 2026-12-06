package tasklifecycle

import (
	"context"
	"maps"
	"time"

	"github.com/clearml/clearml-server/internal/model/taskstatus"
)

func validateStatusChange(current, next string) error {
	if !taskstatus.Known(current) {
		return errInternal("Current status " + current + " not supported by state machine")
	}
	if taskstatus.CanChange(current, next) {
		return nil
	}
	return errInvalidTaskStatus("Invalid status change", "current_status", current, "new_status", next)
}

// statusChange mirrors bll.task.utils.ChangeStatusRequest.
type statusChange struct {
	task            *Task
	newStatus       string
	reason          string
	message         string
	force           bool
	currentOverride string
	userID          string
}

// statusResult is the {updated, fields} result of a status change.
type statusResult struct {
	Updated int64
	Fields  map[string]any
}

// extras holds the additional updates: Fields are stored and returned, Raw are stored only.
// Now names fields stamped with the repository time and returned; MinNow fields are only stored.
type extras struct {
	Fields map[string]any
	Raw    Update
	Now    []string
	MinNow []string
}

func (s *Service) changeStatus(ctx context.Context, c statusChange, ex extras) (*statusResult, error) {
	current := c.currentOverride
	if current == "" {
		current = c.task.Status
	}
	if !c.force && c.newStatus != current {
		if err := validateStatusChange(current, c.newStatus); err != nil {
			return nil, err
		}
	}
	if !validStatuses[c.newStatus] {
		return nil, errInternal("invalid status " + c.newStatus)
	}

	fields := map[string]any{
		"status":          c.newStatus,
		"status_reason":   c.reason,
		"status_message":  c.message,
		"last_changed_by": c.userID,
	}
	maps.Copy(fields, ex.Fields)

	update := Update{
		Set:    map[string]any{},
		Unset:  append([]string(nil), ex.Raw.Unset...),
		Pull:   map[string]any{},
		Min:    map[string]any{},
		Now:    append([]string{"status_changed", "last_update", "last_change"}, ex.Now...),
		MinNow: ex.MinNow,
	}
	maps.Copy(update.Set, fields)
	maps.Copy(update.Set, ex.Raw.Set)
	maps.Copy(update.Pull, ex.Raw.Pull)
	maps.Copy(update.Min, ex.Raw.Min)
	if c.newStatus == StatusQueued {
		update.Pull["system_tags"] = systemTagDevelopment
	}

	updated, at, err := s.tasks.ChangeStatus(ctx, c.task.ID, current, update)
	if err != nil {
		return nil, err
	}
	for _, f := range update.Now {
		fields[f] = at
	}
	if updated == 0 {
		return nil, errFailedChangingStatus("task_id", c.task.ID, "current_status", current, "new_status", c.newStatus)
	}
	if err := s.touchProjects(ctx, c.task.Project); err != nil {
		return nil, err
	}
	return &statusResult{Updated: updated, Fields: fields}, nil
}

func (s *Service) touchProjects(ctx context.Context, ids ...string) error {
	var list []string
	for _, id := range ids {
		if id != "" {
			list = append(list, id)
		}
	}
	if len(list) == 0 {
		return nil
	}
	return s.projects.Touch(ctx, list)
}

func (s *Service) now() time.Time {
	if s.clock != nil {
		return s.clock().UTC()
	}
	return time.Now().UTC()
}

// getTaskForWriting mirrors bll.task.utils.get_task_with_write_access.
func (s *Service) getTaskForWriting(ctx context.Context, company, id string) (*Task, error) {
	task, err := s.tasks.GetForWriting(ctx, company, id)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, errInvalidTaskID("id", id, "company", company)
	}
	if task.Company == "" {
		return nil, errNoWritePermission("cannot modify public task(s), ids=('" + task.ID + "',)")
	}
	return task, nil
}
