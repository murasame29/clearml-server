package access

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

const (
	maxGroupName = 255
	maxBatch     = 1000
)

var errNoPermission = apierr.NoWritePermission

// Service implements access_rules.* and user_groups.*.
type Service struct {
	Engine   *Engine
	Grants   GrantStore
	Projects ProjectSource
	Groups   GroupSource
	// ConfiguredGroups lists group names the configuration maps to the company; it may be nil.
	ConfiguredGroups func(company string) []string
	Logger           *slog.Logger
	Now              func() time.Time
	NewID            func() string
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) newID() string {
	if s.NewID != nil {
		return s.NewID()
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Service) audit(actor *model.Identity, action string, before, after *Grant) {
	if s.Logger == nil {
		return
	}
	g := after
	if g == nil {
		g = before
	}
	attrs := []any{"event", "access_rules." + action, "actor", actor.UserID, "company", actor.CompanyID, "project", g.Project, "group", g.Group}
	if before != nil {
		attrs = append(attrs, "before", before.Level.String())
	}
	if after != nil {
		attrs = append(attrs, "after", after.Level.String())
	}
	s.Logger.Info("access rule changed", attrs...)
}

// canManage allows admins on every project and others only where a grant gives them Manage.
// A project that no grant covers is administered by admins only, so a user cannot lock a project to themselves.
func (s *Service) canManage(ctx context.Context, id *model.Identity, project string) (bool, error) {
	if IsAdmin(id.Role) {
		return true, nil
	}
	restricted, err := s.Engine.Restricted(ctx, id.CompanyID, project)
	if err != nil || !restricted {
		return false, err
	}
	lvl, err := s.Engine.Level(ctx, id, project)
	return lvl == Manage, err
}

func (s *Service) requireManage(ctx context.Context, id *model.Identity, project string) error {
	ok, err := s.canManage(ctx, id, project)
	if err != nil {
		return err
	}
	if !ok {
		return errNoPermission.New("manage permission on the project is required", "project", project)
	}
	return nil
}

func strList(data map[string]any, key string) ([]string, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return nil, nil
	}
	items, ok := v.([]any)
	if !ok {
		return nil, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a list of strings", key))
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		str, ok := it.(string)
		if !ok {
			return nil, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a list of strings", key))
		}
		out = append(out, str)
	}
	if len(out) > maxBatch {
		return nil, apierr.ValidationError.New(fmt.Sprintf("Field '%s' has too many items (max %d)", key, maxBatch))
	}
	return out, nil
}

func strField(data map[string]any, key string) (string, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return "", nil
	}
	str, ok := v.(string)
	if !ok {
		return "", apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a string", key))
	}
	return strings.TrimSpace(str), nil
}

// projectFilter reads `project` as one id or a list of ids; empty means no filter.
func projectFilter(data map[string]any) ([]string, error) {
	switch v := data["project"].(type) {
	case nil:
		return nil, nil
	case string:
		if p := strings.TrimSpace(v); p != "" {
			return []string{p}, nil
		}
		return nil, nil
	case []any:
		list, err := strList(data, "project")
		if err != nil {
			return nil, err
		}
		return list, nil
	}
	return nil, apierr.ValidationError.New("Field 'project' should be a string or a list of strings")
}

func levelField(data map[string]any, required bool) (Level, error) {
	raw, err := strField(data, "level")
	if err != nil {
		return None, err
	}
	if raw == "" {
		if required {
			return None, apierr.ValidationError.New("Field 'level' is required")
		}
		return None, nil
	}
	lvl, ok := ParseLevel(raw)
	if !ok {
		return None, apierr.ValidationError.New("Field 'level' should be one of view, edit, manage")
	}
	return lvl, nil
}

func normalizeGroups(groups []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		g = strings.TrimSpace(g)
		if g == "" || len(g) > maxGroupName {
			return nil, apierr.ValidationError.New("group names must be 1 to 255 characters")
		}
		if lc := strings.ToLower(g); !seen[lc] {
			seen[lc] = true
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return nil, apierr.ValidationError.New("Field 'groups' is required")
	}
	return out, nil
}

func ruleView(g Grant) map[string]any {
	return map[string]any{
		"id": g.ID, "project": g.Project, "group": g.Group, "level": g.Level.String(),
		"created": g.Created, "created_by": g.CreatedBy, "last_modified": g.LastModified,
	}
}

// Create implements access_rules.create.
func (s *Service) Create(ctx context.Context, id *model.Identity, data map[string]any) (map[string]any, error) {
	project, err := strField(data, "project")
	if err != nil {
		return nil, err
	}
	if project == "" {
		return nil, apierr.ValidationError.New("Field 'project' is required")
	}
	groups, err := strList(data, "groups")
	if err != nil {
		return nil, err
	}
	if groups, err = normalizeGroups(groups); err != nil {
		return nil, err
	}
	level, err := levelField(data, true)
	if err != nil {
		return nil, err
	}
	nodes, err := s.Projects.Get(ctx, id.CompanyID, []string{project})
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, apierr.InvalidProjectID.New("", "id", project)
	}
	if err := s.requireManage(ctx, id, project); err != nil {
		return nil, err
	}
	before, err := s.Grants.Find(ctx, id.CompanyID, GrantFilter{Projects: []string{project}})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(groups))
	for _, name := range groups {
		prev := findGrant(before, name)
		stored, err := s.Grants.Upsert(ctx, Grant{
			ID: s.newID(), Company: id.CompanyID, Project: project, Group: name, Level: level,
			Created: s.now(), CreatedBy: id.UserID, LastModified: s.now(),
		})
		if err != nil {
			return nil, err
		}
		s.audit(id, "create", prev, &stored)
		ids = append(ids, stored.ID)
	}
	s.Engine.Invalidate(id.CompanyID)
	return map[string]any{"ids": ids}, nil
}

func findGrant(grants []Grant, group string) *Grant {
	for i := range grants {
		if strings.EqualFold(grants[i].Group, group) {
			g := grants[i]
			return &g
		}
	}
	return nil
}

// GetAll implements access_rules.get_all. Callers see the rules of the projects they manage.
func (s *Service) GetAll(ctx context.Context, id *model.Identity, data map[string]any) (map[string]any, error) {
	f := GrantFilter{}
	projects, err := projectFilter(data)
	if err != nil {
		return nil, err
	}
	f.Projects = projects
	if f.Group, err = strField(data, "group"); err != nil {
		return nil, err
	}
	if f.Level, err = levelField(data, false); err != nil {
		return nil, err
	}
	grants, err := s.Grants.Find(ctx, id.CompanyID, f)
	if err != nil {
		return nil, err
	}
	manageable, all, err := s.Engine.Manageable(ctx, id)
	if err != nil {
		return nil, err
	}
	if !all {
		grants = slices.DeleteFunc(grants, func(g Grant) bool { return !slices.Contains(manageable, g.Project) })
	}
	sort.SliceStable(grants, func(i, j int) bool {
		if grants[i].Project != grants[j].Project {
			return grants[i].Project < grants[j].Project
		}
		return strings.ToLower(grants[i].Group) < strings.ToLower(grants[j].Group)
	})
	rules := make([]map[string]any, 0, len(grants))
	ids := make([]string, 0, len(grants))
	for _, g := range grants {
		rules = append(rules, ruleView(g))
		if !slices.Contains(ids, g.Project) {
			ids = append(ids, g.Project)
		}
	}
	nodes, err := s.Projects.Get(ctx, id.CompanyID, ids)
	if err != nil {
		return nil, err
	}
	names := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		names = append(names, map[string]any{"id": n.ID, "name": n.Name})
	}
	return map[string]any{"rules": rules, "projects": names, "total": len(rules)}, nil
}

// Update implements access_rules.update.
func (s *Service) Update(ctx context.Context, id *model.Identity, data map[string]any) (map[string]any, error) {
	ruleID, err := strField(data, "id")
	if err != nil {
		return nil, err
	}
	if ruleID == "" {
		return nil, apierr.ValidationError.New("Field 'id' is required")
	}
	level, err := levelField(data, true)
	if err != nil {
		return nil, err
	}
	found, err := s.Grants.GetMany(ctx, id.CompanyID, []string{ruleID})
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, apierr.ValidationError.New("access rule not found", "id", ruleID)
	}
	if err := s.requireManage(ctx, id, found[0].Project); err != nil {
		return nil, err
	}
	updated, err := s.Grants.SetLevel(ctx, id.CompanyID, ruleID, level)
	if err != nil {
		return nil, err
	}
	s.audit(id, "update", &found[0], &updated)
	s.Engine.Invalidate(id.CompanyID)
	return map[string]any{"updated": 1, "rule": ruleView(updated)}, nil
}

// Delete implements access_rules.delete.
func (s *Service) Delete(ctx context.Context, id *model.Identity, data map[string]any) (map[string]any, error) {
	ids, err := strList(data, "ids")
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, apierr.ValidationError.New("Field 'ids' is required")
	}
	found, err := s.Grants.GetMany(ctx, id.CompanyID, ids)
	if err != nil {
		return nil, err
	}
	for _, g := range found {
		if err := s.requireManage(ctx, id, g.Project); err != nil {
			return nil, err
		}
	}
	n, err := s.Grants.Delete(ctx, id.CompanyID, ids)
	if err != nil {
		return nil, err
	}
	for i := range found {
		s.audit(id, "delete", &found[i], nil)
	}
	s.Engine.Invalidate(id.CompanyID)
	return map[string]any{"deleted": n}, nil
}

// GetMyAccess implements access_rules.get_my_access.
func (s *Service) GetMyAccess(ctx context.Context, id *model.Identity, data map[string]any) (map[string]any, error) {
	projects, err := strList(data, "projects")
	if err != nil {
		return nil, err
	}
	access := make(map[string]string, len(projects))
	for _, p := range projects {
		lvl, err := s.Engine.Level(ctx, id, p)
		if err != nil {
			return nil, err
		}
		access[p] = lvl.String()
	}
	return map[string]any{"access": access}, nil
}

// userGroupSources orders sources by precedence: the first one is reported as the group's source.
var userGroupSources = []string{"scim", "config", "grant"}

// GetAllGroups implements user_groups.get_all. Admins and users who manage a project may call it.
func (s *Service) GetAllGroups(ctx context.Context, id *model.Identity, _ map[string]any) (map[string]any, error) {
	projects, all, err := s.Engine.Manageable(ctx, id)
	if err != nil {
		return nil, err
	}
	if !all && len(projects) == 0 {
		return nil, errNoPermission.New("manage permission on a project is required")
	}
	type group struct {
		name    string
		sources map[string]bool
		members *int
	}
	byName := map[string]*group{}
	add := func(name, source string) *group {
		lc := strings.ToLower(name)
		g := byName[lc]
		if g == nil {
			g = &group{name: name, sources: map[string]bool{}}
			byName[lc] = g
		}
		g.sources[source] = true
		return g
	}
	scimGroups, err := s.Groups.SCIMGroups(ctx, id.CompanyID)
	if err != nil {
		return nil, err
	}
	for _, g := range scimGroups {
		n := g.Members
		add(g.Name, "scim").members = &n
	}
	if s.ConfiguredGroups != nil {
		for _, name := range s.ConfiguredGroups(id.CompanyID) {
			add(name, "config")
		}
	}
	grants, err := s.Grants.List(ctx, id.CompanyID)
	if err != nil {
		return nil, err
	}
	for _, g := range grants {
		add(g.Group, "grant")
	}
	keys := make([]string, 0, len(byName))
	for k := range byName {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		g := byName[k]
		var sources []string
		for _, src := range userGroupSources {
			if g.sources[src] {
				sources = append(sources, src)
			}
		}
		item := map[string]any{"name": g.name, "source": sources[0], "sources": sources}
		if g.members != nil {
			item["members"] = *g.members
		}
		out = append(out, item)
	}
	return map[string]any{"groups": out}, nil
}
