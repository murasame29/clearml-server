// Package ssomongo keeps SAML login flows, the assertion replay cache and SSO session records in shared MongoDB state.
package ssomongo

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/clearml/clearml-server/internal/application/sso"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
	"github.com/clearml/clearml-server/internal/model"
)

const prefix = "sso/"

// Store implements sso.FlowStore.
type Store struct{ State *sharedstate.Store }

var _ sso.FlowStore = Store{}

func (s Store) put(ctx context.Context, key string, v any, ttl time.Duration) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode %s: %w", key, err)
	}
	if err := s.State.Set(ctx, prefix+key, string(raw), ttl); err != nil {
		return fmt.Errorf("store %s: %w", key, err)
	}
	return nil
}

func decode[T any](raw string, found bool, err error) (*T, error) {
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, model.ErrNotFound
	}
	var v T
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, fmt.Errorf("decode sso record: %w", err)
	}
	return &v, nil
}

func (s Store) SaveFlow(ctx context.Context, relay string, f sso.Flow, ttl time.Duration) error {
	return s.put(ctx, "flow/"+relay, f, ttl)
}

func (s Store) TakeFlow(ctx context.Context, relay string) (*sso.Flow, error) {
	if relay == "" {
		return nil, model.ErrNotFound
	}
	return decode[sso.Flow](s.State.Take(ctx, prefix+"flow/"+relay))
}

func (s Store) FirstUse(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return s.State.SetIfAbsent(ctx, prefix+key, "1", ttl)
}

func (s Store) SaveSession(ctx context.Context, rec sso.SessionRecord, ttl time.Duration) error {
	if err := s.put(ctx, "session/"+rec.SessionID, rec, ttl); err != nil {
		return err
	}
	return s.put(ctx, "user/"+rec.Provider+"/"+rec.UserID, rec, ttl)
}

func (s Store) SessionByUser(ctx context.Context, provider, userID string) (*sso.SessionRecord, error) {
	return decode[sso.SessionRecord](s.State.Get(ctx, prefix+"user/"+provider+"/"+userID))
}

func (s Store) SessionByID(ctx context.Context, id string) (*sso.SessionRecord, error) {
	return decode[sso.SessionRecord](s.State.Get(ctx, prefix+"session/"+id))
}
