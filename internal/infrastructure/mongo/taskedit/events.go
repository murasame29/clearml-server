package taskedit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
)

const eventsChunk = 100

// URLCollector returns the external urls referenced by the events of tasks or models.
type URLCollector interface {
	CollectURLs(ctx context.Context, company string, ids []string) ([]string, error)
}

// URLScheduler queues external urls in url_to_delete; it is the only writer of that collection.
type URLScheduler interface {
	Schedule(ctx context.Context, company, user, taskID string, urls []string, canDeleteFolders bool) ([]string, error)
}

type events struct {
	es        *elasticsearch.Client
	collector URLCollector
	scheduler URLScheduler
}

func eventsIndex(company, eventType string) string {
	return "events-" + eventType + "-" + strings.ToLower(company)
}

func (e *events) DeleteEvents(ctx context.Context, company string, ids []string, _ bool, _ bool) error {
	for start := 0; start < len(ids); start += eventsChunk {
		end := min(start+eventsChunk, len(ids))
		body, err := json.Marshal(map[string]any{"query": map[string]any{"terms": map[string]any{"task": ids[start:end]}}})
		if err != nil {
			return fmt.Errorf("delete events: marshal query: %w", err)
		}
		res, err := e.es.DeleteByQuery([]string{eventsIndex(company, "*")}, bytes.NewReader(body),
			e.es.DeleteByQuery.WithContext(ctx),
			e.es.DeleteByQuery.WithConflicts("proceed"),
			e.es.DeleteByQuery.WithRefresh(true),
		)
		if err != nil {
			return fmt.Errorf("delete events: delete by query: %w", err)
		}
		if err := checkResponse(res); err != nil {
			return err
		}
	}
	return nil
}

func (e *events) DeleteEventsAndCollectURLs(ctx context.Context, company string, ids []string, model, wait bool) ([]string, error) {
	urls, err := e.collector.CollectURLs(ctx, company, ids)
	if err != nil {
		return nil, fmt.Errorf("delete events and collect urls: %w", err)
	}
	if err := e.DeleteEvents(ctx, company, ids, model, wait); err != nil {
		return nil, err
	}
	return urls, nil
}

// ScheduleForDelete queues the urls of supported storages for the async deletion job.
func (e *events) ScheduleForDelete(ctx context.Context, company, user, taskID string, urls []string) error {
	if _, err := e.scheduler.Schedule(ctx, company, user, taskID, urls, false); err != nil {
		return fmt.Errorf("schedule for delete: %w", err)
	}
	return nil
}

// checkResponse drains the response and turns a missing index (404) into success.
func checkResponse(res *esapi.Response) error {
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return nil
	}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("elasticsearch: read response: %w", err)
	}
	if res.IsError() {
		return fmt.Errorf("elasticsearch: %s", strings.TrimSpace(string(raw)))
	}
	return nil
}
