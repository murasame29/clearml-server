package taskread

import (
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

var deniedCond = bson.M{"project": bson.M{"$nin": bson.A{"p8", "p9"}}}

func TestDeniedProjectsAreAddedToTheCompanyFilter(t *testing.T) {
	denied := []string{"p8", "p9"}
	company := bson.M{"company": bson.M{"$in": bson.A{"c1", ""}}}
	wantScope := bson.M{"$and": []bson.M{company, deniedCond}}

	if got := withDenied(taskClass, permFilter(taskClass, "c1", true), denied); !reflect.DeepEqual(got, wantScope) {
		t.Fatalf("task scope = %#v", got)
	}
	if got := withDenied(modelClass, permFilter(modelClass, "c1", true), denied); !reflect.DeepEqual(got, wantScope) {
		t.Fatalf("model scope = %#v", got)
	}
	if got, want := withDenied(projectClass, permFilter(projectClass, "c1", true), denied), permFilter(projectClass, "c1", true); !reflect.DeepEqual(got, want) {
		t.Fatalf("project scope must not change: %#v", got)
	}
	for _, empty := range [][]string{nil, {}} {
		if got, want := withDenied(taskClass, permFilter(taskClass, "c1", true), empty), permFilter(taskClass, "c1", true); !reflect.DeepEqual(got, want) {
			t.Fatalf("empty denied changed the filter: %#v", got)
		}
	}
}

func TestDeniedProjectsInEveryTaskQuery(t *testing.T) {
	denied := []string{"p8", "p9"}
	hasNin := func(t *testing.T, name string, v any) {
		t.Helper()
		if !containsCond(canonical(v), "project", "$nin") {
			t.Fatalf("%s lacks project $nin: %#v", name, v)
		}
	}
	f, err := buildTaskFilter(map[string]any{"project": []any{"p1"}})
	if err != nil {
		t.Fatal(err)
	}
	hasNin(t, "list", listScopeFilter(f, "c1", denied, true, true))
	hasNin(t, "find", findByIDsFilter([]any{"t1"}, "c1", true, denied))
	hasNin(t, "types", taskTypesFilter("c1", denied, true, []string{"p1"}))
	hasNin(t, "config names", configurationNamesPipeline("c1", denied, []string{"t1"}, true))
	hasNin(t, "join task", fetchByIDsFilter(taskClass, "c1", denied, true, []string{"t1"}))
	hasNin(t, "join model", fetchByIDsFilter(modelClass, "c1", denied, true, []string{"m1"}))
}

func containsCond(v any, field, op string) bool {
	switch t := v.(type) {
	case bson.D:
		for _, e := range t {
			if e.Key == field {
				if inner, ok := e.Value.(bson.D); ok && len(inner) == 1 && inner[0].Key == op {
					return true
				}
			}
			if containsCond(e.Value, field, op) {
				return true
			}
		}
	case bson.A:
		for _, e := range t {
			if containsCond(e, field, op) {
				return true
			}
		}
	}
	return false
}
