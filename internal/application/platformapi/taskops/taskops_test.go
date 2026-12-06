package taskops

import (
	"context"
	"net/http"
	"testing"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/model"
)

type fakeRegistry struct{ endpoints map[string]model.Handler }

func (f fakeRegistry) Register(model.Endpoint) error { return nil }
func (f fakeRegistry) List() []model.Endpoint        { return nil }
func (f fakeRegistry) Resolve(name string, _ model.Version) (model.Endpoint, bool) {
	h, ok := f.endpoints[name]
	return model.Endpoint{Name: name, Handler: h}, ok
}

func TestCloneTaskPropagatesGetByIDFailure(t *testing.T) {
	cloned := false
	ops := New(fakeRegistry{endpoints: map[string]model.Handler{
		"tasks.get_by_id": func(context.Context, *model.Request) *model.Response {
			return model.Error(http.StatusNotFound, 101, "task not found", nil)
		},
		"tasks.clone": func(context.Context, *model.Request) *model.Response {
			cloned = true
			return model.OK(map[string]any{"id": "new"})
		},
	}})
	_, err := ops.CloneTask(context.Background(), "c", "u", "t1", map[string]any{"Args": map[string]any{}})
	apiErr, ok := apierr.As(err)
	if !ok || apiErr.Code != http.StatusNotFound || apiErr.Subcode != 101 {
		t.Fatalf("err = %v, want 404/101 api error", err)
	}
	if cloned {
		t.Fatal("clone must not run after get_by_id failure")
	}
}
