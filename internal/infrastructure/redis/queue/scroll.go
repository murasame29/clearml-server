package redisqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	scrollKeyPrefix = "<class 'apiserver.database.model.base.GetMixin.GetManyScrollState'>/"
	// ScrollTTL matches mongo.scroll_state_expiration_seconds.
	ScrollTTL = 600 * time.Second
)

// ScrollStore keeps get_all scroll positions in the apiserver Redis DB.
type ScrollStore struct {
	client *redis.Client
	ttl    time.Duration
}

func NewScrollStore(client *redis.Client) *ScrollStore {
	return &ScrollStore{client: client, ttl: ScrollTTL}
}

type scrollState struct {
	ID       string `json:"_id"`
	Position int    `json:"position"`
}

func scrollKey(id string) string { return scrollKeyPrefix + id }

func (s *ScrollStore) Get(ctx context.Context, id string) (int, bool, error) {
	data, err := s.client.Get(ctx, scrollKey(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("get: bytes: %w", err)
	}
	var st scrollState
	if err := json.Unmarshal(data, &st); err != nil {
		return 0, false, fmt.Errorf("get: unmarshal: %w", err)
	}
	return st.Position, true, nil
}

func (s *ScrollStore) Set(ctx context.Context, id string, position int) error {
	data, err := json.Marshal(scrollState{ID: id, Position: position})
	if err != nil {
		return fmt.Errorf("set: marshal: %w", err)
	}
	if err := s.client.Set(ctx, scrollKey(id), data, s.ttl).Err(); err != nil {
		return fmt.Errorf("set: redis set: %w", err)
	}
	return nil
}
