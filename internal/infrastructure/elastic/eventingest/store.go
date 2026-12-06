package eventingest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"

	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"

	eventapp "github.com/clearml/clearml-server/internal/application/eventingest"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/infrastructure/elastic/esjson"
)

// Store is the Elasticsearch client adapter for event ingest.
type Store struct {
	client *elasticsearch.Client
	now    clock.NowFunc
}

func NewStore(client *elasticsearch.Client, now clock.NowFunc) *Store {
	return &Store{client: client, now: now}
}

func splitIndices(index string) []string { return strings.Split(index, ",") }

func decode(res *esapi.Response, out any) error {
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("decode: read all: %w", err)
	}
	if res.IsError() {
		return fmt.Errorf("elasticsearch %s: %s", res.Status(), strings.TrimSpace(string(body)))
	}
	if out == nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func jsonBody(v any) (io.Reader, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("json body: marshal: %w", err)
	}
	return bytes.NewReader(b), nil
}

func (s *Store) IndexExists(ctx context.Context, index string) (bool, error) {
	res, err := s.client.Indices.Exists(splitIndices(index), s.client.Indices.Exists.WithContext(ctx))
	if err != nil {
		return false, fmt.Errorf("index exists: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusOK:
		return true, nil
	case res.StatusCode == http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("elasticsearch %s checking index %s", res.Status(), index)
}

type bulkResponse struct {
	Items []map[string]struct {
		Status int `json:"status"`
		Error  any `json:"error"`
	} `json:"items"`
}

// BulkIndex writes actions with index semantics and refresh, stamping @timestamp on each document.
func (s *Store) BulkIndex(ctx context.Context, actions []eventapp.IndexAction) (int, int, error) {
	if len(actions) == 0 {
		return 0, 0, nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	stamp := s.now.Now().Format("2006-01-02T15:04:05.000") + "Z"
	for _, a := range actions {
		meta := map[string]any{"index": map[string]any{"_index": a.Index, "_id": a.ID}}
		if err := enc.Encode(meta); err != nil {
			return 0, 0, fmt.Errorf("bulk index: encode: %w", err)
		}
		doc := make(map[string]any, len(a.Source)+1)
		maps.Copy(doc, a.Source)
		doc["@timestamp"] = stamp
		if err := enc.Encode(doc); err != nil {
			return 0, 0, fmt.Errorf("bulk index: encode: %w", err)
		}
	}
	res, err := s.client.Bulk(&buf, s.client.Bulk.WithContext(ctx), s.client.Bulk.WithRefresh("true"))
	if err != nil {
		return 0, 0, fmt.Errorf("bulk index: bulk: %w", err)
	}
	var out bulkResponse
	if err := decode(res, &out); err != nil {
		return 0, 0, err
	}
	added, failed := 0, 0
	for _, item := range out.Items {
		for _, r := range item {
			if r.Status >= 300 || r.Error != nil {
				failed++
			} else {
				added++
			}
		}
	}
	return added, failed, nil
}

// decodeSearch reads a search or scroll response without reflection.
func decodeSearch(res *esapi.Response) (*eventapp.SearchResult, error) {
	defer res.Body.Close()
	out := &eventapp.SearchResult{Hits: []eventapp.Hit{}}
	err := esjson.ReadBody(res.Body, func(body []byte) error {
		if res.IsError() {
			return fmt.Errorf("elasticsearch %s: %s", res.Status(), strings.TrimSpace(string(body)))
		}
		p := esjson.New(body)
		return p.Object(func(key []byte) error {
			switch string(key) {
			case "_scroll_id":
				id, err := p.String()
				out.ScrollID = id
				return err
			case "hits":
				return readHits(p, out)
			}
			return p.Skip()
		})
	})
	if err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return out, nil
}

func readHits(p *esjson.Parser, out *eventapp.SearchResult) error {
	return p.Object(func(key []byte) error {
		switch string(key) {
		case "total":
			return p.Object(func(key []byte) error {
				if string(key) != "value" {
					return p.Skip()
				}
				n, err := p.Number()
				if err != nil {
					return err
				}
				out.Total, _ = n.Int64()
				return nil
			})
		case "hits":
			return p.Array(func() error {
				var hit eventapp.Hit
				err := p.Object(func(key []byte) error {
					switch string(key) {
					case "_id":
						id, err := p.String()
						hit.ID = id
						return err
					case "_source":
						v, err := p.Any()
						if m, ok := v.(map[string]any); ok {
							hit.Source = m
						}
						return err
					}
					return p.Skip()
				})
				out.Hits = append(out.Hits, hit)
				return err
			})
		}
		return p.Skip()
	})
}

func parseKeepAlive(v string) time.Duration {
	d, err := time.ParseDuration(v)
	if err != nil {
		return time.Hour
	}
	return d
}

func (s *Store) Search(ctx context.Context, index string, body map[string]any, scroll string) (*eventapp.SearchResult, error) {
	rd, err := jsonBody(body)
	if err != nil {
		return nil, err
	}
	opts := []func(*esapi.SearchRequest){
		s.client.Search.WithContext(ctx),
		s.client.Search.WithIndex(splitIndices(index)...),
		s.client.Search.WithBody(rd),
	}
	if scroll != "" {
		opts = append(opts, s.client.Search.WithScroll(parseKeepAlive(scroll)))
	}
	res, err := s.client.Search(opts...)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return decodeSearch(res)
}

func (s *Store) Scroll(ctx context.Context, scrollID, keepAlive string) (*eventapp.SearchResult, error) {
	res, err := s.client.Scroll(
		s.client.Scroll.WithContext(ctx),
		s.client.Scroll.WithScrollID(scrollID),
		s.client.Scroll.WithScroll(parseKeepAlive(keepAlive)),
	)
	if err != nil {
		return nil, fmt.Errorf("scroll: %w", err)
	}
	return decodeSearch(res)
}

// ClearScroll ignores 404 and 400 responses, matching the Python server.
func (s *Store) ClearScroll(ctx context.Context, scrollID string) error {
	res, err := s.client.ClearScroll(
		s.client.ClearScroll.WithContext(ctx),
		s.client.ClearScroll.WithScrollID(scrollID),
	)
	if err != nil {
		return fmt.Errorf("clear scroll: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusBadRequest || !res.IsError() {
		return nil
	}
	return fmt.Errorf("elasticsearch %s clearing scroll", res.Status())
}

func (s *Store) DeleteByQuery(ctx context.Context, index string, body map[string]any, refresh bool) (int64, error) {
	rd, err := jsonBody(body)
	if err != nil {
		return 0, err
	}
	res, err := s.client.DeleteByQuery(splitIndices(index), rd,
		s.client.DeleteByQuery.WithContext(ctx),
		s.client.DeleteByQuery.WithConflicts("proceed"),
		s.client.DeleteByQuery.WithRefresh(refresh),
	)
	if err != nil {
		return 0, fmt.Errorf("delete by query: %w", err)
	}
	var out struct {
		Deleted int64 `json:"deleted"`
	}
	if err := decode(res, &out); err != nil {
		return 0, err
	}
	return out.Deleted, nil
}
