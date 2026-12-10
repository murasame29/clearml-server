package access

import (
	"context"
	"slices"
	"testing"
	"time"
)

// Tree: P; A > A1 > A2; B; C > C1.
func testTree() fakeProjects {
	return fakeProjects{parent: map[string]string{"P": "", "A": "", "A1": "A", "A2": "A1", "B": "", "C": "", "C1": "C"}}
}

func newEngine(grants []Grant, users map[string][]string) (*Engine, *fakeGrants) {
	g := &fakeGrants{grants: grants}
	return &Engine{Grants: g, Projects: testTree(), Groups: fakeGroups{users: users}}, g
}

func TestEngineLevels(t *testing.T) {
	e, _ := newEngine(
		[]Grant{grant("1", "A", "Team-X", View), grant("2", "A1", "team-x", Edit), grant("3", "B", "team-y", Manage)},
		map[string][]string{"x": {"TEAM-X"}, "xy": {"team-x", "team-y"}, "none": nil},
	)
	ctx := context.Background()
	cases := []struct {
		user, project string
		want          Level
	}{
		{"x", "A", View}, {"x", "A1", Edit}, {"x", "A2", Edit}, {"x", "B", None},
		{"x", "P", Manage}, {"x", "C1", Manage}, {"xy", "B", Manage}, {"xy", "A2", Edit},
		{"none", "A", None}, {"none", "A2", None}, {"none", "P", Manage}, {"x", "missing", Manage},
	}
	for _, c := range cases {
		got, err := e.Level(ctx, user(c.user, "user"), c.project)
		if err != nil || got != c.want {
			t.Errorf("Level(%s,%s) = %v, %v; want %v", c.user, c.project, got, err, c.want)
		}
	}
}

func TestEngineRoles(t *testing.T) {
	e, _ := newEngine([]Grant{grant("1", "A", "g", Manage)}, map[string][]string{"u": {"g"}})
	ctx := context.Background()
	if l, _ := e.Level(ctx, user("u", "guest"), "A1"); l != View {
		t.Errorf("guest level = %v, want view", l)
	}
	if l, _ := e.Level(ctx, user("someone", "admin"), "A1"); l != Manage {
		t.Errorf("admin level = %v, want manage", l)
	}
	if d, _ := e.DeniedProjects(ctx, user("someone", "root")); d != nil {
		t.Errorf("root denied = %v, want nil", d)
	}
	if _, all, _ := e.Manageable(ctx, user("someone", "admin")); !all {
		t.Error("admin must manage everything")
	}
	if p, all, _ := e.Manageable(ctx, user("u", "guest")); all || len(p) != 0 {
		t.Errorf("guest manageable = %v %v, want none", p, all)
	}
}

func TestEngineDeniedAndListable(t *testing.T) {
	e, _ := newEngine(
		[]Grant{grant("1", "A", "y", View), grant("2", "A2", "x", View), grant("3", "B", "y", View)},
		map[string][]string{"x": {"x"}},
	)
	ctx := context.Background()
	denied, _ := e.DeniedProjects(ctx, user("x", "user"))
	if want := []string{"A", "A1", "B"}; !slices.Equal(denied, want) {
		t.Errorf("denied = %v, want %v", denied, want)
	}
	listable, _ := e.ListableDenied(ctx, user("x", "user"))
	if want := []string{"B"}; !slices.Equal(listable, want) {
		t.Errorf("listable = %v, want %v", listable, want)
	}
	if l, _ := e.Level(ctx, user("x", "user"), "A1"); l != None {
		t.Errorf("A1 = %v, want none", l)
	}
}

func TestEngineNoGrantsNoRestriction(t *testing.T) {
	e, _ := newEngine(nil, nil)
	ctx := context.Background()
	if d, _ := e.DeniedProjects(ctx, user("u", "user")); d != nil {
		t.Errorf("denied = %v, want nil", d)
	}
	if l, _ := e.Level(ctx, user("u", "user"), "A"); l != Manage {
		t.Errorf("level = %v, want manage", l)
	}
}

func TestEngineCacheAndInvalidate(t *testing.T) {
	now := time.Unix(100, 0)
	e, g := newEngine([]Grant{grant("1", "A", "g", View)}, map[string][]string{"u": {"g"}})
	e.TTL, e.Now = 5*time.Second, func() time.Time { return now }
	ctx := context.Background()
	u := user("u", "user")
	if l, _ := e.Level(ctx, u, "A"); l != View {
		t.Fatalf("level = %v", l)
	}
	g.grants[0].Level = Edit
	if l, _ := e.Level(ctx, u, "A"); l != View || g.lists != 1 {
		t.Errorf("cached level = %v lists=%d, want view and 1", l, g.lists)
	}
	e.Invalidate(testCompany)
	if l, _ := e.Level(ctx, u, "A"); l != Edit {
		t.Errorf("after invalidate level = %v, want edit", l)
	}
	g.grants[0].Level = Manage
	now = now.Add(6 * time.Second)
	if l, _ := e.Level(ctx, u, "A"); l != Manage {
		t.Errorf("after ttl level = %v, want manage", l)
	}
}

func TestEngineRenameGroup(t *testing.T) {
	e, g := newEngine([]Grant{grant("1", "A", "old", View)}, map[string][]string{"u": {"new"}})
	e.TTL = time.Minute
	ctx := context.Background()
	if l, _ := e.Level(ctx, user("u", "user"), "A"); l != None {
		t.Fatalf("before rename level = %v", l)
	}
	if err := e.RenameGroup(ctx, testCompany, "old", "new"); err != nil {
		t.Fatal(err)
	}
	if l, _ := e.Level(ctx, user("u", "user"), "A"); l != View || g.grants[0].Group != "new" {
		t.Errorf("after rename level = %v group=%s", l, g.grants[0].Group)
	}
}
