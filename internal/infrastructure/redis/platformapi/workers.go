// Package platformapi implements the Redis stores of the platform API (workers, serving, token revocation).
package platformapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

// WorkerStore keeps worker entries in the workers Redis DB using the Python key layout.
type WorkerStore struct {
	client *redis.Client
	now    func() time.Time
}

func NewWorkerStore(client *redis.Client, now func() time.Time) *WorkerStore {
	if now == nil {
		now = time.Now
	}
	return &WorkerStore{client: client, now: now}
}

func WorkerKey(company, user, worker string) string {
	return port.WorkerKey(company, user, worker)
}

func allWorkersKey(company string) string { return "workers_" + company }

func taggedWorkersKey(company, field, tag string) string {
	return fmt.Sprintf("workers.%s_%s_%s", field, company, tag)
}

func (s *WorkerStore) Get(ctx context.Context, key string) (*port.Worker, error) {
	data, err := s.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get worker %s: %w", key, err)
	}
	var worker port.Worker
	if err := json.Unmarshal([]byte(data), &worker); err != nil {
		return nil, fmt.Errorf("parse worker %s: %w", key, err)
	}
	return &worker, nil
}

func (s *WorkerStore) Save(ctx context.Context, worker *port.Worker, companyID string, stamp port.Stamp) error {
	now := s.now()
	if stamp.Has(port.StampRegister) {
		worker.RegisterTime = port.NewTime(now)
	}
	if stamp.Has(port.StampActivity) {
		worker.LastActivityTime = port.NewTime(now)
	}
	if stamp.Has(port.StampReport) {
		reported := port.NewTime(now)
		worker.LastReportTime = &reported
	}
	payload, err := json.Marshal(worker)
	if err != nil {
		return fmt.Errorf("encode worker: %w", err)
	}
	timeout := time.Duration(worker.RegisterTimeout) * time.Second
	if err := s.client.SetEx(ctx, worker.Key, payload, timeout).Err(); err != nil {
		return fmt.Errorf("save worker: %w", err)
	}
	member := redis.Z{Score: float64(now.Unix() + int64(worker.RegisterTimeout)), Member: worker.Key}
	if err := s.client.ZAdd(ctx, allWorkersKey(companyID), member).Err(); err != nil {
		return fmt.Errorf("index worker: %w", err)
	}
	for field, tags := range map[string][]string{"tags": worker.Tags, "systemtags": worker.SystemTags} {
		for _, tag := range tags {
			if err := s.client.ZAdd(ctx, taggedWorkersKey(companyID, field, tag), member).Err(); err != nil {
				return fmt.Errorf("index worker tag: %w", err)
			}
		}
	}
	return nil
}

func (s *WorkerStore) Delete(ctx context.Context, key string) (bool, error) {
	count, err := s.client.Del(ctx, key).Result()
	if err != nil {
		return false, fmt.Errorf("delete worker: %w", err)
	}
	return count > 0, nil
}

func (s *WorkerStore) GetMany(ctx context.Context, keys []string) ([]*port.Worker, error) {
	workers := make([]*port.Worker, 0, len(keys))
	for _, key := range keys {
		worker, err := s.Get(ctx, key)
		if err != nil {
			return nil, err
		}
		if worker != nil {
			workers = append(workers, worker)
		}
	}
	return workers, nil
}

func (s *WorkerStore) Keys(ctx context.Context, f port.WorkerFilter) ([]string, error) {
	user := f.User
	if user == "" {
		user = "*"
	}
	if len(f.Tags) == 0 && len(f.SystemTags) == 0 {
		pattern := f.Pattern
		if pattern == "" {
			pattern = "*"
		}
		return s.scan(ctx, WorkerKey(f.CompanyID, user, pattern))
	}

	filter, err := keyFilter(user, f.Pattern)
	if err != nil {
		return nil, err
	}
	keys := map[string]struct{}{}
	for _, group := range []struct {
		field string
		tags  []string
	}{{"tags", f.Tags}, {"systemtags", f.SystemTags}} {
		if len(group.tags) == 0 {
			continue
		}
		include, exclude := splitTags(group.tags)
		if len(include) > 0 {
			tagged := map[string]struct{}{}
			for _, tag := range include {
				members, err := s.liveMembers(ctx, taggedWorkersKey(f.CompanyID, group.field, tag))
				if err != nil {
					return nil, err
				}
				for _, m := range members {
					tagged[m] = struct{}{}
				}
			}
			tagged = filter(tagged)
			if len(keys) > 0 {
				keys = intersect(keys, tagged)
			} else {
				keys = tagged
			}
			if len(keys) == 0 {
				return []string{}, nil
			}
		}
		if len(exclude) > 0 {
			if len(keys) == 0 {
				members, err := s.liveMembers(ctx, allWorkersKey(f.CompanyID))
				if err != nil {
					return nil, err
				}
				for _, m := range members {
					keys[m] = struct{}{}
				}
				keys = filter(keys)
				if len(keys) == 0 {
					return []string{}, nil
				}
			}
			for _, tag := range exclude {
				members, err := s.liveMembers(ctx, taggedWorkersKey(f.CompanyID, group.field, tag[1:]))
				if err != nil {
					return nil, err
				}
				for _, m := range members {
					delete(keys, m)
				}
				if len(keys) == 0 {
					return []string{}, nil
				}
			}
		}
	}
	result := make([]string, 0, len(keys))
	for key := range keys {
		result = append(result, key)
	}
	return result, nil
}

// QueueHasWorkers reports whether any registered worker of the company listens to the queue.
func (s *WorkerStore) QueueHasWorkers(ctx context.Context, companyID, queueID string) (bool, error) {
	keys, err := s.Keys(ctx, port.WorkerFilter{CompanyID: companyID})
	if err != nil {
		return false, err
	}
	workers, err := s.GetMany(ctx, keys)
	if err != nil {
		return false, err
	}
	for _, worker := range workers {
		if slices.Contains(worker.Queues, queueID) {
			return true, nil
		}
	}
	return false, nil
}

func (s *WorkerStore) scan(ctx context.Context, match string) ([]string, error) {
	var keys []string
	iter := s.client.Scan(ctx, 0, match, 0).Iterator()
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if err := iter.Err(); err != nil {
		return nil, fmt.Errorf("scan workers: %w", err)
	}
	return keys, nil
}

// liveMembers drops expired members of the zset and returns the remaining ones.
func (s *WorkerStore) liveMembers(ctx context.Context, key string) ([]string, error) {
	now := fmt.Sprint(s.now().Unix())
	if err := s.client.ZRemRangeByScore(ctx, key, "0", now).Err(); err != nil {
		return nil, fmt.Errorf("expire workers index: %w", err)
	}
	members, err := s.client.ZRange(ctx, key, 0, -1).Result()
	if err != nil {
		return nil, fmt.Errorf("read workers index: %w", err)
	}
	return members, nil
}

func splitTags(tags []string) (include, exclude []string) {
	for _, tag := range tags {
		if strings.HasPrefix(tag, "-") {
			exclude = append(exclude, tag)
		} else {
			include = append(include, tag)
		}
	}
	return include, exclude
}

func intersect(a, b map[string]struct{}) map[string]struct{} {
	out := map[string]struct{}{}
	for key := range a {
		if _, ok := b[key]; ok {
			out[key] = struct{}{}
		}
	}
	return out
}

// keyFilter mirrors filter_by_user_and_pattern: user substring and glob-like worker pattern.
func keyFilter(user, pattern string) (func(map[string]struct{}) map[string]struct{}, error) {
	var re *regexp.Regexp
	if pattern != "" {
		translated := strings.NewReplacer("*", ".*", "?", ".?").Replace(pattern) + "$"
		compiled, err := regexp.Compile(translated)
		if err != nil {
			return nil, fmt.Errorf("invalid worker pattern %q: %w", pattern, err)
		}
		re = compiled
	}
	return func(in map[string]struct{}) map[string]struct{} {
		out := map[string]struct{}{}
		for key := range in {
			if user != "*" && !strings.Contains(key, user) {
				continue
			}
			if re != nil && !re.MatchString(key) {
				continue
			}
			out[key] = struct{}{}
		}
		return out
	}, nil
}
