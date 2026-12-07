package access

import (
	"context"
	"testing"

	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

func newService(grants []Grant, users map[string][]string) (*Service, *fakeGrants) {
	e, g := newEngine(grants, users)
	n := 0
	return &Service{
		Engine: e, Grants: g, Projects: testTree(), Groups: fakeGroups{users: users, scim: []GroupInfo{{Name: "Scim-G", Members: 3}}},
		ConfiguredGroups: func(string) []string { return []string{"cfg-g"} },
		NewID:            func() string { n++; return string(rune('a' + n)) },
	}, g
}

func TestCreateRequiresAdminOnUnrestrictedProject(t *testing.T) {
	s, g := newService(nil, map[string][]string{"u": {"team"}})
	ctx := context.Background()
	body := map[string]any{"project": "A", "groups": []any{"team", "TEAM"}, "level": "edit"}
	if _, err := s.Create(ctx, user("u", "user"), body); !apierr.NoWritePermission.Is(err) {
		t.Fatalf("user on unrestricted project: err = %v, want forbidden", err)
	}
	out, err := s.Create(ctx, user("admin", "admin"), body)
	if err != nil {
		t.Fatal(err)
	}
	if ids := out["ids"].([]string); len(ids) != 1 || len(g.grants) != 1 || g.grants[0].CreatedBy != "admin" {
		t.Fatalf("ids = %v grants = %+v", ids, g.grants)
	}
	// Now A is restricted and the team has only edit, so it still cannot manage.
	if _, err := s.Create(ctx, user("u", "user"), map[string]any{"project": "A1", "groups": []any{"x"}, "level": "view"}); !apierr.NoWritePermission.Is(err) {
		t.Fatalf("edit holder: err = %v, want forbidden", err)
	}
}

func TestManageHolderCanDelegate(t *testing.T) {
	s, g := newService([]Grant{grant("m", "A", "owners", Manage)}, map[string][]string{"o": {"owners"}})
	ctx := context.Background()
	out, err := s.Create(ctx, user("o", "user"), map[string]any{"project": "A2", "groups": []any{"dev"}, "level": "edit"})
	if err != nil {
		t.Fatal(err)
	}
	id := out["ids"].([]string)[0]
	if _, err := s.Update(ctx, user("o", "user"), map[string]any{"id": id, "level": "view"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := g.GetMany(ctx, testCompany, []string{id}); got[0].Level != View {
		t.Errorf("level = %v, want view", got[0].Level)
	}
	if _, err := s.Delete(ctx, user("o", "user"), map[string]any{"ids": []any{id}}); err != nil {
		t.Fatal(err)
	}
	if len(g.grants) != 1 {
		t.Errorf("grants left = %d, want 1", len(g.grants))
	}
}

func TestCreateValidation(t *testing.T) {
	s, _ := newService(nil, nil)
	ctx := context.Background()
	admin := user("a", "admin")
	for name, body := range map[string]map[string]any{
		"no project":    {"groups": []any{"g"}, "level": "view"},
		"no groups":     {"project": "A", "level": "view"},
		"empty group":   {"project": "A", "groups": []any{" "}, "level": "view"},
		"bad level":     {"project": "A", "groups": []any{"g"}, "level": "owner"},
		"none level":    {"project": "A", "groups": []any{"g"}, "level": "none"},
		"missing level": {"project": "A", "groups": []any{"g"}},
		"bad groups":    {"project": "A", "groups": "g", "level": "view"},
	} {
		if _, err := s.Create(ctx, admin, body); !apierr.ValidationError.Is(err) {
			t.Errorf("%s: err = %v, want validation error", name, err)
		}
	}
	if _, err := s.Create(ctx, admin, map[string]any{"project": "nope", "groups": []any{"g"}, "level": "view"}); !apierr.InvalidProjectID.Is(err) {
		t.Errorf("unknown project: err = %v", err)
	}
}

func TestGetAllShowsOnlyManagedProjects(t *testing.T) {
	s, _ := newService(
		[]Grant{grant("1", "A", "owners", Manage), grant("2", "B", "owners", View), grant("3", "B", "x", Edit)},
		map[string][]string{"o": {"owners"}},
	)
	ctx := context.Background()
	out, err := s.GetAll(ctx, user("o", "user"), map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if rules := out["rules"].([]map[string]any); len(rules) != 1 || rules[0]["project"] != "A" || rules[0]["level"] != "manage" {
		t.Errorf("rules = %v", rules)
	}
	all, _ := s.GetAll(ctx, user("a", "admin"), map[string]any{"project": "B"})
	if all["total"] != 2 {
		t.Errorf("admin total = %v, want 2", all["total"])
	}
}

func TestGetAllProjectAcceptsListOrString(t *testing.T) {
	s, _ := newService(
		[]Grant{grant("1", "A", "g", View), grant("2", "B", "g", View), grant("3", "C", "g", View)},
		nil,
	)
	ctx := context.Background()
	admin := user("a", "admin")
	for name, project := range map[string]any{"list": []any{"A", "B"}, "string": "A", "none": nil} {
		out, err := s.GetAll(ctx, admin, map[string]any{"project": project})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := map[string]int{"list": 2, "string": 1, "none": 3}[name]
		if out["total"] != want {
			t.Errorf("%s: total = %v, want %d", name, out["total"], want)
		}
	}
	if _, err := s.GetAll(ctx, admin, map[string]any{"project": 5}); !apierr.ValidationError.Is(err) {
		t.Errorf("number: err = %v", err)
	}
}

func TestGetMyAccess(t *testing.T) {
	s, _ := newService([]Grant{grant("1", "A", "g", Edit)}, map[string][]string{"u": {"g"}})
	out, err := s.GetMyAccess(context.Background(), user("u", "user"), map[string]any{"projects": []any{"A1", "B", "P"}})
	if err != nil {
		t.Fatal(err)
	}
	got := out["access"].(map[string]string)
	if got["A1"] != "edit" || got["B"] != "manage" || got["P"] != "manage" {
		t.Errorf("access = %v", got)
	}
}

func TestGetAllGroupsMergesSources(t *testing.T) {
	s, _ := newService([]Grant{grant("1", "A", "scim-g", Manage), grant("2", "A", "Only-Grant", View)}, map[string][]string{"o": {"scim-g"}})
	ctx := context.Background()
	if _, err := s.GetAllGroups(ctx, user("nobody", "user"), nil); !apierr.NoWritePermission.Is(err) {
		t.Fatalf("user without manage: err = %v", err)
	}
	out, err := s.GetAllGroups(ctx, user("o", "user"), nil)
	if err != nil {
		t.Fatal(err)
	}
	groups := out["groups"].([]map[string]any)
	byName := map[string]map[string]any{}
	for _, g := range groups {
		byName[g["name"].(string)] = g
	}
	if len(groups) != 3 || byName["Scim-G"]["source"] != "scim" || byName["Scim-G"]["members"] != 3 ||
		byName["cfg-g"]["source"] != "config" || byName["Only-Grant"]["source"] != "grant" {
		t.Errorf("groups = %v", groups)
	}
}

func TestRegisterOnlyAccessEndpoints(t *testing.T) {
	reg := &recorder{}
	if err := (&Service{}).Register(reg); err != nil {
		t.Fatal(err)
	}
	want := []string{"access_rules.create", "access_rules.get_all", "access_rules.update", "access_rules.delete", "access_rules.get_my_access", "user_groups.get_all"}
	if len(reg.names) != len(want) {
		t.Fatalf("registered %v", reg.names)
	}
	for i, n := range want {
		if reg.names[i] != n {
			t.Errorf("endpoint %d = %s, want %s", i, reg.names[i], n)
		}
	}
}

type recorder struct{ names []string }

func (r *recorder) Register(e model.Endpoint) error { r.names = append(r.names, e.Name); return nil }
func (r *recorder) Resolve(string, model.Version) (model.Endpoint, bool) {
	return model.Endpoint{}, false
}
func (r *recorder) List() []model.Endpoint { return nil }
