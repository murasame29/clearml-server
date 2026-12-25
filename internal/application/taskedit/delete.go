package taskedit

import (
	"context"
	"sort"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
)

type cleanupResult struct {
	updatedChildren int64
	updatedModels   int64
	deletedModels   int64
	deletedModelIDs []string
	modelURLs       []string
	artifactURLs    []string
}

func (r cleanupResult) toRes(returnFileURLs bool) map[string]any {
	res := map[string]any{
		"updated_children": r.updatedChildren,
		"updated_models":   r.updatedModels,
		"deleted_models":   r.deletedModels,
		"urls":             nil,
	}
	if returnFileURLs {
		res["urls"] = map[string]any{
			"model_urls":    toAnyList(sortedUnique(r.modelURLs)),
			"artifact_urls": toAnyList(sortedUnique(r.artifactURLs)),
			"event_urls":    []any{},
		}
	}
	return res
}

func sortedUnique(items []string) []string {
	out := uniqueStrings(items)
	sort.Strings(out)
	return out
}

type deleteOptions struct {
	moveToTrash          bool
	force                bool
	deleteOutputModels   bool
	returnFileURLs       bool
	deleteExternal       bool
	includePipelineSteps bool
	reason, message      string
}

func parseDeleteOptions(data map[string]any) (deleteOptions, error) {
	var o deleteOptions
	var err error
	if o.moveToTrash, err = reqBool(data, "move_to_trash", false); err != nil {
		return o, err
	}
	if o.force, err = reqBool(data, "force", false); err != nil {
		return o, err
	}
	if o.returnFileURLs, err = reqBool(data, "return_file_urls", false); err != nil {
		return o, err
	}
	if o.deleteOutputModels, err = reqBool(data, "delete_output_models", true); err != nil {
		return o, err
	}
	if o.deleteExternal, err = reqBool(data, "delete_external_artifacts", true); err != nil {
		return o, err
	}
	if o.includePipelineSteps, err = reqBool(data, "include_pipeline_steps", false); err != nil {
		return o, err
	}
	if o.reason, err = reqString(data, "status_reason", false); err != nil {
		return o, err
	}
	o.message, err = reqString(data, "status_message", false)
	return o, err
}

func modelRefs(doc domain.Doc, kind string) []string {
	v, _ := nestedGet(doc, "models", kind)
	items, _ := asList(v)
	var out []string
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, docString(m, "model"))
		}
	}
	return out
}

// verifyTaskChildrenAndOutputs returns the published and draft output models and the draft models used by other tasks.
func (s *Service) verifyTaskChildrenAndOutputs(ctx context.Context, task domain.Doc, force bool) (published, drafts []domain.Doc, inUse map[string]bool, err error) {
	id := docString(task, "_id")
	if !force {
		children, err := s.Tasks.Find(ctx, domain.Filter{Equals: map[string]any{"parent": id, "status": statusPublished}})
		if err != nil {
			return nil, nil, nil, err
		}
		if len(children) > 0 {
			return nil, nil, nil, domain.TaskCannotBeDeleted("has children, use force=True",
				domain.A("task", id), domain.A("children", len(children)))
		}
	}
	companies := []string{docString(task, "company")}
	owned, err := s.Models.Find(ctx, domain.Filter{Companies: companies, Equals: map[string]any{"task": id}})
	if err != nil {
		return nil, nil, nil, err
	}
	for _, m := range owned {
		if truthy(m["ready"]) {
			published = append(published, m)
		} else {
			drafts = append(drafts, m)
		}
	}
	if !force && len(published) > 0 {
		return nil, nil, nil, domain.TaskCannotBeDeleted("has output models, use force=True",
			domain.A("task", id), domain.A("models", len(published)))
	}
	if outputs := modelRefs(task, "output"); len(outputs) > 0 {
		found, err := s.Models.Find(ctx, domain.Filter{IDs: outputs, Companies: companies})
		if err != nil {
			return nil, nil, nil, err
		}
		for _, m := range found {
			if truthy(m["ready"]) {
				if !force {
					return nil, nil, nil, domain.TaskCannotBeDeleted("has output model, use force=True",
						domain.A("task", id), domain.A("model", docString(m, "_id")))
				}
				published = append(published, m)
			} else {
				drafts = append(drafts, m)
			}
		}
	}
	inUse = map[string]bool{}
	if len(drafts) > 0 {
		ids := make([]any, 0, len(drafts))
		draftIDs := map[string]bool{}
		for _, m := range drafts {
			ids = append(ids, docString(m, "_id"))
			draftIDs[docString(m, "_id")] = true
		}
		dependents, err := s.Tasks.Find(ctx, domain.Filter{In: map[string][]any{"models.input.model": ids}})
		if err != nil {
			return nil, nil, nil, err
		}
		for _, t := range dependents {
			for _, ref := range modelRefs(t, "input") {
				if draftIDs[ref] {
					inUse[ref] = true
				}
			}
		}
	}
	return published, drafts, inUse, nil
}

func (s *Service) cleanupTask(ctx context.Context, c *call, task domain.Doc, force, updateChildren, deleteOutputModels bool) (cleanupResult, error) {
	var res cleanupResult
	published, drafts, inUse, err := s.verifyTaskChildrenAndOutputs(ctx, task, force)
	if err != nil {
		return res, err
	}
	if arts, ok := nestedGet(task, "execution", "artifacts"); ok {
		if m, ok := arts.(map[string]any); ok {
			for _, a := range m {
				am, _ := a.(map[string]any)
				mode, ok := am["mode"].(string)
				if !ok {
					mode = defaultArtifactMode
				}
				if uri := docString(am, "uri"); mode == "output" && uri != "" {
					res.artifactURLs = append(res.artifactURLs, uri)
				}
			}
		}
	}
	for _, m := range drafts {
		if uri := docString(m, "uri"); uri != "" && !inUse[docString(m, "_id")] {
			res.modelURLs = append(res.modelURLs, uri)
		}
	}

	id := docString(task, "_id")
	deletedID := deletedPrefix + id
	companies := []string{docString(task, "company")}
	if updateChildren {
		res.updatedChildren, _, err = s.Tasks.Update(ctx, domain.Filter{Equals: map[string]any{"parent": id}}, domain.Update{
			Set: map[string]any{"parent": deletedID, "last_changed_by": c.user},
			Now: []string{"last_change"},
		})
		if err != nil {
			return res, err
		}
	}

	touch := domain.Update{Set: map[string]any{"last_changed_by": c.user}, Now: []string{"last_change"}, Unset: []string{"task"}}
	for i, models := range [][]domain.Doc{drafts, published} {
		if len(models) == 0 {
			continue
		}
		allowDelete := i == 0
		if deleteOutputModels && allowDelete {
			var deleteIDs []string
			for _, m := range models {
				if mid := docString(m, "_id"); !inUse[mid] {
					deleteIDs = append(deleteIDs, mid)
				}
			}
			deleteIDs = uniqueStrings(deleteIDs)
			if len(deleteIDs) > 0 {
				n, err := s.Models.Delete(ctx, deleteIDs)
				if err != nil {
					return res, err
				}
				res.deletedModels += n
				res.deletedModelIDs = append(res.deletedModelIDs, deleteIDs...)
			}
			if len(inUse) > 0 {
				ids := make([]string, 0, len(inUse))
				for mid := range inUse {
					ids = append(ids, mid)
				}
				sort.Strings(ids)
				if _, _, err := s.Models.Update(ctx, domain.Filter{IDs: ids, Companies: companies}, touch); err != nil {
					return res, err
				}
			}
			continue
		}
		var ids []string
		for _, m := range models {
			ids = append(ids, docString(m, "_id"))
		}
		if updateChildren {
			n, _, err := s.Models.Update(ctx, domain.Filter{IDs: ids, Companies: companies}, domain.Update{
				Set: map[string]any{"task": deletedID, "last_changed_by": c.user},
				Now: []string{"last_change"},
			})
			if err != nil {
				return res, err
			}
			res.updatedModels += n
		} else if _, _, err := s.Models.Update(ctx, domain.Filter{IDs: ids, Companies: companies}, touch); err != nil {
			return res, err
		}
	}
	return res, nil
}

// deleteTask deletes a task together with its pipeline steps and cleans up its outputs.
func (s *Service) deleteTask(ctx context.Context, c *call) (any, error) {
	req, err := parseStatusRequest(c.data)
	if err != nil {
		return nil, err
	}
	opts, err := parseDeleteOptions(c.data)
	if err != nil {
		return nil, err
	}
	opts.force, opts.reason, opts.message = req.force, req.statusReason, req.statusMessage
	task, cleanup, err := s.deleteTaskCore(ctx, c, req.task, opts)
	if err != nil {
		return nil, err
	}
	if err := s.deleteTaskEvents(ctx, c, []cleanupEntry{{req.task, cleanup}}, opts.deleteExternal, true); err != nil {
		return nil, err
	}
	if err := s.resetCachedTags(ctx, c.company, []string{docString(task, "project")}); err != nil {
		return nil, err
	}
	res := cleanup.toRes(opts.returnFileURLs)
	res["deleted"] = true
	return res, nil
}

func (s *Service) deleteMany(ctx context.Context, c *call) (any, error) {
	req, err := parseBatchRequest(c.data)
	if err != nil {
		return nil, err
	}
	opts, err := parseDeleteOptions(c.data)
	if err != nil {
		return nil, err
	}
	type deleted struct {
		task    domain.Doc
		cleanup cleanupResult
	}
	results, failures, err := runBatch(req.ids, func(id string) (any, error) {
		task, cleanup, err := s.deleteTaskCore(ctx, c, id, opts)
		if err != nil {
			return nil, err
		}
		return deleted{task, cleanup}, nil
	})
	if err != nil {
		return nil, err
	}
	succeeded := []any{}
	var entries []cleanupEntry
	if len(results) > 0 {
		var projects []string
		for _, r := range results {
			d := r.value.(deleted)
			projects = append(projects, docString(d.task, "project"))
			entries = append(entries, cleanupEntry{r.id, d.cleanup})
			item := d.cleanup.toRes(opts.returnFileURLs)
			item["id"] = r.id
			item["deleted"] = true
			succeeded = append(succeeded, item)
		}
		if err := s.deleteTaskEvents(ctx, c, entries, opts.deleteExternal, false); err != nil {
			return nil, err
		}
		if err := s.resetCachedTags(ctx, c.company, projects); err != nil {
			return nil, err
		}
	}
	return map[string]any{"succeeded": succeeded, "failed": failures}, nil
}

// deleteTaskCore ports delete_task. The pipeline steps results are discarded like in the legacy server.
func (s *Service) deleteTaskCore(ctx context.Context, c *call, id string, opts deleteOptions) (domain.Doc, cleanupResult, error) {
	var res cleanupResult
	task, err := s.taskWithWriteAccess(ctx, c.company, id)
	if err != nil {
		return nil, res, err
	}
	tags := strList(task["system_tags"])
	if status := docString(task, "status"); status != statusCreated && !containsString(tags, systemTagArchived) && !opts.force {
		return nil, res, domain.TaskCannotBeDeleted("due to status, use force=True",
			domain.A("task", id), domain.A("expected", statusCreated), domain.A("current", status))
	}

	core := func(t domain.Doc, force bool) (cleanupResult, error) {
		_, err := s.leaveActiveStatus(ctx, c.company, c.user, t, opts.message, opts.reason, "", "")
		if err != nil && !isAPIError(err) {
			return cleanupResult{}, err
		}
		res, err := s.cleanupTask(ctx, c, t, force, true, opts.deleteOutputModels)
		if err != nil {
			return res, err
		}
		tid := docString(t, "_id")
		if opts.moveToTrash {
			_, _, err = s.Tasks.Update(ctx, domain.Filter{IDs: []string{tid}}, domain.Update{Now: []string{"last_update"}})
		} else {
			_, err = s.Tasks.Delete(ctx, []string{tid})
		}
		return res, err
	}

	taskIDs := []string{id}
	if opts.includePipelineSteps {
		steps, err := s.pipelineSteps(ctx, c.company, task)
		if err != nil {
			return nil, res, err
		}
		for _, step := range steps {
			if _, err := core(step, true); err != nil {
				return nil, res, err
			}
			taskIDs = append(taskIDs, docString(step, "_id"))
		}
	}
	if res, err = core(task, opts.force); err != nil {
		return nil, res, err
	}
	if opts.moveToTrash {
		if _, err := s.Tasks.MoveToTrash(ctx, taskIDs); err != nil {
			return nil, res, err
		}
	}
	if err := s.touchProjects(ctx, docString(task, "project")); err != nil {
		return nil, res, err
	}
	return task, res, nil
}

type cleanupEntry struct {
	taskID  string
	cleanup cleanupResult
}

// deleteTaskEvents deletes the events of deleted tasks and schedules their external urls for deletion.
func (s *Service) deleteTaskEvents(ctx context.Context, c *call, tasks []cleanupEntry, deleteExternal, sync bool) error {
	if len(tasks) == 0 || s.Events == nil {
		return nil
	}
	taskIDs := make([]string, len(tasks))
	var modelIDs []string
	for i, t := range tasks {
		taskIDs[i] = t.taskID
		modelIDs = append(modelIDs, t.cleanup.deletedModelIDs...)
	}
	modelIDs = uniqueStrings(modelIDs)

	if !(deleteExternal && !s.DisableAsyncURLsDelete) {
		if err := s.Events.DeleteEvents(ctx, c.company, taskIDs, false, sync); err != nil {
			return err
		}
		if len(modelIDs) > 0 {
			return s.Events.DeleteEvents(ctx, c.company, modelIDs, true, sync)
		}
		return nil
	}

	for _, t := range tasks {
		urls := uniqueStrings(append(append([]string(nil), t.cleanup.modelURLs...), t.cleanup.artifactURLs...))
		if len(urls) > 0 {
			if err := s.Events.ScheduleForDelete(ctx, c.company, c.user, t.taskID, urls); err != nil {
				return err
			}
		}
	}
	eventURLs, err := s.Events.DeleteEventsAndCollectURLs(ctx, c.company, taskIDs, false, sync)
	if err != nil {
		return err
	}
	if len(modelIDs) > 0 {
		more, err := s.Events.DeleteEventsAndCollectURLs(ctx, c.company, modelIDs, true, sync)
		if err != nil {
			return err
		}
		eventURLs = append(eventURLs, more...)
	}
	if urls := uniqueStrings(eventURLs); len(urls) > 0 {
		return s.Events.ScheduleForDelete(ctx, c.company, c.user, taskIDs[0], urls)
	}
	return nil
}
