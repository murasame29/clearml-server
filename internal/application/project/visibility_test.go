package project

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

// fakePolicy hides the project "dx" from entity queries and "dl" from lists.
type fakePolicy struct {
	access.Disabled
	enabled bool
	calls   int
	err     error
}

func (p *fakePolicy) Enabled() bool { return p.enabled }

func (p *fakePolicy) DeniedProjects(context.Context, *model.Identity) ([]string, error) {
	p.calls++
	return []string{"dx"}, p.err
}

func (p *fakePolicy) ListableDenied(context.Context, *model.Identity) ([]string, error) {
	return []string{"dl"}, p.err
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEveryListPathReceivesDeniedProjects(t *testing.T) {
	policy := &fakePolicy{enabled: true}
	got := recordGolden(t, func(e *env) { e.svc.access = policy })
	if policy.calls == 0 {
		t.Fatal("the policy was never asked")
	}
	for _, entry := range got {
		calls, _ := entry["repository"].([]map[string]any)
		all := marshal(t, calls)
		name := entry["endpoint"].(string)
		if !strings.Contains(all, `"dx"`) && !strings.Contains(all, `"dl"`) {
			t.Errorf("%s %v: no denied project reaches the repository", name, entry["request"])
		}
		for _, c := range calls {
			k, _ := c["kind"].(domain.Kind)
			entity := k == domain.KindTask || k == domain.KindModel || (k == "" && c["call"] != "Find" && c["call"] != "Count" && c["call"] != "Distinct" && c["call"] != "ChildProjectStats")
			if entity && !strings.Contains(marshal(t, c), `"dx"`) {
				t.Errorf("%s %v: %v call without the denied entity projects: %s", name, entry["request"], c["call"], marshal(t, c))
			}
		}
	}
}

func TestDisabledPolicyChangesNothing(t *testing.T) {
	plain := marshal(t, recordGolden(t, nil))
	for name, p := range map[string]access.Policy{"disabled": access.Disabled{}, "off": &fakePolicy{}} {
		got := marshal(t, recordGolden(t, func(e *env) { e.svc.access = p }))
		if got != plain {
			t.Errorf("%s policy changed the repository calls", name)
		}
	}
}

func TestPolicyErrorFailsTheRequest(t *testing.T) {
	e := newEnv(t)
	e.svc.access = &fakePolicy{enabled: true, err: errors.New("boom")}
	if resp := e.call("projects.get_all", latest, map[string]any{}); resp.Code != 500 {
		t.Fatalf("got %d", resp.Code)
	}
}

func TestListHidesDeniedProjectsAndStats(t *testing.T) {
	e := newEnv(t)
	seedGolden(e)
	e.addEntity(domain.KindProject, map[string]any{"id": "dl", "company": "c1", "name": "hidden", "basename": "hidden", "path": []any{}, "system_tags": []any{}})
	e.addEntity(domain.KindTask, map[string]any{"id": "tx", "company": "c1", "project": "dx", "tags": []any{"secret"}, "user": "u9"})
	e.svc.access = &fakePolicy{enabled: true}

	ids := []string{}
	for _, p := range projectsOf(e.ok("projects.get_all", map[string]any{})) {
		ids = append(ids, str(p, "id"))
	}
	if !reflect.DeepEqual(ids, []string{"p1", "p2"}) {
		t.Fatalf("listed %v", ids)
	}
	tags := e.ok("projects.get_task_tags", map[string]any{})["tags"]
	if !reflect.DeepEqual(tags, []string{"a"}) {
		t.Fatalf("tags %v", tags)
	}
	users := e.ok("projects.get_user_names", map[string]any{})
	if got, _ := users["users"].([]any); len(got) != 0 {
		t.Fatalf("users %v", got)
	}
}

func TestFilteredResultsAreNotCached(t *testing.T) {
	e := newEnv(t)
	seedGolden(e)
	e.svc.access = &fakePolicy{enabled: true}
	e.ok("projects.get_task_tags", map[string]any{})
	if len(e.kv.lists) != 0 {
		t.Fatalf("filtered tags were cached: %v", e.kv.lists)
	}
	e.repo.lastUpdate, e.repo.hasLast = repoNow, true
	e.ok("projects.get_hyperparam_values", map[string]any{"section": "Args", "name": "lr"})
	if len(e.kv.vals) != 0 {
		t.Fatalf("filtered values were cached: %v", e.kv.vals)
	}
}
