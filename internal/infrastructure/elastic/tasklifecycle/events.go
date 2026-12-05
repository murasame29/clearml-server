package tasklifecycle

import (
	"context"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/infrastructure/elastic/eventmetric"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

type eventDeleter interface {
	DeleteTaskEvents(ctx context.Context, companyID string, ids []string) (int64, error)
}

type urlScheduler interface {
	Schedule(ctx context.Context, company, user, taskID string, urls []string, canDeleteFolders bool) error
}

// EventService implements task lifecycle event cleanup on Elasticsearch.
type EventService struct {
	search    *eventmetric.Store
	deleter   eventDeleter
	scheduler urlScheduler
}

func NewEventService(client *elasticsearch.Client, deleter eventDeleter, scheduler urlScheduler) *EventService {
	return &EventService{
		search:    eventmetric.NewStore(client),
		deleter:   deleter,
		scheduler: scheduler,
	}
}

func (s *EventService) CollectURLs(ctx context.Context, company string, ids []string) ([]string, error) {
	if s == nil || s.search == nil || len(ids) == 0 {
		return nil, nil
	}
	urls := map[string]struct{}{}
	debugIndex := "events-training_debug_image-" + strings.ToLower(company)
	debugBody := map[string]any{
		"size": 0,
		"query": map[string]any{"bool": map[string]any{"must": []any{
			map[string]any{"terms": map[string]any{"task": ids}},
			map[string]any{"exists": map[string]any{"field": "url"}},
		}}},
		"aggs": map[string]any{"urls": map[string]any{"terms": map[string]any{
			"field": "url",
			"size":  10000,
		}}},
	}
	if result, err := s.search.Search(ctx, debugIndex, debugBody, eventmetric.SearchOptions{IgnoreMissing: true}); err == nil {
		collectURLBuckets(urls, result)
	}

	plotIndex := "events-plot-" + strings.ToLower(company)
	plotBody := map[string]any{
		"size":    10000,
		"_source": []string{"source_urls"},
		"query": map[string]any{"bool": map[string]any{"must": []any{
			map[string]any{"terms": map[string]any{"task": ids}},
			map[string]any{"exists": map[string]any{"field": "source_urls"}},
		}}},
	}
	if result, err := s.search.Search(ctx, plotIndex, plotBody, eventmetric.SearchOptions{IgnoreMissing: true}); err == nil {
		collectSourceURLs(urls, result)
	}
	return sortedURLs(urls), nil
}

func (s *EventService) DeleteEvents(ctx context.Context, company string, ids []string, _, _ bool) error {
	if s == nil || s.deleter == nil || len(ids) == 0 {
		return nil
	}
	_, err := s.deleter.DeleteTaskEvents(ctx, company, ids)
	return err
}

func (s *EventService) DeleteModelEvents(ctx context.Context, company string, ids []string, wait bool) error {
	return s.DeleteEvents(ctx, company, ids, true, wait)
}

func (s *EventService) CollectEventURLs(ctx context.Context, company string, ids []string, wait bool) ([]string, error) {
	urls, err := s.CollectURLs(ctx, company, ids)
	if err != nil {
		return nil, err
	}
	if err := s.DeleteEvents(ctx, company, ids, true, wait); err != nil {
		return nil, err
	}
	return urls, nil
}

func (s *EventService) ScheduleURLDelete(ctx context.Context, taskID, company, user string, urls []string) error {
	if s == nil || s.scheduler == nil || len(urls) == 0 {
		return nil
	}
	return s.scheduler.Schedule(ctx, company, user, taskID, urls, false)
}

func collectURLBuckets(target map[string]struct{}, result map[string]any) {
	aggregations, _ := result["aggregations"].(map[string]any)
	urls, _ := aggregations["urls"].(map[string]any)
	buckets, _ := urls["buckets"].([]any)
	for _, raw := range buckets {
		bucket, _ := raw.(map[string]any)
		key, _ := bucket["key"].(map[string]any)
		if url, _ := key["url"].(string); url != "" {
			target[url] = struct{}{}
		}
	}
}

func collectSourceURLs(target map[string]struct{}, result map[string]any) {
	hits, _ := result["hits"].(map[string]any)
	items, _ := hits["hits"].([]any)
	for _, raw := range items {
		hit, _ := raw.(map[string]any)
		source, _ := hit["_source"].(map[string]any)
		switch values := source["source_urls"].(type) {
		case []any:
			for _, value := range values {
				if url, _ := value.(string); url != "" {
					target[url] = struct{}{}
				}
			}
		case string:
			if values != "" {
				target[values] = struct{}{}
			}
		}
	}
}

func sortedURLs(set map[string]struct{}) []string {
	result := make([]string, 0, len(set))
	for url := range set {
		result = append(result, url)
	}
	sort.Strings(result)
	return result
}
