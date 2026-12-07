package project

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

// TestProjectRepositoryDenied needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestProjectRepositoryDenied(t *testing.T) {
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
	db := client.Database("backend_den" + time.Now().Format("150405000"))
	defer db.Drop(ctx)

	hp := func(name string) bson.M { return bson.M{"Args": bson.M{name: bson.M{"value": "1"}}} }
	if _, err := db.Collection("task").InsertMany(ctx, []any{
		bson.M{"_id": "t1", "company": "c", "project": "ok", "status": "created", "hyperparams": hp("lr")},
		bson.M{"_id": "t2", "company": "c", "project": "ok", "status": "created", "hyperparams": hp("lr")},
		bson.M{"_id": "t3", "company": "c", "project": "bad", "status": "created", "hyperparams": hp("secret")},
		bson.M{"_id": "t4", "company": "c", "status": "created"},
	}); err != nil {
		t.Fatal(err)
	}
	repo := New(db, func() time.Time { return time.Unix(1700000000, 0).UTC() })

	match := map[string]any{
		"company": map[string]any{"$in": []any{"", "c"}},
		"project": map[string]any{"$in": []any{"ok", "bad"}},
		"$and":    []any{map[string]any{"project": map[string]any{"$nin": []any{"bad"}}}},
	}
	stats, err := repo.TaskStatsByProject(ctx, match, time.Time{})
	if err != nil || len(stats) != 1 || stats["ok"].StatusCount["created"] != 2 {
		t.Fatalf("stats %+v, %v", stats, err)
	}
	counts, err := repo.CountByField(ctx, domain.KindTask, match, "project")
	if err != nil || len(counts) != 1 || counts["ok"] != 2 {
		t.Fatalf("counts %v, %v", counts, err)
	}

	scope := domain.Scope{Company: "c", NoProjectFilter: true, DeniedProjects: []string{"bad"}}
	total, pairs, err := repo.HyperparamKeys(ctx, scope, 0, 10)
	if err != nil || total != 1 || len(pairs) != 1 || pairs[0].Name != "lr" {
		t.Fatalf("hyperparams %d %v, %v", total, pairs, err)
	}
	scope.DeniedProjects = nil
	if total, _, err = repo.HyperparamKeys(ctx, scope, 0, 10); err != nil || total != 2 {
		t.Fatalf("unfiltered hyperparams %d, %v", total, err)
	}

	docs, err := repo.Find(ctx, domain.KindTask, domain.FindQuery{Cond: domain.AndOf(
		domain.Field{Name: "company", Op: domain.OpEq, Value: "c"},
		domain.Field{Name: "project", Op: domain.OpNin, Value: []any{"bad"}}), Include: []string{"id"}})
	if err != nil || len(docs) != 3 {
		t.Fatalf("a task without a project must stay visible: %v, %v", docs, err)
	}
}
