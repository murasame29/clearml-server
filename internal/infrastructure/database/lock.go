package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const lockPollInterval = 100 * time.Millisecond

var releaseScript = redis.NewScript(`if redis.call("get", KEYS[1]) == ARGV[1] then return redis.call("del", KEYS[1]) end return 0`)

// WithDistributedLock runs fn while holding the Redis lock dist_lock_<name>, as the Python server does (sync.py).
// The lock expires after ttl; acquiring it fails after maxWait (twice the ttl when zero).
func WithDistributedLock(ctx context.Context, client *redis.Client, name string, ttl, maxWait time.Duration, fn func(context.Context) error) error {
	if maxWait <= 0 {
		maxWait = 2 * ttl
	}
	key := "dist_lock_" + name
	token, err := lockToken()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(maxWait)
	for {
		ok, err := client.SetNX(ctx, key, token, ttl).Result()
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
	defer func() { _ = releaseScript.Run(context.WithoutCancel(ctx), client, []string{key}, token).Err() }()
	return fn(ctx)
}

func lockToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("create lock token: %w", err)
	}
	return hex.EncodeToString(b), nil
}
