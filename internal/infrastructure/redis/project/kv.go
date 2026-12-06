// Package project provides the Redis cache of the projects service.
package project

import (
	"context"
	"errors"
	"fmt"
	"time"

	projectapp "github.com/clearml/clearml-server/internal/application/project"
	"github.com/redis/go-redis/v9"
)

type redisKV struct{ client *redis.Client }

// NewKV returns the Redis-backed cache of the projects service.
func NewKV(client *redis.Client) projectapp.KV { return redisKV{client: client} }

func (r redisKV) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := r.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get %s: %w", key, err)
	}
	return v, true, nil
}

func (r redisKV) SetEx(ctx context.Context, key, value string, ttl time.Duration) error {
	if err := r.client.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("set %s: %w", key, err)
	}
	return nil
}

func (r redisKV) ListGet(ctx context.Context, key string) ([]string, error) {
	values, err := r.client.LRange(ctx, key, 0, -1).Result()
	if err != nil {
		return nil, fmt.Errorf("read list %s: %w", key, err)
	}
	return values, nil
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
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("write list %s: %w", key, err)
	}
	return nil
}

func (r redisKV) DeleteByPattern(ctx context.Context, pattern string) error {
	var cursor uint64
	for {
		keys, next, err := r.client.Scan(ctx, cursor, pattern, 500).Result()
		if err != nil {
			return fmt.Errorf("scan %s: %w", pattern, err)
		}
		if len(keys) > 0 {
			if err := r.client.Del(ctx, keys...).Err(); err != nil {
				return fmt.Errorf("delete %s: %w", pattern, err)
			}
		}
		if cursor = next; cursor == 0 {
			return nil
		}
	}
}
