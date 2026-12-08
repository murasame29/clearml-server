package organization

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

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

// TestSharedStateOrganization covers the prepared downloads and the scroll positions of organization.
func TestSharedStateOrganization(t *testing.T) {
	backend, _ := connectTestDBs(t)
	ctx := t.Context()
	repo := NewRepository(backend, nil, nil)

	if _, found, err := repo.Get(ctx, "get_all_download_x"); err != nil || found {
		t.Fatalf("missing download: found=%v err=%v", found, err)
	}
	if err := repo.SetEx(ctx, "get_all_download_x", time.Minute, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if body, found, err := repo.Get(ctx, "get_all_download_x"); err != nil || !found || string(body) != `{"a":1}` {
		t.Fatalf("download = %q, %v, %v", body, found, err)
	}
	if err := repo.SetScroll(ctx, "scroll1", 40); err != nil {
		t.Fatal(err)
	}
	if pos, found, err := repo.GetScroll(ctx, "scroll1"); err != nil || !found || pos != 40 {
		t.Fatalf("scroll = %d, %v, %v", pos, found, err)
	}
	if _, found, _ := repo.GetScroll(ctx, "unknown"); found {
		t.Fatal("an unknown scroll id must not be found")
	}
}
