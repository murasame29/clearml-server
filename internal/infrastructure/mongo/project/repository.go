package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var collections = map[domain.Kind]string{
	domain.KindProject: "project",
	domain.KindTask:    "task",
	domain.KindModel:   "model",
	domain.KindUser:    "user",
	domain.KindCompany: "company",
}

var numericCollation = &options.Collation{Locale: "en_US", NumericOrdering: true}

// Repository implements domain.Repository on MongoDB.
type Repository struct {
	db  *mongo.Database
	now clock.NowFunc
}

var _ domain.Repository = (*Repository)(nil)

// New creates a repository over the backend database db.
func New(db *mongo.Database, now clock.NowFunc) *Repository {
	return &Repository{db: db, now: now}
}

func (r *Repository) coll(kind domain.Kind) *mongo.Collection {
	return r.db.Collection(collections[kind])
}

func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if mongo.IsDuplicateKeyError(err) {
		return domain.ErrDuplicate
	}
	if strings.Contains(strings.ToLower(err.Error()), "regular expression") {
		return fmt.Errorf("%w: %w", domain.ErrInvalidRegex, err)
	}
	return err
}

func decodeAll(ctx context.Context, cur *mongo.Cursor) ([]domain.Doc, error) {
	var raw []bson.M
	if err := cur.All(ctx, &raw); err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Doc, len(raw))
	for i, m := range raw {
		out[i] = normalizeMap(map[string]any(m))
	}
	return out, nil
}

func (r *Repository) Find(ctx context.Context, kind domain.Kind, q domain.FindQuery) ([]domain.Doc, error) {
	filter, err := ToFilter(q.Cond)
	if err != nil {
		return nil, err
	}
	opts := options.Find()
	text := q.SearchText != ""
	if text {
		filter = append(filter, bson.E{Key: "$text", Value: bson.D{{Key: "$search", Value: q.SearchText}}})
	}
	hasScoreSort := false
	for _, s := range q.Sort {
		hasScoreSort = hasScoreSort || s.TextScore
	}
	if proj := projectionDoc(q.Include, q.Exclude, text && hasScoreSort); len(proj) > 0 {
		opts.SetProjection(proj)
	}
	if sort := sortDoc(q.Sort); len(sort) > 0 {
		opts.SetSort(sort)
	}
	if q.Skip > 0 {
		opts.SetSkip(q.Skip)
	}
	if q.Limit > 0 {
		opts.SetLimit(q.Limit)
	}
	cur, err := r.coll(kind).Find(ctx, filter, opts)
	if err != nil {
		return nil, mapErr(err)
	}
	return decodeAll(ctx, cur)
}

func (r *Repository) Count(ctx context.Context, kind domain.Kind, cond domain.Cond) (int64, error) {
	filter, err := ToFilter(cond)
	if err != nil {
		return 0, err
	}
	n, err := r.coll(kind).CountDocuments(ctx, filter)
	return n, mapErr(err)
}

func (r *Repository) Distinct(ctx context.Context, kind domain.Kind, cond domain.Cond, field string) ([]any, error) {
	filter, err := ToFilter(cond)
	if err != nil {
		return nil, err
	}
	var vals []any
	if err := r.coll(kind).Distinct(ctx, dbField(field), filter).Decode(&vals); err != nil {
		return nil, mapErr(err)
	}
	for i, v := range vals {
		vals[i] = normalize(v)
	}
	return vals, nil
}

// Insert stores the document; created and last_update are stamped here.
func (r *Repository) Insert(ctx context.Context, kind domain.Kind, doc domain.Doc) error {
	now := r.now.Now()
	doc["created"], doc["last_update"] = now, now
	_, err := r.coll(kind).InsertOne(ctx, toDBDoc(doc))
	return mapErr(err)
}

func (r *Repository) Update(ctx context.Context, kind domain.Kind, cond domain.Cond, upd domain.Update) (int64, error) {
	filter, err := ToFilter(cond)
	if err != nil {
		return 0, err
	}
	set := bson.D{}
	unset := bson.D{}
	now := r.now.Now()
	for _, k := range sortedKeys(upd.Set) {
		if v := upd.Set[k]; v == nil {
			unset = append(unset, bson.E{Key: k, Value: 1})
		} else {
			set = append(set, bson.E{Key: k, Value: array(v)})
		}
	}
	for _, k := range upd.Now {
		set = append(set, bson.E{Key: k, Value: now})
	}
	for _, k := range upd.Unset {
		unset = append(unset, bson.E{Key: k, Value: 1})
	}
	doc := bson.D{}
	if len(set) > 0 {
		doc = append(doc, bson.E{Key: "$set", Value: set})
	}
	if len(unset) > 0 {
		doc = append(doc, bson.E{Key: "$unset", Value: unset})
	}
	if len(doc) == 0 {
		return r.Count(ctx, kind, cond)
	}
	res, err := r.coll(kind).UpdateMany(ctx, filter, doc)
	if err != nil {
		return 0, mapErr(err)
	}
	return res.MatchedCount, nil
}

func (r *Repository) Delete(ctx context.Context, kind domain.Kind, cond domain.Cond) (int64, error) {
	filter, err := ToFilter(cond)
	if err != nil {
		return 0, err
	}
	res, err := r.coll(kind).DeleteMany(ctx, filter)
	if err != nil {
		return 0, mapErr(err)
	}
	return res.DeletedCount, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func (r *Repository) aggregate(ctx context.Context, kind domain.Kind, pipeline mongo.Pipeline, opts ...options.Lister[options.AggregateOptions]) ([]bson.M, error) {
	cur, err := r.coll(kind).Aggregate(ctx, pipeline, opts...)
	if err != nil {
		return nil, mapErr(err)
	}
	var out []bson.M
	if err := cur.All(ctx, &out); err != nil {
		return nil, mapErr(err)
	}
	return out, nil
}

func num(v any) int64 {
	switch n := v.(type) {
	case int32:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

func asTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case bson.DateTime:
		return t.Time().UTC(), true
	case time.Time:
		return t.UTC(), true
	}
	return time.Time{}, false
}

func idString(v any) string {
	s, _ := v.(string)
	return s
}

var taskStatuses = []string{"created", "queued", "in_progress", "stopped", "publishing", "published", "closed", "failed", "completed", "unknown"}

// TaskStatsByProject ports ProjectBLL.get_project_stats. It groups by project and status so Mongo evaluates
// four accumulators per task instead of one per status (docs/performance/backend-optimizations.md).
func (r *Repository) TaskStatsByProject(ctx context.Context, match map[string]any, since time.Time) (map[string]domain.StatusStats, error) {
	group := bson.D{
		{Key: "_id", Value: bson.D{{Key: "p", Value: "$project"}, {Key: "s", Value: "$status"}}},
		{Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}},
		{Key: "total_runtime", Value: bson.D{{Key: "$sum", Value: bson.D{{Key: "$cond", Value: bson.D{
			{Key: "if", Value: bson.D{{Key: "$and", Value: bson.A{"$started", "$completed", bson.D{{Key: "$gt", Value: bson.A{"$completed", "$started"}}}}}}},
			{Key: "then", Value: bson.D{{Key: "$floor", Value: bson.D{{Key: "$divide", Value: bson.A{bson.D{{Key: "$subtract", Value: bson.A{"$completed", "$started"}}}, 1000.0}}}}}},
			{Key: "else", Value: 0},
		}}}}}},
		// The status part of the Python condition is applied per group below.
		{Key: "completed_after", Value: bson.D{{Key: "$sum", Value: bson.D{{Key: "$cond", Value: bson.D{
			{Key: "if", Value: bson.D{{Key: "$and", Value: bson.A{"$completed", bson.D{{Key: "$gt", Value: bson.A{"$completed", since}}}}}}},
			{Key: "then", Value: 1},
			{Key: "else", Value: 0},
		}}}}}},
		{Key: "max_task_started", Value: bson.D{{Key: "$max", Value: "$started"}}},
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: rawMatch(match)}},
		{{Key: "$project", Value: bson.D{{Key: "project", Value: 1}, {Key: "status", Value: 1}, {Key: "started", Value: 1}, {Key: "completed", Value: 1}}}},
		{{Key: "$group", Value: group}},
	}
	rows, err := r.aggregate(ctx, domain.KindTask, pipeline)
	if err != nil {
		return nil, err
	}
	out := map[string]domain.StatusStats{}
	for _, row := range rows {
		key := docFields(row["_id"])
		project := idString(key["p"])
		st, ok := out[project]
		if !ok {
			st = domain.StatusStats{StatusCount: make(map[string]int64, len(taskStatuses))}
			for _, status := range taskStatuses {
				st.StatusCount[status] = 0
			}
		}
		// A missing or null status counts as unknown; other non-string values match no status.
		status, _ := key["s"].(string)
		if key["s"] == nil {
			status = "unknown"
		}
		if _, known := st.StatusCount[status]; known {
			st.StatusCount[status] += num(row["count"])
		}
		st.TotalRuntime += num(row["total_runtime"])
		if !notRecentlyCompleted[status] {
			st.RecentlyDone += num(row["completed_after"])
		}
		if t, ok := asTime(row["max_task_started"]); ok && (!st.HasMaxTaskStarted || t.After(st.MaxTaskStarted)) {
			st.MaxTaskStarted, st.HasMaxTaskStarted = t, true
		}
		out[project] = st
	}
	return out, nil
}

func docFields(v any) map[string]any {
	switch d := v.(type) {
	case bson.M:
		return d
	case map[string]any:
		return d
	case bson.D:
		m := make(map[string]any, len(d))
		for _, e := range d {
			m[e.Key] = e.Value
		}
		return m
	}
	return nil
}

// notRecentlyCompleted are the statuses excluded from completed_tasks_24h.
var notRecentlyCompleted = map[string]bool{"queued": true, "in_progress": true, "failed": true}

func (r *Repository) DatasetRuntimeByProject(ctx context.Context, match map[string]any) (map[string]domain.DatasetRuntime, error) {
	filter := rawMatch(match)
	filter = append(filter, bson.E{Key: "runtime", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$gt", Value: bson.D{}}}})
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$project", Value: bson.D{{Key: "project", Value: 1}, {Key: "runtime", Value: 1}, {Key: "last_update", Value: 1}}}},
		{{Key: "$sort", Value: bson.D{{Key: "project", Value: 1}, {Key: "last_update", Value: 1}}}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$project"}, {Key: "runtime", Value: bson.D{{Key: "$last", Value: "$runtime"}}}}}},
	}
	rows, err := r.aggregate(ctx, domain.KindTask, pipeline)
	if err != nil {
		return nil, err
	}
	out := map[string]domain.DatasetRuntime{}
	for _, row := range rows {
		rt, _ := normalize(row["runtime"]).(map[string]any)
		out[idString(row["_id"])] = domain.DatasetRuntime{FileCount: num(rt["ds_file_count"]), TotalSize: num(rt["ds_total_size"])}
	}
	return out, nil
}

func (r *Repository) CountByField(ctx context.Context, kind domain.Kind, match map[string]any, field string) (map[string]int64, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: rawMatch(match)}},
		{{Key: "$project", Value: bson.D{{Key: field, Value: 1}}}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$" + field}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	}
	rows, err := r.aggregate(ctx, kind, pipeline)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, row := range rows {
		out[idString(row["_id"])] = num(row["count"])
	}
	return out, nil
}

func (r *Repository) ChildProjectStats(ctx context.Context, match map[string]any, field string) (map[string]domain.ChildStats, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: rawMatch(match)}},
		{{Key: "$project", Value: bson.D{{Key: field, Value: 1}, {Key: "tags", Value: 1}}}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$" + field},
			{Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}},
			{Key: "tags", Value: bson.D{{Key: "$push", Value: "$tags"}}}}}},
	}
	rows, err := r.aggregate(ctx, domain.KindProject, pipeline)
	if err != nil {
		return nil, err
	}
	out := map[string]domain.ChildStats{}
	for _, row := range rows {
		cs := domain.ChildStats{Count: num(row["count"])}
		if lists, ok := row["tags"].(bson.A); ok {
			for _, l := range lists {
				if items, ok := l.(bson.A); ok {
					for _, t := range items {
						if s, ok := t.(string); ok {
							cs.Tags = append(cs.Tags, s)
						}
					}
				}
			}
		}
		out[idString(row["_id"])] = cs
	}
	return out, nil
}

func pageStages(skip, limit int64, resultValue any) []bson.D {
	return []bson.D{
		{{Key: "$skip", Value: skip}},
		{{Key: "$limit", Value: limit}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: 1}, {Key: "total", Value: bson.D{{Key: "$sum", Value: 1}}},
			{Key: "results", Value: bson.D{{Key: "$push", Value: resultValue}}}}}},
	}
}

func (r *Repository) HyperparamKeys(ctx context.Context, scope domain.Scope, skip, limit int64) (int64, []domain.KeyPair, error) {
	match := append(ScopeMatch(scope), bson.E{Key: "hyperparams", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$gt", Value: bson.D{}}}})
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$project", Value: bson.D{{Key: "sections", Value: bson.D{{Key: "$objectToArray", Value: "$hyperparams"}}}}}},
		{{Key: "$unwind", Value: "$sections"}},
		{{Key: "$project", Value: bson.D{{Key: "section", Value: "$sections.k"}, {Key: "names", Value: bson.D{{Key: "$objectToArray", Value: "$sections.v"}}}}}},
		{{Key: "$unwind", Value: "$names"}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: bson.D{{Key: "section", Value: "$section"}, {Key: "name", Value: "$names.k"}}}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_id.section", Value: 1}, {Key: "_id.name", Value: 1}}}},
	}
	pipeline = append(pipeline, pageStages(skip, limit, "$$ROOT")...)
	rows, err := r.aggregate(ctx, domain.KindTask, pipeline)
	if err != nil || len(rows) == 0 {
		return 0, nil, err
	}
	var pairs []domain.KeyPair
	if results, ok := normalize(rows[0]["results"]).([]any); ok {
		for _, item := range results {
			m, _ := item.(map[string]any)
			id, _ := m["id"].(map[string]any)
			pairs = append(pairs, domain.KeyPair{Section: idString(id["section"]), Name: idString(id["name"])})
		}
	}
	return num(rows[0]["total"]), pairs, nil
}

func (r *Repository) ModelMetadataKeys(ctx context.Context, scope domain.Scope, skip, limit int64) (int64, []string, error) {
	match := append(ScopeMatch(scope), bson.E{Key: "metadata", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$gt", Value: bson.D{}}}})
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$project", Value: bson.D{{Key: "metadata", Value: bson.D{{Key: "$objectToArray", Value: "$metadata"}}}}}},
		{{Key: "$unwind", Value: "$metadata"}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$metadata.k"}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_id", Value: 1}}}},
	}
	pipeline = append(pipeline, pageStages(skip, limit, "$$ROOT")...)
	rows, err := r.aggregate(ctx, domain.KindModel, pipeline)
	if err != nil || len(rows) == 0 {
		return 0, nil, err
	}
	var keys []string
	if results, ok := normalize(rows[0]["results"]).([]any); ok {
		for _, item := range results {
			m, _ := item.(map[string]any)
			keys = append(keys, idString(m["id"]))
		}
	}
	return num(rows[0]["total"]), keys, nil
}

func (r *Repository) MetricVariants(ctx context.Context, kind domain.Kind, scope domain.Scope, ids []string) ([]map[string]any, error) {
	match := ScopeMatch(scope)
	if len(ids) > 0 {
		match = append(match, bson.E{Key: "_id", Value: bson.D{{Key: "$in", Value: array(ids)}}})
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$project", Value: bson.D{{Key: "metrics", Value: bson.D{{Key: "$objectToArray", Value: "$last_metrics"}}}}}},
		{{Key: "$unwind", Value: "$metrics"}},
		{{Key: "$project", Value: bson.D{{Key: "metric", Value: "$metrics.k"}, {Key: "variants", Value: bson.D{{Key: "$objectToArray", Value: "$metrics.v"}}}}}},
		{{Key: "$unwind", Value: "$variants"}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: bson.D{{Key: "metric", Value: "$variants.v.metric"}, {Key: "variant", Value: "$variants.v.variant"}}},
			{Key: "metrics", Value: bson.D{{Key: "$addToSet", Value: bson.D{
				{Key: "metric", Value: "$variants.v.metric"}, {Key: "metric_hash", Value: "$metric"},
				{Key: "variant", Value: "$variants.v.variant"}, {Key: "variant_hash", Value: "$variants.k"},
			}}}},
		}}},
		{{Key: "$sort", Value: bson.D{{Key: "_id.metric", Value: 1}, {Key: "_id.variant", Value: 1}}}},
	}
	rows, err := r.aggregate(ctx, kind, pipeline)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if metrics, ok := row["metrics"].(bson.A); ok && len(metrics) > 0 {
			if m, ok := normalize(metrics[0]).(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

func (r *Repository) LastUpdate(ctx context.Context, kind domain.Kind, scope domain.Scope, keyPath string) (time.Time, bool, error) {
	match := append(ScopeMatch(scope), bson.E{Key: keyPath, Value: bson.D{{Key: "$exists", Value: true}}})
	opts := options.FindOne().SetProjection(bson.D{{Key: "last_update", Value: 1}}).SetSort(bson.D{{Key: "last_update", Value: -1}})
	var doc bson.M
	err := r.coll(kind).FindOne(ctx, match, opts).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, mapErr(err)
	}
	t, _ := asTime(doc["last_update"])
	return t, true, nil
}

func (r *Repository) DistinctValues(ctx context.Context, kind domain.Kind, scope domain.Scope, keyPath, pattern string, skip, limit int64) (int64, []any, error) {
	match := append(ScopeMatch(scope), bson.E{Key: keyPath, Value: bson.D{{Key: "$exists", Value: true}}})
	if pattern != "" {
		match = append(match, bson.E{Key: "$expr", Value: bson.D{{Key: "$regexMatch", Value: bson.D{
			{Key: "input", Value: "$" + keyPath + ".value"}, {Key: "regex", Value: pattern}, {Key: "options", Value: "i"},
		}}}})
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$project", Value: bson.D{{Key: "value", Value: "$" + keyPath + ".value"}}}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$value"}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_id", Value: 1}}}},
	}
	pipeline = append(pipeline, pageStages(skip, limit, "$$ROOT._id")...)
	rows, err := r.aggregate(ctx, kind, pipeline, options.Aggregate().SetCollation(numericCollation))
	if err != nil || len(rows) == 0 {
		return 0, nil, err
	}
	values, _ := normalize(rows[0]["results"]).([]any)
	return num(rows[0]["total"]), values, nil
}

func (r *Repository) DetachDeletedModels(ctx context.Context, p domain.DetachModelsParams) error {
	tasks := r.coll(domain.KindTask)
	outside := bson.D{{Key: "$nin", Value: array(p.Projects)}}
	ids := array(p.ModelIDs)
	inIDs := bson.D{{Key: "$in", Value: ids}}
	elemFilter := []any{bson.D{{Key: "elem.model", Value: inIDs}}}

	_, err := tasks.UpdateMany(ctx,
		bson.D{{Key: "project", Value: outside}, {Key: "models.input.model", Value: inIDs}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "models.input.$[elem].model", Value: p.Tombstone}}}},
		options.UpdateMany().SetArrayFilters(elemFilter))
	if err != nil {
		return mapErr(err)
	}
	if len(p.TaskIDs) == 0 {
		return nil
	}
	taskIDs := bson.D{{Key: "$in", Value: array(p.TaskIDs)}}
	_, err = tasks.UpdateMany(ctx,
		bson.D{{Key: "_id", Value: taskIDs}, {Key: "project", Value: outside}, {Key: "models.output.model", Value: inIDs}, {Key: "status", Value: "published"}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "models.output.$[elem].model", Value: p.Tombstone},
			{Key: "last_change", Value: r.now.Now()}, {Key: "last_changed_by", Value: p.User}}}},
		options.UpdateMany().SetArrayFilters(elemFilter))
	if err != nil {
		return mapErr(err)
	}
	_, err = tasks.UpdateMany(ctx,
		bson.D{{Key: "_id", Value: taskIDs}, {Key: "project", Value: outside}, {Key: "status", Value: bson.D{{Key: "$ne", Value: "published"}}}},
		bson.D{
			{Key: "$pull", Value: bson.D{{Key: "models.output", Value: bson.D{{Key: "model", Value: inIDs}}}}},
			{Key: "$set", Value: bson.D{{Key: "last_change", Value: r.now.Now()}, {Key: "last_changed_by", Value: p.User}}},
		})
	return mapErr(err)
}
