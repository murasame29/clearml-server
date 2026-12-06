package eventmetric

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/elastic/go-elasticsearch/v8/esapi"

	eventapp "github.com/clearml/clearml-server/internal/application/eventmetric"
	"github.com/clearml/clearml-server/internal/infrastructure/elastic/esjson"
)

// SearchHistogram runs a metrics > variants > histogram aggregation and decodes only the bucket fields.
func (s *Store) SearchHistogram(ctx context.Context, index string, body map[string]any, agg string) ([]eventapp.MetricHistogram, error) {
	if s == nil || s.client == nil {
		return nil, ErrNoClient
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode search body: %w", err)
	}
	res, err := s.client.Search(
		s.client.Search.WithContext(ctx),
		s.client.Search.WithIndex(strings.Split(index, ",")...),
		s.client.Search.WithBody(bytes.NewReader(payload)),
	)
	if err != nil {
		return nil, fmt.Errorf("search %s: %w", index, err)
	}
	return decodeHistogram(res, agg)
}

func decodeHistogram(res *esapi.Response, agg string) ([]eventapp.MetricHistogram, error) {
	defer res.Body.Close()
	if res.IsError() {
		var raw bytes.Buffer
		_, _ = raw.ReadFrom(res.Body)
		return nil, fmt.Errorf("elasticsearch error %s: %s", res.Status(), strings.TrimSpace(raw.String()))
	}
	var out []eventapp.MetricHistogram
	err := esjson.ReadBody(res.Body, func(body []byte) (err error) {
		out, err = parseHistogram(body, agg)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("decode elasticsearch response: %w", err)
	}
	return out, nil
}

func parseHistogram(body []byte, agg string) ([]eventapp.MetricHistogram, error) {
	p := esjson.New(body)
	var out []eventapp.MetricHistogram
	err := p.Object(func(key []byte) error {
		if string(key) != "aggregations" {
			return p.Skip()
		}
		return member(p, "metrics", func() error {
			return buckets(p, func() error {
				var m eventapp.MetricHistogram
				err := p.Object(func(key []byte) (err error) {
					switch string(key) {
					case "key":
						m.Key, err = p.Any()
					case "variants":
						err = buckets(p, func() error {
							v, err := parseVariant(p, agg)
							m.Variants = append(m.Variants, v)
							return err
						})
					default:
						err = p.Skip()
					}
					return err
				})
				out = append(out, m)
				return err
			})
		})
	})
	if err != nil {
		return nil, err
	}
	return out, p.Done()
}

func parseVariant(p *esjson.Parser, agg string) (eventapp.VariantHistogram, error) {
	var v eventapp.VariantHistogram
	err := p.Object(func(key []byte) (err error) {
		switch string(key) {
		case "key":
			v.Key, err = p.Any()
		case agg:
			err = buckets(p, func() error {
				b, err := parseBucket(p)
				v.Buckets = append(v.Buckets, b)
				return err
			})
		default:
			err = p.Skip()
		}
		return err
	})
	return v, err
}

func parseBucket(p *esjson.Parser) (eventapp.HistogramBucket, error) {
	var b eventapp.HistogramBucket
	err := p.Object(func(key []byte) (err error) {
		switch string(key) {
		case "key":
			b.Key, err = p.Any()
		case "key_as_string":
			b.KeyAsString, err = p.Any()
		case "avg_val":
			err = member(p, "value", func() (err error) {
				b.Avg, err = p.Any()
				return err
			})
		default:
			err = p.Skip()
		}
		return err
	})
	return b, err
}

// member calls fn for the named member of the next object and skips the others.
func member(p *esjson.Parser, name string, fn func() error) error {
	return p.Object(func(key []byte) error {
		if string(key) == name {
			return fn()
		}
		return p.Skip()
	})
}

// buckets calls fn for each element of the "buckets" array of the next object.
func buckets(p *esjson.Parser, fn func() error) error {
	return member(p, "buckets", func() error { return p.Array(fn) })
}
