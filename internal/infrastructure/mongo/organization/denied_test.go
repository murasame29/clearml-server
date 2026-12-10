package organization

import (
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	app "github.com/clearml/clearml-server/internal/application/organization"
)

var deniedFixture = app.Denied{Projects: []string{"p-denied"}, Listable: []string{"p-hidden"}}

func hasClause(q bson.M, want bson.M) bool {
	if reflect.DeepEqual(q, want) {
		return true
	}
	clauses, _ := q["$and"].([]bson.M)
	for _, c := range clauses {
		if reflect.DeepEqual(c, want) {
			return true
		}
	}
	return false
}

func TestCountQueryDenied(t *testing.T) {
	cases := map[string]bson.M{
		"task":    {"project": bson.M{"$nin": []string{"p-denied"}}},
		"model":   {"project": bson.M{"$nin": []string{"p-denied"}}},
		"project": {"_id": bson.M{"$nin": []string{"p-hidden"}}},
	}
	for entity, want := range cases {
		q, err := countQuery(entity, "c1", map[string]any{}, false, false, deniedFixture)
		if err != nil {
			t.Fatal(err)
		}
		if !hasClause(q, bson.M{"company": "c1"}) || !hasClause(q, want) {
			t.Fatalf("%s: company and $nin must share one $and: %#v", entity, q)
		}
	}
}

func TestTagsQueryDenied(t *testing.T) {
	q, _, err := tagsQuery("c1", nil, []string{"p-denied"})
	if err != nil {
		t.Fatal(err)
	}
	if !hasClause(q, bson.M{"company": "c1"}) || !hasClause(q, bson.M{"project": bson.M{"$nin": []string{"p-denied"}}}) {
		t.Fatalf("got %#v", q)
	}
}

func TestSelectedChildrenQueriesDenied(t *testing.T) {
	pq, tq, mq := selectedChildrenQueries("c1", []string{"u1"}, nil, false, deniedFixture)
	if !hasClause(pq, bson.M{"_id": bson.M{"$nin": []string{"p-hidden"}}}) {
		t.Fatalf("project query: %#v", pq)
	}
	for name, q := range map[string]bson.M{"task": tq, "model": mq} {
		if !hasClause(q, bson.M{"project": bson.M{"$nin": []string{"p-denied"}}}) || !hasClause(q, bson.M{"company": "c1"}) {
			t.Fatalf("%s query: %#v", name, q)
		}
	}
}

func TestEntityQueryDenied(t *testing.T) {
	e, p, err := entityFind("task", "c1", map[string]any{}, false)
	if err != nil {
		t.Fatal(err)
	}
	p.DeniedProjects = []string{"p-denied"}
	q, err := entityQuery(e, p)
	if err != nil {
		t.Fatal(err)
	}
	if !hasClause(q, bson.M{"company": "c1"}) || !hasClause(q, bson.M{"project": bson.M{"$nin": []string{"p-denied"}}}) {
		t.Fatalf("got %#v", q)
	}
}

func TestJoinFilterDenied(t *testing.T) {
	p := FindParams{DeniedProjects: []string{"p-denied"}, DeniedListable: []string{"p-hidden"}}
	if q := joinFilter("task", []string{"a"}, p); !hasClause(q, bson.M{"project": bson.M{"$nin": []string{"p-denied"}}}) {
		t.Fatalf("task: %#v", q)
	}
	if q := joinFilter("project", []string{"a"}, p); !hasClause(q, bson.M{"_id": bson.M{"$nin": []string{"p-hidden"}}}) {
		t.Fatalf("project: %#v", q)
	}
	if q := joinFilter("user", []string{"a"}, p); len(q) != 1 {
		t.Fatalf("user joins stay unfiltered: %#v", q)
	}
}

func TestWorkloadsSelectDenied(t *testing.T) {
	cfg := DefaultWorkloadsConfig()
	wp := WorkloadsParams{Company: "c1", DeniedProjects: []string{"p-denied"}}
	m := cfg.selectTasks(wp, []string{"p1"}, time.Unix(0, 0), time.Unix(10, 0))["$match"].(bson.M)
	want := bson.M{"$in": []string{"p1"}, "$nin": []string{"p-denied"}}
	if !reflect.DeepEqual(m["project"], want) {
		t.Fatalf("project = %#v", m["project"])
	}
}

func TestEmptyDeniedKeepsQueries(t *testing.T) {
	q, err := countQuery("task", "c1", map[string]any{}, true, true, app.Denied{})
	if err != nil {
		t.Fatal(err)
	}
	base, err := BuildQuery("c1", map[string]any{}, TaskOptions, true)
	if err != nil {
		t.Fatal(err)
	}
	want := and(base, bson.M{"system_tags": bson.M{"$ne": hiddenSystemTag}})
	if !reflect.DeepEqual(q, want) {
		t.Fatalf("got %#v want %#v", q, want)
	}
}
