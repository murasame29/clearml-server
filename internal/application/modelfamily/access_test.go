package modelfamily

import (
	"context"
	"reflect"
	"testing"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/model"
)

type denyPolicy struct {
	access.Disabled
	enabled bool
	denied  []string
}

func (p denyPolicy) Enabled() bool { return p.enabled }

func (p denyPolicy) DeniedProjects(context.Context, *model.Identity) ([]string, error) {
	return p.denied, nil
}

func TestListingsReceiveDeniedProjects(t *testing.T) {
	data := map[string]map[string]any{
		"models.get_all":        {},
		"models.get_all_ex":     {},
		"models.get_by_id":      {"model": "m1"},
		"models.get_by_id_ex":   {"id": []any{"m1"}},
		"models.get_by_task_id": {"task": "t1"},
	}
	for name, req := range data {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.addModel("m1", nil)
			h.addTask("t1", Doc{"models": map[string]any{"output": []any{map[string]any{"model": "m1"}}}})
			for _, tc := range []struct {
				name   string
				policy access.Policy
				want   []string
			}{
				{"enabled", denyPolicy{enabled: true, denied: []string{"p1", "p2"}}, []string{"p1", "p2"}},
				{"disabled policy is not called", denyPolicy{denied: []string{"p1"}}, nil},
				{"nil policy", nil, nil},
			} {
				h.svc.Access = tc.policy
				h.f.listCalls = nil
				version := "2.20"
				if name == "models.get_by_task_id" {
					version = "2.13"
				}
				h.ok(name, version, cloneReq(req))
				if len(h.f.listCalls) != 1 {
					t.Fatalf("%s: %d list calls", tc.name, len(h.f.listCalls))
				}
				if got := h.f.listCalls[0].DeniedProjects; !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("%s: denied = %v, want %v", tc.name, got, tc.want)
				}
			}
		})
	}
}

func cloneReq(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func TestFrameworksReceiveDeniedProjects(t *testing.T) {
	h := newHarness(t)
	h.svc.Access = denyPolicy{enabled: true, denied: []string{"p9"}}
	h.ok("models.get_frameworks", "2.20", map[string]any{})
	if !reflect.DeepEqual(h.f.frameworksDenied, []string{"p9"}) {
		t.Fatalf("denied = %v", h.f.frameworksDenied)
	}
	h.svc.Access = nil
	h.ok("models.get_frameworks", "2.20", map[string]any{})
	if h.f.frameworksDenied != nil {
		t.Fatalf("denied = %v", h.f.frameworksDenied)
	}
}
