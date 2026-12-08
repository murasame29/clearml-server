package taskread

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
)

func TestNewScrollID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{12}4[0-9a-f]{3}[89ab][0-9a-f]{15}$`)
	a, b := newScrollID(), newScrollID()
	if !re.MatchString(a) || a == b {
		t.Fatalf("ids must be unique uuid4 hex strings: %q %q", a, b)
	}
}

func TestScrollStoreWithoutStorage(t *testing.T) {
	_, err := newScrollStore(nil, time.Minute).getOrCreate(context.Background(), "x")
	if e := apiErr(t, err); e.Code != 500 || e.Subcode != 1 {
		t.Fatalf("got %d/%d", e.Code, e.Subcode)
	}
}

func TestListTasksScrollValidation(t *testing.T) {
	r := &Repository{maxPageSize: 500, scroll: newScrollStore(nil, time.Minute)}
	ctx := context.Background()

	_, err := r.ListTasks(ctx, contract.ListRequest{Params: map[string]any{"scroll_id": "s"}})
	if e := apiErr(t, err); e.Msg != "validation error (Integer size parameter greater than 1 should be provided when working with scroll)" {
		t.Errorf("scroll without size: %q", e.Msg)
	}

	_, err = r.ListTasks(ctx, contract.ListRequest{Params: map[string]any{"scroll_id": "s", "size": 5.0}})
	if e := apiErr(t, err); e.Code != 500 {
		t.Errorf("scroll without storage: %d %q", e.Code, e.Msg)
	}
}

func TestListTasksRejectsBadQueryBeforeDatabase(t *testing.T) {
	r := &Repository{maxPageSize: 500}
	_, err := r.ListTasks(context.Background(), contract.ListRequest{
		Params: map[string]any{"tags": []any{"__$bogus"}},
	})
	if e := apiErr(t, err); e.Subcode != 16 {
		t.Errorf("got %d/%d %q", e.Code, e.Subcode, e.Msg)
	}
	_, err = r.ListTasks(context.Background(), contract.ListRequest{
		Join:   true,
		Params: map[string]any{"projection": []any{"nope"}},
	})
	if e := apiErr(t, err); e.Subcode != 14 {
		t.Errorf("got %d/%d %q", e.Code, e.Subcode, e.Msg)
	}
}
