package project

import (
	"context"
	"time"
)

// KV is the small Redis-like cache used for scroll state, tags and parameter values.
type KV interface {
	Get(ctx context.Context, key string) (string, bool, error)
	SetEx(ctx context.Context, key, value string, ttl time.Duration) error
	ListGet(ctx context.Context, key string) ([]string, error)
	ListSet(ctx context.Context, key string, values []string, ttl time.Duration) error
	DeleteByPattern(ctx context.Context, pattern string) error
}

// noKV is used when Redis is not configured; every read misses.
type noKV struct{}

func (noKV) Get(context.Context, string) (string, bool, error)              { return "", false, nil }
func (noKV) SetEx(context.Context, string, string, time.Duration) error     { return nil }
func (noKV) ListGet(context.Context, string) ([]string, error)              { return nil, nil }
func (noKV) ListSet(context.Context, string, []string, time.Duration) error { return nil }
func (noKV) DeleteByPattern(context.Context, string) error                  { return nil }
