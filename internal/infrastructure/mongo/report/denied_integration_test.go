package report

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// TestReportsHideDeniedProjects needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestReportsHideDeniedProjects(t *testing.T) {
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
	db := client.Database("backend_report_denied")
	defer db.Drop(ctx)

	for _, d := range []bson.M{
		{"_id": "r1", "company": "c1", "type": "report", "project": "p1", "tags": bson.A{"a"}, "name": "report one"},
		{"_id": "r2", "company": "c1", "type": "report", "project": "p2", "tags": bson.A{"secret"}, "name": "report two"},
		{"_id": "r3", "company": "c1", "type": "report", "tags": bson.A{"b"}, "name": "report three"},
	} {
		if _, err := db.Collection("task").InsertOne(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(db, nil, nil)

	tags, err := repo.Tags(ctx, "c1", nil)
	if err != nil || !reflect.DeepEqual(tags, []string{"a", "b", "secret"}) {
		t.Fatalf("unrestricted tags = %v, %v", tags, err)
	}
	tags, err = repo.Tags(ctx, "c1", []string{"p2"})
	if err != nil || !reflect.DeepEqual(tags, []string{"a", "b"}) {
		t.Fatalf("restricted tags = %v, %v", tags, err)
	}

	docs, _, err := repo.GetReports(ctx, "c1", map[string]any{"type": "report", "order_by": []any{"id"}, "only_fields": []any{"id"}}, false, []string{"p2"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range docs {
		ids = append(ids, d["id"].(string))
	}
	if !reflect.DeepEqual(ids, []string{"r1", "r3"}) {
		t.Fatalf("reports = %v", ids)
	}
}
