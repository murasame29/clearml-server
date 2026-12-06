package platformapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

// ServingStore keeps serving container entries in the workers Redis DB using the Python key layout.
type ServingStore struct {
	client *redis.Client
	now    func() time.Time
	logger *slog.Logger
}

func NewServingStore(client *redis.Client, now func() time.Time, logger *slog.Logger) *ServingStore {
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &ServingStore{client: client, now: now, logger: logger}
}

func ContainerKey(company, containerID string) string {
	return port.ContainerKey(company, containerID)
}

// URLKey returns the endpoint url index key; a missing url is rendered as "None" like the Python server.
func URLKey(company string, url *string) string {
	value := "None"
	if url != nil {
		value = *url
	}
	return fmt.Sprintf("serving_url_%s_%s", company, value)
}

func (s *ServingStore) Get(ctx context.Context, key string) (*port.ServingContainer, error) {
	data, err := s.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get serving container: %w", err)
	}
	var entry port.ServingContainer
	if err := json.Unmarshal([]byte(data), &entry); err != nil {
		return nil, fmt.Errorf("parse serving container %s: %w", key, err)
	}
	return &entry, nil
}

func (s *ServingStore) Save(ctx context.Context, entry *port.ServingContainer, stamp port.Stamp) error {
	now := s.now()
	if stamp.Has(port.StampRegister) {
		entry.RegisterTime = port.NewTime(now)
	}
	if stamp.Has(port.StampActivity) {
		entry.LastActivityTime = port.NewTime(now)
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode serving container: %w", err)
	}
	timeout := time.Duration(entry.RegisterTimeout) * time.Second
	if err := s.client.SetEx(ctx, entry.Key, payload, timeout).Err(); err != nil {
		return fmt.Errorf("save serving container: %w", err)
	}
	urlKey := URLKey(entry.CompanyID, entry.EndpointURL)
	member := redis.Z{Score: float64(now.Unix() + int64(entry.RegisterTimeout)), Member: entry.Key}
	if err := s.client.ZAdd(ctx, urlKey, member).Err(); err != nil {
		return fmt.Errorf("index serving container: %w", err)
	}
	ttl := max(time.Hour, timeout)
	if err := s.client.Expire(ctx, urlKey, ttl).Err(); err != nil {
		return fmt.Errorf("expire serving url index: %w", err)
	}
	return nil
}

func (s *ServingStore) Delete(ctx context.Context, key string) (bool, error) {
	count, err := s.client.Del(ctx, key).Result()
	if err != nil {
		return false, fmt.Errorf("delete serving container: %w", err)
	}
	return count > 0, nil
}

func (s *ServingStore) RemoveFromURL(ctx context.Context, companyID string, endpointURL *string, key string) error {
	if err := s.client.ZRem(ctx, URLKey(companyID, endpointURL), key).Err(); err != nil {
		return fmt.Errorf("remove serving container from url index: %w", err)
	}
	return nil
}

func (s *ServingStore) All(ctx context.Context, companyID string) ([]*port.ServingContainer, error) {
	var keys []string
	iter := s.client.Scan(ctx, 0, ContainerKey(companyID, "*"), 0).Iterator()
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if err := iter.Err(); err != nil {
		return nil, fmt.Errorf("scan serving containers: %w", err)
	}
	var entries []*port.ServingContainer
	for _, key := range keys {
		entry, err := s.Get(ctx, key)
		if err != nil {
			s.logger.Error("failed parsing container entry", "key", key, "error", err)
			continue
		}
		if entry != nil {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

func (s *ServingStore) ForURL(ctx context.Context, companyID string, endpointURL *string) ([]*port.ServingContainer, error) {
	urlKey := URLKey(companyID, endpointURL)
	if err := s.client.ZRemRangeByScore(ctx, urlKey, "0", fmt.Sprint(s.now().Unix())).Err(); err != nil {
		return nil, fmt.Errorf("expire serving url index: %w", err)
	}
	keys, err := s.client.ZRange(ctx, urlKey, 0, -1).Result()
	if err != nil {
		return nil, fmt.Errorf("read serving url index: %w", err)
	}
	if len(keys) == 0 {
		return nil, nil
	}
	var entries []*port.ServingContainer
	found := map[string]struct{}{}
	for _, key := range keys {
		entry, err := s.Get(ctx, key)
		if err != nil {
			s.logger.Error("failed parsing container entry", "key", key, "error", err)
			continue
		}
		if entry == nil || !sameURL(entry.EndpointURL, endpointURL) {
			continue
		}
		entries = append(entries, entry)
		found[entry.Key] = struct{}{}
	}
	var missing []any
	for _, key := range keys {
		if _, ok := found[key]; !ok {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		if err := s.client.ZRem(ctx, urlKey, missing...).Err(); err != nil {
			return nil, fmt.Errorf("clean serving url index: %w", err)
		}
	}
	return entries, nil
}

func sameURL(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
