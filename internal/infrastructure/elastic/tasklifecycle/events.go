package tasklifecycle

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/infrastructure/elastic/eventmetric"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

const (
	urlPageSize = 1000
	idsChunk    = 100
	plotScroll  = "10m"
)

type eventSearcher interface {
	Search(ctx context.Context, index string, body map[string]any, opts eventmetric.SearchOptions) (map[string]any, error)
	Scroll(ctx context.Context, scrollID, keepAlive string) (map[string]any, error)
	ClearScroll(ctx context.Context, scrollID string) error
}

type eventDeleter interface {
	DeleteTaskEvents(ctx context.Context, companyID string, ids []string) (int64, error)
}

type urlScheduler interface {
	Schedule(ctx context.Context, company, user, taskID string, urls []string, canDeleteFolders bool) ([]string, error)
}

// EventService implements task lifecycle event cleanup on Elasticsearch.
type EventService struct {
	search    eventSearcher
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
	for chunk := range slices.Chunk(ids, idsChunk) {
		if err := s.collectDebugImageURLs(ctx, company, chunk, urls); err != nil {
			return nil, err
		}
		if err := s.collectPlotURLs(ctx, company, chunk, urls); err != nil {
			return nil, err
		}
	}
	return sortedURLs(urls), nil
}

func (s *EventService) collectDebugImageURLs(ctx context.Context, company string, ids []string, urls map[string]struct{}) error {
	index := "events-training_debug_image-" + strings.ToLower(company)
	var after map[string]any
	for {
		composite := map[string]any{
			"size":    urlPageSize,
			"sources": []any{map[string]any{"url": map[string]any{"terms": map[string]any{"field": "url"}}}},
		}
		if after != nil {
			composite["after"] = after
		}
		body := map[string]any{
			"size": 0,
			"aggs": map[string]any{"debug_images": map[string]any{"composite": composite}},
			"query": map[string]any{"bool": map[string]any{"must": []any{
				map[string]any{"terms": map[string]any{"task": ids}},
				map[string]any{"exists": map[string]any{"field": "url"}},
			}}},
		}
		result, err := s.search.Search(ctx, index, body, eventmetric.SearchOptions{IgnoreMissing: true})
		if err != nil {
			return fmt.Errorf("collect debug image urls from %s: %w", index, err)
		}
		if after = collectURLBuckets(urls, result); after == nil {
			return nil
		}
	}
}

func (s *EventService) collectPlotURLs(ctx context.Context, company string, ids []string, urls map[string]struct{}) error {
	index := "events-plot-" + strings.ToLower(company)
	body := map[string]any{
		"size":    urlPageSize,
		"_source": []string{"source_urls"},
		"query": map[string]any{"bool": map[string]any{"must": []any{
			map[string]any{"terms": map[string]any{"task": ids}},
			map[string]any{"exists": map[string]any{"field": "source_urls"}},
		}}},
	}
	result, err := s.search.Search(ctx, index, body, eventmetric.SearchOptions{IgnoreMissing: true, Scroll: plotScroll})
	if err != nil {
		return fmt.Errorf("collect plot urls from %s: %w", index, err)
	}
	scrollID, _ := result["_scroll_id"].(string)
	if scrollID != "" {
		defer func() { _ = s.search.ClearScroll(context.WithoutCancel(ctx), scrollID) }()
	}
	for collectSourceURLs(urls, result) > 0 && scrollID != "" {
		if result, err = s.search.Scroll(ctx, scrollID, plotScroll); err != nil {
			return fmt.Errorf("scroll plot urls from %s: %w", index, err)
		}
		if next, _ := result["_scroll_id"].(string); next != "" {
			scrollID = next
		}
	}
	return nil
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
	_, err := s.scheduler.Schedule(ctx, company, user, taskID, urls, false)
	return err
}

// collectURLBuckets adds the composite buckets' urls to target and returns the after_key of the next page, if any.
func collectURLBuckets(target map[string]struct{}, result map[string]any) map[string]any {
	aggregations, _ := result["aggregations"].(map[string]any)
	agg, _ := aggregations["debug_images"].(map[string]any)
	buckets, _ := agg["buckets"].([]any)
	for _, raw := range buckets {
		bucket, _ := raw.(map[string]any)
		key, _ := bucket["key"].(map[string]any)
		if url, _ := key["url"].(string); url != "" {
			target[url] = struct{}{}
		}
	}
	if len(buckets) == 0 {
		return nil
	}
	after, _ := agg["after_key"].(map[string]any)
	return after
}

// collectSourceURLs adds the hits' source_urls to target and returns the number of hits.
func collectSourceURLs(target map[string]struct{}, result map[string]any) int {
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
	return len(items)
}

func sortedURLs(set map[string]struct{}) []string {
	result := make([]string, 0, len(set))
	for url := range set {
		result = append(result, url)
	}
	sort.Strings(result)
	return result
}
