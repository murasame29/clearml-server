package sharedstate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// testDB needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func testDB(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("sharedstate_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	return db
}

func TestSharedStateRoundTrip(t *testing.T) {
	ctx := t.Context()
	store := New(testDB(t), nil)

	if _, found, err := store.Get(ctx, "missing"); err != nil || found {
		t.Fatalf("missing key: found=%v err=%v", found, err)
	}
	if err := store.Set(ctx, "k", "first", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(ctx, "k", "second", time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, found, err := store.Get(ctx, "k"); err != nil || !found || v != "second" {
		t.Fatalf("get = %q, %v, %v", v, found, err)
	}
}

func TestSharedStateHidesExpiredEntriesBeforeTheTTLMonitorRemovesThem(t *testing.T) {
	ctx := t.Context()
	now := time.Now()
	db := testDB(t)
	store := New(db, func() time.Time { return now })
	if err := store.Set(ctx, "k", "v", time.Minute); err != nil {
		t.Fatal(err)
	}

	now = now.Add(time.Minute + time.Second)

	if _, found, err := store.Get(ctx, "k"); err != nil || found {
		t.Fatalf("expired entry: found=%v err=%v", found, err)
	}
	if n, _ := db.Collection(Collection).CountDocuments(ctx, bson.M{"_id": "k"}); n != 1 {
		t.Fatal("the document must still exist; only the read ignores it")
	}
	if err := store.Set(ctx, "k", "again", time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, found, _ := store.Get(ctx, "k"); !found || v != "again" {
		t.Fatalf("an expired key must be writable again, got %q, %v", v, found)
	}
}

func TestStoreWithoutDatabaseFails(t *testing.T) {
	store := New(nil, nil)
	if err := store.Set(t.Context(), "k", "v", time.Minute); err == nil {
		t.Fatal("Set must fail without a database")
	}
	if _, _, err := store.Get(t.Context(), "k"); err == nil {
		t.Fatal("Get must fail without a database")
	}
}

func TestWithDistributedLockSerializes(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	var mu sync.Mutex
	active, maxActive := 0, 0
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			err := WithLock(ctx, db, "test_lock", 10*time.Second, 0, nil, func(context.Context) error {
				mu.Lock()
				active++
				maxActive = max(maxActive, active)
				mu.Unlock()
				time.Sleep(150 * time.Millisecond)
				mu.Lock()
				active--
				mu.Unlock()
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if maxActive != 1 {
		t.Fatalf("max concurrent holders = %d, want 1", maxActive)
	}
	if n, _ := db.Collection(LockCollection).CountDocuments(ctx, bson.M{"_id": "test_lock"}); n != 0 {
		t.Fatal("lock was not released")
	}
}

func TestWithDistributedLockRefusesASecondHolder(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	held, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- WithLock(ctx, db, "busy", time.Minute, 0, nil, func(context.Context) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held

	var ran atomic.Bool
	err := WithLock(ctx, db, "busy", time.Minute, 300*time.Millisecond, nil, func(context.Context) error {
		ran.Store(true)
		return nil
	})

	close(release)
	if holderErr := <-done; holderErr != nil {
		t.Fatal(holderErr)
	}
	if err == nil || !strings.Contains(err.Error(), "not acquired") || ran.Load() {
		t.Fatalf("second holder: err=%v ran=%v", err, ran.Load())
	}
}

func TestWithDistributedLockTakesAnExpiredLock(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	_, err := db.Collection(LockCollection).InsertOne(ctx, bson.M{"_id": "stale", "owner": "crashed", ExpiresField: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}

	var ran bool
	err = WithLock(ctx, db, "stale", time.Minute, time.Second, nil, func(context.Context) error {
		ran = true
		return nil
	})

	if err != nil || !ran {
		t.Fatalf("expired lock: err=%v ran=%v", err, ran)
	}
}

func TestWithDistributedLockIsReusableAfterReleaseEvenOnError(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	errBoom := errors.New("boom")
	if err := WithLock(ctx, db, "again", time.Minute, 0, nil, func(context.Context) error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("fn error must pass through, got %v", err)
	}

	if err := WithLock(ctx, db, "again", time.Minute, time.Second, nil, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("lock must be free after fn failed: %v", err)
	}
}

func TestWithDistributedLockReleaseKeepsAnotherOwnersLock(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	coll := db.Collection(LockCollection)

	err := WithLock(ctx, db, "taken_over", time.Minute, 0, nil, func(ctx context.Context) error {
		_, err := coll.UpdateOne(ctx, bson.M{"_id": "taken_over"}, bson.M{"$set": bson.M{"owner": "other"}})
		return err
	})

	if err != nil {
		t.Fatal(err)
	}
	if n, _ := coll.CountDocuments(ctx, bson.M{"_id": "taken_over", "owner": "other"}); n != 1 {
		t.Fatal("release removed a lock that another owner took over")
	}
}

func TestSharedStateTakeIsSingleUse(t *testing.T) {
	ctx := t.Context()
	store := New(testDB(t), nil)
	if err := store.Set(ctx, "once", "value", time.Minute); err != nil {
		t.Fatal(err)
	}

	if value, found, err := store.Take(ctx, "once"); err != nil || !found || value != "value" {
		t.Fatalf("first take = %q, %v, %v", value, found, err)
	}
	if _, found, err := store.Take(ctx, "once"); err != nil || found {
		t.Fatalf("second take: found=%v err=%v", found, err)
	}
}

func TestSharedStateSetIfAbsentReusesExpiredKey(t *testing.T) {
	ctx := t.Context()
	now := time.Now()
	store := New(testDB(t), func() time.Time { return now })

	if stored, err := store.SetIfAbsent(ctx, "unique", "first", time.Minute); err != nil || !stored {
		t.Fatalf("first set: stored=%v err=%v", stored, err)
	}
	if stored, err := store.SetIfAbsent(ctx, "unique", "second", time.Minute); err != nil || stored {
		t.Fatalf("duplicate set: stored=%v err=%v", stored, err)
	}
	now = now.Add(time.Minute + time.Second)
	if stored, err := store.SetIfAbsent(ctx, "unique", "second", time.Minute); err != nil || !stored {
		t.Fatalf("expired set: stored=%v err=%v", stored, err)
	}
	if value, found, err := store.Get(ctx, "unique"); err != nil || !found || value != "second" {
		t.Fatalf("get replacement = %q, %v, %v", value, found, err)
	}
}
