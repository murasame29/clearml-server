package identity

import (
	"context"
	"errors"
	"sync"
	"time"

	auth "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/model"
)

const maxGateEntries = 10000

type gateEntry struct {
	access  auth.Access
	expires time.Time
}

// Gate implements auth.AccessGate on the identity store with a short per-process cache.
type Gate struct {
	Store Store
	// TTL is how long a decision is reused. Zero disables the cache.
	TTL time.Duration
	Now func() time.Time

	mu    sync.Mutex
	cache map[string]gateEntry
}

var _ auth.AccessGate = (*Gate)(nil)

func (g *Gate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Check returns the access state of the user.
func (g *Gate) Check(ctx context.Context, userID string) (auth.Access, error) {
	now := g.now()
	if g.TTL > 0 {
		g.mu.Lock()
		e, ok := g.cache[userID]
		g.mu.Unlock()
		if ok && now.Before(e.expires) {
			return e.access, nil
		}
	}
	ident, err := g.Store.Get(ctx, userID)
	access := auth.Access{Active: true}
	switch {
	case errors.Is(err, model.ErrNotFound):
	case err != nil:
		return auth.Access{}, err
	default:
		access = auth.Access{Active: ident.Active && !ident.Deleted, NotBefore: ident.NotBefore}
	}
	if g.TTL > 0 {
		g.mu.Lock()
		if g.cache == nil || len(g.cache) >= maxGateEntries {
			g.cache = make(map[string]gateEntry)
		}
		g.cache[userID] = gateEntry{access: access, expires: now.Add(g.TTL)}
		g.mu.Unlock()
	}
	return access, nil
}

// Invalidate drops the cached decision so the next request sees the change.
func (g *Gate) Invalidate(userID string) {
	g.mu.Lock()
	delete(g.cache, userID)
	g.mu.Unlock()
}
