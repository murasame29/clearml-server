package project

import (
	"context"
	"sort"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

func (r *reader) requireModel(field string) {
	if _, ok := r.data[field]; !ok && r.err == nil {
		r.err = errValidation("error for field '" + field + "'. field is required!")
	}
}

func (r *reader) requireFields(fields ...string) {
	var missing []string
	for _, f := range fields {
		if _, ok := r.data[f]; !ok {
			missing = append(missing, f)
		}
	}
	if len(missing) > 0 && r.err == nil {
		r.err = errMissingFields(missing)
	}
}

func (s *Service) getByIDHandler(ctx context.Context, req *model.Request) (any, error) {
	r := newReader(req.Data)
	r.requireModel("project")
	id := r.str("project")
	if r.err != nil {
		return nil, r.err
	}
	doc, err := s.getByID(ctx, req.Identity.CompanyID, id, true)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errInvalidProjectID(id)
	}
	doc = properDict(doc, nil, nil)
	doc = withPrivate(doc)
	conformOutputTags(req, doc)
	return jsonSafe(map[string]any{"project": doc}), nil
}

// withPrivate keeps path and the other hidden fields that get_by_id returns.
func withPrivate(doc domain.Doc) domain.Doc { return doc }

// parseCreateFields ports parse_from_call for the create_fields set.
func parseCreateFields(data map[string]any, discardNone bool) (map[string]any, *apiError) {
	out := map[string]any{}
	for _, f := range []string{"name", "description", "tags", "system_tags", "default_output_destination"} {
		v, present := data[f]
		if v == nil {
			if !discardNone && present {
				out[f] = nil
			}
			continue
		}
		if f == "tags" || f == "system_tags" {
			if _, ok := asAnySlice(v); !ok {
				return nil, errFieldsValue("expecting list", "field", f)
			}
		} else if _, ok := v.(string); !ok {
			return nil, errValidation("data." + f + " must be string")
		}
		out[f] = v
	}
	return out, nil
}

func (s *Service) create(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	r.requireFields("name")
	if r.err != nil {
		return nil, r.err
	}
	fields, aerr := parseCreateFields(req.Data, true)
	if aerr != nil {
		return nil, aerr
	}
	if err := conformTagFields(req, fields, true); err != nil {
		return nil, err
	}
	name, _ := fields["name"].(string)
	if projectDepth(name) > s.maxDepth {
		return nil, errPathExceedsMax(s.maxDepth)
	}
	name, location, aerr := validateProjectName(name, true)
	if aerr != nil {
		return nil, aerr
	}
	existing, err := s.writableProjectByName(ctx, company, name)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, errExpectedUnique(company, name)
	}
	base, aerr := basenameOf(name)
	if aerr != nil {
		return nil, aerr
	}
	doc := s.newProjectDoc(company, req.Identity.UserID, name, base)
	doc["description"] = ""
	if v, ok := fields["description"]; ok {
		doc["description"] = v
	}
	for _, f := range []string{"tags", "system_tags"} {
		if v, ok := asStringList(fields[f]); ok {
			sort.Strings(v)
			doc[f] = toAny(v)
		}
	}
	if v, ok := fields["default_output_destination"].(string); ok {
		doc["default_output_destination"] = trimSpace(v)
	}
	parent, err := s.ensureProject(ctx, company, req.Identity.UserID, location, nil)
	if err != nil {
		return nil, err
	}
	if err := s.saveUnderParent(ctx, doc, parent, true); err != nil {
		return nil, err
	}
	if parent != nil {
		if _, err := s.setLastUpdate(ctx, parent); err != nil {
			return nil, err
		}
	}
	return map[string]any{"id": str(doc, "id")}, nil
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}

func (s *Service) update(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	r.requireModel("project")
	projectID := r.str("project")
	if r.err != nil {
		return nil, r.err
	}
	fields, aerr := parseCreateFields(req.Data, false)
	if aerr != nil {
		return nil, aerr
	}
	if err := conformTagFields(req, fields, true); err != nil {
		return nil, err
	}
	project, err := s.getForWriting(ctx, company, projectID)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, errInvalidProjectID(projectID)
	}

	set := map[string]any{}
	var unset []string
	for k, v := range fields {
		if k == "name" {
			continue
		}
		switch {
		case v == nil:
			unset = append(unset, k)
		case k == "tags" || k == "system_tags":
			list, _ := asStringList(v)
			sort.Strings(list)
			set[k] = toAny(list)
		case k == "default_output_destination":
			set[k] = trimSpace(v.(string))
		default:
			set[k] = v
		}
	}
	newName := ""
	if v, ok := fields["name"].(string); ok && v != "" {
		var newLoc, oldLoc string
		if newName, newLoc, aerr = validateProjectName(v, true); aerr != nil {
			return nil, aerr
		}
		if _, oldLoc, aerr = validateProjectName(str(project, "name"), true); aerr != nil {
			return nil, aerr
		}
		if newLoc != oldLoc {
			return nil, newErr(bad, 408, "Cannot update project location. Use projects.move instead", "name", newName)
		}
		base, aerr := basenameOf(newName)
		if aerr != nil {
			return nil, aerr
		}
		set["name"], set["basename"] = newName, base
	}
	updated, err := s.updateProject(ctx, projectID, domain.Update{Set: set, Unset: unset, Now: []string{"last_update"}})
	if err != nil {
		return nil, err
	}
	if newName != "" {
		oldName := str(project, "name")
		project["name"] = newName
		children, err := s.subProjects(ctx, []string{projectID}, true, nil, errSubprojects...)
		if err != nil {
			return nil, err
		}
		if _, err := s.updateSubprojectNames(ctx, project, children[projectID], oldName, false, nil); err != nil {
			return nil, err
		}
	}
	conformOutputTags(req, fields)
	return jsonSafe(map[string]any{"updated": updated, "fields": fields}), nil
}

func (s *Service) validateDepth(projects []domain.Doc, oldDepth, newDepth int) error {
	for _, p := range projects {
		if len(strs(p, "path"))+1-oldDepth+newDepth > s.maxDepth {
			return errPathExceedsMax(s.maxDepth)
		}
	}
	return nil
}

func (s *Service) move(ctx context.Context, req *model.Request) (any, error) {
	company, user := req.Identity.CompanyID, req.Identity.UserID
	r := newReader(req.Data)
	r.requireModel("project")
	projectID := r.str("project")
	newLocation := r.str("new_location")
	if r.err != nil {
		return nil, r.err
	}
	project, err := s.getByID(ctx, company, projectID, false)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, errInvalidProjectID(projectID)
	}
	oldParentID := str(project, "parent")
	var oldParent domain.Doc
	if oldParentID != "" {
		if oldParent, err = s.getForWriting(ctx, str(project, "company"), oldParentID); err != nil {
			return nil, err
		}
	}
	all, err := s.subProjects(ctx, []string{projectID}, true, nil, errSubprojects...)
	if err != nil {
		return nil, err
	}
	children := all[projectID]
	if err := s.validateDepth(append([]domain.Doc{project}, children...), len(strs(project, "path")), projectDepth(newLocation)); err != nil {
		return nil, err
	}
	newParent, err := s.ensureProject(ctx, company, user, newLocation, nil)
	if err != nil {
		return nil, err
	}
	newParentID := ""
	if newParent != nil {
		newParentID = str(newParent, "id")
	}
	if oldParentID == newParentID {
		loc := ""
		if newParent != nil {
			loc = str(newParent, "name")
		}
		return nil, newErr(bad, 410, "Project has the same source and destination paths", "location", loc)
	}
	if newParent != nil && (projectID == newParentID || contains(strs(newParent, "path"), projectID)) {
		return nil, newErr(bad, 411, "Project can not be moved under itself in the projects hierarchy",
			"project", projectID, "parent", newParentID)
	}
	moved, err := s.repositionProjectWithChildren(ctx, project, children, newParent)
	if err != nil {
		return nil, err
	}
	affected := []string{}
	for _, p := range []domain.Doc{oldParent, newParent} {
		if p == nil {
			continue
		}
		if _, err := s.setLastUpdate(ctx, p); err != nil {
			return nil, err
		}
		affected = append(affected, str(p, "id"))
		affected = append(affected, strs(p, "path")...)
	}
	s.resetCachedTags(ctx, company, affected)
	return map[string]any{"moved": moved}, nil
}

func (s *Service) merge(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	r.requireModel("project")
	sourceID := r.str("project")
	hasDest := r.has("destination_project")
	destID := r.str("destination_project")
	if r.err != nil {
		return nil, r.err
	}
	if !hasDest {
		destID = ""
	}
	if sourceID == destID && hasDest {
		return nil, newErr(bad, 410, "Project has the same source and destination paths", "source", sourceID)
	}
	source, err := s.getByID(ctx, company, sourceID, false)
	if err != nil {
		return nil, err
	}
	if source == nil {
		return nil, errInvalidProjectID(sourceID)
	}
	var dest domain.Doc
	if destID != "" {
		if dest, err = s.getByID(ctx, company, destID, false); err != nil {
			return nil, err
		}
		if dest == nil {
			return nil, errInvalidProjectID(destID)
		}
		if contains(strs(dest, "path"), sourceID) {
			return nil, newErr(bad, 412, "Project can not be merged into its own child", "source", sourceID, "destination", destID)
		}
	}
	all, err := s.subProjects(ctx, []string{sourceID}, true, nil, "id", "name", "parent")
	if err != nil {
		return nil, err
	}
	children := all[sourceID]
	if dest != nil {
		if err := s.validateDepth(children, len(strs(source, "path"))+1, len(strs(dest, "path"))+1); err != nil {
			return nil, err
		}
	}
	var movedEntities int64
	for _, kind := range []domain.Kind{domain.KindTask, domain.KindModel} {
		upd := domain.Update{Set: map[string]any{"project": destID}}
		if !hasDest {
			upd = domain.Update{Unset: []string{"project"}}
		}
		n, err := s.repo.Update(ctx, kind, domain.AndOf(eqCond("company", company), eqCond("project", sourceID),
			ninCond("system_tags", archivedTag)), upd)
		if err != nil {
			return nil, err
		}
		movedEntities += n
	}
	direct, err := s.repo.Find(ctx, domain.KindProject, domain.FindQuery{
		Cond: domain.AndOf(eqCond("company", company), eqCond("parent", sourceID)),
	})
	if err != nil {
		return nil, err
	}
	var movedProjects int64
	for _, child := range direct {
		var sub []domain.Doc
		for _, c := range children {
			if str(c, "parent") == str(child, "id") {
				sub = append(sub, c)
			}
		}
		if _, err := s.repositionProjectWithChildren(ctx, child, sub, dest); err != nil {
			return nil, err
		}
		movedProjects++
	}
	affected := append([]string{str(source, "id")}, strs(source, "path")...)
	if _, err := s.repo.Delete(ctx, domain.KindProject, eqCond("id", sourceID)); err != nil {
		return nil, err
	}
	if dest != nil {
		if _, err := s.setLastUpdate(ctx, dest); err != nil {
			return nil, err
		}
		affected = append(affected, str(dest, "id"))
		affected = append(affected, strs(dest, "path")...)
	}
	s.resetCachedTags(ctx, company, affected)
	return map[string]any{"moved_entities": movedEntities, "moved_projects": movedProjects}, nil
}

func (s *Service) setPublic(enabled bool) func(context.Context, *model.Request) (any, error) {
	return func(ctx context.Context, req *model.Request) (any, error) {
		company := req.Identity.CompanyID
		r := newReader(req.Data)
		ids := r.strings("ids")
		if r.err != nil {
			return nil, r.err
		}
		if len(ids) < 1 {
			return nil, errValidation("error for field 'ids'. field is required!")
		}
		var cond domain.Cond
		var upd domain.Update
		if enabled {
			cond = domain.AndOf(inCond("id", ids), eqCond("company", company))
			upd = domain.Update{Set: map[string]any{"company_origin": company, "company": ""}}
		} else {
			cond = domain.AndOf(inCond("id", ids), eqCond("company", ""), eqCond("company_origin", company))
			upd = domain.Update{Set: map[string]any{"company": company}, Unset: []string{"company_origin"}}
		}
		items, err := s.repo.Find(ctx, domain.KindProject, domain.FindQuery{Cond: cond, Include: []string{"id"}})
		if err != nil {
			return nil, err
		}
		found := map[string]bool{}
		for _, it := range items {
			found[str(it, "id")] = true
		}
		if len(found) < len(uniqueStrings(ids)) {
			var missing []string
			for _, id := range uniqueStrings(ids) {
				if !found[id] {
					missing = append(missing, id)
				}
			}
			return nil, errInvalidProjectIDs(missing)
		}
		n, err := s.repo.Update(ctx, domain.KindProject, inCond("id", ids), upd)
		if err != nil {
			return nil, err
		}
		return map[string]any{"updated": n}, nil
	}
}

type projectsSel struct {
	ids  []string
	null bool
	any  bool
}

// readProjects parses a project list that may hold nulls, honoring include_subprojects.
func (s *Service) readProjects(ctx context.Context, r *reader) (projectsSel, error) {
	list, nulls := r.strList("projects", true)
	include := r.boolean("include_subprojects", true)
	if r.err != nil {
		return projectsSel{}, r.err
	}
	sel := projectsSel{any: len(list) > 0}
	for i, p := range list {
		if nulls[i] {
			sel.null = true
		} else {
			sel.ids = append(sel.ids, p)
		}
	}
	if include && len(sel.ids) > 0 {
		var err error
		if sel.ids, err = s.idsWithChildren(ctx, sel.ids); err != nil {
			return sel, err
		}
	}
	return sel, nil
}

func (p projectsSel) cond() domain.Cond {
	if !p.any {
		return nil
	}
	vals := toAny(p.ids)
	if p.null {
		vals = append(vals, nil)
	}
	return domain.Field{Name: "project", Op: domain.OpIn, Value: vals}
}

func (s *Service) getTaskParents(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	state := r.enum("tasks_state", []string{"active", "archived", "hidden"}, "")
	name := r.str("task_name")
	sel, err := s.readProjects(ctx, r)
	if err != nil {
		return nil, err
	}
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	cond := domain.AndOf(companyCond(company, true), sel.cond(), vis.entityCond())
	switch state {
	case "archived":
		cond = domain.AndOf(cond, inCond("system_tags", []string{archivedTag}))
	case "active":
		cond = domain.AndOf(cond, ninCond("system_tags", archivedTag))
	}
	vals, err := s.repo.Distinct(ctx, domain.KindTask, cond, "parent")
	if err != nil {
		return nil, err
	}
	parents := anyStrings(vals)
	if len(parents) == 0 {
		return map[string]any{"parents": []any{}}, nil
	}
	pc := []domain.Cond{inCond("id", parents), companyCond(company, true), vis.entityCond()}
	if name != "" {
		pc = append(pc, domain.Field{Name: "name", Op: domain.OpRegex, Value: domain.Regex{Pattern: name}})
	}
	tasks, err := s.repo.Find(ctx, domain.KindTask, domain.FindQuery{
		Cond: domain.AndOf(pc...), Limit: maxPageSize, Include: []string{"id", "name", "project"},
		Sort: []domain.Sort{{Field: "id"}},
	})
	if err != nil {
		return nil, mapRegexErr(err)
	}
	var pids []string
	for _, t := range tasks {
		if p := str(t, "project"); p != "" {
			pids = append(pids, p)
		}
	}
	names := map[string]string{}
	if len(pids) > 0 {
		projs, err := s.repo.Find(ctx, domain.KindProject, domain.FindQuery{
			Cond: domain.AndOf(inCond("id", uniqueStrings(pids)), companyCond(company, true)), Include: []string{"id", "name"},
		})
		if err != nil {
			return nil, err
		}
		for _, p := range projs {
			names[str(p, "id")] = str(p, "name")
		}
	}
	out := make([]map[string]any, 0, len(tasks))
	for _, t := range tasks {
		item := map[string]any{"id": str(t, "id"), "name": str(t, "name")}
		if p := str(t, "project"); p != "" {
			ref := map[string]any{"id": p}
			if n, ok := names[p]; ok {
				ref["name"] = n
			}
			item["project"] = ref
		} else if _, ok := t["project"]; ok {
			item["project"] = map[string]any{}
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	return map[string]any{"parents": out}, nil
}

func (s *Service) getUserNames(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	entity := r.enum("entity", []string{"task", "model"}, "task")
	sel, err := s.readProjects(ctx, r)
	if err != nil {
		return nil, err
	}
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	kind := domain.KindTask
	if entity == "model" {
		kind = domain.KindModel
	}
	vals, err := s.repo.Distinct(ctx, kind, domain.AndOf(companyCond(company, true), sel.cond(), vis.entityCond()), "user")
	if err != nil {
		return nil, err
	}
	ids := anyStrings(vals)
	if len(ids) == 0 {
		return map[string]any{"users": []any{}}, nil
	}
	users, err := s.repo.Find(ctx, domain.KindUser, domain.FindQuery{Cond: inCond("id", ids), Include: []string{"id", "name"}})
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, map[string]any{"id": str(u, "id"), "name": str(u, "name")})
	}
	return map[string]any{"users": out}, nil
}
