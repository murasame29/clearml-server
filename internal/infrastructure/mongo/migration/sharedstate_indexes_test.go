package migration

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
)

// TestSharedStateIndexes checks that EnsureIndexes lets MongoDB expire the shared state, and that it is repeatable.
func TestSharedStateIndexes(t *testing.T) {
	backend, auth := connectTestDBs(t)
	ctx := t.Context()
	for range 2 {
		if err := EnsureIndexes(ctx, backend, auth); err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{sharedstate.Collection, sharedstate.LockCollection} {
		cur, err := backend.Collection(name).Indexes().List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var indexes []bson.M
		if err := cur.All(ctx, &indexes); err != nil {
			t.Fatal(err)
		}
		var ttl []bson.M
		for _, idx := range indexes {
			if idx["name"] == "expires_at_ttl" {
				ttl = append(ttl, idx)
			}
		}
		if len(ttl) != 1 {
			t.Fatalf("%s: want one expires_at_ttl index, got %v", name, indexes)
		}
		if secs, ok := ttl[0]["expireAfterSeconds"]; !ok || fmt.Sprint(secs) != "0" {
			t.Errorf("%s: expireAfterSeconds = %v, want 0", name, secs)
		}
	}
}

func connectTestDBs(t *testing.T) (backend, auth *mongo.Database) {
	t.Helper()
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	suffix := time.Now().UnixNano()
	backend, auth = client.Database(fmt.Sprintf("state_backend_%d", suffix)), client.Database(fmt.Sprintf("state_auth_%d", suffix))
	t.Cleanup(func() {
		ctx := context.Background()
		_ = backend.Drop(ctx)
		_ = auth.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	return backend, auth
}
