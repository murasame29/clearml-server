// Package eventmetric provides the Elasticsearch access layer for event metric queries.
package eventmetric

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"

	"github.com/clearml/clearml-server/internal/infrastructure/elastic/esjson"
)

// ErrNoClient is returned when the store has no Elasticsearch client.
var ErrNoClient = errors.New("elasticsearch client is not configured")

// Store runs raw Elasticsearch requests and decodes responses into generic maps.
type Store struct {
	client *elasticsearch.Client
}

// NewStore wraps an Elasticsearch client. A nil client yields a store that fails every call.
func NewStore(client *elasticsearch.Client) *Store {
	return &Store{client: client}
}

// SearchOptions tunes a single search call.
type SearchOptions struct {
	// Scroll is the scroll keep-alive such as "1h". Empty disables scrolling.
	Scroll string
	// IgnoreMissing turns a 404 response into an empty result.
	IgnoreMissing bool
}

// IndexExists reports whether all the comma-separated indices exist.
func (s *Store) IndexExists(ctx context.Context, index string) (bool, error) {
	if s == nil || s.client == nil {
		return false, ErrNoClient
	}
	res, err := s.client.Indices.Exists(strings.Split(index, ","), s.client.Indices.Exists.WithContext(ctx))
	if err != nil {
		return false, fmt.Errorf("check index %s: %w", index, err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("check index %s: %s", index, res.Status())
}

// Search executes a search request against the comma-separated indices.
func (s *Store) Search(ctx context.Context, index string, body map[string]any, opts SearchOptions) (map[string]any, error) {
	if s == nil || s.client == nil {
		return nil, ErrNoClient
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode search body: %w", err)
	}
	options := []func(*esapi.SearchRequest){
		s.client.Search.WithContext(ctx),
		s.client.Search.WithIndex(strings.Split(index, ",")...),
		s.client.Search.WithBody(bytes.NewReader(payload)),
	}
	if opts.Scroll != "" {
		options = append(options, s.client.Search.WithScroll(parseKeepAlive(opts.Scroll)))
	}
	res, err := s.client.Search(options...)
	if err != nil {
		return nil, fmt.Errorf("search %s: %w", index, err)
	}
	return decodeResponse(res, opts.IgnoreMissing)
}

// Scroll fetches the next page of a scroll.
func (s *Store) Scroll(ctx context.Context, scrollID, keepAlive string) (map[string]any, error) {
	if s == nil || s.client == nil {
		return nil, ErrNoClient
	}
	res, err := s.client.Scroll(
		s.client.Scroll.WithContext(ctx),
		s.client.Scroll.WithScrollID(scrollID),
		s.client.Scroll.WithScroll(parseKeepAlive(keepAlive)),
	)
	if err != nil {
		return nil, fmt.Errorf("scroll: %w", err)
	}
	return decodeResponse(res, false)
}

// ClearScroll releases a scroll context. Unknown scrolls are not an error.
func (s *Store) ClearScroll(ctx context.Context, scrollID string) error {
	if s == nil || s.client == nil {
		return ErrNoClient
	}
	res, err := s.client.ClearScroll(
		s.client.ClearScroll.WithContext(ctx),
		s.client.ClearScroll.WithScrollID(scrollID),
	)
	if err != nil {
		return fmt.Errorf("clear scroll: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() && res.StatusCode != http.StatusNotFound && res.StatusCode != http.StatusBadRequest {
		return fmt.Errorf("clear scroll: %s", res.Status())
	}
	return nil
}

// Count returns the number of documents matching the query in body.
func (s *Store) Count(ctx context.Context, index string, body map[string]any) (int64, error) {
	if s == nil || s.client == nil {
		return 0, ErrNoClient
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return 0, fmt.Errorf("encode count body: %w", err)
	}
	res, err := s.client.Count(
		s.client.Count.WithContext(ctx),
		s.client.Count.WithIndex(strings.Split(index, ",")...),
		s.client.Count.WithBody(bytes.NewReader(payload)),
	)
	if err != nil {
		return 0, fmt.Errorf("count %s: %w", index, err)
	}
	out, err := decodeResponse(res, false)
	if err != nil {
		return 0, err
	}
	number, ok := out["count"].(json.Number)
	if !ok {
		return 0, errors.New("count: unexpected response")
	}
	n, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("count: parse number: %w", err)
	}
	return n, nil
}

func decodeResponse(res *esapi.Response, ignoreMissing bool) (map[string]any, error) {
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound && ignoreMissing {
		return map[string]any{}, nil
	}
	if res.IsError() {
		var raw bytes.Buffer
		_, _ = raw.ReadFrom(res.Body)
		return nil, fmt.Errorf("elasticsearch error %s: %s", res.Status(), strings.TrimSpace(raw.String()))
	}
	var out map[string]any
	err := esjson.ReadBody(res.Body, func(body []byte) (err error) {
		out, err = esjson.DecodeMap(body)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("decode elasticsearch response: %w", err)
	}
	return out, nil
}

func parseKeepAlive(value string) time.Duration {
	if d, err := time.ParseDuration(value); err == nil {
		return d
	}
	return time.Hour
}
