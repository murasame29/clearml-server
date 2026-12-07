package project

import (
	"context"
	"errors"
	"maps"
	"strings"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

// getByID returns a company (or public when allowed) project, or nil when missing.
func (s *Service) getByID(ctx context.Context, company, id string, includePublic bool, include ...string) (domain.Doc, error) {
	docs, err := s.repo.Find(ctx, domain.KindProject, domain.FindQuery{
		Cond:    domain.AndOf(eqCond("id", id), companyCond(company, includePublic)),
		Limit:   1,
		Include: include,
	})
	if err != nil || len(docs) == 0 {
		return nil, err
	}
	return docs[0], nil
}

// getForWriting returns a project the company may modify; public projects are refused.
func (s *Service) getForWriting(ctx context.Context, company, id string, include ...string) (domain.Doc, error) {
	doc, err := s.getByID(ctx, company, id, true, include...)
	if err != nil || doc == nil {
		return nil, err
	}
	if str(doc, "company") == "" {
		return nil, errNoWritePermission(str(doc, "id"))
	}
	return doc, nil
}

var errSubprojects = []string{"id", "name", "path"}

// writableProjectByName finds a project by name; public name clashes are refused.
func (s *Service) writableProjectByName(ctx context.Context, company, name string) (domain.Doc, error) {
	docs, err := s.repo.Find(ctx, domain.KindProject, domain.FindQuery{
		Cond: domain.AndOf(inCond("company", []string{company, ""}), eqCond("name", name)),
	})
	if err != nil || len(docs) == 0 {
		return nil, err
	}
	for _, d := range docs {
		if str(d, "company") == company {
			return d, nil
		}
	}
	return nil, errPublicProjectExists(name)
}

// ensureProject returns the named project creating it and the missing parents when needed.
func (s *Service) ensureProject(ctx context.Context, company, user, name string, creation map[string]any) (domain.Doc, error) {
	name, location, aerr := validateProjectName(name, false)
	if aerr != nil {
		return nil, aerr
	}
	if name == "" {
		return nil, nil
	}
	existing, err := s.writableProjectByName(ctx, company, name)
	if err != nil || existing != nil {
		return existing, err
	}
	base, aerr := basenameOf(name)
	if aerr != nil {
		return nil, aerr
	}
	doc := s.newProjectDoc(company, user, name, base)
	if creation == nil {
		doc["description"] = ""
	} else {
		maps.Copy(doc, creation)
	}
	parent, err := s.ensureProject(ctx, company, user, location, creation)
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
	return doc, nil
}

func (s *Service) newProjectDoc(company, user, name, basename string) domain.Doc {
	return domain.Doc{
		"id":          s.newID(),
		"user":        user,
		"company":     company,
		"name":        name,
		"basename":    basename,
		"tags":        []any{},
		"system_tags": []any{},
		"featured":    9999,
		"path":        []any{},
	}
}

func (s *Service) setLastUpdate(ctx context.Context, doc domain.Doc) (int64, error) {
	return s.updateProject(ctx, str(doc, "id"), domain.Update{Now: []string{"last_update"}})
}

func (s *Service) updateProject(ctx context.Context, id string, upd domain.Update) (int64, error) {
	n, err := s.repo.Update(ctx, domain.KindProject, eqCond("id", id), upd)
	if errors.Is(err, domain.ErrDuplicate) {
		return 0, newErr(bad, 801, "value combination already exists (unique field already contains this value)", "name", upd.Set["name"])
	}
	return n, err
}

// saveUnderParent stores the project under the parent (or top level) after checking the location.
func (s *Service) saveUnderParent(ctx context.Context, doc, parent domain.Doc, insert bool) error {
	name := str(doc, "name")
	location := ""
	if i := strings.LastIndex(name, nameSeparator); i >= 0 {
		location = name[:i]
	}
	if parent == nil {
		if location != "" {
			return errors.New("Project location " + location + " does not match empty parent name")
		}
		delete(doc, "parent")
		doc["path"] = []any{}
	} else {
		if location != str(parent, "name") {
			return errors.New("Project location " + location + " does not match parent name " + str(parent, "name"))
		}
		doc["parent"] = str(parent, "id")
		doc["path"] = toAny(append(append([]string(nil), strs(parent, "path")...), str(parent, "id")))
	}
	if insert {
		err := s.repo.Insert(ctx, domain.KindProject, doc)
		if errors.Is(err, domain.ErrDuplicate) {
			return newErr(bad, 801, "value combination already exists (unique field already contains this value)", "name", name)
		}
		return err
	}
	upd := domain.Update{Set: map[string]any{"name": name, "path": doc["path"]}, Now: []string{"last_update"}}
	if parent == nil {
		upd.Unset = []string{"parent"}
	} else {
		upd.Set["parent"] = doc["parent"]
	}
	_, err := s.updateProject(ctx, str(doc, "id"), upd)
	return err
}

// subProjects returns all-level children per parent id.
func (s *Service) subProjects(ctx context.Context, ids []string, searchHidden bool, allowed []string, include ...string) (map[string][]domain.Doc, error) {
	return s.subProjectsExcluding(ctx, ids, searchHidden, allowed, nil, include...)
}

// subProjectsExcluding is subProjects without the projects listed in excluded.
func (s *Service) subProjectsExcluding(ctx context.Context, ids []string, searchHidden bool, allowed, excluded []string, include ...string) (map[string][]domain.Doc, error) {
	out := make(map[string][]domain.Doc, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	conds := []domain.Cond{inCond("path", ids)}
	if !searchHidden {
		conds = append(conds, ninCond("system_tags", "hidden"))
	}
	if len(allowed) > 0 {
		conds = append(conds, inCond("id", allowed))
	}
	if len(excluded) > 0 {
		conds = append(conds, ninCondOf("id", excluded))
	}
	if len(include) == 0 {
		include = []string{"id"}
	}
	inc := append(append([]string(nil), include...), "path")
	if contains(include, "path") {
		inc = append([]string(nil), include...)
	}
	docs, err := s.repo.Find(ctx, domain.KindProject, domain.FindQuery{Cond: domain.AndOf(conds...), Include: inc})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = nil
		for _, d := range docs {
			if contains(strs(d, "path"), id) {
				out[id] = append(out[id], d)
			}
		}
	}
	return out, nil
}

// idsWithChildren returns the ids together with the ids of all their sub projects.
func (s *Service) idsWithChildren(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return ids, nil
	}
	children, err := s.repo.Distinct(ctx, domain.KindProject, inCond("path", ids), "id")
	if err != nil {
		return nil, err
	}
	all := append([]string(nil), ids...)
	for _, c := range children {
		if id, ok := c.(string); ok {
			all = append(all, id)
		}
	}
	return uniqueStrings(all), nil
}

// idsWithParents returns the ids together with all their parent project ids.
func (s *Service) idsWithParents(ctx context.Context, ids []string) ([]string, error) {
	docs, err := s.repo.Find(ctx, domain.KindProject, domain.FindQuery{Cond: inCond("id", ids), Include: []string{"id", "path"}})
	if err != nil {
		return nil, err
	}
	var all []string
	for _, d := range docs {
		all = append(all, str(d, "id"))
		all = append(all, strs(d, "path")...)
	}
	return uniqueStrings(all), nil
}

func uniqueStrings(items []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, i := range items {
		if !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	return out
}

// updateSubprojectNames rewrites child names (and optionally paths) after the base project changed.
func (s *Service) updateSubprojectNames(ctx context.Context, project domain.Doc, children []domain.Doc, oldName string, updatePath bool, oldPath []string) (int64, error) {
	var updated int64
	oldParts := len(strings.Split(oldName, nameSeparator))
	for _, child := range children {
		parts := strings.Split(str(child, "name"), nameSeparator)
		suffix := ""
		if len(parts) > oldParts {
			suffix = strings.Join(parts[oldParts:], nameSeparator)
		}
		set := map[string]any{"name": str(project, "name") + nameSeparator + suffix}
		if updatePath {
			path := append([]string(nil), strs(project, "path")...)
			childPath := strs(child, "path")
			if len(childPath) > len(oldPath) {
				path = append(path, childPath[len(oldPath):]...)
			}
			set["path"] = toAny(path)
		}
		n, err := s.updateProject(ctx, str(child, "id"), domain.Update{Set: set, Now: []string{"last_update"}})
		if err != nil {
			return updated, err
		}
		updated += n
	}
	return updated, nil
}

// repositionProjectWithChildren moves the project under a new parent and returns the moved count.
func (s *Service) repositionProjectWithChildren(ctx context.Context, project domain.Doc, children []domain.Doc, parent domain.Doc) (int64, error) {
	newLocation := ""
	if parent != nil {
		newLocation = str(parent, "name")
	}
	oldName := str(project, "name")
	oldPath := strs(project, "path")
	parts := strings.Split(oldName, nameSeparator)
	last := parts[len(parts)-1]
	if newLocation != "" {
		project["name"] = newLocation + nameSeparator + last
	} else {
		project["name"] = last
	}
	if err := s.saveUnderParent(ctx, project, parent, false); err != nil {
		return 0, err
	}
	n, err := s.updateSubprojectNames(ctx, project, children, oldName, true, oldPath)
	return 1 + n, err
}
