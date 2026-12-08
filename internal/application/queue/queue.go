// Package queue serves the read-only queues.* endpoints on top of the Kueue LocalQueue catalog.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/clearml/clearml-server/internal/application/launcher/domain"
	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

const defaultPageSize = 500

// Counter counts the tasks that wait for or occupy a Job of a queue.
type Counter interface {
	CountActive(ctx context.Context, queueID string) (int64, error)
}

// Service implements queues.get_all, get_all_ex, get_by_id, get_default and get_num_entries.
type Service struct {
	Catalog domain.Catalog
	Counts  Counter
}

// Register registers the endpoints.
func (s *Service) Register(registry model.Registry) error {
	v := model.Version{Major: 2, Minor: 4}
	defs := []struct {
		name     string
		min      model.Version
		fn       func(context.Context, *model.Request) (any, error)
		internal bool
	}{
		{"queues.get_by_id", v, s.getByID, false},
		{"queues.get_default", v, s.getDefault, false},
		{"queues.get_all", v, s.getAll, false},
		{"queues.get_all_ex", v, s.getAll, true},
		{"queues.get_num_entries", model.Version{Major: 2, Minor: 15}, s.getNumEntries, false},
	}
	for _, d := range defs {
		ep := model.Endpoint{Name: d.name, MinVersion: d.min, Handler: s.handle(d.fn), Authorize: true, Internal: d.internal}
		if err := registry.Register(ep); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) handle(fn func(context.Context, *model.Request) (any, error)) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		if req.Identity == nil {
			return model.Error(401, 0, "missing identity", nil)
		}
		if s.Catalog == nil {
			return apierr.InternalError.New("queue catalog is not configured").Response()
		}
		data, err := fn(ctx, req)
		if err != nil {
			if apiErr, ok := errors.AsType[*apierr.Error](err); ok {
				return apiErr.Response()
			}
			return apierr.InternalError.New(err.Error()).Response()
		}
		return model.OK(data)
	}
}

func str(data map[string]any, key string) (string, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return "", nil
	}
	s, isStr := v.(string)
	if !isStr {
		return "", apierr.ValidationError.New(fmt.Sprintf("data.%s must be string", key))
	}
	return s, nil
}

func required(data map[string]any, key string) (string, error) {
	if v, ok := data[key]; !ok || v == nil {
		return "", apierr.ValidationError.New(fmt.Sprintf("data must contain ['%s'] properties", key))
	}
	return str(data, key)
}

func queueDoc(q domain.Queue) map[string]any {
	systemTags := []string{}
	if q.Default {
		systemTags = append(systemTags, "default")
	}
	return map[string]any{
		"id": q.ID, "name": q.Name, "company": "", "tags": []string{}, "system_tags": systemTags,
		"entries": []any{}, "metadata": map[string]any{},
	}
}

func (s *Service) getByID(ctx context.Context, req *model.Request) (any, error) {
	id, err := required(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	q, err := s.Catalog.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if q == nil {
		return nil, apierr.InvalidQueueID.New("", "id", id)
	}
	return map[string]any{"queue": queueDoc(*q)}, nil
}

func (s *Service) getDefault(ctx context.Context, _ *model.Request) (any, error) {
	all, err := s.Catalog.List(ctx)
	if err != nil {
		return nil, err
	}
	var defaults []domain.Queue
	for _, q := range all {
		if q.Default {
			defaults = append(defaults, q)
		}
	}
	switch len(defaults) {
	case 0:
		return nil, apierr.NoDefaultQueue.New("")
	case 1:
		return map[string]any{"id": defaults[0].ID, "name": defaults[0].Name}, nil
	}
	ids := make([]string, len(defaults))
	for i, q := range defaults {
		ids[i] = q.ID
	}
	return nil, apierr.MultipleDefaultQueues.New("", "queues", ids)
}

func stringList(data map[string]any, key string) ([]string, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, apierr.ValidationError.New(fmt.Sprintf("data.%s must be array", key))
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, apierr.ValidationError.New(fmt.Sprintf("data.%s must contain strings", key))
		}
		out = append(out, s)
	}
	return out, nil
}

func intField(data map[string]any, key string) (int, bool, error) {
	v, ok := data[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	switch n := v.(type) {
	case float64:
		return int(n), true, nil
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil, err
	case int:
		return n, true, nil
	}
	return 0, false, apierr.ValidationError.New(fmt.Sprintf("data.%s must be integer", key))
}

// getAll filters by id, name (regular expression) and pages the result. Only these parameters apply because the
// catalog has no tags, users or timestamps to filter on.
func (s *Service) getAll(ctx context.Context, req *model.Request) (any, error) {
	ids, err := stringList(req.Data, "id")
	if err != nil {
		return nil, err
	}
	pattern, err := str(req.Data, "name")
	if err != nil {
		return nil, err
	}
	var re *regexp.Regexp
	if pattern != "" {
		if re, err = regexp.Compile("(?i)" + pattern); err != nil {
			return nil, apierr.ValidationError.New("name: invalid regular expression")
		}
	}
	all, err := s.Catalog.List(ctx)
	if err != nil {
		return nil, err
	}
	matched := make([]domain.Queue, 0, len(all))
	for _, q := range all {
		if len(ids) > 0 && !slices.Contains(ids, q.ID) {
			continue
		}
		if re != nil && !re.MatchString(q.Name) {
			continue
		}
		matched = append(matched, q)
	}
	page, hasPage, err := intField(req.Data, "page")
	if err != nil {
		return nil, err
	}
	size, hasSize, err := intField(req.Data, "page_size")
	if err != nil {
		return nil, err
	}
	if hasPage || hasSize {
		if size <= 0 {
			size = defaultPageSize
		}
		from := min(max(page, 0)*size, len(matched))
		matched = matched[from:min(from+size, len(matched))]
	}
	only, err := stringList(req.Data, "only_fields")
	if err != nil {
		return nil, err
	}
	docs := make([]any, 0, len(matched))
	for _, q := range matched {
		docs = append(docs, project(queueDoc(q), only))
	}
	return map[string]any{"queues": docs}, nil
}

// project keeps the requested top-level fields; id is always returned.
func project(doc map[string]any, fields []string) map[string]any {
	if len(fields) == 0 {
		return doc
	}
	out := map[string]any{"id": doc["id"]}
	for _, f := range fields {
		root, _, _ := strings.Cut(strings.TrimPrefix(f, "-"), ".")
		if v, ok := doc[root]; ok {
			out[root] = v
		}
	}
	return out
}

func (s *Service) getNumEntries(ctx context.Context, req *model.Request) (any, error) {
	id, err := required(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	q, err := s.Catalog.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if q == nil {
		return nil, apierr.InvalidQueueID.New("", "id", id)
	}
	if s.Counts == nil {
		return nil, apierr.InternalError.New("queue statistics are not configured")
	}
	n, err := s.Counts.CountActive(ctx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"num": n}, nil
}
