package modelfamily

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	store "github.com/clearml/clearml-server/internal/infrastructure/mongo/modelfamily"
)

const outputModelName = "Output Model"

func dataValidationError(field, msg string) *APIError {
	return store.NewAPIError(400, 800, "data validation error", "", field, msg)
}

func (s *Service) taskWithWriteAccess(c *call, taskID string, only []string) (Doc, error) {
	task, err := s.tasks.GetTaskForWriting(c.ctx, c.company, taskID, only)
	if errors.Is(err, store.ErrNotFound) {
		return nil, store.InvalidTaskID("", "id", taskID, "company", c.company)
	}
	if err != nil {
		return nil, err
	}
	if company, _ := task["company"].(string); company == "" {
		return nil, store.NoWritePermission(fmt.Sprintf("cannot modify public task(s), ids=(%s,)", taskID))
	}
	return task, nil
}

func (s *Service) invalidateTags(c *call, projects []string, fields []string) error {
	var ps []string
	for _, p := range projects {
		if p != "" {
			ps = append(ps, p)
		}
	}
	return s.tags.InvalidateTags(c.ctx, c.company, ps, fields)
}

// updateCachedTags invalidates the tag caches of the fields present in the update.
func (s *Service) updateCachedTags(c *call, project string, fields map[string]any) error {
	var names []string
	for _, f := range []string{"tags", "system_tags"} {
		if val, ok := fields[f]; ok && val != nil {
			names = append(names, f)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return s.invalidateTags(c, []string{project}, names)
}

func (s *Service) resetCachedTags(c *call, projects []string) error {
	return s.invalidateTags(c, projects, []string{"tags", "system_tags"})
}

func (s *Service) refExists(c *call, kind, id string) (bool, error) {
	return s.refs.ReferenceExists(c.ctx, kind, id)
}

// parseModelFields ports parse_model_fields.
func (s *Service) parseModelFields(c *call) (map[string]any, error) {
	if t, ok := c.data["task"].(string); ok && strings.HasPrefix(t, deletedPrefix) {
		delete(c.data, "task")
	}
	fields := map[string]any{}
	for _, f := range createFields {
		val := c.data[f.name]
		if val == nil {
			continue
		}
		switch f.kind {
		case "Task", "Project", "Model":
			id, _ := val.(string)
			ok := false
			if id != "" {
				var err error
				if ok, err = s.refExists(c, strings.ToLower(f.kind), id); err != nil {
					return nil, err
				}
			}
			if !ok {
				return nil, store.FieldsValueError("expecting "+f.kind+" id", "id", val, "field", f.name)
			}
		case "list":
			switch val.(type) {
			case float64, bool:
				return nil, store.FieldsValueError("expecting list", "field", f.name)
			}
		case "dict":
			if _, ok := val.(map[string]any); !ok {
				return nil, store.FieldsValueError("expecting dict", "field", f.name)
			}
		}
		fields[f.name] = val
	}
	if err := c.conformTagFields(fields, true); err != nil {
		return nil, err
	}
	if err := escapeMetadata(fields); err != nil {
		return nil, err
	}
	return fields, nil
}

func validateLabels(labels map[string]any) error {
	var invalid []any
	for _, val := range labels {
		switch n := val.(type) {
		case float64:
			if n != math.Trunc(n) {
				invalid = append(invalid, val)
			}
		case json.Number:
			if _, err := n.Int64(); err != nil {
				invalid = append(invalid, val)
			}
		default:
			invalid = append(invalid, val)
		}
	}
	if len(invalid) > 0 {
		return store.ValidationError("labels values must be integers", "values", invalid)
	}
	return nil
}

// prepareUpdateFields ports prepare_update_fields.
func (s *Service) prepareUpdateFields(c *call, fields map[string]any) (map[string]any, error) {
	fields = cloneMap(fields)
	if _, ok := fields["uri"]; ok {
		if _, has := fields["ui_cache"]; !has {
			fields["ui_cache"] = map[string]any{}
		}
	}
	if task, ok := fields["task"]; ok {
		id, _ := task.(string)
		if _, err := s.taskWithWriteAccess(c, id, []string{"id"}); err != nil {
			return nil, err
		}
	}
	if raw, ok := fields["labels"]; ok {
		labels, isMap := raw.(map[string]any)
		if !isMap {
			return nil, store.ValidationError("labels must be a dictionary")
		}
		if err := validateLabels(labels); err != nil {
			return nil, err
		}
	}
	if err := c.conformTagFields(fields, true); err != nil {
		return nil, err
	}
	if err := escapeMetadata(fields); err != nil {
		return nil, err
	}
	return fields, nil
}

func hasAny(fields map[string]any, names []string) bool {
	for _, n := range names {
		if _, ok := fields[n]; ok {
			return true
		}
	}
	return false
}

func modelProject(model Doc) string {
	p, _ := model["project"].(string)
	return p
}

// outputFields renders update fields for the response (datetimes as ISO strings).
func outputFields(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for k, val := range fields {
		if t, ok := val.(time.Time); ok {
			out[k] = store.FormatTime(t)
			continue
		}
		out[k] = val
	}
	return out
}

func (s *Service) updateIteration(c *call, taskID string, iteration *int64) error {
	if taskID == "" || iteration == nil {
		return nil
	}
	return s.tasks.UpdateTaskStats(c.ctx, TaskStatsUpdate{TaskID: taskID, Company: c.company, User: c.user, LastIterationMax: iteration})
}

func (s *Service) afterModelUpdate(c *call, model Doc, fields map[string]any) error {
	oldProject := modelProject(model)
	newProject := oldProject
	if p, ok := fields["project"].(string); ok {
		newProject = p
	}
	if newProject != oldProject {
		return s.resetCachedTags(c, []string{newProject, oldProject})
	}
	return s.updateCachedTags(c, oldProject, fields)
}

func (s *Service) edit(c *call) (any, error) {
	a := &args{d: c.data}
	id := a.str("model", true)
	a.str("task", false)
	iteration := a.integer("iteration")
	if a.err != nil {
		return nil, a.err
	}
	model, err := s.getCompanyModel(c, id, nil)
	if err != nil {
		return nil, err
	}
	fields, err := s.parseModelFields(c)
	if err != nil {
		return nil, err
	}
	if fields, err = s.prepareUpdateFields(c, fields); err != nil {
		return nil, err
	}
	taskID, _ := model["task"].(string)
	if taskID == "" {
		taskID, _ = fields["task"].(string)
	}
	if err := s.updateIteration(c, taskID, iteration); err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return map[string]any{"updated": 0}, nil
	}
	now := s.now().UTC()
	fields["last_change"] = now
	fields["last_changed_by"] = c.user
	if hasAny(fields, lastUpdateFields) {
		fields["last_update"] = now
	}
	updated, err := s.models.Update(c.ctx, UpdateFilter{IDs: []string{id}}, UpdateOps{Set: fields})
	if err != nil {
		return nil, err
	}
	if updated > 0 {
		if err := s.afterModelUpdate(c, model, fields); err != nil {
			return nil, err
		}
	}
	out := outputFields(fields)
	c.conformModelData(out)
	return map[string]any{"updated": updated, "fields": out}, nil
}

// safeUpdate ports Model.safe_update restricted to the user-settable fields.
func (s *Service) safeUpdate(c *call, id string, data map[string]any, now time.Time) (int64, map[string]any, error) {
	set := map[string]any{}
	var unset []string
	for _, f := range userSetAllowed {
		val, ok := data[f]
		if !ok {
			continue
		}
		if val == nil {
			unset = append(unset, f)
			continue
		}
		if f == "created" {
			str, isStr := val.(string)
			if !isStr {
				return 0, nil, dataValidationError("created", "cannot parse datetime")
			}
			t, err := store.ParseTime(str)
			if err != nil {
				return 0, nil, dataValidationError("created", err.Error())
			}
			val = t
		}
		set[f] = val
	}
	if len(set) == 0 && len(unset) == 0 {
		return 0, map[string]any{}, nil
	}
	set["last_change"] = now
	set["last_changed_by"] = c.user
	company := c.company
	updated, err := s.models.Update(c.ctx, UpdateFilter{Company: &company, IDs: []string{id}}, UpdateOps{Set: set, Unset: unset})
	return updated, set, err
}

func (s *Service) updateModel(c *call, id string) (map[string]any, error) {
	model, err := s.getCompanyModel(c, id, nil)
	if err != nil {
		return nil, err
	}
	data, err := s.prepareUpdateFields(c, c.data)
	if err != nil {
		return nil, err
	}
	a := &args{d: data}
	taskID, _ := data["task"].(string)
	iteration := a.integer("iteration")
	if a.err != nil {
		return nil, a.err
	}
	if err := s.updateIteration(c, taskID, iteration); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	updated, fields, err := s.safeUpdate(c, id, data, now)
	if err != nil {
		return nil, err
	}
	if updated > 0 {
		if hasAny(fields, lastUpdateFields) {
			if _, err := s.models.Update(c.ctx, UpdateFilter{IDs: []string{id}}, UpdateOps{Set: map[string]any{"last_update": now}}); err != nil {
				return nil, err
			}
		}
		if err := s.afterModelUpdate(c, model, fields); err != nil {
			return nil, err
		}
	}
	out := outputFields(fields)
	c.conformModelData(out)
	return map[string]any{"updated": updated, "fields": out}, nil
}

func (s *Service) update(c *call) (any, error) {
	a := &args{d: c.data}
	id := a.str("model", true)
	a.str("task", false)
	a.integer("iteration")
	if a.err != nil {
		return nil, a.err
	}
	return s.updateModel(c, id)
}

func validateMetadataDict(a *args, key string) map[string]any {
	raw := a.dict(key)
	if raw == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(raw))
	for k, item := range raw {
		out[k] = metadataItem(a, item)
	}
	return out
}

func metadataItem(a *args, item any) map[string]any {
	m, ok := item.(map[string]any)
	if !ok {
		a.fail(store.ValidationError("metadata item must be a dictionary"))
		return nil
	}
	sub := &args{d: m}
	out := map[string]any{"key": sub.str("key", true), "type": sub.str("type", true), "value": sub.str("value", true)}
	if sub.err != nil {
		a.fail(sub.err)
	}
	return out
}

func (s *Service) create(c *call) (any, error) {
	a := &args{d: c.data}
	name := a.str("name", true)
	uri := a.str("uri", true)
	labels := a.dict("labels")
	tags := a.strList("tags", false, 0)
	systemTags := a.strList("system_tags", false, 0)
	public := a.boolean("public", false)
	project := a.str("project", false)
	design := a.dict("design")
	ready := a.boolean("ready", true)
	uiCache := a.dict("ui_cache")
	task := a.str("task", false)
	metadata := validateMetadataDict(a, "metadata")
	for _, f := range []string{"comment", "parent", "framework"} {
		a.str(f, false)
	}
	for k, val := range labels {
		switch t := val.(type) {
		case string:
		case float64:
			if t != math.Trunc(t) {
				a.fail(store.ValidationError("labels values must be strings or integers", "field", k))
			}
		case json.Number:
			if _, err := t.Int64(); err != nil {
				a.fail(store.ValidationError("labels values must be strings or integers", "field", k))
			}
		default:
			a.fail(store.ValidationError("labels values must be strings or integers", "field", k))
		}
	}
	if a.err != nil {
		return nil, a.err
	}
	company := c.company
	if public {
		company = ""
	}
	if project != "" {
		missing, err := s.projects.MissingProjects(c.ctx, company, []string{project})
		if err != nil {
			return nil, err
		}
		if len(missing) > 0 {
			return nil, store.ValidationError("Invalid project ids", "project", project)
		}
	}
	if task != "" {
		cc := *c
		cc.company = company
		if _, err := s.taskWithWriteAccess(&cc, task, []string{"id"}); err != nil {
			return nil, err
		}
	}
	fields := map[string]any{
		"name": name, "uri": uri, "labels": orEmpty(labels), "tags": anyList(tags), "system_tags": anyList(systemTags),
		"design": orEmpty(design), "ready": ready, "ui_cache": orEmpty(uiCache), "metadata": metadata,
	}
	for _, f := range []string{"comment", "project", "parent", "framework", "task"} {
		if val, ok := c.data[f].(string); ok && val != "" || ok && f == "comment" {
			fields[f] = val
		}
	}
	if err := c.conformTagFields(fields, true); err != nil {
		return nil, err
	}
	if err := escapeMetadata(fields); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	doc := Doc{"id": s.newID(), "user": c.user, "company": company, "created": now, "last_update": now, "last_change": now, "last_changed_by": c.user}
	for k, val := range fields {
		doc[k] = val
	}
	if err := validateModelDoc(doc); err != nil {
		return nil, err
	}
	if err := s.models.Insert(c.ctx, doc); err != nil {
		return nil, err
	}
	cc := *c
	cc.company = company
	if err := s.updateCachedTags(&cc, modelProject(doc), fields); err != nil {
		return nil, err
	}
	return map[string]any{"id": doc["id"], "created": true}, nil
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// validateModelDoc mirrors the mongoengine validation done on Model.save().
func validateModelDoc(doc Doc) error {
	name := strings.TrimSpace(fmt.Sprint(doc["name"]))
	doc["name"] = name
	if len(name) < 3 {
		return dataValidationError("name", "String value is too short")
	}
	if uri, ok := doc["uri"].(string); ok {
		doc["uri"] = strings.TrimSpace(uri)
	}
	if labels, ok := doc["labels"].(map[string]any); ok {
		seen := map[any]bool{}
		for _, val := range labels {
			if val == nil || val == float64(0) || val == "" {
				continue
			}
			if seen[val] {
				return dataValidationError("labels", "Same label id appears more than once in model labels")
			}
			seen[val] = true
		}
	}
	return nil
}

func (s *Service) updateForTask(c *call) (any, error) {
	if c.version.Compare(v(2, 13)) > 0 {
		return nil, store.NotSupportedMoved("use tasks.add_or_update_model")
	}
	a := &args{d: c.data}
	taskID := a.str("task", true)
	uri := a.str("uri", false)
	iteration := a.integer("iteration")
	override := a.str("override_model_id", false)
	if a.err != nil {
		return nil, a.err
	}
	if (uri == "" && override == "") || (uri != "" && override != "") {
		return nil, store.MissingRequiredFields("exactly one field is required", "fields", []string{"uri", "override_model_id"})
	}
	task, err := s.taskWithWriteAccess(c, taskID, []string{"models", "execution", "name", "status", "project"})
	if err != nil {
		return nil, err
	}
	status, _ := task["status"].(string)
	if status != "created" && status != "in_progress" {
		return nil, store.InvalidTaskStatus("model can only be updated for tasks in the ['created', 'in_progress'] states",
			"id", taskID, "company", c.company)
	}
	var modelID string
	if override != "" {
		model, err := s.getCompanyModel(c, override, nil)
		if err != nil {
			return nil, err
		}
		modelID, _ = model["id"].(string)
	} else {
		taskName, _ := task["name"].(string)
		if _, ok := c.data["name"]; !ok {
			c.data["name"] = taskName
		}
		if _, ok := c.data["comment"]; !ok {
			c.data["comment"] = fmt.Sprintf("Created by task `%s` (%s)", taskName, taskID)
		}
		if output := taskModelItems(task, "output"); len(output) > 0 {
			existing, _ := output[len(output)-1]["model"].(string)
			res, err := s.updateModel(c, existing)
			if err != nil {
				return nil, err
			}
			res["id"] = existing
			res["created"] = false
			return res, nil
		}
		modelID, err = s.createModelForTask(c, task)
		if err != nil {
			return nil, err
		}
	}
	item := Doc{"model": modelID, "name": outputModelName, "updated": s.now().UTC()}
	err = s.tasks.UpdateTaskStats(c.ctx, TaskStatsUpdate{TaskID: taskID, Company: c.company, User: c.user, LastIterationMax: iteration, OutputModel: item})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": modelID, "created": true}, nil
}

func (s *Service) createModelForTask(c *call, task Doc) (string, error) {
	fields, err := s.parseModelFields(c)
	if err != nil {
		return "", err
	}
	now := s.now().UTC()
	status, _ := task["status"].(string)
	doc := Doc{"id": s.newID(), "created": now, "last_update": now, "last_change": now, "last_changed_by": c.user,
		"user": c.user, "company": c.company, "ready": status == "published"}
	set := func(key string, val any) {
		if val != nil && val != "" {
			doc[key] = val
		}
	}
	execution, _ := task["execution"].(map[string]any)
	set("project", task["project"])
	set("framework", execution["framework"])
	if input := taskModelItems(task, "input"); len(input) > 0 {
		set("parent", input[0]["model"])
	}
	set("design", execution["model_desc"])
	set("labels", execution["model_labels"])
	for k, val := range fields {
		doc[k] = val
	}
	if err := validateModelDoc(doc); err != nil {
		return "", err
	}
	if err := s.models.Insert(c.ctx, doc); err != nil {
		return "", err
	}
	if err := s.updateCachedTags(c, modelProject(doc), fields); err != nil {
		return "", err
	}
	return doc["id"].(string), nil
}

func publishedTask(taskID string, result Doc) map[string]any {
	return map[string]any{"id": taskID, "data": result}
}

// publishModel ports ModelBLL.publish_model and returns the update count and the published task.
func (s *Service) publishModel(c *call, id string, forceTask, publishTask bool) (int64, map[string]any, error) {
	model, err := s.getCompanyModel(c, id, nil)
	if err != nil {
		return 0, nil, err
	}
	if asBool(model["ready"]) {
		return 0, nil, store.ModelIsReady("", "company", c.company, "model", id)
	}
	var published map[string]any
	if taskID, _ := model["task"].(string); taskID != "" && publishTask {
		task, err := s.tasks.GetTask(c.ctx, c.company, taskID, []string{"id", "status"})
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return 0, nil, err
		}
		if err == nil && task["status"] != "published" {
			result, err := s.tasks.PublishTask(c.ctx, taskID, c.company, c.user, forceTask)
			if err != nil {
				return 0, nil, err
			}
			published = publishedTask(taskID, result)
		}
	}
	now := s.now().UTC()
	updated, err := s.models.Update(c.ctx, UpdateFilter{IDs: []string{id}}, UpdateOps{Set: map[string]any{
		"ready": true, "last_update": now, "last_change": now, "last_changed_by": c.user}})
	return updated, published, err
}

func (s *Service) setReady(c *call) (any, error) {
	a := &args{d: c.data}
	id := a.str("model", true)
	force := a.boolean("force_publish_task", false)
	publish := a.boolean("publish_task", true)
	if a.err != nil {
		return nil, a.err
	}
	updated, task, err := s.publishModel(c, id, force, publish)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"updated": updated}
	if task != nil {
		out["published_task"] = task
	}
	return out, nil
}

func (s *Service) publishMany(c *call) (any, error) {
	a := &args{d: c.data}
	ids := a.strList("ids", true, 1)
	force := a.boolean("force_publish_task", false)
	publish := a.boolean("publish_task", true)
	if a.err != nil {
		return nil, a.err
	}
	succeeded := []any{}
	failed, err := runBatch(ids, func(id string) error {
		updated, task, err := s.publishModel(c, id, force, publish)
		if err != nil {
			return err
		}
		var pt any
		if task != nil {
			pt = task
		}
		succeeded = append(succeeded, map[string]any{"id": id, "updated": updated != 0, "published_task": pt})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"succeeded": succeeded, "failed": failed}, nil
}

// runBatch ports run_batch_operation: API errors are collected per id, other errors abort.
func runBatch(ids []string, fn func(id string) error) ([]any, error) {
	failed := []any{}
	for _, id := range ids {
		err := fn(id)
		if err == nil {
			continue
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			return nil, err
		}
		data := apiErr.Data
		if data == nil {
			data = map[string]any{}
		}
		msg := apiErr.Msg
		if msg != "" {
			msg = strings.ToUpper(msg[:1]) + msg[1:]
		}
		failed = append(failed, map[string]any{"id": id, "error": map[string]any{
			"codes": []int{apiErr.Code, apiErr.Subcode}, "msg": msg, "data": data}})
	}
	return failed, nil
}
