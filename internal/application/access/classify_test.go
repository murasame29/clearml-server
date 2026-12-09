package access

import (
	"encoding/json"
	"os"
	"sort"
	"testing"

	"github.com/clearml/clearml-server/internal/model"
)

func compatEndpoints(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/compat/endpoints.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Endpoints []struct {
			Name string `json:"name"`
		} `json:"endpoints"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(doc.Endpoints))
	for _, e := range doc.Endpoints {
		names = append(names, e.Name)
	}
	return names
}

func TestEveryEndpointIsClassified(t *testing.T) {
	names := compatEndpoints(t)
	known := map[string]bool{}
	for _, n := range names {
		known[n] = true
		if _, ok := classes[n]; !ok {
			t.Errorf("endpoint %s is not classified in classify.go", n)
		}
	}
	for n := range classes {
		if !known[n] {
			t.Errorf("classify.go lists %s, which is not in docs/compat/endpoints.json", n)
		}
	}
}

func TestClassificationCounts(t *testing.T) {
	counts := map[string]int{}
	for _, c := range Classes() {
		counts[c]++
	}
	t.Logf("entity=%d company=%d open=%d", counts["entity"], counts["company"], counts["open"])
	if counts["entity"] == 0 || counts["company"] == 0 || counts["open"] == 0 {
		t.Fatalf("unexpected counts: %v", counts)
	}
}

func TestRulesAreWellFormed(t *testing.T) {
	var names []string
	for n := range classes {
		names = append(names, n)
	}
	sort.Strings(names)
	kinds := map[string]bool{model.AccessTask: true, model.AccessModel: true, model.AccessProject: true, model.AccessTaskOrModel: true,
		model.AccessProjectName: true, model.AccessParentName: true}
	modes := map[string]bool{"": true, model.AccessModeMany: true, model.AccessModeFilter: true, model.AccessModeBatch: true}
	for _, n := range names {
		c := classes[n]
		if len(c.rules) > 0 && c.scope != "" {
			t.Errorf("%s has rules and a scope", n)
		}
		if len(c.rules) == 0 && c.scope == "" {
			t.Errorf("%s has neither rules nor a scope", n)
		}
		for _, r := range c.rules {
			if _, ok := ParseLevel(r.Level); !ok || !kinds[r.Kind] || !modes[r.Mode] || r.Field == "" {
				t.Errorf("%s has a malformed rule %+v", n, r)
			}
		}
	}
}

func TestAnnotateCopiesTheClass(t *testing.T) {
	ep := Annotate(model.Endpoint{Name: "tasks.move"})
	if len(ep.Access) != 3 || !ep.Reshapes {
		t.Fatalf("tasks.move = %+v", ep)
	}
	if got := Annotate(model.Endpoint{Name: "queues.get_all"}); got.Scope != model.AccessScopeCompany {
		t.Fatalf("queues.get_all scope = %q", got.Scope)
	}
	if got := Annotate(model.Endpoint{Name: "access_rules.create"}); got.Access != nil || got.Scope != "" {
		t.Fatalf("unlisted endpoint changed: %+v", got)
	}
}
