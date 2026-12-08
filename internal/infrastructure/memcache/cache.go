// Package memcache is the per-process TTL cache for data that replicas do not need to share
// (tags, distinct values, fileserver token validations). Another replica keeps serving its own copy until the
// entry expires, so the TTLs bound how stale a read can be after a change handled by a different replica.
package memcache

import (
	"context"
	"slices"
	"sync"
	"time"
)

type entry struct {
	value   string
	list    []string
	isList  bool
	expires time.Time
}

// Cache holds at most max entries.
type Cache struct {
	mu    sync.Mutex
	max   int
	now   func() time.Time
	items map[string]entry
}

// New returns a Cache that evicts when it holds max entries; max must be positive.
func New(max int) *Cache {
	return &Cache{max: max, now: time.Now, items: make(map[string]entry)}
}

// Get returns the string stored under key.
func (c *Cache) Get(_ context.Context, key string) (string, bool, error) {
	e, ok := c.live(key)
	if !ok || e.isList {
		return "", false, nil
	}
	return e.value, true, nil
}

// SetEx stores value for ttl; a non-positive ttl stores nothing.
func (c *Cache) SetEx(_ context.Context, key, value string, ttl time.Duration) error {
	c.put(key, entry{value: value}, ttl)
	return nil
}

// ListGet returns a copy of the list stored under key.
func (c *Cache) ListGet(_ context.Context, key string) ([]string, error) {
	e, ok := c.live(key)
	if !ok || !e.isList {
		return nil, nil
	}
	return slices.Clone(e.list), nil
}

// ListSet replaces the list under key; an empty list removes it.
func (c *Cache) ListSet(_ context.Context, key string, values []string, ttl time.Duration) error {
	if len(values) == 0 {
		c.mu.Lock()
		delete(c.items, key)
		c.mu.Unlock()
		return nil
	}
	c.put(key, entry{list: slices.Clone(values), isList: true}, ttl)
	return nil
}

// DeleteByPattern removes the keys matching a glob where * matches any run, ? one character and \ escapes.
func (c *Cache) DeleteByPattern(_ context.Context, pattern string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.items {
		if globMatch(pattern, k) {
			delete(c.items, k)
		}
	}
	return nil
}

func (c *Cache) live(key string) (entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if ok && !e.expires.After(c.now()) {
		delete(c.items, key)
		return entry{}, false
	}
	return e, ok
}

func (c *Cache) put(key string, e entry, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	e.expires = now.Add(ttl)
	if _, exists := c.items[key]; !exists && len(c.items) >= c.max {
		c.evict(now)
	}
	c.items[key] = e
}

// evict drops the expired entries and, if that frees nothing, one arbitrary entry. Map order is random,
// which keeps this O(n) only when the cache is full of live entries; ponytail: swap for LRU if hit rates matter.
func (c *Cache) evict(now time.Time) {
	for k, e := range c.items {
		if !e.expires.After(now) {
			delete(c.items, k)
		}
	}
	if len(c.items) < c.max {
		return
	}
	for k := range c.items {
		delete(c.items, k)
		return
	}
}

func globMatch(pattern, s string) bool {
	p, i := 0, 0
	star, mark := -1, 0
	for i < len(s) {
		switch {
		case p < len(pattern) && pattern[p] == '*':
			star, mark = p, i
			p++
			continue
		case p < len(pattern) && pattern[p] == '?':
			p++
			i++
			continue
		case p < len(pattern):
			c := pattern[p]
			next := p + 1
			if c == '\\' && next < len(pattern) {
				c = pattern[next]
				next++
			}
			if c == s[i] {
				p, i = next, i+1
				continue
			}
		}
		if star < 0 {
			return false
		}
		mark++
		p, i = star+1, mark
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}
