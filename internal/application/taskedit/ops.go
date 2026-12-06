package taskedit

import (
	"context"
	"errors"
	"maps"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
)

type batchResult struct {
	id    string
	value any
}

// runBatch applies fn to every id and collects API errors as failures.
func runBatch(ids []string, fn func(id string) (any, error)) ([]batchResult, []any, error) {
	var results []batchResult
	failures := []any{}
	for _, id := range ids {
		value, err := fn(id)
		if err != nil {
			if apiErr, ok := errors.AsType[*domain.Error](err); ok {
				data := apiErr.Data
				if data == nil {
					data = map[string]any{}
				}
				failures = append(failures, map[string]any{
					"id": id,
					"error": map[string]any{
						"codes": []any{apiErr.Code, apiErr.Subcode},
						"msg":   apiErr.Msg,
						"data":  data,
					},
				})
				continue
			}
			return nil, nil, err
		}
		results = append(results, batchResult{id: id, value: value})
	}
	return results, failures, nil
}

func (s *Service) pipelineSteps(ctx context.Context, company string, task domain.Doc) ([]domain.Doc, error) {
	if docString(task, "type") != taskTypeController {
		return nil, nil
	}
	return s.Tasks.Find(ctx, domain.Filter{Companies: []string{company}, Equals: map[string]any{"parent": docString(task, "_id")}})
}

type archiveOptions struct {
	reason, message string
	includeSteps    bool
}

func (s *Service) archiveTaskDoc(ctx context.Context, c *call, task domain.Doc, opts archiveOptions) (int64, error) {
	core := func(t domain.Doc) (int64, error) {
		_, err := s.dequeueAndChangeStatus(ctx, c.company, c.user, t, opts.message, opts.reason, true, "", statusStopped)
		if err != nil && !isAPIError(err) {
			return 0, err
		}
		n, _, err := s.Tasks.Update(ctx, domain.Filter{IDs: []string{docString(t, "_id")}}, domain.Update{
			Set: map[string]any{
				"status_message": opts.message, "status_reason": opts.reason, "last_changed_by": c.user,
			},
			Now:      []string{"last_change"},
			AddToSet: map[string][]any{"system_tags": {systemTagArchived}},
		})
		return n, err
	}
	if opts.includeSteps {
		steps, err := s.pipelineSteps(ctx, c.company, task)
		if err != nil {
			return 0, err
		}
		for _, step := range steps {
			if _, err := core(step); err != nil {
				return 0, err
			}
		}
	}
	return core(task)
}

func (s *Service) unarchiveTaskID(ctx context.Context, c *call, id string, opts archiveOptions) (int64, error) {
	task, err := s.taskWithWriteAccess(ctx, c.company, id)
	if err != nil {
		return 0, err
	}
	core := func(t domain.Doc) (int64, error) {
		n, _, err := s.Tasks.Update(ctx, domain.Filter{IDs: []string{docString(t, "_id")}}, domain.Update{
			Set: map[string]any{
				"status_message": opts.message, "status_reason": opts.reason, "last_changed_by": c.user,
			},
			Now:    []string{"last_change"},
			PullIn: map[string][]any{"system_tags": {systemTagArchived}},
		})
		return n, err
	}
	if opts.includeSteps {
		steps, err := s.pipelineSteps(ctx, c.company, task)
		if err != nil {
			return 0, err
		}
		for _, step := range steps {
			if _, err := core(step); err != nil {
				return 0, err
			}
		}
	}
	return core(task)
}

func (s *Service) archive(ctx context.Context, c *call) (any, error) {
	ids, err := reqStringList(c.data, "tasks", 1)
	if err != nil {
		return nil, err
	}
	reason, err := reqString(c.data, "status_reason", false)
	if err != nil {
		return nil, err
	}
	message, err := reqString(c.data, "status_message", false)
	if err != nil {
		return nil, err
	}
	steps, err := reqBool(c.data, "include_pipeline_steps", false)
	if err != nil {
		return nil, err
	}
	tasks, err := s.assertWritableTasks(ctx, c.company, ids)
	if err != nil {
		return nil, err
	}
	var archived int64
	for _, task := range tasks {
		n, err := s.archiveTaskDoc(ctx, c, task, archiveOptions{reason, message, steps})
		if err != nil {
			return nil, err
		}
		archived += n
	}
	return map[string]any{"archived": archived}, nil
}

func parseArchiveMany(data map[string]any) (batchRequest, archiveOptions, error) {
	req, err := parseBatchRequest(data)
	if err != nil {
		return req, archiveOptions{}, err
	}
	steps, err := reqBool(data, "include_pipeline_steps", false)
	return req, archiveOptions{reason: req.statusReason, message: req.statusMessage, includeSteps: steps}, err
}

func (s *Service) archiveMany(ctx context.Context, c *call) (any, error) {
	req, opts, err := parseArchiveMany(c.data)
	if err != nil {
		return nil, err
	}
	results, failures, err := runBatch(req.ids, func(id string) (any, error) {
		task, err := s.taskWithWriteAccess(ctx, c.company, id)
		if err != nil {
			return nil, err
		}
		return s.archiveTaskDoc(ctx, c, task, opts)
	})
	if err != nil {
		return nil, err
	}
	succeeded := []any{}
	for _, r := range results {
		succeeded = append(succeeded, map[string]any{"id": r.id, "archived": r.value.(int64) != 0})
	}
	return map[string]any{"succeeded": succeeded, "failed": failures}, nil
}

func (s *Service) unarchiveMany(ctx context.Context, c *call) (any, error) {
	req, opts, err := parseArchiveMany(c.data)
	if err != nil {
		return nil, err
	}
	results, failures, err := runBatch(req.ids, func(id string) (any, error) {
		return s.unarchiveTaskID(ctx, c, id, opts)
	})
	if err != nil {
		return nil, err
	}
	succeeded := []any{}
	for _, r := range results {
		succeeded = append(succeeded, map[string]any{"id": r.id, "unarchived": r.value.(int64) != 0})
	}
	return map[string]any{"succeeded": succeeded, "failed": failures}, nil
}

// publishModel marks a task output model as ready.
func (s *Service) publishModel(ctx context.Context, company, user, modelID string) error {
	docs, err := s.Models.Find(ctx, domain.Filter{IDs: []string{modelID}, Companies: []string{company}})
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return domain.InvalidModelID("", domain.A("company", company), domain.A("id", modelID))
	}
	if truthy(docs[0]["ready"]) {
		return domain.ModelIsReady("", domain.A("company", company), domain.A("model", modelID))
	}
	_, _, err = s.Models.Update(ctx, domain.Filter{IDs: []string{modelID}}, domain.Update{
		Set: map[string]any{"ready": true, "last_changed_by": user},
		Now: []string{"last_update", "last_change"},
	})
	return err
}

type publishOptions struct {
	force, publishModel bool
	reason, message     string
}

func (s *Service) publishTask(ctx context.Context, c *call, taskID string, opts publishOptions) (map[string]any, error) {
	task, err := s.taskWithWriteAccess(ctx, c.company, taskID)
	if err != nil {
		return nil, err
	}
	previous := docString(task, "status")
	if !opts.force {
		if err := validateStatusChange(previous, statusPublished); err != nil {
			return nil, err
		}
	}
	output, _ := task["output"].(map[string]any)
	if output == nil {
		output = map[string]any{}
	}
	id := docString(task, "_id")
	setStatus := func(status string) error {
		_, _, err := s.Tasks.Update(ctx, domain.Filter{IDs: []string{id}}, domain.Update{Set: map[string]any{"status": status}})
		return err
	}

	res, err := func() (map[string]any, error) {
		task["status"] = statusPublishing
		if err := setStatus(statusPublishing); err != nil {
			return nil, err
		}
		if outputs, _ := nestedGet(task, "models", "output"); opts.publishModel && truthy(outputs) {
			items, _ := asList(outputs)
			last, _ := items[len(items)-1].(map[string]any)
			modelID := docString(last, "model")
			found, err := s.Models.Find(ctx, domain.Filter{IDs: []string{modelID}, Companies: []string{c.company}})
			if err != nil {
				return nil, err
			}
			if len(found) > 0 && !truthy(found[0]["ready"]) {
				if err := s.publishModel(ctx, c.company, c.user, modelID); err != nil {
					return nil, err
				}
			}
		}
		return s.changeStatus(ctx, statusChange{
			task: task, newStatus: statusPublished, reason: opts.reason, message: opts.message,
			force: opts.force, user: c.user,
		}, map[string]any{"output": output}, []string{"published"}, nil)
	}()
	if err != nil {
		if rerr := setStatus(previous); rerr != nil {
			return nil, rerr
		}
		return nil, err
	}
	return res, nil
}

func parsePublishOptions(data map[string]any, force, reason, message string) (publishOptions, error) {
	var opts publishOptions
	var err error
	if opts.force, err = reqBool(data, force, false); err != nil {
		return opts, err
	}
	if opts.publishModel, err = reqBool(data, "publish_model", true); err != nil {
		return opts, err
	}
	if opts.reason, err = reqString(data, reason, false); err != nil {
		return opts, err
	}
	opts.message, err = reqString(data, message, false)
	return opts, err
}

func (s *Service) publish(ctx context.Context, c *call) (any, error) {
	task, err := reqString(c.data, "task", true)
	if err != nil {
		return nil, err
	}
	opts, err := parsePublishOptions(c.data, "force", "status_reason", "status_message")
	if err != nil {
		return nil, err
	}
	return s.publishTask(ctx, c, task, opts)
}

func (s *Service) publishMany(ctx context.Context, c *call) (any, error) {
	req, err := parseBatchRequest(c.data)
	if err != nil {
		return nil, err
	}
	opts, err := parsePublishOptions(c.data, "force", "status_reason", "status_message")
	if err != nil {
		return nil, err
	}
	results, failures, err := runBatch(req.ids, func(id string) (any, error) {
		return s.publishTask(ctx, c, id, opts)
	})
	if err != nil {
		return nil, err
	}
	succeeded := []any{}
	for _, r := range results {
		item := map[string]any{"id": r.id}
		maps.Copy(item, r.value.(map[string]any))
		succeeded = append(succeeded, item)
	}
	return map[string]any{"succeeded": succeeded, "failed": failures}, nil
}

func (s *Service) makePublic(ctx context.Context, c *call) (any, error) {
	return s.setPublic(ctx, c, true)
}

func (s *Service) makePrivate(ctx context.Context, c *call) (any, error) {
	return s.setPublic(ctx, c, false)
}

func (s *Service) setPublic(ctx context.Context, c *call, enabled bool) (any, error) {
	ids, err := reqStringList(c.data, "ids", 1)
	if err != nil {
		return nil, err
	}
	var filter domain.Filter
	var update domain.Update
	if enabled {
		filter = domain.Filter{IDs: ids, Companies: []string{c.company}}
		update.Set = map[string]any{"company_origin": c.company, "company": ""}
	} else {
		filter = domain.Filter{IDs: ids, Companies: []string{""}, Equals: map[string]any{"company_origin": c.company}}
		update.Set = map[string]any{"company": c.company}
		update.Unset = []string{"company_origin"}
	}
	items, err := s.Tasks.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	if len(items) < len(ids) {
		found := map[string]bool{}
		for _, d := range items {
			found[docString(d, "_id")] = true
		}
		var missing []string
		for _, id := range uniqueStrings(ids) {
			if !found[id] {
				missing = append(missing, id)
			}
		}
		return nil, domain.InvalidTaskID("", domain.A("ids", missing))
	}
	update.Set["last_changed_by"] = c.user
	update.Now = append(update.Now, "last_change")
	updated, _, err := s.Tasks.Update(ctx, domain.Filter{IDs: ids}, update)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func (s *Service) move(ctx context.Context, c *call) (any, error) {
	ids, err := reqStringList(c.data, "ids", 1)
	if err != nil {
		return nil, err
	}
	project, err := reqString(c.data, "project", false)
	if err != nil {
		return nil, err
	}
	projectName, err := reqString(c.data, "project_name", false)
	if err != nil {
		return nil, err
	}
	if _, hasProject := c.data["project"]; !hasProject && projectName == "" {
		return nil, domain.MissingRequiredFields("project or project_name is required")
	}
	tasks, err := s.assertWritableTasks(ctx, c.company, ids)
	if err != nil {
		return nil, err
	}
	projects := []string{}
	for _, t := range tasks {
		if p := docString(t, "project"); p != "" {
			projects = append(projects, p)
		}
	}
	if projectName != "" || project != "" {
		project, err = s.Projects.FindOrCreate(ctx, c.user, c.company, project, projectName)
		if err != nil {
			return nil, err
		}
	}
	var projectValue any
	if project != "" {
		projectValue = project
	}
	_, _, err = s.Tasks.Update(ctx, domain.Filter{IDs: ids, Companies: []string{c.company}}, domain.Update{
		Set: map[string]any{"project": projectValue, "last_changed_by": c.user},
		Now: []string{"last_change"},
	})
	projects = uniqueStrings(append(projects, project))
	if err := s.resetCachedTags(ctx, c.company, projects); err != nil {
		return nil, err
	}
	if err := s.touchProjects(ctx, projects...); err != nil {
		return nil, err
	}
	var projectID any
	if project != "" {
		projectID = project
	}
	return map[string]any{"project_id": projectID}, nil
}

func (s *Service) updateTags(ctx context.Context, c *call) (any, error) {
	ids, err := reqStringList(c.data, "ids", 1)
	if err != nil {
		return nil, err
	}
	add, err := reqStringList(c.data, "add_tags", 0)
	if err != nil {
		return nil, err
	}
	remove, err := reqStringList(c.data, "remove_tags", 0)
	if err != nil {
		return nil, err
	}
	if _, err := s.assertWritableTasks(ctx, c.company, ids); err != nil {
		return nil, err
	}
	if len(add) == 0 && len(remove) == 0 {
		return nil, domain.ValidationError("Either add tags or remove tags should be provided")
	}
	filter := domain.Filter{IDs: ids, Companies: []string{c.company}}
	changed := func() map[string]any { return map[string]any{"last_changed_by": c.user} }
	var updated int64
	if len(add) > 0 {
		n, _, err := s.Tasks.Update(ctx, filter, domain.Update{Set: changed(), Now: []string{"last_change"}, AddToSet: map[string][]any{"tags": toAnyList(add)}})
		if err != nil {
			return nil, err
		}
		updated += n
	}
	if len(remove) > 0 {
		n, _, err := s.Tasks.Update(ctx, filter, domain.Update{Set: changed(), Now: []string{"last_change"}, PullAll: map[string][]any{"tags": toAnyList(remove)}})
		if err != nil {
			return nil, err
		}
		updated += n
	}
	if updated == 0 {
		return map[string]any{"updated": 0}, nil
	}
	projects, err := s.Tasks.DistinctProjects(ctx, c.company, ids)
	if err != nil {
		return nil, err
	}
	if err := s.touchProjects(ctx, projects...); err != nil {
		return nil, err
	}
	var valid []string
	for _, p := range projects {
		if p != "" {
			valid = append(valid, p)
		}
	}
	if err := s.Tags.UpdateTags(ctx, c.company, valid, true, false); err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}
