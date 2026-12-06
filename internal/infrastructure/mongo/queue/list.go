package mongoqueue

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var queueTopFields = map[string]bool{
	"id": true, "name": true, "display_name": true, "company": true, "created": true, "tags": true,
	"system_tags": true, "entries": true, "last_update": true, "metadata": true, "resources": true,
}

const joinPrefix = "entries.task."

var numericCollation = &options.Collation{Locale: "en_US", NumericOrdering: true}

func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	}
	return 0, false
}

func toStrings(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, i := range t {
			if s, ok := i.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return []string{t}
	}
	return nil
}

// paging mirrors validate_paging; size 0 means unlimited.
func paging(params map[string]any) (start, size int, err error) {
	if v, ok := params["start"]; ok && v != nil {
		start, _ = toInt(v)
		size, ok = toInt(params["size"])
		if !ok || size < 1 {
			return 0, 0, domain.ErrValidation("Integer size parameter greater than 1 should be provided when working with scroll")
		}
		return start, size, nil
	}
	page := 0
	if v, ok := params["page"]; ok && v != nil {
		page, _ = toInt(v)
	}
	if page < 0 {
		return 0, 0, domain.ErrValidation("page must be >=0", domain.KV{Key: "field", Value: "page"})
	}
	size = maxPageDef
	if v, ok := params["page_size"]; ok && v != nil {
		size, _ = toInt(v)
	}
	if size < 1 {
		return 0, 0, domain.ErrValidation("page_size must be >0", domain.KV{Key: "field", Value: "page_size"})
	}
	if size > maxPageDef {
		size = maxPageDef
	}
	return page * size, size, nil
}

func orderBy(params map[string]any) ([]string, error) {
	order := toStrings(params["order_by"])
	if len(order) == 0 {
		return nil, nil
	}
	hasID := false
	for _, f := range order {
		if f == "@text_score" {
			return nil, domain.ErrFieldsValue("text score cannot be used in order_by when search text is not used")
		}
		if f == "id" || f == "-id" {
			hasID = true
		}
	}
	if !hasID {
		order = append(append([]string(nil), order...), "id")
	}
	return order, nil
}

func sortDoc(order []string) bson.D {
	sort := bson.D{}
	for _, f := range order {
		dir := 1
		if strings.HasPrefix(f, "-") {
			dir, f = -1, f[1:]
		}
		sort = append(sort, bson.E{Key: mongoField(f), Value: dir})
	}
	return sort
}

type projection struct {
	include  []string
	exclude  []string
	joinSub  []string
	joinAll  bool
	hasEntry bool
}

// parseProjection splits the request projection into include/exclude and join sub-fields.
func parseProjection(fields []string, join bool) (*projection, error) {
	p := &projection{}
	var invalid []string
	for _, f := range fields {
		neg := strings.HasPrefix(f, "-")
		name := strings.TrimPrefix(f, "-")
		name = strings.TrimSuffix(name, ".*")
		if name == "" {
			return nil, domain.ErrInvalidFields("", domain.KV{Key: "field", Value: f}, domain.KV{Key: "object", Value: "Queue"})
		}
		if name == "*" && !neg {
			// Python expands "*" to every class field.
			for _, top := range slices.Sorted(maps.Keys(queueTopFields)) {
				if !contains(p.include, top) {
					p.include = append(p.include, top)
				}
			}
			continue
		}
		if join && !neg && strings.HasPrefix(name, joinPrefix) {
			sub := strings.TrimPrefix(name, joinPrefix)
			if strings.HasSuffix(f, ".*") && sub == "" {
				p.joinAll = true
			} else {
				p.joinSub = append(p.joinSub, sub)
			}
			p.hasEntry = true
			continue
		}
		if join && !queueTopFields[strings.SplitN(name, ".", 2)[0]] {
			invalid = append(invalid, name)
			continue
		}
		if neg {
			p.exclude = append(p.exclude, name)
		} else {
			p.include = append(p.include, name)
		}
	}
	if len(invalid) > 0 {
		return nil, domain.ErrInvalidFields("", domain.KV{Key: "fields", Value: invalid}, domain.KV{Key: "object", Value: "Queue"})
	}
	if p.hasEntry && !containsPrefix(p.include, "entries") {
		p.include = append(p.include, "entries.task")
	}
	if join && len(p.include) > 0 && !contains(p.include, "id") {
		p.include = append(p.include, "id")
	}
	return p, nil
}

func contains(list []string, v string) bool {
	return slices.Contains(list, v)
}

func containsPrefix(list []string, v string) bool {
	for _, i := range list {
		if i == v || strings.HasPrefix(i, v+".") {
			return true
		}
	}
	return false
}

// mongoProjection selects top-level fields; the slice limits returned entries.
func (p *projection) mongoProjection(maxEntries int) bson.D {
	out := bson.D{}
	seen := map[string]bool{}
	for _, f := range p.include {
		top := mongoField(strings.SplitN(f, ".", 2)[0])
		if !seen[top] {
			seen[top] = true
			out = append(out, bson.E{Key: top, Value: 1})
		}
	}
	if len(out) == 0 {
		for _, f := range p.exclude {
			if !strings.Contains(f, ".") && f != "id" {
				out = append(out, bson.E{Key: f, Value: 0})
			}
		}
	}
	if maxEntries > 0 {
		out = removeKey(out, "entries")
		out = append(out, bson.E{Key: "entries", Value: bson.D{{Key: "$slice", Value: maxEntries}}})
	}
	return out
}

func removeKey(d bson.D, key string) bson.D {
	out := bson.D{}
	for _, e := range d {
		if e.Key != key {
			out = append(out, e)
		}
	}
	return out
}

func orderedEmptyQueries(filter bson.D, field string) (nonEmpty, empty bson.D) {
	mf := mongoField(field)
	var emptyValues bson.A
	switch field {
	case "tags", "system_tags", "entries":
		emptyValues = bson.A{nil, bson.A{}}
	case "name", "display_name", "company", "id":
		emptyValues = bson.A{nil, ""}
	default:
		emptyValues = bson.A{nil}
	}
	nonEmpty = bson.D{{Key: "$and", Value: bson.A{filter, bson.D{{Key: mf, Value: bson.D{{Key: "$exists", Value: true}, {Key: "$nin", Value: emptyValues}}}}}}}
	empty = bson.D{{Key: "$and", Value: bson.A{filter, bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: mf, Value: bson.D{{Key: "$exists", Value: false}}}},
		bson.D{{Key: mf, Value: bson.D{{Key: "$in", Value: emptyValues}}}},
	}}}}}}
	return
}

func (r *QueueRepository) List(ctx context.Context, q domain.ListQuery) ([]map[string]any, error) {
	if _, ok := q.Params["search_text"]; ok && q.Params["search_text"] != nil && q.Params["search_text"] != "" {
		return nil, domain.ErrFieldsValue("text search is not supported for queues")
	}
	filter, err := buildFilter(q.Company, q.Params, q.HiddenTags)
	if err != nil {
		return nil, err
	}
	order, err := orderBy(q.Params)
	if err != nil {
		return nil, err
	}
	start, size, err := paging(q.Params)
	if err != nil {
		return nil, err
	}
	fields := toStrings(q.Params["projection"])
	if len(fields) == 0 {
		fields = toStrings(q.Params["only_fields"])
	}
	if q.Join {
		fields = q.Projection
	}
	proj, err := parseProjection(fields, q.Join)
	if err != nil {
		return nil, err
	}

	var collation *options.Collation
	for key := range q.Params {
		if strings.HasPrefix(key, "metadata.") {
			collation = numericCollation
			break
		}
	}
	filters := []bson.D{filter}
	if len(order) > 0 {
		first := order[0]
		if collation == nil && strings.Contains(strings.TrimPrefix(first, "-"), "metadata.") &&
			strings.HasPrefix(strings.TrimPrefix(first, "-"), "metadata.") {
			collation = numericCollation
		}
		if !strings.HasPrefix(first, "-") && !strings.Contains(first, "[") {
			nonEmpty, empty := orderedEmptyQueries(filter, first)
			filters = []bson.D{nonEmpty, empty}
		}
	}

	var raw []bson.M
	skip, limit := start, size
	for i, f := range filters {
		opts := options.Find()
		if len(order) > 0 {
			opts.SetSort(sortDoc(order))
		}
		if collation != nil {
			opts.SetCollation(collation)
		}
		if p := proj.mongoProjection(q.MaxTaskEntries); len(p) > 0 {
			opts.SetProjection(p)
		}
		if skip > 0 {
			opts.SetSkip(int64(skip))
		}
		opts.SetLimit(int64(limit))
		cur, err := r.queues.Find(ctx, f, opts)
		if err != nil {
			return nil, fmt.Errorf("list: find: %w", err)
		}
		var batch []bson.M
		if err := cur.All(ctx, &batch); err != nil {
			return nil, fmt.Errorf("list: all: %w", err)
		}
		raw = append(raw, batch...)
		if len(batch) > 0 {
			skip = 0
			limit -= len(batch)
		} else if i != len(filters)-1 {
			cnt, err := r.queues.CountDocuments(ctx, f)
			if err != nil {
				return nil, fmt.Errorf("list: count documents: %w", err)
			}
			if int(cnt) < skip {
				skip -= int(cnt)
			} else {
				skip = 0
			}
		}
		if limit <= 0 {
			break
		}
	}

	docs := make([]map[string]any, len(raw))
	for i, rd := range raw {
		docs[i] = properDoc(rd)
	}
	if q.Join {
		if err := r.join(ctx, docs, proj); err != nil {
			return nil, err
		}
	}
	for i, d := range docs {
		if len(proj.include) > 0 {
			d = projectPaths(d, splitPaths(proj.include)).(map[string]any)
		}
		if len(proj.exclude) > 0 {
			excludePaths(d, splitPaths(proj.exclude))
		}
		docs[i] = d
	}
	return docs, nil
}

// join expands entries.task (and company) into {id, ...} objects like the reference reference-field expansion.
func (r *QueueRepository) join(ctx context.Context, docs []map[string]any, proj *projection) error {
	var taskIDs []string
	seen := map[string]bool{}
	for _, d := range docs {
		entries, _ := d["entries"].([]any)
		for _, e := range entries {
			if em, ok := e.(map[string]any); ok {
				if id, ok := em["task"].(string); ok && id != "" && !seen[id] {
					seen[id] = true
					taskIDs = append(taskIDs, id)
				}
			}
		}
	}
	joined := map[string]map[string]any{}
	if proj.hasEntry && len(taskIDs) > 0 {
		opts := options.Find()
		if !proj.joinAll && len(proj.joinSub) > 0 {
			p := bson.D{}
			for _, f := range proj.joinSub {
				p = append(p, bson.E{Key: mongoField(f), Value: 1})
			}
			opts.SetProjection(p)
		}
		cur, err := r.tasks.Find(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: taskIDs}}}}, opts)
		if err != nil {
			return fmt.Errorf("join: find: %w", err)
		}
		var tasks []bson.M
		if err := cur.All(ctx, &tasks); err != nil {
			return fmt.Errorf("join: all: %w", err)
		}
		for _, t := range tasks {
			doc := properDoc(t)
			if !proj.joinAll && len(proj.joinSub) > 0 {
				paths := append(splitPaths(proj.joinSub), []string{"id"})
				doc = projectPaths(doc, paths).(map[string]any)
			}
			id, _ := doc["id"].(string)
			joined[id] = doc
		}
	}
	for _, d := range docs {
		if c, ok := d["company"].(string); ok {
			d["company"] = map[string]any{"id": c}
		}
		entries, _ := d["entries"].([]any)
		for _, e := range entries {
			em, ok := e.(map[string]any)
			if !ok {
				continue
			}
			id, _ := em["task"].(string)
			if id == "" {
				continue
			}
			if doc, found := joined[id]; found {
				em["task"] = copyMap(doc)
			} else {
				em["task"] = map[string]any{"id": id}
			}
		}
	}
	return nil
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	maps.Copy(out, m)
	return out
}
