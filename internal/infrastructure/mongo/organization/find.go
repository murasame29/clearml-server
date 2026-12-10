package organization

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"maps"
	"math"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/model"
)

const (
	maxPageSize     = 500
	numericOrdering = "numericOrdering"
)

// RefField describes a reference field (path may contain "*" for list items) and its collection.
type RefField struct {
	Path string
	Coll string
}

// Entity describes how one document class is queried.
type Entity struct {
	Coll             string
	Options          Options
	Refs             []RefField
	ExcludeByDefault []string
	CollationPrefix  []string
	Conform          func(map[string]any)
}

var (
	TaskEntity = Entity{
		Coll:    "task",
		Options: TaskOptions,
		Refs: []RefField{{"company", "company"}, {"user", "user"}, {"parent", "task"}, {"project", "project"},
			{"execution.queue", "queue"}, {"models.input.*.model", "model"}, {"models.output.*.model", "model"}},
		ExcludeByDefault: []string{"unique_metrics", "company_origin", "enqueue_status"},
		CollationPrefix:  []string{"execution.parameters.", "last_metrics.", "hyperparams."},
		Conform:          ConformTask,
	}
	ModelEntity = Entity{
		Coll:    "model",
		Options: ModelOptions,
		Refs: []RefField{{"company", "company"}, {"user", "user"}, {"parent", "model"}, {"project", "project"},
			{"task", "task"}},
		ExcludeByDefault: []string{"ui_cache", "company_origin", "unique_metrics"},
		CollationPrefix:  []string{"metadata.", "last_metrics."},
		Conform:          ConformModel,
	}
)

// ScrollStore keeps get_many scroll positions (shared between replicas in production).
type ScrollStore interface {
	GetScroll(ctx context.Context, id string) (position int, found bool, err error)
	SetScroll(ctx context.Context, id string, position int) error
}

// FindParams are the inputs of GetManyWithJoin.
type FindParams struct {
	Company     string
	Params      map[string]any
	Extra       bson.M
	AllowPublic bool
	Scroll      ScrollStore
	NewID       func() string
	// Projection overrides the request projection when non-nil.
	Projection []string
	// DeniedProjects hides tasks and models of these projects, and DeniedListable the projects themselves (also in joins).
	DeniedProjects []string
	DeniedListable []string
	// DefaultOrder is the index order the Python query planner falls back to
	// when the request has no order_by. It is applied without the empty/non-empty
	// split used for explicit ordering.
	DefaultOrder []string
}

func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int32:
		return int(t), true
	case int64:
		return int(t), true
	case float64:
		if t == math.Trunc(t) {
			return int(t), true
		}
	case json.Number:
		// Request bodies are decoded with UseNumber.
		if i, err := t.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	}
	return true
}

func validateScrollSize(params map[string]any) (int, error) {
	size, ok := toInt(params["size"])
	if !ok || size < 1 {
		return 0, apierr.ValidationError.New("Integer size parameter greater than 1 should be provided when working with scroll")
	}
	return size, nil
}

// validatePaging returns start/size; size 0 means no paging.
func validatePaging(params map[string]any) (start, size int, err error) {
	if v, ok := params["start"]; ok && v != nil {
		s, _ := toInt(v)
		size, err = validateScrollSize(params)
		return s, size, err
	}
	page := 0
	if v, ok := params["page"]; ok && v != nil {
		p, ok := toInt(v)
		if !ok {
			return 0, 0, apierr.ValidationError.New("page must be an integer", "field", "page")
		}
		page = p
	}
	if page < 0 {
		return 0, 0, apierr.ValidationError.New("page must be >=0", "field", "page")
	}
	size = maxPageSize
	if v, ok := params["page_size"]; ok && v != nil {
		ps, ok := toInt(v)
		if !ok {
			return 0, 0, apierr.ValidationError.New("page_size must be an integer", "field", "page_size")
		}
		if ps < 1 {
			return 0, 0, apierr.ValidationError.New("page_size must be >0", "field", "page_size")
		}
		size = min(ps, maxPageSize)
	}
	return page * size, size, nil
}

func orderBy(params map[string]any, searchText bool) ([]string, error) {
	order := stringList(params["order_by"])
	if len(order) == 0 {
		return nil, nil
	}
	order = append([]string(nil), order...)
	hasScore, hasID := false, false
	for i, o := range order {
		if o == "@text_score" {
			order[i] = "$text_score"
			hasScore = true
		}
		if o == "id" || o == "-id" {
			hasID = true
		}
	}
	if hasScore && !searchText {
		return nil, apierr.FieldsValueError.New("text score cannot be used in order_by when search text is not used")
	}
	if !hasID {
		order = append(order, "id")
	}
	return order, nil
}

func sortSpec(order []string) bson.D {
	var d bson.D
	for _, o := range order {
		if o == "$text_score" || o == "-$text_score" {
			d = append(d, bson.E{Key: "_text_score", Value: bson.M{"$meta": "textScore"}})
			continue
		}
		dir := 1
		if strings.HasPrefix(o, "-") {
			dir, o = -1, o[1:]
		}
		d = append(d, bson.E{Key: DBField(o), Value: dir})
	}
	return d
}

type joinSpec struct {
	ref  RefField
	only []string
}

type projectionPlan struct {
	include []string
	exclude []string
	joins   []joinSpec
}

func planProjection(e Entity, projection []string) projectionPlan {
	var plan projectionPlan
	joinSubs := map[string][]string{}
	var joinOrder []string
	excl := map[string]bool{}
	for _, f := range e.ExcludeByDefault {
		excl[f] = true
	}
	for _, f := range projection {
		neg := strings.HasPrefix(f, "-")
		name := strings.TrimLeft(f, "-")
		matched := false
		for _, ref := range e.Refs {
			rp := strings.ReplaceAll(ref.Path, ".*", "")
			if sub, ok := strings.CutPrefix(name, rp+"."); ok {
				if _, seen := joinSubs[ref.Path]; !seen {
					joinOrder = append(joinOrder, ref.Path)
				}
				if neg {
					sub = "-" + sub
				}
				joinSubs[ref.Path] = append(joinSubs[ref.Path], sub)
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		name = strings.TrimSuffix(name, ".*")
		if name == "" || name == "*" {
			continue
		}
		if neg {
			excl[name] = true
		} else {
			plan.include = append(plan.include, name)
		}
	}
	for _, p := range joinOrder {
		for _, ref := range e.Refs {
			if ref.Path == p {
				plan.joins = append(plan.joins, joinSpec{ref: ref, only: joinSubs[p]})
				if len(plan.include) > 0 {
					plan.include = append(plan.include, strings.ReplaceAll(p, ".*", ""))
				}
			}
		}
	}
	for f := range excl {
		plan.exclude = append(plan.exclude, f)
	}
	sort.Strings(plan.exclude)
	return plan
}

func (p projectionPlan) mongoProjection() bson.M {
	if len(p.include) > 0 {
		set := map[string]bool{}
		for _, f := range p.include {
			set[f] = true
		}
		for _, x := range p.exclude {
			delete(set, x)
		}
		for f := range set {
			for other := range set {
				if other != f && strings.HasPrefix(f, other+".") {
					delete(set, f)
					break
				}
			}
		}
		proj := bson.M{}
		for f := range set {
			proj[DBField(f)] = 1
		}
		return proj
	}
	if len(p.exclude) == 0 {
		return nil
	}
	proj := bson.M{}
	for _, f := range p.exclude {
		proj[DBField(f)] = 0
	}
	return proj
}

// Normalize converts decoded BSON values into JSON friendly values and renames _id to id.
func Normalize(v any) any {
	switch t := v.(type) {
	case bson.M:
		return normalizeMap(map[string]any(t))
	case map[string]any:
		return normalizeMap(t)
	case bson.D:
		m := make(map[string]any, len(t))
		for _, e := range t {
			m[e.Key] = e.Value
		}
		return normalizeMap(m)
	case bson.A:
		return normalizeList([]any(t))
	case []any:
		return normalizeList(t)
	case bson.DateTime:
		return model.Timestamp(t.Time())
	case time.Time:
		return model.Timestamp(t)
	case bson.ObjectID:
		return t.Hex()
	case bson.Decimal128:
		return t.String()
	}
	return v
}

func normalizeMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k == "_id" {
			k = "id"
		}
		out[k] = Normalize(v)
	}
	return out
}

func normalizeList(l []any) []any {
	out := make([]any, len(l))
	for i, v := range l {
		out[i] = Normalize(v)
	}
	return out
}

// walkPath calls fn for every parent map that holds the last path part.
func walkPath(node any, parts []string, fn func(parent map[string]any, key string)) {
	if len(parts) == 0 {
		return
	}
	switch t := node.(type) {
	case []any:
		if parts[0] == "*" {
			for _, item := range t {
				walkPath(item, parts[1:], fn)
			}
			return
		}
		for _, item := range t {
			walkPath(item, parts, fn)
		}
	case map[string]any:
		if len(parts) == 1 {
			if _, ok := t[parts[0]]; ok {
				fn(t, parts[0])
			}
			return
		}
		next, ok := t[parts[0]]
		if ok {
			walkPath(next, parts[1:], fn)
		}
	}
}

func idProxy(v any) map[string]any {
	if s, ok := v.(string); ok && s != "" {
		return map[string]any{"id": s}
	}
	return map[string]any{}
}

// GetManyWithJoin ports GetMixin.get_many_with_join for dictionary results.
func GetManyWithJoin(ctx context.Context, db *mongo.Database, e Entity, p FindParams, ret map[string]any) ([]map[string]any, error) {
	params := p.Params
	if params == nil {
		params = map[string]any{}
	}
	query, err := entityQuery(e, p)
	if err != nil {
		return nil, err
	}
	projection := p.Projection
	if projection == nil {
		projection = Projection(params)
	}
	plan := planProjection(e, projection)

	var state scrollState
	getter := func() ([]map[string]any, error) {
		return findMany(ctx, db, e, query, params, plan, p.DefaultOrder)
	}
	docs, err := withScroll(ctx, p, params, ret, &state, getter)
	if err != nil {
		return nil, err
	}
	if err := joinRefs(ctx, db, e, docs, plan, p); err != nil {
		return nil, err
	}
	return docs, nil
}

func entityQuery(e Entity, p FindParams) (bson.M, error) {
	filterParams := make(map[string]any, len(p.Params))
	maps.Copy(filterParams, p.Params)
	query, err := BuildQuery(p.Company, filterParams, e.Options, p.AllowPublic)
	if err != nil {
		return nil, err
	}
	if len(p.Extra) > 0 {
		query = and(query, p.Extra)
	}
	return withDenied(query, notIn("project", p.DeniedProjects)), nil
}

type scrollState struct {
	id string
}

func withScroll(ctx context.Context, p FindParams, params map[string]any, ret map[string]any, st *scrollState,
	getter func() ([]map[string]any, error)) ([]map[string]any, error) {
	if _, ok := params["scroll_id"]; ok {
		size, err := validateScrollSize(params)
		if err != nil {
			return nil, err
		}
		if p.Scroll == nil {
			return nil, apierr.DataError.New("scroll storage is not available")
		}
		id, _ := params["scroll_id"].(string)
		position := 0
		if id != "" {
			pos, found, err := p.Scroll.GetScroll(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("with scroll: get scroll: %w", err)
			}
			if found {
				position = pos
			} else {
				id = ""
			}
		}
		if id == "" {
			if p.NewID != nil {
				id = p.NewID()
			}
		}
		st.id = id
		if truthy(params["refresh_scroll"]) {
			params["size"] = max(position, size)
			position = 0
		}
		params["start"] = position
	}
	data, err := getter()
	if err != nil {
		return nil, err
	}
	if v, ok := params["start"]; ok {
		start, _ := toInt(v)
		params["start"] = start + len(data)
	}
	if st.id != "" {
		pos, _ := toInt(params["start"])
		if err := p.Scroll.SetScroll(ctx, st.id, pos); err != nil {
			return nil, fmt.Errorf("with scroll: set scroll: %w", err)
		}
		if ret != nil {
			ret["scroll_id"] = st.id
		}
	}
	return data, nil
}

func collationFor(e Entity, field string) *options.Collation {
	f := strings.TrimPrefix(field, "-")
	for _, prefix := range e.CollationPrefix {
		if strings.HasPrefix(f, prefix) {
			return &options.Collation{Locale: "en_US", NumericOrdering: true}
		}
	}
	return nil
}

func findMany(ctx context.Context, db *mongo.Database, e Entity, query bson.M, params map[string]any, plan projectionPlan, defaultOrder []string) ([]map[string]any, error) {
	searchText, _ := params["search_text"].(string)
	order, err := orderBy(params, searchText != "")
	if err != nil {
		return nil, err
	}
	defaulted := false
	if len(order) == 0 && len(defaultOrder) > 0 {
		order = defaultOrder
		defaulted = true
	}
	start, size, err := validatePaging(params)
	if err != nil {
		return nil, err
	}
	if searchText != "" {
		query = and(query, bson.M{"$text": bson.M{"$search": searchText}})
	}
	queries := []bson.M{query}
	var coll *options.Collation
	if len(order) > 0 && !defaulted {
		first := ""
		for _, o := range order {
			if !strings.HasPrefix(o, "$") {
				first = o
				break
			}
		}
		if first != "" && !strings.HasPrefix(first, "-") && first != "id" && !strings.Contains(first, "[") {
			f := DBField(first)
			queries = []bson.M{
				and(query, bson.M{f: bson.M{"$exists": true, "$nin": bson.A{nil, ""}}}),
				and(query, or(bson.M{f: bson.M{"$exists": false}}, bson.M{f: bson.M{"$in": bson.A{nil, ""}}})),
			}
		}
		for _, o := range order {
			if c := collationFor(e, o); c != nil {
				coll = c
				break
			}
		}
	}
	proj := plan.mongoProjection()
	coll_ := db.Collection(e.Coll)
	var out []map[string]any
	for i, q := range queries {
		opts := options.Find()
		if len(order) > 0 {
			opts.SetSort(sortSpec(order))
		}
		if coll != nil {
			opts.SetCollation(coll)
		}
		if proj != nil {
			opts.SetProjection(proj)
		}
		if size > 0 {
			opts.SetSkip(int64(start)).SetLimit(int64(size))
		}
		cur, err := coll_.Find(ctx, q, opts)
		if err != nil {
			return nil, apierr.DataError.New(err.Error())
		}
		var raw []bson.M
		if err := cur.All(ctx, &raw); err != nil {
			return nil, apierr.DataError.New(err.Error())
		}
		for _, r := range raw {
			doc := normalizeMap(map[string]any(r))
			out = append(out, doc)
		}
		if len(queries) == 1 || size <= 0 {
			continue
		}
		if len(raw) > 0 {
			start = 0
			size = max(0, size-len(raw))
		} else if i != len(queries)-1 {
			n, err := coll_.CountDocuments(ctx, q)
			if err != nil {
				return nil, apierr.DataError.New(err.Error())
			}
			start -= min(start, int(n))
		}
		if size <= 0 {
			break
		}
	}
	for _, d := range out {
		if e.Conform != nil {
			e.Conform(d)
		}
	}
	return out, nil
}

func joinFilter(coll string, ids []string, p FindParams) bson.M {
	q := bson.M{"_id": bson.M{"$in": ids}}
	switch coll {
	case "project":
		return withDenied(q, notIn("_id", p.DeniedListable))
	case "task", "model":
		return withDenied(q, notIn("project", p.DeniedProjects))
	}
	return q
}

func joinRefs(ctx context.Context, db *mongo.Database, e Entity, docs []map[string]any, plan projectionPlan, p FindParams) error {
	joined := map[string]bool{}
	for _, j := range plan.joins {
		joined[j.ref.Path] = true
		parts := strings.Split(j.ref.Path, ".")
		ids := map[string]bool{}
		for _, d := range docs {
			walkPath(d, parts, func(parent map[string]any, key string) {
				if s, ok := parent[key].(string); ok && s != "" {
					ids[s] = true
				}
			})
		}
		fetched := map[string]map[string]any{}
		if len(ids) > 0 {
			var idList []string
			for id := range ids {
				idList = append(idList, id)
			}
			sort.Strings(idList)
			proj := bson.M{}
			var inc, exc []string
			for _, s := range j.only {
				if strings.HasPrefix(s, "-") {
					exc = append(exc, s[1:])
				} else if s != "" && s != "*" && s != "id" {
					inc = append(inc, strings.TrimSuffix(s, ".*"))
				}
			}
			switch {
			case len(inc) > 0:
				for _, f := range inc {
					proj[DBField(f)] = 1
				}
			case len(exc) > 0:
				for _, f := range exc {
					proj[DBField(f)] = 0
				}
			}
			opts := options.Find()
			if len(proj) > 0 {
				opts.SetProjection(proj)
			}
			cur, err := db.Collection(j.ref.Coll).Find(ctx, joinFilter(j.ref.Coll, idList, p), opts)
			if err != nil {
				return apierr.DataError.New(err.Error())
			}
			var raw []bson.M
			if err := cur.All(ctx, &raw); err != nil {
				return apierr.DataError.New(err.Error())
			}
			for _, r := range raw {
				doc := normalizeMap(map[string]any(r))
				fetched[asString(doc["id"])] = doc
			}
		}
		for _, d := range docs {
			walkPath(d, parts, func(parent map[string]any, key string) {
				id, _ := parent[key].(string)
				if doc, ok := fetched[id]; ok {
					parent[key] = doc
				} else {
					parent[key] = idProxy(parent[key])
				}
			})
		}
	}
	for _, d := range docs {
		for _, ref := range e.Refs {
			if joined[ref.Path] {
				continue
			}
			walkPath(d, strings.Split(ref.Path, "."), func(parent map[string]any, key string) {
				parent[key] = idProxy(parent[key])
			})
		}
	}
	return nil
}

// Count ports GetMixin.get_count (limit 0 counts everything).
func Count(ctx context.Context, db *mongo.Database, coll string, query bson.M, limit int) (int, error) {
	c := db.Collection(coll)
	if limit > 0 {
		opts := options.Count().SetLimit(int64(limit))
		n, err := c.CountDocuments(ctx, query, opts)
		return int(n), wrapErr(err)
	}
	n, err := c.CountDocuments(ctx, query)
	return int(n), wrapErr(err)
}

func wrapErr(err error) error {
	if err == nil {
		return nil
	}
	return apierr.DataError.New(fmt.Sprint(err))
}
