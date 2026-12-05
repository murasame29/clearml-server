package mongoqueue

import (
	"reflect"
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := bson.MarshalExtJSON(v, false, false)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestListFieldQuery(t *testing.T) {
	tests := []struct {
		name string
		data any
		want string
	}{
		{"include", []any{"a", "b"}, `{"tags":{"$in":["a","b"]}}`},
		{"legacy exclude", []any{"a", "-b"}, `{"$and":[{"tags":{"$in":["a"]}},{"tags":{"$nin":["b"]}}]}`},
		{"all operator", []any{"__$all", "a", "b"}, `{"tags":{"$all":["a","b"]}}`},
		{"not operator", []any{"__$not", "a"}, `{"tags":{"$nin":["a"]}}`},
		{"scalar", "x", `{"tags":{"$in":["x"]}}`},
		{"allow empty", []any{nil}, `{"$or":[{"tags":{"$exists":false}},{"tags":[]},{"tags":null}]}`},
		{"include or empty", []any{"a", nil}, `{"$or":[{"tags":{"$in":["a"]}},{"tags":{"$exists":false}},{"tags":[]},{"tags":null}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := listFieldQuery("tags", tt.data)
			if err != nil {
				t.Fatal(err)
			}
			if got := mustJSON(t, q); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
	for _, bad := range [][]any{{"__$bogus"}, {"__$not"}, {"-"}, {5}} {
		if _, err := listFieldQuery("tags", bad); err == nil {
			t.Errorf("%v must fail", bad)
		}
	}
}

func TestBuildFilter(t *testing.T) {
	q, err := buildFilter("c1", map[string]any{
		"name": "abc", "id": []any{"q1"},
		"filters":      map[string]any{"tags": map[string]any{"any": map[string]any{"include": []any{"x"}}}},
		"_any_":        map[string]any{"fields": []any{"name", "display_name"}, "pattern": "foo"},
		"metadata.k.v": []any{"1"},
		"page":         1,
	}, []string{"k8s-glue"})
	if err != nil {
		t.Fatal(err)
	}
	got := mustJSON(t, q)
	for _, want := range []string{
		`{"company":"c1"}`,
		`{"name":{"$regex":"abc"}}`,
		`{"_id":{"$in":["q1"]}}`,
		`{"tags":{"$in":["x"]}}`,
		`{"name":{"$regex":"foo","$options":"i"}}`,
		`{"metadata.k.v":{"$in":["1"]}}`,
		`{"system_tags":{"$nin":["k8s-glue"]}}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("filter %s lacks %s", got, want)
		}
	}
	if _, err := buildFilter("c", map[string]any{"_any_": map[string]any{"fields": []any{"name"}}}, nil); err == nil {
		t.Error("multi-field query without pattern must fail")
	}
	if _, err := buildFilter("c", map[string]any{"filters": "bad"}, nil); err == nil {
		t.Error("non-object filters must fail")
	}
	plain, _ := buildFilter("c", nil, nil)
	if mustJSON(t, plain) != `{"company":"c"}` {
		t.Errorf("plain filter = %s", mustJSON(t, plain))
	}
}

func TestListFilterQuery(t *testing.T) {
	q, err := listFilterQuery("tags", map[string]any{
		"op":  "or",
		"any": map[string]any{"include": []any{"a"}, "exclude": []any{"b"}},
		"all": map[string]any{"include": []any{"c", nil}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := mustJSON(t, q)
	for _, want := range []string{`"$or"`, `{"tags":{"$in":["a"]}}`, `{"tags":{"$not":{"$all":["b"]}}}`, `{"tags":{"$size":0}}`, `{"tags":{"$all":["c"]}}`} {
		if !strings.Contains(got, want) {
			t.Errorf("filter %s lacks %s", got, want)
		}
	}
	if _, err := listFilterQuery("tags", map[string]any{"op": "xor"}); err == nil {
		t.Error("invalid op must fail")
	}
	if _, err := listFilterQuery("tags", "x"); err == nil {
		t.Error("non-object filter must fail")
	}
}

func TestPaging(t *testing.T) {
	tests := []struct {
		name        string
		params      map[string]any
		start, size int
		wantErr     bool
	}{
		{"defaults", nil, 0, 500, false},
		{"page", map[string]any{"page": 2, "page_size": 10}, 20, 10, false},
		{"size capped", map[string]any{"page_size": 5000}, 0, 500, false},
		{"scroll", map[string]any{"start": 7, "size": 3}, 7, 3, false},
		{"scroll without size", map[string]any{"start": 7}, 0, 0, true},
		{"negative page", map[string]any{"page": -1}, 0, 0, true},
		{"zero page size", map[string]any{"page_size": 0}, 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, size, err := paging(tt.params)
			if (err != nil) != tt.wantErr || start != tt.start || size != tt.size {
				t.Errorf("got %d,%d,%v", start, size, err)
			}
		})
	}
}

func TestOrderBy(t *testing.T) {
	got, err := orderBy(map[string]any{"order_by": []any{"-name"}})
	if err != nil || !reflect.DeepEqual(got, []string{"-name", "id"}) {
		t.Errorf("got %v %v", got, err)
	}
	got, _ = orderBy(map[string]any{"order_by": []any{"name", "-id"}})
	if !reflect.DeepEqual(got, []string{"name", "-id"}) {
		t.Errorf("got %v", got)
	}
	if got, _ := orderBy(nil); got != nil {
		t.Errorf("got %v", got)
	}
	if _, err := orderBy(map[string]any{"order_by": []any{"@text_score"}}); err == nil {
		t.Error("text score without search must fail")
	}
	if mustJSON(t, sortDoc([]string{"-name", "id"})) != `{"name":-1,"_id":1}` {
		t.Errorf("sort = %s", mustJSON(t, sortDoc([]string{"-name", "id"})))
	}
}

func TestParseProjection(t *testing.T) {
	p, err := parseProjection([]string{"name", "entries", "entries.task.name", "company"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.include, []string{"name", "entries", "company", "id"}) || !reflect.DeepEqual(p.joinSub, []string{"name"}) || !p.hasEntry {
		t.Errorf("projection = %+v", p)
	}
	only, _ := parseProjection([]string{"entries.task.name"}, true)
	if !strings.Contains(mustJSON(t, only.mongoProjection(0)), `"entries":1`) || !reflect.DeepEqual(only.include, []string{"entries.task", "id"}) {
		t.Errorf("projection = %+v", only)
	}
	if _, err := parseProjection([]string{"bogus"}, true); err == nil {
		t.Error("unknown field must fail with join")
	}
	// Python projection expands "*" to every class field (database/projection.py).
	star, err := parseProjection([]string{"*", "entries.task.name"}, true)
	if err != nil {
		t.Fatalf("star projection: %v", err)
	}
	if len(star.include) != len(queueTopFields) || !contains(star.include, "entries") || !star.hasEntry {
		t.Errorf("star projection = %+v", star)
	}
	if _, err := parseProjection([]string{"-"}, false); err == nil {
		t.Error("empty field must fail")
	}
	slice := (&projection{include: []string{"name"}}).mongoProjection(2)
	if mustJSON(t, slice) != `{"name":1,"entries":{"$slice":2}}` {
		t.Errorf("slice projection = %s", mustJSON(t, slice))
	}
	excl := (&projection{exclude: []string{"entries"}}).mongoProjection(0)
	if mustJSON(t, excl) != `{"entries":0}` {
		t.Errorf("exclude projection = %s", mustJSON(t, excl))
	}
}

func TestProjectAndExcludePaths(t *testing.T) {
	doc := map[string]any{
		"id": "q", "name": "n",
		"entries": []any{map[string]any{"task": map[string]any{"id": "t", "name": "tn"}, "added": "x"}},
	}
	got := projectPaths(doc, splitPaths([]string{"id", "entries.task.name"})).(map[string]any)
	want := map[string]any{"id": "q", "entries": []any{map[string]any{"task": map[string]any{"name": "tn"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	excludePaths(doc, splitPaths([]string{"entries.added", "name"}))
	if _, ok := doc["name"]; ok {
		t.Error("name not excluded")
	}
	if _, ok := doc["entries"].([]any)[0].(map[string]any)["added"]; ok {
		t.Error("entries.added not excluded")
	}
}

func TestNormalizeAndProperDoc(t *testing.T) {
	raw := bson.M{"_id": "q1", "entries": bson.A{bson.M{"task": "t", "n": int32(3)}}, "nested": bson.D{{Key: "k", Value: "v"}}}
	got := properDoc(raw)
	want := map[string]any{
		"id":      "q1",
		"entries": []any{map[string]any{"task": "t", "n": 3}},
		"nested":  map[string]any{"k": "v"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v", got)
	}
}

func TestRepositionPipeline(t *testing.T) {
	first := mustJSON(t, bson.D{{Key: "p", Value: repositionPipeline("t", domain.Move{Kind: domain.MoveFirst})}})
	if !strings.Contains(first, `"$concatArrays":[{"$filter":{"input":"$entries","as":"entry","cond":{"$eq":["$$entry.task","t"]}}}`) {
		t.Errorf("first pipeline = %s", first)
	}
	last := mustJSON(t, bson.D{{Key: "p", Value: repositionPipeline("t", domain.Move{Kind: domain.MoveLast})}})
	if !strings.Contains(last, `"$concatArrays":[{"$filter":{"input":"$entries","as":"entry","cond":{"$ne":`) {
		t.Errorf("last pipeline = %s", last)
	}
	rel := repositionPipeline("t", domain.Move{Kind: domain.MoveRelative, Count: -2})
	if len(rel) != 3 {
		t.Fatalf("relative pipeline has %d stages", len(rel))
	}
	out := mustJSON(t, bson.D{{Key: "p", Value: rel}})
	for _, want := range []string{`"$indexOfArray":["$entries.task","t"]`, `-2`, `"$switch"`, `"$unset":["new_pos","without_entry","task_entry"]`} {
		if !strings.Contains(out, want) {
			t.Errorf("relative pipeline lacks %s: %s", want, out)
		}
	}
}

func TestQueueDocRoundTrip(t *testing.T) {
	q := domain.Queue{
		ID: "q", Name: "n", Company: "c", Tags: []string{"a"},
		Entries:  []domain.Entry{{Task: "t"}},
		Metadata: map[string]domain.MetadataItem{"k": {Key: "k", Type: "str", Value: "v"}},
	}
	back := toDoc(q).toDomain()
	if !reflect.DeepEqual(back, q) {
		t.Errorf("round trip changed queue: %+v", back)
	}
}
