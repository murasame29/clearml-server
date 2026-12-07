package eventmetric

import (
	"context"
	"net/http"
	"testing"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/model"
)

// denyingPolicy hides the listed projects.
type denyingPolicy struct {
	access.Disabled
	denied []string
}

func (denyingPolicy) Enabled() bool { return true }

func (p denyingPolicy) DeniedProjects(context.Context, *model.Identity) ([]string, error) {
	return p.denied, nil
}

func TestEventsHideDeniedProjects(t *testing.T) {
	h := newHarness(t)
	h.entities.projects = map[string]string{"t1": "p-open", "t2": "p-denied"}
	h.svc.Access = denyingPolicy{denied: []string{"p-denied"}}

	if resp := h.call(t, "events.get_scalar_metrics_and_variants", v(2, 20), map[string]any{"task": "t2"}); resp.Code != http.StatusBadRequest {
		t.Fatalf("denied task: code %d, want 400 (invalid task id)", resp.Code)
	}
	if resp := h.call(t, "events.get_scalar_metrics_and_variants", v(2, 20), map[string]any{"task": "t1"}); resp.Code != http.StatusOK {
		t.Fatalf("readable task: code %d", resp.Code)
	}
	if got := h.entities.lastDenied; len(got) != 1 || got[0] != "p-denied" {
		t.Fatalf("Find received %v", got)
	}
}

func TestEventsNoFilterWhenDisabled(t *testing.T) {
	h := newHarness(t)
	h.entities.projects = map[string]string{"t2": "p-denied"}
	for name, policy := range map[string]access.Policy{"nil": nil, "disabled": access.Disabled{}} {
		h.svc.Access = policy
		if resp := h.call(t, "events.get_scalar_metrics_and_variants", v(2, 20), map[string]any{"task": "t2"}); resp.Code != http.StatusOK {
			t.Fatalf("%s: code %d", name, resp.Code)
		}
		if len(h.entities.lastDenied) != 0 {
			t.Fatalf("%s: Find received %v", name, h.entities.lastDenied)
		}
	}
}
