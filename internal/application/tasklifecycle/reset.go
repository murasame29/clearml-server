package tasklifecycle

import (
	"context"
	"sort"
)

// CleanupResult mirrors bll.task.task_cleanup.CleanupResult.
type CleanupResult struct {
	UpdatedChildren int
	UpdatedModels   int
	DeletedModels   int
	DeletedModelIDs []string
	ModelURLs       []string
	ArtifactURLs    []string
}

func (c *CleanupResult) urls() map[string]any {
	return map[string]any{
		"model_urls":    nonNil(c.ModelURLs),
		"artifact_urls": nonNil(c.ArtifactURLs),
		"event_urls":    []string{},
	}
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// verifyTaskChildrenAndOutputs mirrors task_cleanup.verify_task_children_and_ouptuts.
func (s *Service) verifyTaskChildrenAndOutputs(ctx context.Context, task *Task, force bool) (published, draft []ModelRef, inUse map[string]bool, err error) {
	if !force {
		n, err := s.tasks.CountPublishedChildren(ctx, task.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		if n > 0 {
			return nil, nil, nil, errTaskCannotBeDeleted("has children, use force=True", "task", task.ID, "children", n)
		}
	}

	owned, err := s.models.ListByTask(ctx, task.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, m := range owned {
		if m.Ready {
			published = append(published, m)
		} else {
			draft = append(draft, m)
		}
	}
	if !force && len(published) > 0 {
		return nil, nil, nil, errTaskCannotBeDeleted("has output models, use force=True", "task", task.ID, "models", len(published))
	}

	if len(task.OutputModels) > 0 {
		outputs, err := s.models.ListByIDs(ctx, task.OutputModels)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, m := range outputs {
			if m.Ready {
				if !force {
					return nil, nil, nil, errTaskCannotBeDeleted("has output model, use force=True", "task", task.ID, "model", m.ID)
				}
				published = append(published, m)
			} else {
				draft = append(draft, m)
			}
		}
	}

	inUse = map[string]bool{}
	if len(draft) > 0 {
		ids := make([]string, 0, len(draft))
		for _, m := range draft {
			ids = append(ids, m.ID)
		}
		used, err := s.tasks.TasksUsingInputModels(ctx, ids)
		if err != nil {
			return nil, nil, nil, err
		}
		want := map[string]bool{}
		for _, id := range ids {
			want[id] = true
		}
		for _, id := range used {
			if want[id] {
				inUse[id] = true
			}
		}
	}
	return published, draft, inUse, nil
}

// cleanupTaskForReset mirrors task_cleanup.cleanup_task with update_children=False.
func (s *Service) cleanupTaskForReset(ctx context.Context, a Actor, task *Task, force, deleteOutputModels bool) (*CleanupResult, error) {
	published, draft, inUse, err := s.verifyTaskChildrenAndOutputs(ctx, task, force)
	if err != nil {
		return nil, err
	}

	artifactURLs := map[string]bool{}
	for _, art := range task.Artifacts {
		if art.Mode == artifactModeOutput && art.URI != "" {
			artifactURLs[art.URI] = true
		}
	}
	modelURLs := map[string]bool{}
	for _, m := range draft {
		if m.URI != "" && !inUse[m.ID] {
			modelURLs[m.URI] = true
		}
	}

	res := &CleanupResult{ModelURLs: sortedKeys(modelURLs), ArtifactURLs: sortedKeys(artifactURLs)}
	now := s.now()
	deleted := map[string]bool{}
	groups := []struct {
		models      []ModelRef
		allowDelete bool
	}{{draft, true}, {published, false}}
	for _, g := range groups {
		if len(g.models) == 0 {
			continue
		}
		if deleteOutputModels && g.allowDelete {
			seen := map[string]bool{}
			var ids []string
			for _, m := range g.models {
				if !inUse[m.ID] && !seen[m.ID] {
					seen[m.ID] = true
					ids = append(ids, m.ID)
				}
			}
			if len(ids) > 0 {
				n, err := s.models.Delete(ctx, ids)
				if err != nil {
					return nil, err
				}
				res.DeletedModels += int(n)
				for _, id := range ids {
					deleted[id] = true
				}
			}
			if len(inUse) > 0 {
				if err := s.models.UnsetTask(ctx, sortedKeys(inUse), a.UserID, now); err != nil {
					return nil, err
				}
			}
			continue
		}
		ids := make([]string, len(g.models))
		for i, m := range g.models {
			ids[i] = m.ID
		}
		if err := s.models.UnsetTask(ctx, ids, a.UserID, now); err != nil {
			return nil, err
		}
	}
	res.DeletedModelIDs = sortedKeys(deleted)
	return res, nil
}

// ResetOutcome is the result of resetting one task.
type ResetOutcome struct {
	Dequeued *int
	Cleanup  *CleanupResult
	Res      *statusResult
}

// resetTask mirrors task_operations.reset_task.
func (s *Service) resetTask(ctx context.Context, a Actor, taskID string, force, deleteOutputModels, clearAll bool) (*ResetOutcome, error) {
	task, err := s.getTaskForWriting(ctx, a.Company, taskID)
	if err != nil {
		return nil, err
	}
	if !force && task.Status == StatusPublished {
		return nil, errInvalidTaskStatus("", "task_id", task.ID, "status", task.Status)
	}

	dequeued, err := s.dequeueFromQueue(ctx, a.Company, task, true)
	if err != nil && !isAPIError(err) {
		return nil, err
	}
	if err != nil {
		dequeued = nil
	}
	if err := s.removeTaskFromAllQueues(ctx, a.Company, task.ID, ""); err != nil {
		return nil, err
	}

	cleanup, err := s.cleanupTaskForReset(ctx, a, task, force, deleteOutputModels)
	if err != nil {
		return nil, err
	}

	raw := Update{
		Set: map[string]any{
			"last_iteration": defaultLastIteration,
			"last_metrics":   map[string]any{},
			"unique_metrics": []any{},
			"metric_stats":   map[string]any{},
			"models.output":  []any{},
			"runtime":        map[string]any{},
		},
		Unset: []string{
			"output.result", "output.error", "last_worker", "last_worker_report",
			"started", "completed", "published", "active_duration", "enqueue_status",
		},
	}
	if clearAll {
		raw.Set["execution"] = map[string]any{
			"test_split": 0, "parameters": map[string]any{}, "model_desc": map[string]any{},
			"model_labels": map[string]any{}, "artifacts": map[string]any{},
		}
		raw.Unset = append(raw.Unset, "script")
	} else {
		raw.Unset = append(raw.Unset, "execution.queue")
		if len(task.Artifacts) > 0 {
			kept := map[string]any{}
			for key, art := range task.Artifacts {
				if art.Mode == artifactModeInput {
					kept[key] = art.Raw
				}
			}
			raw.Set["execution.artifacts"] = kept
		}
	}

	res, err := s.changeStatus(ctx, statusChange{
		task: task, newStatus: StatusCreated, force: force, reason: "reset", message: "reset",
		userID: a.UserID,
	}, extras{Raw: raw})
	if err != nil {
		return nil, err
	}
	return &ResetOutcome{Dequeued: dequeued, Cleanup: cleanup, Res: res}, nil
}

type resetTarget struct {
	taskID  string
	cleanup *CleanupResult
}

// deleteTaskEvents mirrors services.tasks._delete_task_events.
func (s *Service) deleteTaskEvents(ctx context.Context, a Actor, tasks []resetTarget, deleteExternal, sync bool) error {
	if len(tasks) == 0 {
		return nil
	}
	if s.events == nil {
		return errNotConfigured("events service")
	}
	ids := make([]string, len(tasks))
	modelIDs := map[string]bool{}
	for i, t := range tasks {
		ids[i] = t.taskID
		for _, id := range t.cleanup.DeletedModelIDs {
			modelIDs[id] = true
		}
	}
	deletedModels := sortedKeys(modelIDs)

	if !(deleteExternal && s.cfg.AsyncURLsDelete) {
		if err := s.events.DeleteEvents(ctx, a.Company, ids, false, sync); err != nil {
			return err
		}
		if len(deletedModels) > 0 {
			return s.events.DeleteEvents(ctx, a.Company, deletedModels, true, sync)
		}
		return nil
	}

	if s.urls == nil {
		return errNotConfigured("url deletion scheduler")
	}
	for _, t := range tasks {
		urls := unionStrings(t.cleanup.ModelURLs, t.cleanup.ArtifactURLs)
		if len(urls) > 0 {
			if err := s.urls.Schedule(ctx, a.Company, a.UserID, t.taskID, urls, false); err != nil {
				return err
			}
		}
	}

	eventURLs, err := s.collectAndDeleteEvents(ctx, a.Company, ids, false, sync)
	if err != nil {
		return err
	}
	if len(deletedModels) > 0 {
		more, err := s.collectAndDeleteEvents(ctx, a.Company, deletedModels, true, sync)
		if err != nil {
			return err
		}
		eventURLs = unionStrings(eventURLs, more)
	}
	if len(eventURLs) > 0 {
		return s.urls.Schedule(ctx, a.Company, a.UserID, ids[0], eventURLs, false)
	}
	return nil
}

func (s *Service) collectAndDeleteEvents(ctx context.Context, company string, ids []string, model, wait bool) ([]string, error) {
	urls, err := s.events.CollectURLs(ctx, company, ids)
	if err != nil {
		return nil, err
	}
	if err := s.events.DeleteEvents(ctx, company, ids, model, wait); err != nil {
		return nil, err
	}
	return urls, nil
}

func unionStrings(lists ...[]string) []string {
	set := map[string]bool{}
	for _, l := range lists {
		for _, v := range l {
			set[v] = true
		}
	}
	return sortedKeys(set)
}
