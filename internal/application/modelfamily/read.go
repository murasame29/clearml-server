package modelfamily

import (
	"errors"
	"sort"
)

func (s *Service) getCompanyModel(c *call, id string, only []string) (Doc, error) {
	doc, err := s.models.Get(c.ctx, c.company, id, only)
	if errors.Is(err, ErrNotFound) {
		return nil, InvalidModelID("", "company", c.company, "id", id)
	}
	return doc, err
}

func (s *Service) processIncludeSubprojects(c *call, data map[string]any) error {
	include := asBool(data["include_subprojects"])
	delete(data, "include_subprojects")
	var ids []string
	switch p := data["project"].(type) {
	case string:
		if p != "" {
			ids = []string{p}
		}
	case []any:
		ids = asStrings(p)
	}
	if len(ids) == 0 || !include {
		return nil
	}
	all, err := s.projects.ProjectsWithChildren(c.ctx, ids)
	if err != nil {
		return err
	}
	data["project"] = anyList(all)
	return nil
}

func (s *Service) getByID(c *call) (any, error) {
	a := &args{d: c.data}
	id := a.str("model", true)
	if a.err != nil {
		return nil, a.err
	}
	query, err := escapeQueryParameters(c.data)
	if err != nil {
		return nil, err
	}
	denied, err := s.denied(c)
	if err != nil {
		return nil, err
	}
	res, err := s.models.List(c.ctx, ListParams{Company: c.company, AllowPublic: true, Params: query, IDs: []string{id}, FilterOnly: true, DeniedProjects: denied})
	if err != nil {
		return nil, err
	}
	if len(res.Docs) == 0 {
		return nil, InvalidModelID("no such public or company model", "id", id, "company", c.company)
	}
	c.conformModelData(res.Docs[0])
	return map[string]any{"model": res.Docs[0]}, nil
}

func (s *Service) getByTaskID(c *call) (any, error) {
	if c.version.Compare(v(2, 13)) > 0 {
		return nil, NotSupportedMoved("use models.get_by_id/get_all apis")
	}
	a := &args{d: c.data}
	taskID := a.str("task", true)
	if a.err != nil {
		return nil, a.err
	}
	task, err := s.tasks.GetTask(c.ctx, c.company, taskID, []string{"models"})
	if errors.Is(err, ErrNotFound) {
		return nil, InvalidTaskID("", "id", taskID, "company", c.company)
	}
	if err != nil {
		return nil, err
	}
	output := taskModelItems(task, "output")
	if len(output) == 0 {
		return nil, MissingTaskFields("", "field", "models.output")
	}
	modelID, _ := output[len(output)-1]["model"].(string)
	denied, err := s.denied(c)
	if err != nil {
		return nil, err
	}
	res, err := s.models.List(c.ctx, ListParams{Company: c.company, AllowPublic: true, IDs: []string{modelID}, IncludeHidden: true, DeniedProjects: denied})
	if err != nil {
		return nil, err
	}
	if len(res.Docs) == 0 {
		return nil, InvalidModelID("no such public or company model", "id", modelID, "company", c.company)
	}
	c.conformModelData(res.Docs[0])
	return map[string]any{"model": res.Docs[0]}, nil
}

func taskModelItems(task Doc, kind string) []map[string]any {
	models, _ := task["models"].(map[string]any)
	list, _ := models[kind].([]any)
	var out []map[string]any
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func (s *Service) getAllEx(c *call) (any, error) {
	a := &args{d: c.data}
	includeStats := a.boolean("include_stats", false)
	allowPublic := a.boolean("allow_public", true)
	if a.err != nil {
		return nil, a.err
	}
	if err := c.conformTagFields(c.data, false); err != nil {
		return nil, err
	}
	query, err := escapeQueryParameters(c.data)
	if err != nil {
		return nil, err
	}
	if err := s.processIncludeSubprojects(c, query); err != nil {
		return nil, err
	}
	denied, err := s.denied(c)
	if err != nil {
		return nil, err
	}
	res, err := s.models.List(c.ctx, ListParams{Company: c.company, AllowPublic: allowPublic, Params: query, Join: true, DeniedProjects: denied})
	if err != nil {
		return nil, err
	}
	docs := docsToMaps(res.Docs)
	c.conformModelData(docs...)
	if includeStats {
		ids := make([]string, 0, len(docs))
		for _, d := range docs {
			if id, ok := d["id"].(string); ok {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		stats, err := s.models.Stats(c.ctx, c.company, ids)
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			id, _ := d["id"].(string)
			if st, ok := stats[id]; ok {
				d["stats"] = st
			} else {
				d["stats"] = nil
			}
		}
	}
	return listResult("models", res, docs), nil
}

func listResult(key string, res ListResult, docs []map[string]any) map[string]any {
	out := map[string]any{key: docs}
	if res.ScrollID != "" {
		out["scroll_id"] = res.ScrollID
	}
	return out
}

func (s *Service) getByIDEx(c *call) (any, error) {
	if _, ok := c.data["id"]; !ok {
		return nil, MissingRequiredFields("", "missing", []string{"id"})
	}
	if err := c.conformTagFields(c.data, false); err != nil {
		return nil, err
	}
	query, err := escapeQueryParameters(c.data)
	if err != nil {
		return nil, err
	}
	denied, err := s.denied(c)
	if err != nil {
		return nil, err
	}
	res, err := s.models.List(c.ctx, ListParams{Company: c.company, AllowPublic: true, Params: query, Join: true, DeniedProjects: denied})
	if err != nil {
		return nil, err
	}
	docs := docsToMaps(res.Docs)
	c.conformModelData(docs...)
	return map[string]any{"models": docs}, nil
}

func (s *Service) getAll(c *call) (any, error) {
	if err := c.conformTagFields(c.data, false); err != nil {
		return nil, err
	}
	query, err := escapeQueryParameters(c.data)
	if err != nil {
		return nil, err
	}
	if err := s.processIncludeSubprojects(c, query); err != nil {
		return nil, err
	}
	denied, err := s.denied(c)
	if err != nil {
		return nil, err
	}
	res, err := s.models.List(c.ctx, ListParams{Company: c.company, AllowPublic: true, Params: query, DeniedProjects: denied})
	if err != nil {
		return nil, err
	}
	docs := docsToMaps(res.Docs)
	c.conformModelData(docs...)
	return listResult("models", res, docs), nil
}

func (s *Service) getFrameworks(c *call) (any, error) {
	a := &args{d: c.data}
	projects := a.strList("projects", false, 0)
	if a.err != nil {
		return nil, a.err
	}
	denied, err := s.denied(c)
	if err != nil {
		return nil, err
	}
	frameworks, err := s.models.Frameworks(c.ctx, c.company, projects, denied)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, f := range frameworks {
		if f != "" {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return map[string]any{"frameworks": out}, nil
}
