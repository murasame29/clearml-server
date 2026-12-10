package organization

import (
	"context"
	"reflect"
	"testing"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/model"
)

// fixedPolicy denies fixed project sets.
type fixedPolicy struct {
	access.Disabled
	denied, listable []string
}

func (fixedPolicy) Enabled() bool { return true }

func (p fixedPolicy) DeniedProjects(context.Context, *model.Identity) ([]string, error) {
	return p.denied, nil
}

func (p fixedPolicy) ListableDenied(context.Context, *model.Identity) ([]string, error) {
	return p.listable, nil
}

// exerciseAll calls every organization endpoint that reads tasks, models or projects.
func exerciseAll(t *testing.T, s *Service) {
	t.Helper()
	call(t, s.handle(s.GetTags), map[string]any{})
	call(t, s.handle(s.GetEntitiesCount), map[string]any{"tasks": map[string]any{}, "active_users": []any{"u1"}, "projects": map[string]any{}})
	call(t, s.handle(s.PrepareDownloadForGetAll), prepareBody())
	call(t, s.handle(s.DownloadForGetAll), map[string]any{"prepare_id": "prep1"})
	call(t, s.handle(s.GetProjectWorkloads), map[string]any{"projects": []any{"p"}, "from_date": "2024-01-01", "to_date": "2024-01-02"})
}

func TestEndpointsPassDeniedProjects(t *testing.T) {
	repo := &fakeRepo{selected: []string{"p1"}}
	s, _ := newService(repo)
	s.Access = fixedPolicy{denied: []string{"p-denied"}, listable: []string{"p-hidden"}}
	exerciseAll(t, s)
	want := Denied{Projects: []string{"p-denied"}, Listable: []string{"p-hidden"}}
	for _, method := range []string{"Tags", "Count", "ProjectsWithSelectedChildren", "GetMany", "Workloads"} {
		if got, ok := repo.seen[method]; !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s received %+v (called %v), want %+v", method, got, ok, want)
		}
	}
}

func TestEndpointsPassNothingWhenDisabled(t *testing.T) {
	for name, policy := range map[string]access.Policy{"nil": nil, "disabled": access.Disabled{}} {
		repo := &fakeRepo{selected: []string{"p1"}}
		s, _ := newService(repo)
		s.Access = policy
		exerciseAll(t, s)
		for method, got := range repo.seen {
			if len(got.Projects) != 0 || len(got.Listable) != 0 {
				t.Errorf("%s: %s received %+v", name, method, got)
			}
		}
		if len(repo.seen) != 5 {
			t.Errorf("%s: expected all 5 repository methods to run, got %v", name, repo.seen)
		}
	}
}
