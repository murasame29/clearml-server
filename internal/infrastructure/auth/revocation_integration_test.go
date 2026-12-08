package auth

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

// TestSharedStateRevocations needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestSharedStateRevocations(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("revocations_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	ctx := t.Context()
	now := time.Now()
	clock := now
	revocations := Revocations{Store: sharedstate.New(db, func() time.Time { return clock })}

	if err := revocations.Revoke(ctx, "s1", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if err := revocations.Revoke(ctx, "gone", now.Add(-time.Second), now); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[string]bool{"s1": true, "other": false, "gone": false} {
		if got, err := revocations.IsRevoked(ctx, id); err != nil || got != want {
			t.Errorf("IsRevoked(%q) = %v, %v; want %v", id, got, err, want)
		}
	}
	clock = now.Add(2 * time.Hour)
	if got, _ := revocations.IsRevoked(ctx, "s1"); got {
		t.Error("a revocation must lapse with the token it covers")
	}
	// The platform API passes unix seconds.
	if err := (TokenRevoker{Revocations: revocations}).Revoke(ctx, "s2", clock.Add(time.Hour).Unix(), clock.Unix()); err != nil {
		t.Fatal(err)
	}
	if got, _ := revocations.IsRevoked(ctx, "s2"); !got {
		t.Error("TokenRevoker must revoke the session")
	}
}

func TestRevocationsWithoutStoreFail(t *testing.T) {
	if _, err := (Revocations{}).IsRevoked(t.Context(), "s"); err == nil {
		t.Error("IsRevoked must fail without a store")
	}
	if err := (Revocations{}).Revoke(t.Context(), "s", time.Now().Add(time.Hour), time.Now()); err == nil {
		t.Error("Revoke must fail without a store")
	}
}
