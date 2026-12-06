package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const revokedTokensKey = "revoked_tokens"

// RedisRevocations stores revoked session IDs in a sorted set scored by expiry.
type RedisRevocations struct {
	Client *redis.Client
}

var errRedisMissing = errors.New("redis is not configured")

func (r RedisRevocations) IsRevoked(ctx context.Context, sessionID string) (bool, error) {
	if r.Client == nil {
		return false, errRedisMissing
	}
	_, err := r.Client.ZScore(ctx, revokedTokensKey, sessionID).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("is revoked: zscore: %w", err)
	}
	return true, nil
}

func (r RedisRevocations) Revoke(ctx context.Context, sessionID string, expiresAt, now time.Time) error {
	if r.Client == nil {
		return errRedisMissing
	}
	if err := r.Client.ZAdd(ctx, revokedTokensKey, redis.Z{Score: float64(expiresAt.Unix()), Member: sessionID}).Err(); err != nil {
		return fmt.Errorf("revoke: err: %w", err)
	}
	if err := r.Client.ZRemRangeByScore(ctx, revokedTokensKey, "0", strconv.FormatInt(now.Unix(), 10)).Err(); err != nil {
		return fmt.Errorf("revoke: remove expired: %w", err)
	}
	return nil
}
