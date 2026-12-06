package project

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// KV is the small Redis-like cache used for scroll state, tags and parameter values.
type KV interface {
	Get(ctx context.Context, key string) (string, bool, error)
	SetEx(ctx context.Context, key, value string, ttl time.Duration) error
	ListGet(ctx context.Context, key string) ([]string, error)
	ListSet(ctx context.Context, key string, values []string, ttl time.Duration) error
	DeleteByPattern(ctx context.Context, pattern string) error
}

type redisKV struct{ client *redis.Client }

// NewRedisKV exposes the Redis-backed KV implementation for wiring.
func NewRedisKV(client *redis.Client) KV { return redisKV{client: client} }

func (r redisKV) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := r.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (r redisKV) SetEx(ctx context.Context, key, value string, ttl time.Duration) error {
	return r.client.Set(ctx, key, value, ttl).Err()
}

func (r redisKV) ListGet(ctx context.Context, key string) ([]string, error) {
	return r.client.LRange(ctx, key, 0, -1).Result()
}

func (r redisKV) ListSet(ctx context.Context, key string, values []string, ttl time.Duration) error {
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}
	pipe := r.client.TxPipeline()
	pipe.Del(ctx, key)
	if len(args) > 0 {
		pipe.RPush(ctx, key, args...)
		pipe.Expire(ctx, key, ttl)
	}
	_, err := pipe.Exec(ctx)
	return err
}

func (r redisKV) DeleteByPattern(ctx context.Context, pattern string) error {
	var cursor uint64
	for {
		keys, next, err := r.client.Scan(ctx, cursor, pattern, 500).Result()
		if err != nil {
			return err
		}
		if len(keys) > 0 {
			if err := r.client.Del(ctx, keys...).Err(); err != nil {
				return err
			}
		}
		if cursor = next; cursor == 0 {
			return nil
		}
	}
}

// noKV is used when Redis is not configured; every read misses.
type noKV struct{}

func (noKV) Get(context.Context, string) (string, bool, error)              { return "", false, nil }
func (noKV) SetEx(context.Context, string, string, time.Duration) error     { return nil }
func (noKV) ListGet(context.Context, string) ([]string, error)              { return nil, nil }
func (noKV) ListSet(context.Context, string, []string, time.Duration) error { return nil }
func (noKV) DeleteByPattern(context.Context, string) error                  { return nil }

// memKV is an in-memory KV (glob patterns support a trailing '*' only).
type memKV struct {
	mu    sync.Mutex
	vals  map[string]string
	lists map[string][]string
}

func newMemKV() *memKV { return &memKV{vals: map[string]string{}, lists: map[string][]string{}} }

func (m *memKV) Get(_ context.Context, key string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.vals[key]
	return v, ok, nil
}

func (m *memKV) SetEx(_ context.Context, key, value string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vals[key] = value
	return nil
}

func (m *memKV) ListGet(_ context.Context, key string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.lists[key]...), nil
}

func (m *memKV) ListSet(_ context.Context, key string, values []string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lists[key] = append([]string(nil), values...)
	return nil
}

func (m *memKV) DeleteByPattern(_ context.Context, pattern string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := pattern
	if n := len(pattern); n > 0 && pattern[n-1] == '*' {
		prefix = pattern[:n-1]
	}
	for k := range m.lists {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(m.lists, k)
		}
	}
	for k := range m.vals {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(m.vals, k)
		}
	}
	return nil
}
