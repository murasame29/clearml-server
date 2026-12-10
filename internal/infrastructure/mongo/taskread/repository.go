// Package taskread is the Mongo adapter of the read-only task endpoints.
package taskread

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	defaultPageSize  = 500
	defaultScrollTTL = 600 * time.Second
)

var externalTaskTypes = []string{
	"training", "testing", "inference", "data_processing", "application", "monitor",
	"controller", "report", "optimizer", "service", "qc", "custom",
}

// Options tunes the repository; zero values use the server defaults.
type Options struct {
	MaxPageSize int
	ScrollTTL   time.Duration
}

// Repository implements contract.Repository on top of MongoDB.
type Repository struct {
	db          *mongo.Database
	scroll      *scrollStore
	maxPageSize int
}

var _ contract.Repository = (*Repository)(nil)

func NewRepository(db *mongo.Database, opts Options) *Repository {
	if opts.MaxPageSize <= 0 {
		opts.MaxPageSize = defaultPageSize
	}
	if opts.ScrollTTL <= 0 {
		opts.ScrollTTL = defaultScrollTTL
	}
	return &Repository{
		db:          db,
		scroll:      newScrollStore(sharedstate.New(db, nil), opts.ScrollTTL),
		maxPageSize: opts.MaxPageSize,
	}
}

func toAPIError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*contract.Error](err); ok {
		return err
	}
	var cmdErr mongo.CommandError
	if errors.As(err, &cmdErr) && cmdErr.Code == 51091 {
		return contract.InvalidRegexError("")
	}
	return contract.InternalError("", contract.KV{Key: "err", Value: err.Error()})
}

func permFilter(spec *classSpec, company string, allowPublic bool) bson.M {
	if spec.noCompany {
		return bson.M{}
	}
	if allowPublic && company != "" {
		return bson.M{"company": bson.M{"$in": bson.A{company, ""}}}
	}
	if allowPublic {
		return bson.M{"company": ""}
	}
	return bson.M{"company": company}
}

// withDenied adds project $nin to the company filter; no denied projects leaves the filter untouched.
func withDenied(spec *classSpec, filter bson.M, denied []string) bson.M {
	if len(denied) == 0 || !spec.hasField("project") {
		return filter
	}
	return combine(opAnd, filter, bson.M{"project": bson.M{"$nin": toAnySlice(denied)}})
}

func toAnySlice(in []string) bson.A {
	out := make(bson.A, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

func findByIDsFilter(unique []any, company string, allowPublic bool, denied []string) bson.M {
	return combine(opAnd, bson.M{"_id": bson.M{"$in": unique}}, withDenied(taskClass, permFilter(taskClass, company, allowPublic), denied))
}

func (r *Repository) FindTasksByID(ctx context.Context, company string, denied []string, ids []string, allowPublic bool, only []string) ([]contract.Document, error) {
	unique := uniqueStrings(ids)
	if len(unique) == 0 {
		return []contract.Document{}, nil
	}
	filter := findByIDsFilter(unique, company, allowPublic, denied)
	coll := r.db.Collection(taskClass.collection)

	// A limited find can validate the entire request unless there are more IDs than the page can hold.
	if len(unique) > r.maxPageSize {
		count, err := coll.CountDocuments(ctx, filter)
		if err != nil {
			return nil, toAPIError(err)
		}
		if count != int64(len(unique)) {
			return nil, contract.InvalidTaskID(ids)
		}
	}

	find := options.Find().SetLimit(int64(r.maxPageSize))
	if len(only) > 0 {
		find.SetProjection(includeProjection(only))
	} else {
		find.SetProjection(excludeProjection(taskClass.exclude))
	}
	cur, err := coll.Find(ctx, filter, find)
	if err != nil {
		return nil, toAPIError(err)
	}
	raws, err := decodeAll(ctx, cur)
	if err != nil {
		return nil, toAPIError(err)
	}
	if len(unique) <= r.maxPageSize && len(raws) != len(unique) {
		return nil, contract.InvalidTaskID(ids)
	}
	docs := make([]contract.Document, 0, len(raws))
	for _, raw := range raws {
		if len(only) > 0 {
			d, _ := normalize(raw).(map[string]any)
			if id, ok := d["_id"]; ok {
				d["id"] = id
				delete(d, "_id")
			}
			docs = append(docs, d)
			continue
		}
		d := toProperDoc(taskClass, raw)
		excludeFields(d, []string{"company_origin", "enqueue_status"})
		docs = append(docs, d)
	}
	return docs, nil
}

func taskTypesFilter(company string, denied []string, withProjects bool, allProjects []string) bson.M {
	filter := withDenied(taskClass, permFilter(taskClass, company, true), denied)
	if withProjects {
		filter = combine(opAnd, filter, bson.M{"project": bson.M{"$in": toAnySlice(allProjects)}})
	}
	return filter
}

func (r *Repository) TaskTypes(ctx context.Context, company string, denied []string, projects []string) ([]string, error) {
	var all []string
	if len(projects) > 0 {
		var err error
		all, err = r.ProjectsWithChildren(ctx, projects)
		if err != nil {
			return nil, err
		}
	}
	filter := taskTypesFilter(company, denied, len(projects) > 0, all)
	var types []string
	if err := r.db.Collection(taskClass.collection).Distinct(ctx, "type", filter).Decode(&types); err != nil {
		return nil, toAPIError(err)
	}
	var out []string
	for _, t := range types {
		if contains(externalTaskTypes, t) {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out, nil
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

func (r *Repository) ProjectsWithChildren(ctx context.Context, ids []string) ([]string, error) {
	cur, err := r.db.Collection(projectClass.collection).Find(ctx,
		bson.M{"path": bson.M{"$in": toAnySlice(ids)}},
		options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, toAPIError(err)
	}
	raws, err := decodeAll(ctx, cur)
	if err != nil {
		return nil, toAPIError(err)
	}
	set := map[string]struct{}{}
	for _, id := range ids {
		set[id] = struct{}{}
	}
	for _, raw := range raws {
		if id, ok := raw["_id"].(string); ok {
			set[id] = struct{}{}
		}
	}
	return sortedKeys(set), nil
}

func configurationNamesPipeline(company string, denied []string, ids []string, skipEmpty bool) bson.A {
	match := bson.M{"company": bson.M{"$in": bson.A{"", company}}, "_id": bson.M{"$in": toAnySlice(ids)}}
	if len(denied) > 0 {
		match["project"] = bson.M{"$nin": toAnySlice(denied)}
	}
	pipeline := bson.A{
		bson.M{"$match": match},
		bson.M{"$project": bson.M{"items": bson.M{"$objectToArray": "$configuration"}}},
		bson.M{"$unwind": "$items"},
	}
	if skipEmpty {
		pipeline = append(pipeline, bson.M{"$match": bson.M{"items.v.value": bson.M{"$nin": bson.A{nil, ""}}}})
	}
	return append(pipeline, bson.M{"$group": bson.M{"_id": "$_id", "names": bson.M{"$addToSet": "$items.k"}}})
}

func (r *Repository) ConfigurationNames(ctx context.Context, company string, denied []string, ids []string, skipEmpty bool) (map[string][]string, error) {
	pipeline := configurationNamesPipeline(company, denied, ids, skipEmpty)
	cur, err := r.db.Collection(taskClass.collection).Aggregate(ctx, pipeline, options.Aggregate().SetAllowDiskUse(true))
	if err != nil {
		return nil, toAPIError(err)
	}
	raws, err := decodeAll(ctx, cur)
	if err != nil {
		return nil, toAPIError(err)
	}
	out := make(map[string][]string, len(raws))
	for _, raw := range raws {
		id, _ := raw["_id"].(string)
		var names []string
		if list, ok := normalize(raw["names"]).([]any); ok {
			for _, n := range list {
				if s, isStr := n.(string); isStr {
					names = append(names, s)
				}
			}
		}
		out[id] = names
	}
	return out, nil
}

func listScopeFilter(filter bson.M, company string, denied []string, allowPublic, excludeHidden bool) bson.M {
	filter = combine(opAnd, filter, withDenied(taskClass, permFilter(taskClass, company, allowPublic), denied))
	if excludeHidden {
		filter = combine(opAnd, filter, bson.M{"system_tags": bson.M{"$ne": "hidden"}})
	}
	return filter
}

// ListTasks ports Task.get_many / Task.get_many_with_join.
func (r *Repository) ListTasks(ctx context.Context, req contract.ListRequest) (contract.ListResult, error) {
	params := make(map[string]any, len(req.Params))
	maps.Copy(params, req.Params)
	filter, err := buildTaskFilter(params)
	if err != nil {
		return contract.ListResult{}, err
	}
	filter = listScopeFilter(filter, req.Company, req.DeniedProjects, req.AllowPublic, req.ExcludeHidden)

	var helper *projectionHelper
	var override []string
	hasOverride := false
	if req.Join {
		helper, err = newProjectionHelper(taskClass, getProjection(params, nil, false), true)
		if err != nil {
			return contract.ListResult{}, err
		}
		if helper.hasProjection {
			override, hasOverride = helper.docProjection, true
		}
	}

	var collation *options.Collation
	for _, key := range sortedKeys(params) {
		if c := collationOverride(taskClass, key); c != nil {
			collation = c
			break
		}
	}

	var scrollID string
	var state *scrollState
	if _, ok := params["scroll_id"]; ok {
		size, err := validateScrollSize(params)
		if err != nil {
			return contract.ListResult{}, err
		}
		id, _ := params["scroll_id"].(string)
		state, err = r.scroll.getOrCreate(ctx, id)
		if err != nil {
			return contract.ListResult{}, err
		}
		if b, _ := params["refresh_scroll"].(bool); b {
			params["size"] = max(state.Position, size)
			state.Position = 0
		}
		params["start"] = state.Position
	}

	docs, err := r.getManyDicts(ctx, manyArgs{
		spec: taskClass, filter: filter, params: params,
		override: override, hasOverride: hasOverride, collation: collation,
	})
	if err != nil {
		return contract.ListResult{}, err
	}

	if startVal, ok := params["start"]; ok {
		start, _ := toInt(startVal)
		params["start"] = start + len(docs)
		if state != nil {
			state.Position = start + len(docs)
			if err := r.scroll.set(ctx, state); err != nil {
				return contract.ListResult{}, err
			}
			scrollID = state.ID
		}
	}

	if helper != nil {
		fetch := func(cls *classSpec, projection []string, ids []string) ([]map[string]any, error) {
			return r.fetchByIDs(ctx, cls, req.Company, req.DeniedProjects, req.AllowPublic, projection, ids)
		}
		if err := helper.project(docs, fetch); err != nil {
			return contract.ListResult{}, err
		}
	}
	return contract.ListResult{Tasks: docs, ScrollID: scrollID}, nil
}

func fetchByIDsFilter(spec *classSpec, company string, denied []string, allowPublic bool, ids []string) bson.M {
	return combine(opAnd, bson.M{"_id": bson.M{"$in": toAnySlice(ids)}}, withDenied(spec, permFilter(spec, company, allowPublic), denied))
}

// fetchByIDs is the join sub-query: get_many_with_join(query=id__in) of a referenced class.
func (r *Repository) fetchByIDs(ctx context.Context, spec *classSpec, company string, denied []string, allowPublic bool, projection, ids []string) ([]map[string]any, error) {
	helper, err := newProjectionHelper(spec, projection, true)
	if err != nil {
		return nil, err
	}
	filter := fetchByIDsFilter(spec, company, denied, allowPublic, ids)
	args := manyArgs{spec: spec, filter: filter, params: map[string]any{}}
	if helper.hasProjection {
		args.override, args.hasOverride = helper.docProjection, true
	}
	docs, err := r.getManyDicts(ctx, args)
	if err != nil {
		return nil, err
	}
	fetch := func(cls *classSpec, proj []string, sub []string) ([]map[string]any, error) {
		return r.fetchByIDs(ctx, cls, company, denied, allowPublic, proj, sub)
	}
	if err := helper.project(docs, fetch); err != nil {
		return nil, err
	}
	return docs, nil
}

func collationOverride(spec *classSpec, field string) *options.Collation {
	for _, c := range spec.collations {
		if strings.HasPrefix(field, c.prefix) || strings.HasPrefix(field, "-"+c.prefix) {
			return &options.Collation{Locale: "en_US", NumericOrdering: true}
		}
	}
	return nil
}
