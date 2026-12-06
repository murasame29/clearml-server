package database

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// TestWithDistributedLockSerializes needs a throwaway Redis addressed by CLEARML_TEST_REDIS_ADDR.
func TestWithDistributedLockSerializes(t *testing.T) {
	addr := os.Getenv("CLEARML_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("CLEARML_TEST_REDIS_ADDR is not set")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	defer client.Close()
	ctx := context.Background()

	var mu sync.Mutex
	active, maxActive := 0, 0
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := WithDistributedLock(ctx, client, "test_lock", 10*time.Second, 0, func(context.Context) error {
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
		}()
	}
	wg.Wait()
	if maxActive != 1 {
		t.Fatalf("max concurrent holders = %d, want 1", maxActive)
	}
	if n, _ := client.Exists(ctx, "dist_lock_test_lock").Result(); n != 0 {
		t.Fatal("lock was not released")
	}
}

func TestWithDistributedLockTimesOut(t *testing.T) {
	addr := os.Getenv("CLEARML_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("CLEARML_TEST_REDIS_ADDR is not set")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	defer client.Close()
	ctx := context.Background()
	if err := client.Set(ctx, "dist_lock_held", "other", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	defer client.Del(ctx, "dist_lock_held")
	err := WithDistributedLock(ctx, client, "held", time.Minute, 300*time.Millisecond, func(context.Context) error {
		t.Error("fn must not run")
		return nil
	})
	if err == nil {
		t.Fatal("expected a timeout error")
	}
}
