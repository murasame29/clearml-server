package sharedstate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const lockPollInterval = 100 * time.Millisecond

// WithLock runs fn while holding the lock name. The lock expires after ttl, so a crashed holder blocks the
// others for at most ttl; fn is not interrupted when it outlives ttl, as the lock is not renewed.
// Acquiring fails after maxWait (twice the ttl when zero). Expiry compares the replicas' clocks, so they must
// agree within a small fraction of ttl.
func WithLock(ctx context.Context, db *mongo.Database, name string, ttl, maxWait time.Duration, now func() time.Time, fn func(context.Context) error) error {
	if now == nil {
		now = time.Now
	}
	if maxWait <= 0 {
		maxWait = 2 * ttl
	}
	coll := db.Collection(LockCollection)
	owner, err := newOwner()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(maxWait)
	for {
		ok, err := tryAcquire(ctx, coll, name, owner, ttl, now())
		if err != nil {
			return fmt.Errorf("acquire lock %s: %w", name, err)
		}
		if ok {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("acquire lock %s: not acquired within %s", name, maxWait)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("acquire lock %s: %w", name, ctx.Err())
		case <-time.After(lockPollInterval):
		}
	}
	defer release(ctx, coll, name, owner)
	return fn(ctx)
}

// tryAcquire takes the lock when it is absent or expired. A live lock fails the filter, so the upsert then
// collides on _id with the holder's document and reports a duplicate key.
func tryAcquire(ctx context.Context, coll *mongo.Collection, name, owner string, ttl time.Duration, now time.Time) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	filter := bson.M{"_id": name, ExpiresField: bson.M{"$lte": now}}
	update := bson.M{"$set": bson.M{"owner": owner, ExpiresField: now.Add(ttl)}}
	_, err := coll.UpdateOne(ctx, filter, update, options.UpdateOne().SetUpsert(true))
	switch {
	case err == nil:
		return true, nil
	case mongo.IsDuplicateKeyError(err):
		return false, nil
	}
	return false, fmt.Errorf("update lock: %w", err)
}

// release deletes the lock only while this owner still holds it. A failure is logged and left to the expiry:
// returning it would fail an fn that already succeeded.
func release(ctx context.Context, coll *mongo.Collection, name, owner string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), opTimeout)
	defer cancel()
	if _, err := coll.DeleteOne(ctx, bson.M{"_id": name, "owner": owner}); err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		slog.WarnContext(ctx, "release lock failed; it expires on its own", "lock", name, "error", err)
	}
}

func newOwner() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("create lock owner: %w", err)
	}
	return hex.EncodeToString(b), nil
}
