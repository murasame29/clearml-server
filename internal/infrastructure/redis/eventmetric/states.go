// Package eventmetric keeps the event metric iterator states in Redis.
package eventmetric

import (
	"context"
	"errors"
	"fmt"
	"time"

	eventapp "github.com/clearml/clearml-server/internal/application/eventmetric"
	"github.com/redis/go-redis/v9"
)

var errNoRedis = errors.New("redis client is not configured")

// redisStates keeps iterator states in Redis.
type redisStates struct{ client *redis.Client }

// NewStates returns the Redis-backed iterator state store.
func NewStates(client *redis.Client) eventapp.StateStore { return redisStates{client: client} }

func (r redisStates) Get(ctx context.Context, key string) (string, bool, error) {
	if r.client == nil {
		return "", false, errNoRedis
	}
	value, err := r.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get state: %w", err)
	}
	return value, true, nil
}

func (r redisStates) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if r.client == nil {
		return errNoRedis
	}
	if err := r.client.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("set state: %w", err)
	}
	return nil
}
