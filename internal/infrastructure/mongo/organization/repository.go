package organization

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	scrollKeyPrefix    = "<class 'apiserver.database.model.base.GetMixin.GetManyScrollState'>/"
	scrollTTL          = 600 * time.Second
	defaultTagsTTL     = 3600 * time.Second
	tagsDummy          = "__dummy__"
	hiddenSystemTag    = "hidden"
	tagsCacheNameTask  = "Task"
	tagsCacheNameModel = "Model"
)

// Repository is the Mongo/Redis implementation of the organization application repository.
type Repository struct {
	db        *mongo.Database
	redis     *redis.Client
	workloads WorkloadsConfig
	now       func() time.Time
}

// NewRepository builds a repository; redis may be nil when only Mongo backed calls are needed.
func NewRepository(db *mongo.Database, rc *redis.Client, now func() time.Time) *Repository {
	if now == nil {
		now = time.Now
	}
	return &Repository{db: db, redis: rc, workloads: DefaultWorkloadsConfig(), now: now}
}

// DB exposes the backend database for sibling repositories.
func (r *Repository) DB() *mongo.Database { return r.db }

// NewID generates a ClearML style entity id.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func optionsProjection(p bson.M) *options.FindOptionsBuilder {
	return options.Find().SetProjection(p)
}

func distinctIDs(ctx context.Context, db *mongo.Database, coll string, filter bson.M) ([]string, error) {
	cur, err := db.Collection(coll).Find(ctx, filter, optionsProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	ids := make([]string, 0, len(docs))
	for _, d := range docs {
		if id, ok := d["_id"].(string); ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (r *Repository) needRedis() error {
	if r.redis == nil {
		return apierr.DataError.New("redis is not available")
	}
	return nil
}

// --- Redis helpers ---

// SetEx stores a value with a TTL.
func (r *Repository) SetEx(ctx context.Context, key string, ttl time.Duration, value []byte) error {
	if err := r.needRedis(); err != nil {
		return err
	}
	return wrapErr(r.redis.Set(ctx, key, value, ttl).Err())
}

// Get reads a value; found is false when the key is missing.
func (r *Repository) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if err := r.needRedis(); err != nil {
		return nil, false, err
	}
	v, err := r.redis.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	return v, err == nil, wrapErr(err)
}

// GetScroll implements ScrollStore.
func (r *Repository) GetScroll(ctx context.Context, id string) (int, bool, error) {
	raw, found, err := r.Get(ctx, scrollKeyPrefix+id)
	if err != nil || !found {
		return 0, false, err
	}
	var st struct {
		Position int `json:"position"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return 0, false, apierr.DataError.New("invalid scroll state")
	}
	return st.Position, true, nil
}

// SetScroll implements ScrollStore.
func (r *Repository) SetScroll(ctx context.Context, id string, position int) error {
	raw, _ := json.Marshal(map[string]any{"_id": id, "position": position})
	return r.SetEx(ctx, scrollKeyPrefix+id, scrollTTL, raw)
}

// --- tags ---

func tagsCacheKey(company, field, className string, filter [][2]any) string {
	var filterStr string
	if len(filter) > 0 {
		parts := []string{"filter"}
		for _, f := range filter {
			parts = append(parts, f[0].(string))
			parts = append(parts, f[1].([]string)...)
		}
		filterStr = strings.Join(parts, "_")
	}
	var parts []string
	for _, p := range []string{field, company, className, filterStr} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "_")
}

// Tags returns the (cached) distinct tags and optionally system tags of tasks or models.
func (r *Repository) Tags(ctx context.Context, company, entity string, includeSystem bool, filter map[string][]any) (map[string][]string, error) {
	coll, className := "task", tagsCacheNameTask
	if entity == "model" {
		coll, className = "model", tagsCacheNameModel
	}
	fields := []string{"tags"}
	if includeSystem {
		fields = append(fields, "system_tags")
	}
	var ordered [][2]any
	var clauses []bson.M
	clauses = append(clauses, bson.M{"company": company})
	for _, name := range []string{"tags", "system_tags"} {
		vals := filter[name]
		if len(vals) == 0 {
			continue
		}
		strs := make([]string, len(vals))
		for i, v := range vals {
			strs[i] = fmt.Sprint(v)
			if v == nil {
				strs[i] = "None"
			}
		}
		ordered = append(ordered, [2]any{name, strs})
		q, err := ListFieldQuery(name, vals)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, q)
	}
	query := and(clauses...)
	ret := map[string][]string{}
	for _, field := range fields {
		key := tagsCacheKey(company, field, className, ordered)
		if r.redis != nil {
			cached, err := r.redis.LRange(ctx, key, 0, -1).Result()
			if err != nil {
				return nil, wrapErr(err)
			}
			if len(cached) > 0 {
				ret[field] = cached[1:]
				continue
			}
		}
		var tags []string
		res := r.db.Collection(coll).Distinct(ctx, field, query)
		if err := res.Err(); err != nil {
			return nil, wrapErr(err)
		}
		if err := res.Decode(&tags); err != nil {
			return nil, wrapErr(err)
		}
		if r.redis != nil {
			vals := make([]any, 0, len(tags)+1)
			vals = append(vals, tagsDummy)
			for _, t := range tags {
				vals = append(vals, t)
			}
			if err := r.redis.RPush(ctx, key, vals...).Err(); err != nil {
				return nil, wrapErr(err)
			}
			if err := r.redis.Expire(ctx, key, defaultTagsTTL).Err(); err != nil {
				return nil, wrapErr(err)
			}
		}
		ret[field] = tags
	}
	return ret, nil
}

// Users returns the id/name/avatar of the company users.
func (r *Repository) Users(ctx context.Context, company string) ([]map[string]any, error) {
	cur, err := r.db.Collection("user").Find(ctx, bson.M{"company": company},
		optionsProjection(bson.M{"avatar": 1, "name": 1, "company": 1}))
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	out := make([]map[string]any, 0, len(docs))
	for _, d := range docs {
		out = append(out, map[string]any{"id": d["_id"], "name": d["name"], "avatar": d["avatar"]})
	}
	return out, nil
}

var entityOptions = map[string]Options{"project": ProjectOptions, "task": TaskOptions, "model": ModelOptions}

// Count ports get_count (and the limited variant) for projects, tasks and models.
func (r *Repository) Count(ctx context.Context, entity, company string, data map[string]any, allowPublic, excludeHidden bool, limit int) (int, error) {
	opts, ok := entityOptions[entity]
	if !ok {
		return 0, apierr.ValidationError.New("unsupported entity", "entity", entity)
	}
	params := make(map[string]any, len(data))
	maps.Copy(params, data)
	q, err := BuildQuery(company, params, opts, allowPublic)
	if err != nil {
		return 0, err
	}
	if excludeHidden {
		q = and(q, bson.M{"system_tags": bson.M{"$ne": hiddenSystemTag}})
	}
	return Count(ctx, r.db, entity, q, limit)
}

// ProjectsWithSelectedChildren ports ProjectBLL.get_projects_with_selected_children for active users.
func (r *Repository) ProjectsWithSelectedChildren(ctx context.Context, company string, users, projectIDs []string, allowPublic bool) ([]string, error) {
	if len(users) == 0 {
		return nil, apierr.ValidationError.New("Either active users or children_condition should be specified")
	}
	base := and(PermQuery(company, allowPublic), bson.M{"user": bson.M{"$in": users}})
	projectQ, taskQ, modelQ := base, base, base
	if len(projectIDs) > 0 {
		withChildren, err := r.idsWithChildren(ctx, projectIDs)
		if err != nil {
			return nil, err
		}
		projectQ = and(projectQ, bson.M{"_id": bson.M{"$in": withChildren}})
		taskQ = and(taskQ, bson.M{"project": bson.M{"$in": withChildren}})
		modelQ = and(modelQ, bson.M{"project": bson.M{"$in": withChildren}})
	}
	found := map[string]bool{}
	ids, err := distinctIDs(ctx, r.db, "project", projectQ)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		found[id] = true
	}
	for coll, q := range map[string]bson.M{"task": taskQ, "model": modelQ} {
		var vals []string
		res := r.db.Collection(coll).Distinct(ctx, "project", q)
		if err := res.Err(); err != nil {
			return nil, wrapErr(err)
		}
		if err := res.Decode(&vals); err != nil {
			return nil, wrapErr(err)
		}
		for _, v := range vals {
			if v != "" {
				found[v] = true
			}
		}
	}
	if len(found) == 0 {
		return []string{}, nil
	}
	list := make([]string, 0, len(found))
	for id := range found {
		list = append(list, id)
	}
	selected, err := r.idsWithParents(ctx, list)
	if err != nil {
		return nil, err
	}
	if len(projectIDs) == 0 {
		return selected, nil
	}
	want := map[string]bool{}
	for _, id := range projectIDs {
		want[id] = true
	}
	out := []string{}
	for _, id := range selected {
		if want[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

func (r *Repository) idsWithChildren(ctx context.Context, ids []string) ([]string, error) {
	children, err := distinctIDs(ctx, r.db, "project", bson.M{"path": bson.M{"$in": ids}})
	if err != nil {
		return nil, err
	}
	return uniq(append(append([]string(nil), ids...), children...)), nil
}

func (r *Repository) idsWithParents(ctx context.Context, ids []string) ([]string, error) {
	cur, err := r.db.Collection("project").Find(ctx, bson.M{"_id": bson.M{"$in": ids}}, optionsProjection(bson.M{"path": 1}))
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	set := map[string]bool{}
	for _, d := range docs {
		if id, ok := d["_id"].(string); ok {
			set[id] = true
		}
		if path, ok := d["path"].(bson.A); ok {
			for _, p := range path {
				if s, ok := p.(string); ok {
					set[s] = true
				}
			}
		}
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

// IDsWithChildren returns the ids together with all their sub project ids.
func (r *Repository) IDsWithChildren(ctx context.Context, ids []string) ([]string, error) {
	return r.idsWithChildren(ctx, ids)
}

// GetMany returns task or model documents for download (escaping and conforming included).
func (r *Repository) GetMany(ctx context.Context, entity, company string, params map[string]any, allowPublic bool) ([]map[string]any, error) {
	return GetEntitiesWithJoin(ctx, r.db, r, entity, company, params, allowPublic, nil)
}

// GetEntitiesWithJoin implements the shared get_all_ex style retrieval for tasks and models.
func GetEntitiesWithJoin(ctx context.Context, db *mongo.Database, scroll ScrollStore, entity, company string,
	params map[string]any, allowPublic bool, ret map[string]any) ([]map[string]any, error) {
	var (
		e     Entity
		extra bson.M
		err   error
	)
	switch entity {
	case "task":
		e = TaskEntity
		if params, err = EscapeQuery(params, EscapeTaskPaths); err != nil {
			return nil, err
		}
		if !truthy(params["search_hidden"]) && !truthy(params["id"]) {
			extra = bson.M{"system_tags": bson.M{"$ne": hiddenSystemTag}}
		}
	case "model":
		e = ModelEntity
		if params, err = EscapeQuery(params, EscapeMetadataPaths); err != nil {
			return nil, err
		}
	default:
		return nil, apierr.ValidationError.New(fmt.Sprintf("Unsupported entity type: %s", entity))
	}
	return GetManyWithJoin(ctx, db, e, FindParams{Company: company, Params: params, Extra: extra,
		AllowPublic: allowPublic, Scroll: scroll, NewID: NewID}, ret)
}

// ProjectBasename returns the basename of a project.
func (r *Repository) ProjectBasename(ctx context.Context, id string) (string, bool, error) {
	var doc bson.M
	err := r.db.Collection("project").FindOne(ctx, bson.M{"_id": id}, options.FindOne().SetProjection(bson.M{"basename": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", false, nil
	}
	if err != nil {
		return "", false, apierr.DataError.New(err.Error())
	}
	name, _ := doc["basename"].(string)
	return name, true, nil
}

// Workloads returns the project usage breakdown.
func (r *Repository) Workloads(ctx context.Context, company string, projectIDs []string, from, to string, includeDev bool, breakdown, usage []string) (map[string]any, error) {
	return ProjectWorkloads(ctx, r.db, r.workloads, WorkloadsParams{
		Company: company, ProjectIDs: projectIDs, FromDate: from, ToDate: to,
		IncludeDevelopment: includeDev, BreakdownKeys: breakdown, UsageFields: usage, Now: r.now(),
	})
}
