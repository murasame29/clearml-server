package taskread

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
)

// TestSharedStateTaskScroll needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestSharedStateTaskScroll(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("task_scroll_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	ctx := t.Context()
	first := newScrollStore(sharedstate.New(db, nil), time.Minute)
	second := newScrollStore(sharedstate.New(db, nil), time.Minute)

	if err := first.set(ctx, &scrollState{ID: "s1", Position: 30}); err != nil {
		t.Fatal(err)
	}

	got, err := second.getOrCreate(ctx, "s1")
	if err != nil || got.ID != "s1" || got.Position != 30 {
		t.Fatalf("resumed scroll = %+v, %v", got, err)
	}
	fresh, err := second.getOrCreate(ctx, "unknown")
	if err != nil || fresh.ID == "unknown" || fresh.Position != 0 {
		t.Fatalf("unknown scroll id must start a new scroll, got %+v, %v", fresh, err)
	}
}
