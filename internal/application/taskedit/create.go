package taskedit

import (
	"context"
	"fmt"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
)

var embeddedTaskFields = []string{"output", "execution", "script", "models"}

// parseCreateRequest validates the CreateRequest model (name and type are required).
func parseCreateRequest(data map[string]any) error {
	if _, err := reqString(data, "name", true); err != nil {
		return err
	}
	_, err := reqEnum(data, "type", true, "", taskTypes...)
	return err
}

// buildTask creates the in-memory task of the request (task_bll.create).
func (s *Service) buildTask(c *call, fields map[string]any) (domain.Doc, error) {
	now := s.now()
	doc := domain.Doc{
		"_id": s.newID(), "user": c.user, "company": c.company, "created": now,
		"last_update": now, "last_change": now, "last_changed_by": c.user,
	}
	for k, val := range fields {
		doc[k] = val
	}
	if err := checkStrict(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// validateTask checks the task references (parent, project and input models).
func (s *Service) validateTask(ctx context.Context, doc domain.Doc, validateModels, validateParent, validateProject bool) error {
	company := docString(doc, "company")
	companies := []string{company, ""}
	if parent := docString(doc, "parent"); validateParent && parent != "" && !strings.HasPrefix(parent, deletedPrefix) {
		found, err := s.Tasks.Find(ctx, domain.Filter{IDs: []string{parent}, Companies: companies})
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return domain.InvalidTaskID("invalid parent", domain.A("parent", parent))
		}
	}
	if project := docString(doc, "project"); project != "" {
		found, err := s.Projects.Find(ctx, domain.Filter{IDs: []string{project}, Companies: companies})
		if err != nil {
			return err
		}
		if len(found) > 0 && docString(found[0], "company") == "" {
			return domain.NoWritePermission(fmt.Sprintf("cannot modify public project(s), ids=%s", pyTuple([]string{project})))
		}
		if validateProject && len(found) == 0 {
			return domain.InvalidProjectID("", domain.A("id", project))
		}
	}
	if !validateModels {
		return nil
	}
	return s.validateInputModels(ctx, doc)
}

func (s *Service) validateInputModels(ctx context.Context, doc domain.Doc) error {
	input, _ := nestedGet(doc, "models", "input")
	items, _ := asList(input)
	var ids []string
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			ids = append(ids, docString(m, "model"))
		}
	}
	ids = uniqueStrings(ids)
	if len(ids) == 0 {
		return nil
	}
	company := docString(doc, "company")
	found, err := s.Models.Find(ctx, domain.Filter{IDs: ids, Companies: []string{company, ""}})
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, d := range found {
		have[docString(d, "_id")] = true
	}
	var missing []string
	for _, id := range ids {
		if !have[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return domain.InvalidModelID("", domain.A("models", missing))
	}
	return nil
}

func (s *Service) validateAndGetTask(ctx context.Context, c *call) (domain.Doc, map[string]any, error) {
	if err := parseCreateRequest(c.data); err != nil {
		return nil, nil, err
	}
	fields, err := s.prepareCreateFields(ctx, c, c.data, createFields, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	doc, err := s.buildTask(c, fields)
	if err != nil {
		return nil, nil, err
	}
	if err := s.validateTask(ctx, doc, true, true, true); err != nil {
		return nil, nil, err
	}
	return doc, fields, nil
}

func (s *Service) validate(ctx context.Context, c *call) (any, error) {
	if parent, _ := c.data["parent"].(string); parent != "" && strings.HasPrefix(parent, deletedPrefix) {
		delete(c.data, "parent")
	}
	_, _, err := s.validateAndGetTask(ctx, c)
	return nil, err
}

func (s *Service) create(ctx context.Context, c *call) (any, error) {
	doc, fields, err := s.validateAndGetTask(ctx, c)
	if err != nil {
		return nil, err
	}
	applyTaskDefaults(doc)
	if err := validateTaskDoc(doc); err != nil {
		return nil, err
	}
	if err := s.Tasks.Insert(ctx, doc); err != nil {
		return nil, err
	}
	project := docString(doc, "project")
	if err := s.updateCachedTags(ctx, c.company, project, fields); err != nil {
		return nil, err
	}
	if err := s.touchProjects(ctx, project); err != nil {
		return nil, err
	}
	return map[string]any{"id": docString(doc, "_id")}, nil
}

// storedSet converts request-style fields into the stored form of a $set.
func storedSet(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for k, val := range fields {
		key := strings.ReplaceAll(k, "__", ".")
		switch k {
		case "name":
			if str, ok := val.(string); ok {
				val = strings.TrimSpace(str)
			}
		case "tags", "system_tags":
			if sorted := sortedTags(val); sorted != nil {
				val = sorted
			}
		case "output":
			if m, ok := val.(map[string]any); ok {
				val = copyMap(m)
				if d, ok := val.(map[string]any)["destination"].(string); ok {
					val.(map[string]any)["destination"] = strings.TrimSpace(d)
				}
			}
		case "script":
			if m, ok := val.(map[string]any); ok {
				val = copyMap(m)
				stripScriptFields(val.(map[string]any))
			}
		default:
			val = deepCopy(val)
		}
		out[key] = val
	}
	return out
}

func (s *Service) update(ctx context.Context, c *call) (any, error) {
	req, err := parseStatusRequest(c.data)
	if err != nil {
		return nil, err
	}
	task, err := s.taskWithWriteAccess(ctx, c.company, req.task)
	if err != nil {
		return nil, err
	}
	fields, err := s.prepareUpdateFields(ctx, c, c.data)
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return map[string]any{"updated": 0}, nil
	}
	updateDict := safeUpdateDict(fields)
	if len(updateDict) == 0 {
		return map[string]any{"updated": 0, "fields": map[string]any{}}, nil
	}
	updateDict["last_change"] = s.now()
	updateDict["last_changed_by"] = c.user
	count, err := s.Tasks.Update(ctx,
		domain.Filter{IDs: []string{req.task}, Companies: []string{c.company}},
		domain.Update{Set: storedSet(updateDict)})
	if err != nil {
		return nil, err
	}
	if count > 0 {
		if err := s.afterTaskUpdate(ctx, c.company, task, updateDict); err != nil {
			return nil, err
		}
	}
	conformTaskData(c, updateDict)
	return map[string]any{"updated": count, "fields": updateDict}, nil
}

// afterTaskUpdate refreshes the cached tags and project update times after a task update.
func (s *Service) afterTaskUpdate(ctx context.Context, company string, task domain.Doc, updated map[string]any) error {
	oldProject := docString(task, "project")
	newProject := oldProject
	if p, ok := updated["project"]; ok {
		newProject, _ = p.(string)
	}
	if newProject != oldProject {
		if err := s.resetCachedTags(ctx, company, []string{newProject, oldProject}); err != nil {
			return err
		}
	} else if err := s.updateCachedTags(ctx, company, oldProject, updated); err != nil {
		return err
	}
	newProj, _ := updated["project"].(string)
	return s.touchProjects(ctx, newProj)
}

func (s *Service) setRequirements(ctx context.Context, c *call) (any, error) {
	task, err := reqString(c.data, "task", true)
	if err != nil {
		return nil, err
	}
	requirements, err := reqMap(c.data, "requirements", true)
	if err != nil {
		return nil, err
	}
	doc, err := s.taskWithWriteAccess(ctx, c.company, task)
	if err != nil {
		return nil, err
	}
	if script, ok := doc["script"]; ok && script == nil {
		return nil, domain.MissingTaskFields("Task has no script field", domain.A("task", task))
	}
	updated, err := s.updateTask(ctx, doc, c.user, domain.Update{Set: map[string]any{"script.requirements": requirements}}, true)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"updated": updated}
	if updated > 0 {
		res["fields"] = map[string]any{"script.requirements": requirements}
	}
	return res, nil
}

func (s *Service) updateBatch(ctx context.Context, c *call) (any, error) {
	if len(c.req.BatchedData) == 0 {
		return nil, domain.BatchContainsNoItems("")
	}
	var order []string
	items := map[string]map[string]any{}
	for _, raw := range c.req.BatchedData {
		item, _ := normalize(raw).(map[string]any)
		id, ok := item["task"].(string)
		if !ok {
			return nil, domain.InternalError("", domain.A("err", "'task'"))
		}
		if _, seen := items[id]; !seen {
			order = append(order, id)
		}
		items[id] = item
	}
	docs, err := s.assertWritableTasks(ctx, c.company, order)
	if err != nil {
		return nil, err
	}
	tasks := map[string]domain.Doc{}
	for _, d := range docs {
		tasks[docString(d, "_id")] = d
	}
	now := s.now()
	var ops []domain.SetOp
	projects := map[string]bool{}
	for _, id := range order {
		fields, err := s.prepareUpdateFields(ctx, c, items[id])
		if err != nil {
			return nil, err
		}
		partial := safeUpdateDict(fields)
		if len(partial) == 0 {
			continue
		}
		partial["last_change"] = now
		partial["last_changed_by"] = c.user
		set := make(map[string]any, len(partial))
		for k, val := range partial {
			set[strings.ReplaceAll(k, "__", ".")] = val
		}
		ops = append(ops, domain.SetOp{ID: id, Company: c.company, Set: set})

		oldProject := docString(tasks[id], "project")
		newProject := oldProject
		if p, ok := partial["project"]; ok {
			newProject, _ = p.(string)
		}
		if newProject != oldProject {
			projects[newProject], projects[oldProject] = true, true
		} else if _, ok := partial["tags"]; ok {
			projects[oldProject] = true
		} else if _, ok := partial["system_tags"]; ok {
			projects[oldProject] = true
		}
	}
	var updated int64
	if len(ops) > 0 {
		if updated, err = s.Tasks.BulkSet(ctx, ops); err != nil {
			return nil, err
		}
	}
	if updated > 0 && len(projects) > 0 {
		list := make([]string, 0, len(projects))
		for p := range projects {
			if p != "" {
				list = append(list, p)
			}
		}
		if err := s.resetCachedTags(ctx, c.company, list); err != nil {
			return nil, err
		}
		if err := s.touchProjects(ctx, list...); err != nil {
			return nil, err
		}
	}
	return map[string]any{"updated": updated}, nil
}

func (s *Service) edit(ctx context.Context, c *call) (any, error) {
	req, err := parseStatusRequest(c.data)
	if err != nil {
		return nil, err
	}
	task, err := s.taskWithWriteAccess(ctx, c.company, req.task)
	if err != nil {
		return nil, err
	}
	if status := docString(task, "status"); !req.force && status != statusCreated {
		return nil, domain.InvalidTaskStatus("", domain.A("expected", statusCreated), domain.A("status", status))
	}
	spec := append(append([]fieldSpec(nil), createFields...), fieldSpec{"status", kindAny})
	output, _ := task["output"].(map[string]any)
	fields, err := s.prepareCreateFields(ctx, c, c.data, spec, output, task)
	if err != nil {
		return nil, err
	}

	defaults := copyMap(task)
	applyTaskDefaults(defaults)
	for _, key := range embeddedTaskFields {
		value, ok := fields[key].(map[string]any)
		if !ok {
			continue
		}
		if existing, ok := defaults[key].(map[string]any); ok {
			merged := copyMap(existing)
			for k, val := range value {
				merged[k] = val
			}
			fields[key] = merged
		}
	}

	doc, err := s.buildTask(c, fields)
	if err != nil {
		return nil, err
	}
	if err := s.validateTask(ctx, doc, true, true, true); err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return map[string]any{"updated": 0}, nil
	}

	now := s.now()
	fields["last_change"] = now
	fields["last_changed_by"] = c.user
	allowed := true
	for k := range fields {
		if k == "last_change" || k == "last_changed_by" {
			continue
		}
		if !containsString(userSetAllowed, k) {
			allowed = false
		}
	}
	if !allowed {
		fields["last_update"] = now
	}
	updated, err := s.Tasks.Update(ctx, domain.Filter{IDs: []string{req.task}}, domain.Update{Set: storedSet(fields)})
	if err != nil {
		return nil, err
	}
	if updated > 0 {
		if err := s.afterTaskUpdate(ctx, c.company, task, fields); err != nil {
			return nil, err
		}
	}
	conformTaskData(c, fields)
	return map[string]any{"updated": updated, "fields": fields}, nil
}
