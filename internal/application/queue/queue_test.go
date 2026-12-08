package queue

import (
	"context"
	"testing"

	"github.com/clearml/clearml-server/internal/application/launcher/domain"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

type catalog struct{ queues []domain.Queue }

func (c catalog) Get(_ context.Context, id string) (*domain.Queue, error) {
	for _, q := range c.queues {
		if q.ID == id {
			return &q, nil
		}
	}
	return nil, nil
}
func (c catalog) GetByName(context.Context, string) (*domain.Queue, error) { return nil, nil }
func (c catalog) List(context.Context) ([]domain.Queue, error)             { return c.queues, nil }
func (c catalog) Replace(context.Context, []domain.Queue) error            { return nil }

type counter int64

func (c counter) CountActive(context.Context, string) (int64, error) { return int64(c), nil }

func call(t *testing.T, s *Service, name string, data map[string]any) *model.Response {
	t.Helper()
	reg := registry.New()
	if err := s.Register(reg); err != nil {
		t.Fatal(err)
	}
	ep, ok := reg.Resolve(name, model.Version{Major: 2, Minor: 35})
	if !ok {
		t.Fatalf("%s not registered", name)
	}
	return ep.Handler(t.Context(), &model.Request{EndpointName: name, Data: data, Identity: &model.Identity{CompanyID: "acme"}})
}

func body(t *testing.T, resp *model.Response) map[string]any {
	t.Helper()
	if resp.Code != 200 {
		t.Fatalf("code %d/%d: %s", resp.Code, resp.Subcode, resp.Message)
	}
	m, ok := resp.Data.(map[string]any)
	if !ok {
		t.Fatalf("data = %#v", resp.Data)
	}
	return m
}

func newService(queues ...domain.Queue) *Service {
	return &Service{Catalog: catalog{queues}, Counts: counter(4)}
}

func TestGetAllFiltersAndProjects(t *testing.T) {
	s := newService(
		domain.Queue{ID: "1", Name: "cpu", Default: true},
		domain.Queue{ID: "2", Name: "gpu-a100"},
		domain.Queue{ID: "3", Name: "gpu-t4"},
	)
	got := body(t, call(t, s, "queues.get_all", map[string]any{"name": "^gpu", "only_fields": []any{"name"}}))["queues"].([]any)
	if len(got) != 2 || got[0].(map[string]any)["name"] != "gpu-a100" {
		t.Fatalf("queues = %v", got)
	}
	if _, has := got[0].(map[string]any)["system_tags"]; has {
		t.Fatal("only_fields must limit the document")
	}
	got = body(t, call(t, s, "queues.get_all", map[string]any{"id": []any{"1"}}))["queues"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["system_tags"].([]string)[0] != "default" {
		t.Fatalf("queues = %v", got)
	}
	got = body(t, call(t, s, "queues.get_all", map[string]any{"page": float64(1), "page_size": float64(2)}))["queues"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["id"] != "3" {
		t.Fatalf("second page = %v", got)
	}
}

func TestGetByIDAndDefault(t *testing.T) {
	s := newService(domain.Queue{ID: "1", Name: "cpu", Default: true})
	q := body(t, call(t, s, "queues.get_by_id", map[string]any{"queue": "1"}))["queue"].(map[string]any)
	if q["name"] != "cpu" {
		t.Fatalf("queue = %v", q)
	}
	if resp := call(t, s, "queues.get_by_id", map[string]any{"queue": "nope"}); resp.Code != 400 || resp.Subcode != 701 {
		t.Fatalf("unknown queue = %d/%d", resp.Code, resp.Subcode)
	}
	if resp := call(t, s, "queues.get_by_id", nil); resp.Code != 400 {
		t.Fatalf("missing field = %d", resp.Code)
	}
	if d := body(t, call(t, s, "queues.get_default", nil)); d["id"] != "1" || d["name"] != "cpu" {
		t.Fatalf("default = %v", d)
	}
	if resp := call(t, newService(domain.Queue{ID: "1"}), "queues.get_default", nil); resp.Subcode != 707 {
		t.Fatalf("no default = %d", resp.Subcode)
	}
	two := newService(domain.Queue{ID: "1", Default: true}, domain.Queue{ID: "2", Default: true})
	if resp := call(t, two, "queues.get_default", nil); resp.Subcode != 708 {
		t.Fatalf("two defaults = %d", resp.Subcode)
	}
}

func TestGetNumEntries(t *testing.T) {
	s := newService(domain.Queue{ID: "1"})
	if n := body(t, call(t, s, "queues.get_num_entries", map[string]any{"queue": "1"}))["num"]; n != int64(4) {
		t.Fatalf("num = %v", n)
	}
	if resp := call(t, s, "queues.get_num_entries", map[string]any{"queue": "x"}); resp.Subcode != 701 {
		t.Fatalf("unknown queue = %d", resp.Subcode)
	}
}
