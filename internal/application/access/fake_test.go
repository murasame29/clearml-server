package access

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

type fakeGrants struct {
	mu     sync.Mutex
	grants []Grant
	lists  int
}

func (f *fakeGrants) List(_ context.Context, company string) ([]Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	var out []Grant
	for _, g := range f.grants {
		if g.Company == company {
			out = append(out, g)
		}
	}
	return out, nil
}

func (f *fakeGrants) Find(ctx context.Context, company string, flt GrantFilter) ([]Grant, error) {
	all, _ := f.List(ctx, company)
	var out []Grant
	for _, g := range all {
		if len(flt.Projects) > 0 && !slices.Contains(flt.Projects, g.Project) {
			continue
		}
		if flt.Group != "" && !strings.EqualFold(flt.Group, g.Group) {
			continue
		}
		if flt.Level != None && flt.Level != g.Level {
			continue
		}
		out = append(out, g)
	}
	return out, nil
}

func (f *fakeGrants) GetMany(ctx context.Context, company string, ids []string) ([]Grant, error) {
	all, _ := f.List(ctx, company)
	var out []Grant
	for _, g := range all {
		if slices.Contains(ids, g.ID) {
			out = append(out, g)
		}
	}
	return out, nil
}

func (f *fakeGrants) Upsert(_ context.Context, g Grant) (Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.grants {
		old := &f.grants[i]
		if old.Company == g.Company && old.Project == g.Project && strings.EqualFold(old.Group, g.Group) {
			old.Level, old.LastModified = g.Level, g.LastModified
			return *old, nil
		}
	}
	f.grants = append(f.grants, g)
	return g, nil
}

func (f *fakeGrants) SetLevel(_ context.Context, company, id string, level Level) (Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.grants {
		if f.grants[i].Company == company && f.grants[i].ID == id {
			f.grants[i].Level = level
			return f.grants[i], nil
		}
	}
	return Grant{}, model.ErrNotFound
}

func (f *fakeGrants) Delete(_ context.Context, company string, ids []string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.grants)
	f.grants = slices.DeleteFunc(f.grants, func(g Grant) bool { return g.Company == company && slices.Contains(ids, g.ID) })
	return int64(before - len(f.grants)), nil
}

func (f *fakeGrants) RenameGroup(_ context.Context, company, from, to string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for i := range f.grants {
		if f.grants[i].Company == company && strings.EqualFold(f.grants[i].Group, from) {
			f.grants[i].Group = to
			n++
		}
	}
	return n, nil
}

// fakeProjects holds a tree as id -> parent; the empty parent is a root.
type fakeProjects struct{ parent map[string]string }

func (f fakeProjects) path(id string) []string {
	var rev []string
	for p := f.parent[id]; p != ""; p = f.parent[p] {
		rev = append(rev, p)
	}
	slices.Reverse(rev)
	return rev
}

func (f fakeProjects) Subtrees(_ context.Context, _ string, roots []string) ([]Node, error) {
	var out []Node
	for id := range f.parent {
		p := f.path(id)
		if slices.Contains(roots, id) || len(slices.DeleteFunc(slices.Clone(p), func(a string) bool { return !slices.Contains(roots, a) })) > 0 {
			out = append(out, Node{ID: id, Name: id, Path: p})
		}
	}
	return out, nil
}

func (f fakeProjects) Get(_ context.Context, _ string, ids []string) ([]Node, error) {
	var out []Node
	for _, id := range ids {
		if _, ok := f.parent[id]; ok {
			out = append(out, Node{ID: id, Name: id, Path: f.path(id)})
		}
	}
	return out, nil
}

type fakeGroups struct {
	users map[string][]string
	scim  []GroupInfo
}

func (f fakeGroups) UserGroups(_ context.Context, _, userID string) ([]string, error) {
	return f.users[userID], nil
}

func (f fakeGroups) SCIMGroups(context.Context, string) ([]GroupInfo, error) { return f.scim, nil }

const testCompany = "c1"

func user(id, role string) *model.Identity {
	return &model.Identity{UserID: id, CompanyID: testCompany, Role: role}
}

func grant(id, project, group string, lvl Level) Grant {
	return Grant{ID: id, Company: testCompany, Project: project, Group: group, Level: lvl, Created: time.Unix(1, 0)}
}
