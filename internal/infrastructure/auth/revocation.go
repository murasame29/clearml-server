package auth

import (
	"context"
	"errors"
	"time"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
)

const revokedKeyPrefix = "revoked_token/"

var errNoRevocationStore = errors.New("revocation store is not configured")

// Revocations stores revoked session IDs until their token would have expired anyway.
type Revocations struct {
	Store *sharedstate.Store
}

func (r Revocations) IsRevoked(ctx context.Context, sessionID string) (bool, error) {
	if r.Store == nil {
		return false, errNoRevocationStore
	}
	_, found, err := r.Store.Get(ctx, revokedKeyPrefix+sessionID)
	return found, err
}

func (r Revocations) Revoke(ctx context.Context, sessionID string, expiresAt, now time.Time) error {
	if r.Store == nil {
		return errNoRevocationStore
	}
	ttl := expiresAt.Sub(now)
	if ttl <= 0 {
		return nil
	}
	return r.Store.Set(ctx, revokedKeyPrefix+sessionID, "1", ttl)
}

// TokenRevoker adapts Revocations to the platform API port, which passes unix seconds.
type TokenRevoker struct{ Revocations Revocations }

func (r TokenRevoker) Revoke(ctx context.Context, sessionID string, expiration, now int64) error {
	return r.Revocations.Revoke(ctx, sessionID, time.Unix(expiration, 0), time.Unix(now, 0))
}
