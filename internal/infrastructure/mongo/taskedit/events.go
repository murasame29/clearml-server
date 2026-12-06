package taskedit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const (
	eventsChunk   = 100
	debugImages   = "training_debug_image"
	plotEvents    = "plot"
	sourceURLsKey = "source_urls"
)

var storagePrefixes = []struct{ prefix, kind string }{
	{"s3://", "s3"}, {"azure://", "azure"}, {"gs://", "gs"},
	{"https://", "fileserver"}, {"http://", "fileserver"},
}

type events struct {
	es   *elasticsearch.Client
	urls *mongo.Collection
	now  clock.NowFunc
}

func eventsIndex(company, eventType string) string {
	return "events-" + eventType + "-" + strings.ToLower(company)
}

func (e *events) DeleteEvents(ctx context.Context, company string, ids []string, _ bool, _ bool) error {
	for start := 0; start < len(ids); start += eventsChunk {
		end := min(start+eventsChunk, len(ids))
		body, _ := json.Marshal(map[string]any{"query": map[string]any{"terms": map[string]any{"task": ids[start:end]}}})
		res, err := e.es.DeleteByQuery([]string{eventsIndex(company, "*")}, bytes.NewReader(body),
			e.es.DeleteByQuery.WithContext(ctx),
			e.es.DeleteByQuery.WithConflicts("proceed"),
			e.es.DeleteByQuery.WithRefresh(true),
		)
		if err != nil {
			return fmt.Errorf("delete events: delete by query: %w", err)
		}
		if _, err := decode(res, true); err != nil {
			return err
		}
	}
	return nil
}

func (e *events) DeleteEventsAndCollectURLs(ctx context.Context, company string, ids []string, model, wait bool) ([]string, error) {
	urls := map[string]bool{}
	for start := 0; start < len(ids); start += eventsChunk {
		end := min(start+eventsChunk, len(ids))
		if err := e.debugImageURLs(ctx, company, ids[start:end], urls); err != nil {
			return nil, err
		}
		if err := e.plotURLs(ctx, company, ids[start:end], urls); err != nil {
			return nil, err
		}
	}
	if err := e.DeleteEvents(ctx, company, ids, model, wait); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(urls))
	for u := range urls {
		out = append(out, u)
	}
	return out, nil
}

func decode(res *esapi.Response, ignoreMissing bool) (map[string]any, error) {
	defer res.Body.Close()
	if res.StatusCode == 404 && ignoreMissing {
		return nil, nil
	}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("decode: read all: %w", err)
	}
	if res.IsError() {
		return nil, fmt.Errorf("elasticsearch: %s", strings.TrimSpace(string(raw)))
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode: unmarshal: %w", err)
	}
	return out, nil
}

func (e *events) indexExists(ctx context.Context, index string) (bool, error) {
	res, err := e.es.Indices.Exists([]string{index}, e.es.Indices.Exists.WithContext(ctx))
	if err != nil {
		return false, fmt.Errorf("index exists: %w", err)
	}
	defer res.Body.Close()
	return res.StatusCode == 200, nil
}

func (e *events) debugImageURLs(ctx context.Context, company string, ids []string, urls map[string]bool) error {
	index := eventsIndex(company, debugImages)
	if ok, err := e.indexExists(ctx, index); err != nil || !ok {
		return err
	}
	var after map[string]any
	for {
		composite := map[string]any{"size": 1000, "sources": []any{map[string]any{"url": map[string]any{"terms": map[string]any{"field": "url"}}}}}
		if after != nil {
			composite["after"] = after
		}
		body, _ := json.Marshal(map[string]any{
			"size": 0,
			"aggs": map[string]any{"debug_images": map[string]any{"composite": composite}},
			"query": map[string]any{"bool": map[string]any{"must": []any{
				map[string]any{"terms": map[string]any{"task": ids}},
				map[string]any{"exists": map[string]any{"field": "url"}},
			}}},
		})
		res, err := e.es.Search(e.es.Search.WithContext(ctx), e.es.Search.WithIndex(index), e.es.Search.WithBody(bytes.NewReader(body)))
		if err != nil {
			return fmt.Errorf("debug image urls: search: %w", err)
		}
		out, err := decode(res, true)
		if err != nil || out == nil {
			return err
		}
		agg, _ := out["aggregations"].(map[string]any)
		di, _ := agg["debug_images"].(map[string]any)
		buckets, _ := di["buckets"].([]any)
		for _, b := range buckets {
			key, _ := b.(map[string]any)["key"].(map[string]any)
			if u, ok := key["url"].(string); ok {
				urls[u] = true
			}
		}
		after, _ = di["after_key"].(map[string]any)
		if after == nil {
			return nil
		}
	}
}

func (e *events) plotURLs(ctx context.Context, company string, ids []string, urls map[string]bool) error {
	index := eventsIndex(company, plotEvents)
	if ok, err := e.indexExists(ctx, index); err != nil || !ok {
		return err
	}
	body, _ := json.Marshal(map[string]any{
		"size":    1000,
		"_source": []string{sourceURLsKey},
		"query": map[string]any{"bool": map[string]any{"must": []any{
			map[string]any{"terms": map[string]any{"task": ids}},
			map[string]any{"exists": map[string]any{"field": sourceURLsKey}},
		}}},
	})
	res, err := e.es.Search(e.es.Search.WithContext(ctx), e.es.Search.WithIndex(index),
		e.es.Search.WithBody(bytes.NewReader(body)), e.es.Search.WithScroll(10*time.Minute))
	if err != nil {
		return fmt.Errorf("plot urls: search: %w", err)
	}
	out, err := decode(res, true)
	for err == nil && out != nil {
		hits, _ := out["hits"].(map[string]any)
		items, _ := hits["hits"].([]any)
		if len(items) == 0 {
			break
		}
		for _, h := range items {
			src, _ := h.(map[string]any)["_source"].(map[string]any)
			list, _ := src[sourceURLsKey].([]any)
			for _, u := range list {
				if s, ok := u.(string); ok {
					urls[s] = true
				}
			}
		}
		scrollID, _ := out["_scroll_id"].(string)
		if scrollID == "" {
			break
		}
		var next *esapi.Response
		next, err = e.es.Scroll(e.es.Scroll.WithContext(ctx), e.es.Scroll.WithScrollID(scrollID), e.es.Scroll.WithScroll(10*time.Minute))
		if err != nil {
			return fmt.Errorf("plot urls: scroll: %w", err)
		}
		out, err = decode(next, true)
	}
	return err
}

func storageType(url string) string {
	for _, s := range storagePrefixes {
		if strings.HasPrefix(url, s.prefix) {
			return s.kind
		}
	}
	return ""
}

// ScheduleForDelete queues the urls of supported storages in the url_to_delete collection.
func (e *events) ScheduleForDelete(ctx context.Context, company, user, taskID string, urls []string) error {
	now := e.now.Now()
	scheduled := map[string]bool{}
	for _, url := range urls {
		kind := storageType(url)
		if kind == "" || scheduled[kind+"|"+url] {
			continue
		}
		scheduled[kind+"|"+url] = true
		doc := bson.M{
			"_id": newID(), "company": company, "user": user, "url": url, "task": taskID,
			"created": now, "storage_type": kind, "type": "file", "retry_count": int64(0), "status": "created",
		}
		if _, err := e.urls.InsertOne(ctx, doc); err != nil {
			if !mongo.IsDuplicateKeyError(err) {
				return fmt.Errorf("schedule for delete: insert one: %w", err)
			}
			_, err = e.urls.UpdateOne(ctx, bson.M{"company": company, "url": url}, bson.M{
				"$set":   bson.M{"user": user, "task": taskID, "created": now, "retry_count": int64(0), "status": "created"},
				"$unset": bson.M{"last_failure_time": "", "last_failure_reason": ""},
			})
			if err != nil {
				return fmt.Errorf("schedule for delete: update one: %w", err)
			}
		}
	}
	return nil
}
