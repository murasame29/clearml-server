package tasklifecycle

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/infrastructure/elastic/eventmetric"
)

type fakeSearcher struct {
	search  func(index string, body map[string]any, opts eventmetric.SearchOptions) (map[string]any, error)
	scrolls []map[string]any
	cleared []string
}

func (f *fakeSearcher) Search(_ context.Context, index string, body map[string]any, opts eventmetric.SearchOptions) (map[string]any, error) {
	return f.search(index, body, opts)
}

func (f *fakeSearcher) Scroll(context.Context, string, string) (map[string]any, error) {
	next := f.scrolls[0]
	f.scrolls = f.scrolls[1:]
	return next, nil
}

func (f *fakeSearcher) ClearScroll(_ context.Context, id string) error {
	f.cleared = append(f.cleared, id)
	return nil
}

func compositePage(after map[string]any, urls ...string) map[string]any {
	buckets := make([]any, 0, len(urls))
	for _, u := range urls {
		buckets = append(buckets, map[string]any{"key": map[string]any{"url": u}})
	}
	agg := map[string]any{"buckets": buckets}
	if after != nil {
		agg["after_key"] = after
	}
	return map[string]any{"aggregations": map[string]any{"debug_images": agg}}
}

func plotHits(scrollID string, urls ...any) map[string]any {
	hits := make([]any, 0, len(urls))
	for _, u := range urls {
		hits = append(hits, map[string]any{"_source": map[string]any{"source_urls": u}})
	}
	return map[string]any{"_scroll_id": scrollID, "hits": map[string]any{"hits": hits}}
}

func TestCollectURLsPagesCompositeAndScrollsPlots(t *testing.T) {
	var afters []any
	f := &fakeSearcher{scrolls: []map[string]any{plotHits("s2", []any{"p2"}), plotHits("s3")}}
	f.search = func(index string, body map[string]any, _ eventmetric.SearchOptions) (map[string]any, error) {
		if strings.HasPrefix(index, "events-plot-") {
			return plotHits("s1", "p1", []any{"p0"}), nil
		}
		composite := body["aggs"].(map[string]any)["debug_images"].(map[string]any)["composite"].(map[string]any)
		afters = append(afters, composite["after"])
		if composite["after"] == nil {
			return compositePage(map[string]any{"url": "b"}, "a", "b"), nil
		}
		return compositePage(nil, "c"), nil
	}
	got, err := (&EventService{search: f}).CollectURLs(context.Background(), "Co", []string{"t1"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b", "c", "p0", "p1", "p2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("urls = %v, want %v", got, want)
	}
	if len(afters) != 2 || afters[1].(map[string]any)["url"] != "b" {
		t.Fatalf("after keys = %v", afters)
	}
	if !reflect.DeepEqual(f.cleared, []string{"s3"}) {
		t.Fatalf("cleared scrolls = %v", f.cleared)
	}
}

func TestCollectURLsReturnsSearchErrors(t *testing.T) {
	boom := errors.New("es down")
	for _, failOn := range []string{"events-training_debug_image-", "events-plot-"} {
		f := &fakeSearcher{}
		f.search = func(index string, _ map[string]any, _ eventmetric.SearchOptions) (map[string]any, error) {
			if strings.HasPrefix(index, failOn) {
				return nil, boom
			}
			return map[string]any{}, nil
		}
		urls, err := (&EventService{search: f}).CollectURLs(context.Background(), "co", []string{"t1"})
		if !errors.Is(err, boom) || urls != nil {
			t.Fatalf("%s: urls=%v err=%v", failOn, urls, err)
		}
	}
}
