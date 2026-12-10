package organization

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	app "github.com/clearml/clearml-server/internal/application/organization"
)

// TestDeniedProjectsOnMongo needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestDeniedProjectsOnMongo(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("backend_denied_" + time.Now().Format("150405"))
	defer db.Drop(ctx)

	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Collection("project").InsertMany(ctx, []bson.M{
		{"_id": "pa", "company": "c1", "name": "a", "path": bson.A{}},
		{"_id": "pb", "company": "c1", "name": "b", "path": bson.A{}},
	}))
	var tasks []bson.M
	for i, proj := range []any{"pa", "pa", "pb", nil} {
		tasks = append(tasks, bson.M{"_id": "t" + string(rune('0'+i)), "company": "c1", "project": proj, "user": "u1",
			"tags": bson.A{"tag-" + string(rune('a'+i))}, "name": "task"})
	}
	must(db.Collection("task").InsertMany(ctx, tasks))
	must(db.Collection("model").InsertMany(ctx, []bson.M{
		{"_id": "m0", "company": "c1", "project": "pb", "user": "u1", "name": "model"},
	}))

	repo := NewRepository(db, nil, nil)
	denied := app.Denied{Projects: []string{"pb"}, Listable: []string{"pb"}}

	count := func(entity string, d app.Denied) int {
		n, err := repo.Count(ctx, entity, "c1", map[string]any{}, false, false, 0, d)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for entity, want := range map[string][2]int{"task": {4, 3}, "model": {1, 0}, "project": {2, 1}} {
		if got := count(entity, app.Denied{}); got != want[0] {
			t.Errorf("%s unrestricted = %d, want %d", entity, got, want[0])
		}
		if got := count(entity, denied); got != want[1] {
			t.Errorf("%s restricted = %d, want %d", entity, got, want[1])
		}
	}

	tags, err := repo.Tags(ctx, "c1", "task", false, nil, denied)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(tags["tags"], "tag-c") || !slices.Contains(tags["tags"], "tag-a") || !slices.Contains(tags["tags"], "tag-d") {
		t.Errorf("tags = %v", tags["tags"])
	}

	for page, want := range []int{2, 1} {
		docs, err := repo.GetMany(ctx, "task", "c1", map[string]any{"page": page, "page_size": 2, "order_by": []any{"id"}}, false, denied)
		if err != nil {
			t.Fatal(err)
		}
		if len(docs) != want {
			t.Errorf("page %d has %d documents, want %d", page, len(docs), want)
		}
		for _, d := range docs {
			if p, _ := d["project"].(string); p == "pb" {
				t.Errorf("denied project leaked: %v", d["id"])
			}
		}
	}
}
