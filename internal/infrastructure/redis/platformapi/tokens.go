package platformapi

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

const revokedTokensKey = "revoked_tokens"

// TokenRevoker stores revoked token session ids in the apiserver Redis DB.
type TokenRevoker struct{ client *redis.Client }

func NewTokenRevoker(client *redis.Client) *TokenRevoker { return &TokenRevoker{client: client} }

// Revoke blocks the session until expiration (unix seconds) and drops entries already expired at now.
func (r *TokenRevoker) Revoke(ctx context.Context, sessionID string, expiration, now int64) error {
	if err := r.client.ZAdd(ctx, revokedTokensKey, redis.Z{Score: float64(expiration), Member: sessionID}).Err(); err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	if err := r.client.ZRemRangeByScore(ctx, revokedTokensKey, "0", fmt.Sprint(now)).Err(); err != nil {
		return fmt.Errorf("clean revoked tokens: %w", err)
	}
	return nil
}
