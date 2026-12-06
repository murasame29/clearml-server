// Package ssoredis keeps SAML login flows, the assertion replay cache and SSO session records in Redis.
package ssoredis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/clearml/clearml-server/internal/application/sso"
	"github.com/clearml/clearml-server/internal/model"
)

const prefix = "sso:"

// Store implements sso.FlowStore.
type Store struct{ Client *redis.Client }

var _ sso.FlowStore = Store{}

func (s Store) put(ctx context.Context, key string, v any, ttl time.Duration) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode %s: %w", key, err)
	}
	if err := s.Client.Set(ctx, prefix+key, raw, ttl).Err(); err != nil {
		return fmt.Errorf("redis set %s: %w", key, err)
	}
	return nil
}

func decode[T any](raw string, err error) (*T, error) {
	if errors.Is(err, redis.Nil) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("redis get: %w", err)
	}
	var v T
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, fmt.Errorf("decode sso record: %w", err)
	}
	return &v, nil
}

func (s Store) SaveFlow(ctx context.Context, relay string, f sso.Flow, ttl time.Duration) error {
	return s.put(ctx, "flow:"+relay, f, ttl)
}

// TakeFlow uses GETDEL so that a relay state can complete only one login.
func (s Store) TakeFlow(ctx context.Context, relay string) (*sso.Flow, error) {
	if relay == "" {
		return nil, model.ErrNotFound
	}
	return decode[sso.Flow](s.Client.GetDel(ctx, prefix+"flow:"+relay).Result())
}

func (s Store) FirstUse(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	ok, err := s.Client.SetNX(ctx, prefix+key, 1, ttl).Result()
	if err != nil {
		return false, fmt.Errorf("redis setnx: %w", err)
	}
	return ok, nil
}

func (s Store) SaveSession(ctx context.Context, rec sso.SessionRecord, ttl time.Duration) error {
	if err := s.put(ctx, "sess:"+rec.SessionID, rec, ttl); err != nil {
		return err
	}
	return s.put(ctx, "user:"+rec.Provider+":"+rec.UserID, rec, ttl)
}

func (s Store) SessionByUser(ctx context.Context, provider, userID string) (*sso.SessionRecord, error) {
	return decode[sso.SessionRecord](s.Client.Get(ctx, prefix+"user:"+provider+":"+userID).Result())
}

func (s Store) SessionByID(ctx context.Context, id string) (*sso.SessionRecord, error) {
	return decode[sso.SessionRecord](s.Client.Get(ctx, prefix+"sess:"+id).Result())
}
