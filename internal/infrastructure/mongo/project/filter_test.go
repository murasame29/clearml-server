package project

import (
	"strings"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type mongoPipeline = mongo.Pipeline

func ext(t *testing.T, v any) string {
	t.Helper()
	b, err := bson.MarshalExtJSON(v, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestToFilter(t *testing.T) {
	tests := []struct {
		name string
		cond domain.Cond
		want string
	}{
		{"nil", nil, `{}`},
		{"id maps to _id", domain.Field{Name: "id", Op: domain.OpIn, Value: []any{"a", "b"}}, `{"_id":{"$in":["a","b"]}}`},
		{"typed string slice", domain.Field{Name: "tags", Op: domain.OpAll, Value: []string{"x"}}, `{"tags":{"$all":["x"]}}`},
		{"eq null", domain.Field{Name: "parent", Op: domain.OpEq, Value: nil}, `{"parent":null}`},
		{"eq empty array", domain.Field{Name: "tags", Op: domain.OpEq, Value: []any{}}, `{"tags":[]}`},
		{"ne", domain.Field{Name: "system_tags", Op: domain.OpNe, Value: "hidden"}, `{"system_tags":{"$ne":"hidden"}}`},
		{"not all", domain.Field{Name: "tags", Op: domain.OpNotAll, Value: []any{"a"}}, `{"tags":{"$not":{"$all":["a"]}}}`},
		{"not size", domain.Field{Name: "tags", Op: domain.OpNotSize, Value: 0}, `{"tags":{"$not":{"$size":0}}}`},
		{"size", domain.Field{Name: "tags", Op: domain.OpSize, Value: 0}, `{"tags":{"$size":0}}`},
		{"exists", domain.Field{Name: "x", Op: domain.OpExists, Value: false}, `{"x":{"$exists":false}}`},
		{"range", domain.And{
			domain.Field{Name: "n", Op: domain.OpGte, Value: 1},
			domain.Field{Name: "n", Op: domain.OpLte, Value: 2},
		}, `{"$and":[{"n":{"$gte":1}},{"n":{"$lte":2}}]}`},
		{"regex", domain.Field{Name: "name", Op: domain.OpRegex, Value: domain.Regex{Pattern: "^a", IgnoreCase: true}},
			`{"name":{"$regex":"^a","$options":"i"}}`},
		{"regex case sensitive", domain.Field{Name: "name", Op: domain.OpRegex, Value: domain.Regex{Pattern: "a"}}, `{"name":{"$regex":"a"}}`},
		{"or", domain.Or{domain.Field{Name: "a", Op: domain.OpEq, Value: 1}, domain.Field{Name: "b", Op: domain.OpEq, Value: 2}},
			`{"$or":[{"a":1},{"b":2}]}`},
		{"empty or matches nothing", domain.Or{}, `{"$nor":[{}]}`},
		{"single child and is flattened", domain.And{domain.And{}, domain.Field{Name: "a", Op: domain.OpEq, Value: 1}}, `{"a":1}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ToFilter(tc.cond)
			if err != nil {
				t.Fatal(err)
			}
			if s := ext(t, got); s != tc.want {
				t.Fatalf("got %s want %s", s, tc.want)
			}
		})
	}
}

func TestToFilterRejectsBadInput(t *testing.T) {
	if _, err := ToFilter(domain.Field{Name: "a", Op: domain.Op("bogus")}); err == nil {
		t.Fatal("unknown operator must fail")
	}
	if _, err := ToFilter(domain.Field{Name: "a", Op: domain.OpRegex, Value: "x"}); err == nil {
		t.Fatal("regex without Regex value must fail")
	}
}

func TestScopeMatch(t *testing.T) {
	tests := []struct {
		name  string
		scope domain.Scope
		want  string
	}{
		{"public no project filter", domain.Scope{Company: "c", AllowPublic: true, NoProjectFilter: true}, `{"company":{"$in":["","c"]}}`},
		{"private projects", domain.Scope{Company: "c", Projects: []string{"p"}}, `{"company":"c","project":{"$in":["p"]}}`},
		{"null project", domain.Scope{Company: "c", NullProject: true}, `{"company":"c","project":{"$in":[null]}}`},
		{"projects and null", domain.Scope{Company: "c", Projects: []string{"p"}, NullProject: true}, `{"company":"c","project":{"$in":["p",null]}}`},
		{"empty means no filter", domain.Scope{Company: "c"}, `{"company":"c"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if s := ext(t, ScopeMatch(tc.scope)); s != tc.want {
				t.Fatalf("got %s want %s", s, tc.want)
			}
		})
	}
}

func TestRawMatchIsDeterministic(t *testing.T) {
	m := map[string]any{
		"project": map[string]any{"$in": []any{"p"}},
		"company": map[string]any{"$in": []any{"", "c"}},
		"$or":     []any{map[string]any{"tags": map[string]any{"$in": []string{"a"}}}},
	}
	want := `{"$or":[{"tags":{"$in":["a"]}}],"company":{"$in":["","c"]},"project":{"$in":["p"]}}`
	if s := ext(t, rawMatch(m)); s != want {
		t.Fatalf("got %s want %s", s, want)
	}
}

func TestProjectionAndSort(t *testing.T) {
	if s := ext(t, projectionDoc([]string{"id", "name", "path"}, []string{"path"}, false)); s != `{"_id":1,"name":1}` {
		t.Fatalf("include projection %s", s)
	}
	if s := ext(t, projectionDoc(nil, []string{"path", "id"}, false)); s != `{"path":0}` {
		t.Fatalf("exclude projection %s", s)
	}
	if s := ext(t, projectionDoc(nil, nil, true)); s != `{"_text_score":{"$meta":"textScore"}}` {
		t.Fatalf("text projection %s", s)
	}
	got := sortDoc([]domain.Sort{{Field: "-x"}, {Field: "name", Desc: true}, {TextScore: true}, {Field: "id"}})
	if s := ext(t, got); s != `{"-x":1,"name":-1,"_text_score":{"$meta":"textScore"},"_id":1}` {
		t.Fatalf("sort %s", s)
	}
}

func TestNormalize(t *testing.T) {
	when := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	got := normalize(bson.M{
		"_id":           "p1",
		"created":       bson.NewDateTimeFromTime(when),
		"n":             int32(3),
		"tags":          bson.A{"a"},
		"nested":        bson.M{"_id": "x"},
		"_text_score":   1.5,
		"runtime":       bson.D{{Key: "k", Value: int32(1)}},
		"plain_strings": []any{"s"},
	}).(map[string]any)
	if got["id"] != "p1" || !got["created"].(time.Time).Equal(when) || got["n"] != 3 {
		t.Fatalf("unexpected %v", got)
	}
	if _, ok := got["_text_score"]; ok {
		t.Fatal("text score must be dropped")
	}
	if got["nested"].(map[string]any)["id"] != "x" || got["runtime"].(map[string]any)["k"] != 1 {
		t.Fatalf("nested conversion %v", got)
	}
	if _, ok := got["tags"].([]any); !ok {
		t.Fatalf("tags %T", got["tags"])
	}
}

func TestToDBDoc(t *testing.T) {
	doc := toDBDoc(domain.Doc{"id": "p", "name": "n", "parent": nil, "tags": []string{"a"}})
	m := bson.M{}
	for _, e := range doc {
		m[e.Key] = e.Value
	}
	if m["_id"] != "p" || m["name"] != "n" {
		t.Fatalf("doc %v", m)
	}
	if _, ok := m["parent"]; ok {
		t.Fatal("nil values must be omitted")
	}
	if _, ok := m["id"]; ok {
		t.Fatal("id must be stored as _id")
	}
}

func TestScopeMatchDenied(t *testing.T) {
	tests := []struct {
		name  string
		scope domain.Scope
		want  string
	}{
		{"no project filter", domain.Scope{Company: "c", NoProjectFilter: true, DeniedProjects: []string{"d"}},
			`{"company":"c","project":{"$nin":["d"]}}`},
		{"projects", domain.Scope{Company: "c", Projects: []string{"p"}, DeniedProjects: []string{"d1", "d2"}},
			`{"company":"c","project":{"$in":["p"],"$nin":["d1","d2"]}}`},
		{"null project", domain.Scope{Company: "c", AllowPublic: true, NullProject: true, DeniedProjects: []string{"d"}},
			`{"company":{"$in":["","c"]},"project":{"$in":[null],"$nin":["d"]}}`},
		{"empty denied is unchanged", domain.Scope{Company: "c", Projects: []string{"p"}, DeniedProjects: []string{}},
			`{"company":"c","project":{"$in":["p"]}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if s := ext(t, ScopeMatch(tc.scope)); s != tc.want {
				t.Fatalf("got %s want %s", s, tc.want)
			}
		})
	}
}

func TestDeniedProjectsShareTheCompanyAnd(t *testing.T) {
	cond := domain.AndOf(
		domain.Field{Name: "company", Op: domain.OpEq, Value: "c"},
		domain.Field{Name: "project", Op: domain.OpNin, Value: []any{"d1", "d2"}})
	f, err := ToFilter(cond)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"$and":[{"company":"c"},{"project":{"$nin":["d1","d2"]}}]}`
	if s := ext(t, f); s != want {
		t.Fatalf("got %s want %s", s, want)
	}
}

func TestDeniedMatchInPipelines(t *testing.T) {
	match := map[string]any{
		"company": map[string]any{"$in": []any{"", "c"}},
		"$and":    []any{map[string]any{"project": map[string]any{"$nin": []any{"d"}}}},
	}
	for name, p := range map[string]mongoPipeline{
		"task stats":      taskStatsPipeline(match, time.Time{}),
		"dataset runtime": datasetRuntimePipeline(match),
		"count":           countByFieldPipeline(match, "project"),
		"child stats":     childProjectStatsPipeline(match, "parent"),
	} {
		got := ext(t, bson.D{{Key: "m", Value: p[0][0].Value}})
		if !strings.Contains(got, `"$and":[{"project":{"$nin":["d"]}}]`) {
			t.Errorf("%s: match lost the exclusion: %s", name, got)
		}
	}
}
