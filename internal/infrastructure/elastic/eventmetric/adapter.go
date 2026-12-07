package eventmetric

import (
	"context"

	eventapp "github.com/clearml/clearml-server/internal/application/eventmetric"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

// Adapter exposes the Elasticsearch store as the event metric application port.
type Adapter struct {
	store *Store
}

func NewAdapter(client *elasticsearch.Client) eventapp.EventStore {
	return Adapter{store: NewStore(client)}
}

func (a Adapter) IndexExists(ctx context.Context, index string) (bool, error) {
	return a.store.IndexExists(ctx, index)
}

func (a Adapter) Search(ctx context.Context, index string, body map[string]any, opts eventapp.SearchOptions) (map[string]any, error) {
	return a.store.Search(ctx, index, body, SearchOptions{Scroll: opts.Scroll, IgnoreMissing: opts.IgnoreMissing})
}

func (a Adapter) Scroll(ctx context.Context, scrollID, keepAlive string) (map[string]any, error) {
	return a.store.Scroll(ctx, scrollID, keepAlive)
}

func (a Adapter) ClearScroll(ctx context.Context, scrollID string) error {
	return a.store.ClearScroll(ctx, scrollID)
}

func (a Adapter) Count(ctx context.Context, index string, body map[string]any) (int64, error) {
	return a.store.Count(ctx, index, body)
}

func (a Adapter) SearchHistogram(ctx context.Context, index string, body map[string]any, agg string) ([]eventapp.MetricHistogram, error) {
	return a.store.SearchHistogram(ctx, index, body, agg)
}
