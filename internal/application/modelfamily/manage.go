package modelfamily

import (
	"errors"
	"sort"

	store "github.com/clearml/clearml-server/internal/infrastructure/mongo/modelfamily"
)

// deleteModel ports ModelBLL.delete_model.
func (s *Service) deleteModel(c *call, id string, force bool) (int64, Doc, error) {
	model, err := s.getCompanyModel(c, id, []string{"id", "task", "project", "uri"})
	if err != nil {
		return 0, nil, err
	}
	deletedID := deletedPrefix + id
	using, err := s.tasks.TasksUsingInputModel(c.ctx, id)
	if err != nil {
		return 0, nil, err
	}
	if len(using) > 0 {
		if !force {
			return 0, nil, store.ModelInUse("as execution model, use force=True to delete", "num_tasks", len(using))
		}
		if err := s.tasks.ReplaceTaskInputModel(c.ctx, using, id, deletedID); err != nil {
			return 0, nil, err
		}
	}
	if taskID, _ := model["task"].(string); taskID != "" {
		task, err := s.tasks.GetTask(c.ctx, "", taskID, []string{"id", "status"})
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return 0, nil, err
		}
		if err == nil {
			if task["status"] == "published" {
				if !force {
					return 0, nil, store.ModelCreatingTaskExists("and published, use force=True to delete", "task", taskID)
				}
				err = s.tasks.MarkTaskOutputModelDeleted(c.ctx, taskID, id, deletedID, c.user)
			} else {
				err = s.tasks.PullTaskOutputModel(c.ctx, taskID, id, c.user)
			}
			if err != nil {
				return 0, nil, err
			}
		}
	}
	deleted, err := s.models.Delete(c.ctx, c.company, id)
	return deleted, model, err
}

// deleteModelEvents ports _delete_model_events.
func (s *Service) deleteModelEvents(c *call, models []Doc, deleteExternal, sync bool) error {
	if len(models) == 0 {
		return nil
	}
	ids := make([]string, len(models))
	for i, m := range models {
		ids[i], _ = m["id"].(string)
	}
	if deleteExternal && s.urlsGC {
		seen := map[string]bool{}
		var urls []string
		for _, m := range models {
			if uri, _ := m["uri"].(string); uri != "" && !seen[uri] {
				seen[uri] = true
				urls = append(urls, uri)
			}
		}
		sort.Strings(urls)
		if len(urls) > 0 {
			if err := s.events.ScheduleURLDelete(c.ctx, ids[0], c.company, c.user, urls); err != nil {
				return err
			}
		}
		eventURLs, err := s.events.CollectEventURLs(c.ctx, c.company, ids, sync)
		if err != nil {
			return err
		}
		if len(eventURLs) > 0 {
			if err := s.events.ScheduleURLDelete(c.ctx, ids[0], c.company, c.user, eventURLs); err != nil {
				return err
			}
		}
	}
	return s.events.DeleteModelEvents(c.ctx, c.company, ids, sync)
}

func (s *Service) delete(c *call) (any, error) {
	a := &args{d: c.data}
	id := a.str("model", true)
	force := a.boolean("force", false)
	external := a.boolean("delete_external_artifacts", true)
	if a.err != nil {
		return nil, a.err
	}
	deleted, model, err := s.deleteModel(c, id, force)
	if err != nil {
		return nil, err
	}
	if deleted > 0 {
		if err := s.deleteModelEvents(c, []Doc{model}, external, true); err != nil {
			return nil, err
		}
		if err := s.resetCachedTags(c, []string{modelProject(model)}); err != nil {
			return nil, err
		}
	}
	return map[string]any{"deleted": deleted > 0, "url": model["uri"]}, nil
}

func (s *Service) deleteMany(c *call) (any, error) {
	a := &args{d: c.data}
	ids := a.strList("ids", true, 1)
	force := a.boolean("force", false)
	external := a.boolean("delete_external_artifacts", true)
	if a.err != nil {
		return nil, a.err
	}
	succeeded := []any{}
	var deleted []Doc
	failed, err := runBatch(ids, func(id string) error {
		n, model, err := s.deleteModel(c, id, force)
		if err != nil {
			return err
		}
		succeeded = append(succeeded, map[string]any{"id": id, "deleted": n > 0, "url": model["uri"]})
		deleted = append(deleted, model)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(deleted) > 0 {
		if err := s.deleteModelEvents(c, deleted, external, false); err != nil {
			return nil, err
		}
		projects := map[string]bool{}
		for _, m := range deleted {
			projects[modelProject(m)] = true
		}
		if err := s.resetCachedTags(c, sortedSet(projects)); err != nil {
			return nil, err
		}
	}
	return map[string]any{"succeeded": succeeded, "failed": failed}, nil
}

func (s *Service) setArchived(c *call, id string, archived bool) (bool, error) {
	if _, err := s.getCompanyModel(c, id, []string{"id"}); err != nil {
		return false, err
	}
	company := c.company
	ops := UpdateOps{Set: map[string]any{"last_change": s.now().UTC(), "last_changed_by": c.user}}
	if archived {
		ops.AddToSet = map[string]any{"system_tags": "archived"}
	} else {
		ops.Pull = map[string]any{"system_tags": "archived"}
	}
	n, err := s.models.Update(c.ctx, UpdateFilter{Company: &company, IDs: []string{id}}, ops)
	return n > 0, err
}

func (s *Service) archiveMany(c *call) (any, error)   { return s.archiveBatch(c, true, "archived") }
func (s *Service) unarchiveMany(c *call) (any, error) { return s.archiveBatch(c, false, "unarchived") }

func (s *Service) archiveBatch(c *call, archive bool, key string) (any, error) {
	a := &args{d: c.data}
	ids := a.strList("ids", true, 1)
	if a.err != nil {
		return nil, a.err
	}
	succeeded := []any{}
	failed, err := runBatch(ids, func(id string) error {
		done, err := s.setArchived(c, id, archive)
		if err != nil {
			return err
		}
		succeeded = append(succeeded, map[string]any{"id": id, key: done})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"succeeded": succeeded, "failed": failed}, nil
}

func (s *Service) makePublic(c *call) (any, error)  { return s.setPublic(c, true) }
func (s *Service) makePrivate(c *call) (any, error) { return s.setPublic(c, false) }

// setPublic ports DbModelMixin.set_public.
func (s *Service) setPublic(c *call, enabled bool) (any, error) {
	a := &args{d: c.data}
	ids := a.strList("ids", true, 1)
	if a.err != nil {
		return nil, a.err
	}
	company := c.company
	empty := ""
	filter := UpdateFilter{Company: &company, IDs: ids}
	ops := UpdateOps{}
	if enabled {
		ops.Set = map[string]any{"company_origin": company, "company": ""}
	} else {
		filter = UpdateFilter{Company: &empty, IDs: ids, Eq: map[string]any{"company_origin": company}}
		ops.Set = map[string]any{"company": company}
		ops.Unset = []string{"company_origin"}
	}
	found, err := s.models.FindIDs(c.ctx, filter)
	if err != nil {
		return nil, err
	}
	if len(found) < len(ids) {
		have := map[string]bool{}
		for _, id := range found {
			have[id] = true
		}
		missing := map[string]bool{}
		for _, id := range ids {
			if !have[id] {
				missing[id] = true
			}
		}
		return nil, store.InvalidModelID("", "ids", sortedSet(missing))
	}
	ops.Set["last_change"] = s.now().UTC()
	ops.Set["last_changed_by"] = c.user
	updated, err := s.models.Update(c.ctx, UpdateFilter{IDs: ids}, ops)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func (s *Service) move(c *call) (any, error) {
	a := &args{d: c.data}
	ids := a.strList("ids", true, 1)
	project := a.str("project", false)
	projectName := a.str("project_name", false)
	if a.err != nil {
		return nil, a.err
	}
	if _, has := c.data["project"]; !has && projectName == "" {
		return nil, store.MissingRequiredFields("project or project_name is required")
	}
	var result any
	if project != "" || projectName != "" {
		id, err := s.projects.FindOrCreateProject(c.ctx, c.user, c.company, project, projectName)
		if err != nil {
			return nil, err
		}
		project, result = id, id
	} else if c.data["project"] != nil {
		result = project
	}
	company := c.company
	ops := UpdateOps{Set: map[string]any{"last_change": s.now().UTC(), "last_changed_by": c.user}}
	if result == nil {
		ops.Unset = []string{"project"}
	} else {
		ops.Set["project"] = project
	}
	if _, err := s.models.Update(c.ctx, UpdateFilter{Company: &company, IDs: ids}, ops); err != nil {
		return nil, err
	}
	return map[string]any{"project_id": result}, nil
}

func (s *Service) updateTags(c *call) (any, error) {
	a := &args{d: c.data}
	ids := a.strList("ids", true, 1)
	add := a.strList("add_tags", false, 0)
	remove := a.strList("remove_tags", false, 0)
	if a.err != nil {
		return nil, a.err
	}
	if len(add) == 0 && len(remove) == 0 {
		return nil, store.ValidationError("Either add tags or remove tags should be provided")
	}
	company := c.company
	filter := UpdateFilter{Company: &company, IDs: ids}
	now := s.now().UTC()
	changed := map[string]any{"last_change": now, "last_changed_by": c.user}
	var updated int64
	if len(add) > 0 {
		n, err := s.models.Update(c.ctx, filter, UpdateOps{Set: changed, AddToSet: map[string]any{"tags": map[string]any{"$each": anyList(add)}}})
		if err != nil {
			return nil, err
		}
		updated += n
	}
	if len(remove) > 0 {
		n, err := s.models.Update(c.ctx, filter, UpdateOps{Set: changed, PullAll: map[string]any{"tags": anyList(remove)}})
		if err != nil {
			return nil, err
		}
		updated += n
	}
	if updated == 0 {
		return map[string]any{"updated": 0}, nil
	}
	projects, err := s.models.DistinctProjects(c.ctx, company, ids)
	if err != nil {
		return nil, err
	}
	if len(projects) > 0 {
		if err := s.projects.TouchProjects(c.ctx, projects); err != nil {
			return nil, err
		}
	}
	if err := s.invalidateTags(c, projects, []string{"tags"}); err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func (s *Service) addOrUpdateMetadata(c *call) (any, error) {
	a := &args{d: c.data}
	id := a.str("model", true)
	replace := a.boolean("replace_metadata", false)
	raw, _ := c.data["metadata"].([]any)
	if _, ok := c.data["metadata"]; !ok {
		a.fail(errRequired("metadata"))
	} else if len(raw) == 0 {
		a.fail(store.ValidationError("value '[]' length is lower than allowed minimum '1'.", "field", "metadata"))
	}
	items := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		items = append(items, metadataItem(a, r))
	}
	if a.err != nil {
		return nil, a.err
	}
	if _, err := s.getCompanyModel(c, id, nil); err != nil {
		return nil, err
	}
	metadata := map[string]any{}
	for _, item := range items {
		key, err := escapeKey(item["key"].(string))
		if err != nil {
			return nil, err
		}
		metadata[key] = item
	}
	now := s.now().UTC()
	set := map[string]any{"last_update": now, "last_change": now, "last_changed_by": c.user}
	if replace {
		set["metadata"] = metadata
	} else {
		for k, val := range metadata {
			set["metadata."+k] = val
		}
	}
	updated, err := s.models.Update(c.ctx, UpdateFilter{IDs: []string{id}}, UpdateOps{Set: set})
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func (s *Service) deleteMetadata(c *call) (any, error) {
	a := &args{d: c.data}
	id := a.str("model", true)
	keys := a.strList("keys", true, 1)
	if a.err != nil {
		return nil, a.err
	}
	if _, err := s.getCompanyModel(c, id, []string{"id"}); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var unset []string
	for _, k := range keys {
		ek, err := escapeKey(k)
		if err != nil {
			return nil, err
		}
		if !seen[ek] {
			seen[ek] = true
			unset = append(unset, "metadata."+ek)
		}
	}
	sort.Strings(unset)
	now := s.now().UTC()
	set := map[string]any{"last_update": now, "last_change": now, "last_changed_by": c.user}
	updated, err := s.models.Update(c.ctx, UpdateFilter{IDs: []string{id}}, UpdateOps{Set: set, Unset: unset})
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}
