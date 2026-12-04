package queue

import (
	"context"
	"fmt"
	"strings"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/model"
)

const taskNameField = "entries.task.name"

var queueFields = []string{
	"id", "name", "display_name", "company", "created", "tags",
	"system_tags", "entries", "last_update", "metadata", "resources",
}

// ListInput carries a prepared get_all/get_all_ex request.
type ListInput struct {
	Params           map[string]any
	MaxTaskEntries   int
	CountTaskEntries bool
	// Extended joins tasks, adds workers and entry counts (get_all_ex).
	Extended bool
}

// ListResult holds the queue documents and extra response params such as scroll_id.
type ListResult struct {
	Queues []map[string]any
	Extra  map[string]any
}

func (s *Service) hiddenTags() []string {
	if s.HiddenTags != nil {
		return s.HiddenTags
	}
	return defaultHiddenTags
}

// hiddenFor returns the tags to hide unless the request names queues explicitly.
func (s *Service) hiddenFor(data map[string]any) []string {
	if truthy(data["search_hidden"]) || truthy(data["id"]) || truthy(data["name"]) {
		return nil
	}
	return s.hiddenTags()
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case []any:
		return len(t) > 0
	case []string:
		return len(t) > 0
	case float64:
		return t != 0
	}
	return true
}

func processMetadataPath(path string) (string, error) {
	parts := strings.Split(path, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return "", domain.ErrValidation("invalid field", domain.KV{Key: "path", Value: path})
	}
	for i, p := range parts {
		escaped, err := escapeKey(unescapeKey(p))
		if err != nil {
			return "", err
		}
		parts[i] = escaped
	}
	return strings.Join(parts, "."), nil
}

func escapePaths(paths []string) ([]string, error) {
	out := make([]string, len(paths))
	for i, p := range paths {
		if strings.HasPrefix(p, "metadata.") || strings.HasPrefix(p, "-metadata.") {
			escaped, err := processMetadataPath(p)
			if err != nil {
				return nil, err
			}
			p = escaped
		}
		out[i] = p
	}
	return out, nil
}

// prepareListParams conforms legacy tags and escapes metadata paths in a get_all request.
func prepareListParams(req *model.Request) (map[string]any, error) {
	data := make(map[string]any, len(req.Data))
	for k, v := range req.Data {
		data[k] = v
	}
	if rawTags, ok := data["tags"]; ok {
		tags := toStringSlice(rawTags)
		system := toStringSlice(data["system_tags"])
		ct, cs := conformTags(req, tags, system)
		if !equalStrings(ct, tags) {
			data["tags"] = ct
		}
		if !equalStrings(cs, system) {
			data["system_tags"] = cs
		}
	}
	escaped := make(map[string]any, len(data))
	for k, v := range data {
		if strings.HasPrefix(k, "metadata.") || strings.HasPrefix(k, "-metadata.") {
			ek, err := processMetadataPath(k)
			if err != nil {
				return nil, err
			}
			k = ek
		}
		escaped[k] = v
	}
	if projection := projectionOf(escaped); len(projection) > 0 {
		paths, err := escapePaths(projection)
		if err != nil {
			return nil, err
		}
		delete(escaped, "only_fields")
		escaped["projection"] = paths
	}
	if order := toStringSlice(escaped["order_by"]); len(order) > 0 {
		paths, err := escapePaths(order)
		if err != nil {
			return nil, err
		}
		escaped["order_by"] = paths
	} else if s, ok := escaped["order_by"].(string); ok && s != "" {
		paths, err := escapePaths([]string{s})
		if err != nil {
			return nil, err
		}
		escaped["order_by"] = paths
	}
	return escaped, nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func projectionOf(params map[string]any) []string {
	if p := toStringSlice(params["projection"]); len(p) > 0 {
		return p
	}
	return toStringSlice(params["only_fields"])
}

func fieldRequested(projection []string, field string) bool {
	if len(projection) == 0 {
		return true
	}
	for _, f := range projection {
		if f == "*" || f == field || strings.HasPrefix(f, field+".") {
			return true
		}
	}
	return false
}

func intParam(params map[string]any, key string) (int, bool) {
	v, ok := params[key]
	if !ok || v == nil {
		return 0, false
	}
	f, isNum := asFloat(v)
	if !isNum {
		return 0, false
	}
	return int(f), true
}

func validateScrollSize(params map[string]any) (int, error) {
	size, ok := intParam(params, "size")
	if !ok || size < 1 {
		return 0, domain.ErrValidation("Integer size parameter greater than 1 should be provided when working with scroll")
	}
	return size, nil
}

// List implements get_all and get_all_ex including scroll handling.
func (s *Service) List(ctx context.Context, company string, in ListInput) (*ListResult, error) {
	params := make(map[string]any, len(in.Params))
	for k, v := range in.Params {
		params[k] = v
	}
	query := domain.ListQuery{
		Company:        company,
		Params:         params,
		HiddenTags:     s.hiddenFor(in.Params),
		MaxTaskEntries: in.MaxTaskEntries,
		Join:           in.Extended,
	}
	workersRequested := false
	if in.Extended {
		projection := projectionOf(params)
		if len(projection) == 0 {
			projection = append(append([]string(nil), queueFields...), taskNameField)
			workersRequested = true
		} else {
			projection = append([]string(nil), projection...)
			if fieldRequested(projection, "entries") && !containsString(projection, taskNameField) {
				projection = append(projection, taskNameField)
			}
			if fieldRequested(projection, "workers") {
				workersRequested = true
				kept := projection[:0]
				for _, f := range projection {
					if f != "workers" && !strings.HasPrefix(f, "workers.") {
						kept = append(kept, f)
					}
				}
				projection = kept
			}
		}
		if len(projection) == 0 {
			projection = []string{"id"}
		}
		query.Projection = projection
	}

	extra := map[string]any{}
	var scrollID string
	var scrollPos int
	if rawScroll, ok := params["scroll_id"]; ok {
		size, err := validateScrollSize(params)
		if err != nil {
			return nil, err
		}
		if s.Scroll == nil {
			return nil, domain.ErrInternal(fmt.Errorf("scroll store is not configured"))
		}
		scrollID, _ = rawScroll.(string)
		pos, found, err := s.Scroll.Get(ctx, scrollID)
		if err != nil {
			return nil, err
		}
		if !found || scrollID == "" {
			scrollID, pos = s.newID(), 0
		}
		if truthy(params["refresh_scroll"]) {
			if pos > size {
				size = pos
			}
			params["size"] = size
			pos = 0
		}
		scrollPos = pos
		params["start"] = pos
	}

	docs, err := s.Queues.List(ctx, query)
	if err != nil {
		return nil, err
	}

	if start, ok := intParam(params, "start"); ok {
		start += len(docs)
		if scrollID != "" {
			scrollPos = start
			if err := s.Scroll.Set(ctx, scrollID, scrollPos); err != nil {
				return nil, err
			}
			extra["scroll_id"] = scrollID
		}
	}

	if in.Extended && len(docs) > 0 {
		if workersRequested {
			if err := s.attachWorkers(ctx, company, docs); err != nil {
				return nil, err
			}
		}
		if in.CountTaskEntries {
			if err := s.attachEntryCounts(ctx, docs); err != nil {
				return nil, err
			}
		}
	}
	return &ListResult{Queues: docs, Extra: extra}, nil
}

func containsString(list []string, v string) bool {
	for _, i := range list {
		if i == v {
			return true
		}
	}
	return false
}

func (s *Service) attachWorkers(ctx context.Context, company string, docs []map[string]any) error {
	if s.Workers == nil {
		return domain.ErrInternal(fmt.Errorf("worker repository is not configured"))
	}
	workers, err := s.Workers.List(ctx, company)
	if err != nil {
		return newDataError("failed loading worker entries", err)
	}
	byQueue := map[string][]domain.Worker{}
	for _, w := range workers {
		for _, q := range w.Queues {
			byQueue[q] = append(byQueue[q], w)
		}
	}
	for _, doc := range docs {
		id, _ := doc["id"].(string)
		list := make([]any, 0, len(byQueue[id]))
		for _, w := range byQueue[id] {
			item := map[string]any{"name": w.ID, "ip": w.IP, "key": w.Key, "task": nil}
			if w.Task != nil {
				item["task"] = map[string]any{"id": w.Task.ID, "name": w.Task.Name}
			}
			list = append(list, item)
		}
		doc["workers"] = list
	}
	return nil
}

func newDataError(msg string, err error) *domain.APIError {
	return &domain.APIError{
		Code: 500, Subcode: 100,
		Msg:  "general data error (" + msg + "): err=" + err.Error(),
		Data: map[string]any{"err": err.Error()},
	}
}

func (s *Service) attachEntryCounts(ctx context.Context, docs []map[string]any) error {
	ids := make([]string, 0, len(docs))
	for _, d := range docs {
		if id, ok := d["id"].(string); ok {
			ids = append(ids, id)
		}
	}
	counts, err := s.Queues.EntryCounts(ctx, ids)
	if err != nil {
		return err
	}
	for _, d := range docs {
		id, _ := d["id"].(string)
		if n, ok := counts[id]; ok {
			d["entries_count"] = n
		} else {
			d["entries_count"] = nil
		}
	}
	return nil
}
