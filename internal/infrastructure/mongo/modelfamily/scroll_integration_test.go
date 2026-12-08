package modelfamily

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/infrastructure/clock"
)

// TestSharedStateModelScroll needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
// Two Stores stand for two replicas: the second resumes the scroll the first saved.
func TestSharedStateModelScroll(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("model_scroll_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	ctx := t.Context()
	first, second := New(db, nil, clock.NowFunc(nil)), New(db, nil, clock.NowFunc(nil))

	if err := first.saveScroll(ctx, &scrollState{ID: "s1", Position: 25}); err != nil {
		t.Fatal(err)
	}

	got, err := second.loadScroll(ctx, "s1")
	if err != nil || got.ID != "s1" || got.Position != 25 {
		t.Fatalf("resumed scroll = %+v, %v", got, err)
	}
	fresh, err := second.loadScroll(ctx, "unknown")
	if err != nil || fresh.ID == "" || fresh.ID == "unknown" || fresh.Position != 0 {
		t.Fatalf("unknown scroll id must start a new scroll, got %+v, %v", fresh, err)
	}
}
