package organization

import (
	"context"
	"encoding/json"
	"github.com/clearml/clearml-server/internal/model"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestPlanProjection(t *testing.T) {
	plan := planProjection(TaskEntity, []string{"name", "project.name", "-status", "models.input.model.name"})
	if !reflect.DeepEqual(plan.include, []string{"name", "project", "models.input.model"}) {
		t.Fatalf("include = %v", plan.include)
	}
	if len(plan.joins) != 2 {
		t.Fatalf("joins = %+v", plan.joins)
	}
	proj := plan.mongoProjection()
	want := bson.M{"name": 1, "project": 1, "models.input.model": 1}
	if !reflect.DeepEqual(proj, want) {
		t.Fatalf("projection = %#v want %#v", proj, want)
	}

	plan = planProjection(TaskEntity, []string{"-hyperparams"})
	proj = plan.mongoProjection()
	for _, f := range []string{"hyperparams", "unique_metrics", "company_origin", "enqueue_status"} {
		if proj[f] != 0 {
			t.Fatalf("%s not excluded: %#v", f, proj)
		}
	}
	plan = planProjection(TaskEntity, []string{"id", "execution.queue", "execution"})
	if p := plan.mongoProjection(); !reflect.DeepEqual(p, bson.M{"_id": 1, "execution": 1}) {
		t.Fatalf("nested projection not collapsed: %#v", p)
	}
}

func TestValidatePaging(t *testing.T) {
	tests := []struct {
		name        string
		params      map[string]any
		start, size int
		wantErr     bool
	}{
		{"defaults", map[string]any{}, 0, 500, false},
		{"page and size", map[string]any{"page": 2.0, "page_size": 10.0}, 20, 10, false},
		{"json number paging", map[string]any{"page": json.Number("1"), "page_size": json.Number("3")}, 3, 3, false},
		{"fractional json number", map[string]any{"page": json.Number("1.5")}, 0, 0, true},
		{"size capped", map[string]any{"page_size": 5000.0}, 0, 500, false},
		{"scroll", map[string]any{"start": 30.0, "size": 5.0}, 30, 5, false},
		{"scroll without size", map[string]any{"start": 0.0}, 0, 0, true},
		{"negative page", map[string]any{"page": -1.0}, 0, 0, true},
		{"zero page size", map[string]any{"page_size": 0.0}, 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, size, err := validatePaging(tt.params)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err == nil && (start != tt.start || size != tt.size) {
				t.Fatalf("got %d,%d want %d,%d", start, size, tt.start, tt.size)
			}
		})
	}
}

func TestOrderBy(t *testing.T) {
	got, err := orderBy(map[string]any{"order_by": []any{"-created"}}, false)
	if err != nil || !reflect.DeepEqual(got, []string{"-created", "id"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	got, _ = orderBy(map[string]any{"order_by": []any{"name", "-id"}}, false)
	if !reflect.DeepEqual(got, []string{"name", "-id"}) {
		t.Fatalf("id must not be duplicated: %v", got)
	}
	if _, err := orderBy(map[string]any{"order_by": []any{"@text_score"}}, false); err == nil {
		t.Fatal("expected error for text score without search text")
	}
	if got, _ := orderBy(map[string]any{}, false); got != nil {
		t.Fatalf("no order expected, got %v", got)
	}
}

func TestNormalizeAndTimestamp(t *testing.T) {
	ts := time.Date(2024, 3, 4, 5, 6, 7, 123456000, time.UTC)
	in := bson.M{
		"_id":     "x",
		"created": bson.NewDateTimeFromTime(ts),
		"nested":  bson.M{"_id": "y", "list": bson.A{bson.D{{Key: "k", Value: 1}}}},
	}
	got := Normalize(in).(map[string]any)
	if got["id"] != "x" {
		t.Fatalf("_id not renamed: %#v", got)
	}
	raw, err := json.Marshal(got["created"])
	if err != nil || string(raw) != `"2024-03-04T05:06:07.123000+00:00"` {
		t.Fatalf("created = %s, %v", raw, err)
	}
	if s := got["created"].(model.Timestamp).PyString(); s != "2024-03-04 05:06:07.123000" {
		t.Fatalf("PyString = %q", s)
	}
	nested := got["nested"].(map[string]any)
	if nested["id"] != "y" || nested["list"].([]any)[0].(map[string]any)["k"] != 1 {
		t.Fatalf("nested = %#v", nested)
	}
	if got := model.FormatTime(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)); got != "2024-01-01T00:00:00+00:00" {
		t.Fatalf("whole seconds format = %q", got)
	}
}

func TestJoinRefsExpandsReferenceIDs(t *testing.T) {
	docs := []map[string]any{{
		"project":   "p1",
		"user":      "",
		"execution": map[string]any{"queue": "q1"},
		"models":    map[string]any{"input": []any{map[string]any{"model": "m1"}}},
	}}
	if err := joinRefs(context.Background(), nil, TaskEntity, docs, projectionPlan{}, FindParams{}); err != nil {
		t.Fatal(err)
	}
	d := docs[0]
	if !reflect.DeepEqual(d["project"], map[string]any{"id": "p1"}) {
		t.Fatalf("project = %#v", d["project"])
	}
	if !reflect.DeepEqual(d["user"], map[string]any{}) {
		t.Fatalf("empty user must become {}: %#v", d["user"])
	}
	if !reflect.DeepEqual(d["execution"].(map[string]any)["queue"], map[string]any{"id": "q1"}) {
		t.Fatalf("queue = %#v", d["execution"])
	}
	model := d["models"].(map[string]any)["input"].([]any)[0].(map[string]any)["model"]
	if !reflect.DeepEqual(model, map[string]any{"id": "m1"}) {
		t.Fatalf("model = %#v", model)
	}
}

type fakeScroll struct{ pos map[string]int }

func (f *fakeScroll) GetScroll(_ context.Context, id string) (int, bool, error) {
	p, ok := f.pos[id]
	return p, ok, nil
}

func (f *fakeScroll) SetScroll(_ context.Context, id string, position int) error {
	f.pos[id] = position
	return nil
}

func TestWithScroll(t *testing.T) {
	store := &fakeScroll{pos: map[string]int{"s1": 4}}
	params := map[string]any{"scroll_id": "s1", "size": 3.0}
	ret := map[string]any{}
	var seenStart int
	got, err := withScroll(context.Background(), FindParams{Scroll: store, NewID: func() string { return "new" }}, params, ret,
		&scrollState{}, func() ([]map[string]any, error) {
			seenStart, _ = toInt(params["start"])
			return []map[string]any{{"id": "a"}, {"id": "b"}}, nil
		})
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	if seenStart != 4 || store.pos["s1"] != 6 || ret["scroll_id"] != "s1" {
		t.Fatalf("start=%d pos=%v ret=%v", seenStart, store.pos, ret)
	}

	params = map[string]any{"scroll_id": "gone", "size": 2.0, "refresh_scroll": true}
	ret = map[string]any{}
	_, err = withScroll(context.Background(), FindParams{Scroll: store, NewID: func() string { return "new" }}, params, ret,
		&scrollState{}, func() ([]map[string]any, error) { return nil, nil })
	if err != nil || ret["scroll_id"] != "new" || store.pos["new"] != 0 {
		t.Fatalf("new scroll not created: %v %v %v", err, ret, store.pos)
	}

	_, err = withScroll(context.Background(), FindParams{Scroll: store}, map[string]any{"scroll_id": "x"}, nil,
		&scrollState{}, func() ([]map[string]any, error) { return nil, nil })
	if err == nil {
		t.Fatal("expected error for scroll without size")
	}
}
