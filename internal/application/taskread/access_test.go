package taskread

import (
	"context"
	"reflect"
	"testing"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"github.com/clearml/clearml-server/internal/model"
)

type denyPolicy struct {
	access.Disabled
	denied []string
}

func (denyPolicy) Enabled() bool { return true }

func (p denyPolicy) DeniedProjects(context.Context, *model.Identity) ([]string, error) {
	return p.denied, nil
}

func accessCalls() []struct {
	name string
	ver  string
	data map[string]any
} {
	return []struct {
		name string
		ver  string
		data map[string]any
	}{
		{"tasks.get_by_id", "2.20", map[string]any{"task": "t1"}},
		{"tasks.get_by_id_ex", "2.20", map[string]any{"id": []any{"t1"}}},
		{"tasks.get_all_ex", "2.20", map[string]any{}},
		{"tasks.get_all", "2.20", map[string]any{}},
		{"tasks.get_types", "2.20", map[string]any{}},
		{"tasks.get_hyper_params", "2.20", map[string]any{"tasks": []any{"t1"}}},
		{"tasks.get_configurations", "2.20", map[string]any{"tasks": []any{"t1"}}},
		{"tasks.get_configuration_names", "2.20", map[string]any{"tasks": []any{"t1"}}},
	}
}

func newAccessRepo() *fakeRepo {
	return &fakeRepo{tasks: map[string]contract.Document{"t1": {"id": "t1"}}, order: []string{"t1"}}
}

func TestDeniedProjectsReachRepository(t *testing.T) {
	for _, tc := range accessCalls() {
		t.Run(tc.name, func(t *testing.T) {
			repo := newAccessRepo()
			reg := registry.New()
			if err := RegisterWithRepository(reg, nil, repo, WithAccess(denyPolicy{denied: []string{"p9"}})); err != nil {
				t.Fatal(err)
			}
			if resp := call(t, reg, tc.name, tc.ver, tc.data); resp.Code != 200 {
				t.Fatalf("response %d: %v", resp.Code, resp.Data)
			}
			got := repo.listReq.DeniedProjects
			if tc.name == "tasks.get_all" || tc.name == "tasks.get_all_ex" || tc.name == "tasks.get_by_id_ex" {
				if !reflect.DeepEqual(got, []string{"p9"}) {
					t.Fatalf("list denied = %v", got)
				}
				return
			}
			if len(repo.deniedSeen) == 0 || !reflect.DeepEqual(repo.deniedSeen[0], []string{"p9"}) {
				t.Fatalf("denied seen = %v", repo.deniedSeen)
			}
		})
	}
}

func TestDisabledAccessPassesNoDenied(t *testing.T) {
	for _, opt := range [][]Option{nil, {WithAccess(nil)}, {WithAccess(access.Disabled{})}} {
		for _, tc := range accessCalls() {
			repo := newAccessRepo()
			reg := registry.New()
			if err := RegisterWithRepository(reg, nil, repo, opt...); err != nil {
				t.Fatal(err)
			}
			call(t, reg, tc.name, tc.ver, tc.data)
			if len(repo.listReq.DeniedProjects) != 0 {
				t.Fatalf("%s: list denied = %v", tc.name, repo.listReq.DeniedProjects)
			}
			for _, d := range repo.deniedSeen {
				if len(d) != 0 {
					t.Fatalf("%s: denied = %v", tc.name, d)
				}
			}
		}
	}
}
