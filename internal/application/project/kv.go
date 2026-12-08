package project

import (
	"context"
	"time"
)

// StateStore keeps the scroll states, which every replica must see.
type StateStore interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
}

// KV is the per-process cache of tags and parameter values.
type KV interface {
	Get(ctx context.Context, key string) (string, bool, error)
	SetEx(ctx context.Context, key, value string, ttl time.Duration) error
	ListGet(ctx context.Context, key string) ([]string, error)
	ListSet(ctx context.Context, key string, values []string, ttl time.Duration) error
	DeleteByPattern(ctx context.Context, pattern string) error
}

// noKV is used when no cache is configured; every read misses.
type noKV struct{}

func (noKV) Get(context.Context, string) (string, bool, error)              { return "", false, nil }
func (noKV) SetEx(context.Context, string, string, time.Duration) error     { return nil }
func (noKV) ListGet(context.Context, string) ([]string, error)              { return nil, nil }
func (noKV) ListSet(context.Context, string, []string, time.Duration) error { return nil }
func (noKV) DeleteByPattern(context.Context, string) error                  { return nil }

// noState is used when no state store is configured; scrolling restarts from the beginning.
type noState struct{}

func (noState) Get(context.Context, string) (string, bool, error)        { return "", false, nil }
func (noState) Set(context.Context, string, string, time.Duration) error { return nil }
