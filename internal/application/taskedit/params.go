package taskedit

import (
	"context"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
)

const propertiesSection = "properties"

type taskUpdateRequest struct {
	task  string
	force bool
}

func parseTaskUpdateRequest(data map[string]any) (r taskUpdateRequest, err error) {
	if r.task, err = reqString(data, "task", true); err != nil {
		return
	}
	r.force, err = reqBool(data, "force", false)
	return
}

func lowerPropertiesSection(items []map[string]any) bool {
	all := true
	for _, p := range items {
		section, _ := p["section"].(string)
		if strings.ToLower(section) == propertiesSection {
			p["section"] = propertiesSection
		}
		if p["section"] != propertiesSection {
			all = false
		}
	}
	return all
}

func parseHyperParamItems(data map[string]any, key string, needValue bool) ([]map[string]any, error) {
	items, err := reqItems(data, key, 1)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		section, err := reqString(item, "section", true)
		if err != nil {
			return nil, err
		}
		if section == "" {
			return nil, vErr("value length is lower than allowed minimum '1' (section)")
		}
		if needValue {
			name, err := reqString(item, "name", true)
			if err != nil {
				return nil, err
			}
			if name == "" {
				return nil, vErr("value length is lower than allowed minimum '1' (name)")
			}
			if _, err := reqString(item, "value", true); err != nil {
				return nil, err
			}
			for _, opt := range []string{"type", "description"} {
				if _, err := reqString(item, opt, false); err != nil {
					return nil, err
				}
			}
		} else if _, err := reqString(item, "name", false); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func paramItem(item map[string]any) map[string]any {
	out := map[string]any{"section": item["section"], "name": item["name"], "value": item["value"]}
	for _, opt := range []string{"type", "description"} {
		if val, ok := item[opt]; ok && val != nil {
			out[opt] = val
		}
	}
	return out
}

func (s *Service) editHyperParams(ctx context.Context, c *call) (any, error) {
	req, err := parseTaskUpdateRequest(c.data)
	if err != nil {
		return nil, err
	}
	items, err := parseHyperParamItems(c.data, "hyperparams", true)
	if err != nil {
		return nil, err
	}
	replace, err := reqEnum(c.data, "replace_hyperparams", false, "none", "none", "section", "all")
	if err != nil {
		return nil, err
	}
	propertiesOnly := lowerPropertiesSection(items)
	task, err := s.taskForUpdate(ctx, c.company, req.task, propertiesOnly, req.force)
	if err != nil {
		return nil, err
	}

	sections := map[string]map[string]any{}
	var sectionOrder []string
	for _, item := range items {
		section, err := escapeKey(item["section"].(string))
		if err != nil {
			return nil, err
		}
		name, err := escapeKey(item["name"].(string))
		if err != nil {
			return nil, err
		}
		if sections[section] == nil {
			sections[section] = map[string]any{}
			sectionOrder = append(sectionOrder, section)
		}
		sections[section][name] = paramItem(item)
	}

	var ops domain.Update
	switch replace {
	case "all":
		all := map[string]any{}
		for sec, params := range sections {
			all[sec] = params
		}
		ops.Set = map[string]any{"hyperparams": all}
	case "section":
		ops.Set = map[string]any{}
		for _, sec := range sectionOrder {
			ops.Set["hyperparams."+sec] = sections[sec]
		}
	default:
		ops.Set = map[string]any{}
		for _, sec := range sectionOrder {
			for name, val := range sections[sec] {
				ops.Set["hyperparams."+sec+"."+name] = val
			}
		}
	}
	updated, err := s.updateTask(ctx, task, c.user, ops, !propertiesOnly)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func (s *Service) deleteHyperParams(ctx context.Context, c *call) (any, error) {
	req, err := parseTaskUpdateRequest(c.data)
	if err != nil {
		return nil, err
	}
	items, err := parseHyperParamItems(c.data, "hyperparams", false)
	if err != nil {
		return nil, err
	}
	propertiesOnly := lowerPropertiesSection(items)
	task, err := s.taskForUpdate(ctx, c.company, req.task, propertiesOnly, req.force)
	if err != nil {
		return nil, err
	}

	sectionsToDelete := map[string]bool{}
	var ops domain.Update
	for _, item := range items {
		if name, _ := item["name"].(string); name != "" {
			continue
		}
		section := item["section"].(string)
		if sectionsToDelete[section] {
			continue
		}
		sectionsToDelete[section] = true
		escaped, err := escapeKey(section)
		if err != nil {
			return nil, err
		}
		ops.Unset = append(ops.Unset, "hyperparams."+escaped)
	}
	for _, item := range items {
		name, _ := item["name"].(string)
		if name == "" {
			continue
		}
		raw := item["section"].(string)
		section, err := escapeKey(raw)
		if err != nil {
			return nil, err
		}
		if sectionsToDelete[raw] {
			return nil, domain.FieldsConflict("Cannot delete section field if the whole section was scheduled for deletion")
		}
		escapedName, err := escapeKey(name)
		if err != nil {
			return nil, err
		}
		ops.Unset = append(ops.Unset, "hyperparams."+section+"."+escapedName)
	}
	deleted, err := s.updateTask(ctx, task, c.user, ops, !propertiesOnly)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": deleted}, nil
}

func (s *Service) editConfiguration(ctx context.Context, c *call) (any, error) {
	req, err := parseTaskUpdateRequest(c.data)
	if err != nil {
		return nil, err
	}
	items, err := reqItems(c.data, "configuration", 1)
	if err != nil {
		return nil, err
	}
	replace, err := reqBool(c.data, "replace_configuration", false)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		name, err := reqString(item, "name", true)
		if err != nil {
			return nil, err
		}
		if name == "" {
			return nil, vErr("value length is lower than allowed minimum '1' (name)")
		}
		if _, err := reqString(item, "value", true); err != nil {
			return nil, err
		}
		for _, opt := range []string{"type", "description"} {
			if _, err := reqString(item, opt, false); err != nil {
				return nil, err
			}
		}
	}
	task, err := s.taskForUpdate(ctx, c.company, req.task, false, req.force)
	if err != nil {
		return nil, err
	}
	configuration := map[string]any{}
	for _, item := range items {
		key, err := escapeKey(item["name"].(string))
		if err != nil {
			return nil, err
		}
		entry := map[string]any{"name": item["name"], "value": item["value"]}
		for _, opt := range []string{"type", "description"} {
			if val, ok := item[opt]; ok && val != nil {
				entry[opt] = val
			}
		}
		configuration[key] = entry
	}
	ops := domain.Update{Set: map[string]any{}}
	if replace {
		ops.Set["configuration"] = configuration
	} else {
		for key, val := range configuration {
			ops.Set["configuration."+key] = val
		}
	}
	updated, err := s.updateTask(ctx, task, c.user, ops, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func (s *Service) deleteConfiguration(ctx context.Context, c *call) (any, error) {
	req, err := parseTaskUpdateRequest(c.data)
	if err != nil {
		return nil, err
	}
	names, err := reqStringList(c.data, "configuration", 1)
	if err != nil {
		return nil, err
	}
	task, err := s.taskForUpdate(ctx, c.company, req.task, false, req.force)
	if err != nil {
		return nil, err
	}
	var ops domain.Update
	for _, name := range uniqueStrings(names) {
		escaped, err := escapeKey(name)
		if err != nil {
			return nil, err
		}
		ops.Unset = append(ops.Unset, "configuration."+escaped)
	}
	deleted, err := s.updateTask(ctx, task, c.user, ops, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": deleted}, nil
}

// runtimePath mimics the mongoengine path of a runtime key where "__" separates levels.
func runtimePath(name string) string {
	return "runtime." + strings.ReplaceAll(name, "__", ".")
}

func (s *Service) editRuntime(ctx context.Context, c *call) (any, error) {
	req, err := parseTaskUpdateRequest(c.data)
	if err != nil {
		return nil, err
	}
	addOrUpdate, err := reqMap(c.data, "add_or_update", false)
	if err != nil {
		return nil, err
	}
	remove, err := reqStringList(c.data, "remove", 0)
	if err != nil {
		return nil, err
	}
	task, err := s.taskForUpdate(ctx, c.company, req.task, false, true)
	if err != nil {
		return nil, err
	}
	var ops domain.Update
	for _, name := range sortedKeys(addOrUpdate) {
		if ops.Set == nil {
			ops.Set = map[string]any{}
		}
		ops.Set[runtimePath(name)] = addOrUpdate[name]
	}
	for _, name := range remove {
		ops.Unset = append(ops.Unset, runtimePath(name))
	}
	if len(ops.Set) == 0 && len(ops.Unset) == 0 {
		return map[string]any{"updated": 0}, nil
	}
	updated, err := s.updateTask(ctx, task, c.user, ops, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func parseArtifacts(data map[string]any) ([]map[string]any, error) {
	items, err := reqItems(data, "artifacts", 1)
	if err != nil {
		return nil, err
	}
	for _, a := range items {
		for _, key := range []string{"key", "type"} {
			if _, err := reqString(a, key, true); err != nil {
				return nil, err
			}
		}
		mode, err := reqEnum(a, "mode", false, defaultArtifactMode, artifactModes...)
		if err != nil {
			return nil, err
		}
		a["mode"] = mode
		for _, key := range []string{"uri", "hash"} {
			if _, err := reqString(a, key, false); err != nil {
				return nil, err
			}
		}
		for _, key := range []string{"content_size", "timestamp"} {
			if _, err := reqInt(a, key); err != nil {
				return nil, err
			}
		}
		if td, ok := a["type_data"]; ok && td != nil {
			tdm, ok := td.(map[string]any)
			if !ok {
				return nil, wrongType("type_data", "dict")
			}
			for _, key := range []string{"preview", "content_type", "data_hash"} {
				if _, err := reqString(tdm, key, false); err != nil {
					return nil, err
				}
			}
		}
		if dd, ok := a["display_data"]; ok && dd != nil {
			list, ok := asList(dd)
			if !ok {
				return nil, wrongType("display_data", "list")
			}
			for _, row := range list {
				if _, ok := asList(row); !ok {
					return nil, wrongType("display_data", "list")
				}
			}
			a["display_data"] = safeSort(list)
		}
	}
	return items, nil
}

func (s *Service) addOrUpdateArtifacts(ctx context.Context, c *call) (any, error) {
	req, err := parseTaskUpdateRequest(c.data)
	if err != nil {
		return nil, err
	}
	artifacts, err := parseArtifacts(c.data)
	if err != nil {
		return nil, err
	}
	task, err := s.taskForUpdate(ctx, c.company, req.task, false, true)
	if err != nil {
		return nil, err
	}
	ops := domain.Update{Set: map[string]any{}}
	for _, a := range artifacts {
		id, err := artifactID(a)
		if err != nil {
			return nil, err
		}
		ops.Set["execution.artifacts."+id] = a
	}
	updated, err := s.updateTask(ctx, task, c.user, ops, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func (s *Service) deleteArtifacts(ctx context.Context, c *call) (any, error) {
	req, err := parseTaskUpdateRequest(c.data)
	if err != nil {
		return nil, err
	}
	items, err := reqItems(c.data, "artifacts", 1)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, a := range items {
		if _, err := reqString(a, "key", true); err != nil {
			return nil, err
		}
		mode, err := reqEnum(a, "mode", false, defaultArtifactMode, artifactModes...)
		if err != nil {
			return nil, err
		}
		a["mode"] = mode
		id, err := artifactID(a)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	task, err := s.taskForUpdate(ctx, c.company, req.task, false, true)
	if err != nil {
		return nil, err
	}
	var ops domain.Update
	for _, id := range uniqueStrings(ids) {
		ops.Unset = append(ops.Unset, "execution.artifacts."+id)
	}
	deleted, err := s.updateTask(ctx, task, c.user, ops, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": deleted}, nil
}

var taskModelTypes = []string{"input", "output"}

func (s *Service) addOrUpdateModel(ctx context.Context, c *call) (any, error) {
	task, err := reqString(c.data, "task", true)
	if err != nil {
		return nil, err
	}
	name, err := reqString(c.data, "name", true)
	if err != nil {
		return nil, err
	}
	modelID, err := reqString(c.data, "model", true)
	if err != nil {
		return nil, err
	}
	kind, err := reqEnum(c.data, "type", true, "", taskModelTypes...)
	if err != nil {
		return nil, err
	}
	iteration, err := reqInt(c.data, "iteration")
	if err != nil {
		return nil, err
	}
	if _, err := s.taskForUpdate(ctx, c.company, task, false, true); err != nil {
		return nil, err
	}
	if err := s.checkModelAccess(ctx, c.company, modelID, kind); err != nil {
		return nil, err
	}
	item := domain.Doc{"name": name, "model": modelID, "updated": domain.NowStamp{}}
	matched, err := s.Tasks.UpdateModelItem(ctx, task, kind, name, item)
	if err != nil {
		return nil, err
	}
	extra := domain.Update{}
	if matched == 0 {
		extra.Push = map[string]any{"models." + kind: item}
	}
	updated, err := s.updateStatistics(ctx, c.company, c.user, task, iteration, extra)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

// checkModelAccess requires the model to belong to the company; input models may also be public.
func (s *Service) checkModelAccess(ctx context.Context, company, modelID, kind string) error {
	companies := []string{company}
	if kind == "input" {
		companies = append(companies, "")
	}
	found, err := s.Models.Find(ctx, domain.Filter{IDs: []string{modelID}, Companies: companies})
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return domain.InvalidModelID("", domain.A("models", []string{modelID}))
	}
	return nil
}

// updateStatistics mirrors TaskBLL.update_statistics for the iteration and extra updates.
func (s *Service) updateStatistics(ctx context.Context, company, user, taskID string, iterationMax *int64, extra domain.Update) (int64, error) {
	if iterationMax != nil {
		extra.Max = map[string]any{"last_iteration": *iterationMax}
	}
	docs, err := s.Tasks.Find(ctx, domain.Filter{IDs: []string{taskID}, Companies: []string{company}})
	if err != nil {
		return 0, err
	}
	var count int64
	for _, doc := range docs {
		ops := extra
		ops.Set = copyFields(extra.Set)
		ops.Set["last_changed_by"] = user
		ops.Now = []string{"last_update", "last_change"}
		if started, ok := doc["started"].(time.Time); ok && docString(doc, "status") == statusInProgress {
			ops.ElapsedSince = map[string]time.Time{"active_duration": started}
		}
		n, _, err := s.Tasks.Update(ctx, domain.Filter{IDs: []string{taskID}, Companies: []string{company}}, ops)
		if err != nil {
			return 0, err
		}
		count += n
	}
	return count, nil
}

func (s *Service) deleteModels(ctx context.Context, c *call) (any, error) {
	task, err := reqString(c.data, "task", true)
	if err != nil {
		return nil, err
	}
	items, err := reqItems(c.data, "models", 1)
	if err != nil {
		return nil, err
	}
	names := map[string][]any{}
	for _, item := range items {
		name, err := reqString(item, "name", true)
		if err != nil {
			return nil, err
		}
		kind, err := reqEnum(item, "type", true, "", taskModelTypes...)
		if err != nil {
			return nil, err
		}
		names[kind] = append(names[kind], name)
	}
	doc, err := s.taskForUpdate(ctx, c.company, task, false, true)
	if err != nil {
		return nil, err
	}
	ops := domain.Update{
		Set:       map[string]any{"last_changed_by": c.user},
		Now:       []string{"last_change"},
		PullWhere: map[string]map[string][]any{},
	}
	for _, kind := range taskModelTypes {
		if len(names[kind]) > 0 {
			ops.PullWhere["models."+kind] = map[string][]any{"name": names[kind]}
		}
	}
	updated, _, err := s.Tasks.Update(ctx, domain.Filter{IDs: []string{docString(doc, "_id")}}, ops)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}
