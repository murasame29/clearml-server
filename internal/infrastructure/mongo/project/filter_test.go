package project

import (
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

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

func TestDatabaseName(t *testing.T) {
	for uri, want := range map[string]string{
		"mongodb://host:27017/backend":       "backend",
		"mongodb://host:27017/custom?x=1":    "custom",
		"mongodb://host:27017":               "backend",
		"://bad":                             "backend",
		"mongodb://u:p@host:27017/db?a=b&c=": "db",
	} {
		if got := DatabaseName(uri); got != want {
			t.Errorf("%q: got %q want %q", uri, got, want)
		}
	}
}
