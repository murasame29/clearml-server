package taskread

import (
	"context"
	"encoding/json"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const textScoreKey = "$text_score"

type manyArgs struct {
	spec        *classSpec
	filter      bson.M
	params      map[string]any
	override    []string
	hasOverride bool
	collation   *options.Collation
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
		return int(t), true
	case json.Number:
		i, err := t.Int64()
		return int(i), err == nil
	}
	return 0, false
}

// getProjection ports GetMixin.get_projection.
func getProjection(params map[string]any, override []string, hasOverride bool) []string {
	if hasOverride {
		return override
	}
	if len(params) == 0 {
		return nil
	}
	for _, key := range []string{"projection", "only_fields"} {
		switch t := params[key].(type) {
		case []string:
			if len(t) > 0 {
				return t
			}
		case []any:
			if len(t) > 0 {
				out := make([]string, 0, len(t))
				for _, item := range t {
					out = append(out, pyStr(item))
				}
				return out
			}
		}
	}
	return nil
}

// splitProjection ports GetMixin.split_projection.
func splitProjection(spec *classSpec, projection []string) (include, exclude []string) {
	excl := map[string]struct{}{}
	for _, f := range spec.exclude {
		excl[f] = struct{}{}
	}
	for _, p := range projection {
		if strings.HasPrefix(p, exclusionPrefix) {
			excl[strings.TrimLeft(p, exclusionPrefix)] = struct{}{}
		} else {
			include = append(include, p)
		}
	}
	for _, f := range include {
		delete(excl, f)
	}
	return include, sortedKeys(excl)
}

func validateScrollSize(params map[string]any) (int, error) {
	size, ok := toInt(params["size"])
	if !ok || size < 1 {
		return 0, contract.ValidationError("Integer size parameter greater than 1 should be provided when working with scroll")
	}
	return size, nil
}

// validatePaging ports GetMixin.validate_paging; nil start means no paging.
func (r *Repository) validatePaging(params map[string]any) (*int, *int, error) {
	if sv, ok := params["start"]; ok && sv != nil {
		start, _ := toInt(sv)
		size, err := validateScrollSize(params)
		if err != nil {
			return nil, nil, err
		}
		return &start, &size, nil
	}
	var page, pageSize *int
	zero := 0
	page = &zero
	if pv, ok := params["page"]; ok {
		page = nil
		if pv != nil {
			p, _ := toInt(pv)
			page = &p
		}
	}
	def := r.maxPageSize
	pageSize = &def
	if sv, ok := params["page_size"]; ok {
		pageSize = nil
		if sv != nil {
			s, _ := toInt(sv)
			pageSize = &s
		}
	}
	if page != nil && *page < 0 {
		return nil, nil, contract.ValidationError("page must be >=0", contract.KV{Key: "field", Value: "page"})
	}
	if pageSize != nil && *pageSize < 1 {
		return nil, nil, contract.ValidationError("page_size must be >0", contract.KV{Key: "field", Value: "page_size"})
	}
	if pageSize != nil {
		p := 0
		if page != nil {
			p = *page
		}
		size := min(*pageSize, r.maxPageSize)
		start := p * size
		return &start, &size, nil
	}
	if page != nil {
		return nil, nil, apierr.MissingRequiredFields.New("page_size is required when page is requested", "field", "page_size")
	}
	return nil, nil, nil
}

// validateOrderBy ports GetMixin.validate_order_by.
func validateOrderBy(params map[string]any, hasSearch bool) ([]string, error) {
	raw := params["order_by"]
	var list []string
	switch t := raw.(type) {
	case nil:
		return nil, nil
	case string:
		list = []string{t}
	case []string:
		list = append(list, t...)
	case []any:
		for _, item := range t {
			list = append(list, pyStr(item))
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	hasScore, hasID := false, false
	for i, f := range list {
		if f == "@text_score" {
			list[i] = textScoreKey
			f = textScoreKey
		}
		if f == textScoreKey {
			hasScore = true
		}
		if f == "id" || f == "-id" {
			hasID = true
		}
	}
	if !hasSearch && hasScore {
		return nil, contract.FieldsValueError("text score cannot be used in order_by when search text is not used")
	}
	if !hasID {
		list = append(list, "id")
	}
	return list, nil
}

func sortSpec(orderBy []string) bson.D {
	d := make(bson.D, 0, len(orderBy))
	for _, f := range orderBy {
		if f == textScoreKey {
			d = append(d, bson.E{Key: "_text_score", Value: bson.M{"$meta": "textScore"}})
			continue
		}
		dir := 1
		switch {
		case strings.HasPrefix(f, "-"):
			dir, f = -1, f[1:]
		case strings.HasPrefix(f, "+"):
			f = f[1:]
		}
		d = append(d, bson.E{Key: fieldPath(f), Value: dir})
	}
	return d
}

// pruneNested drops paths that have a parent path in the list (Mongo path collision).
func pruneNested(paths []string) []string {
	set := map[string]struct{}{}
	for _, p := range paths {
		set[strings.TrimSuffix(p, ".*")] = struct{}{}
	}
	var out []string
	for p := range set {
		redundant := false
		for other := range set {
			if other != p && strings.HasPrefix(p, other+".") {
				redundant = true
				break
			}
		}
		if !redundant {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func includeProjection(fields []string) bson.M {
	proj := bson.M{}
	for _, f := range pruneNested(fields) {
		proj[fieldPath(f)] = 1
	}
	return proj
}

func excludeProjection(fields []string) bson.M {
	proj := bson.M{}
	for _, f := range pruneNested(fields) {
		if f != "id" {
			proj[f] = 0
		}
	}
	return proj
}

func lookupError(field string) error {
	return apierr.InvalidFields.WithMessage("Lookup error", "probably an invalid field name or unsupported nested field",
		"err", "Cannot resolve field \""+field+"\"")
}

func validateProjectionFields(spec *classSpec, fields []string) error {
	for _, f := range fields {
		top, _, _ := strings.Cut(strings.TrimSuffix(f, ".*"), ".")
		if !spec.hasField(top) {
			return lookupError(top)
		}
	}
	return nil
}

type fieldKind int

const (
	kindOther fieldKind = iota
	kindString
	kindList
)

var taskStringFields = map[string]bool{
	"id": true, "company": true, "user": true, "name": true, "type": true, "status": true, "status_reason": true,
	"status_message": true, "comment": true, "report": true, "parent": true, "project": true, "last_worker": true,
	"last_changed_by": true, "company_origin": true, "enqueue_status": true,
	"execution.framework": true, "execution.queue": true, "output.destination": true, "output.error": true,
	"output.result": true, "script.binary": true, "script.repository": true, "script.tag": true,
	"script.branch": true, "script.version_num": true, "script.entry_point": true,
	"script.working_dir": true, "script.diff": true,
}

var taskListFieldNames = map[string]bool{"report_assets": true, "tags": true, "system_tags": true, "unique_metrics": true}

func taskFieldKind(name string) fieldKind {
	if taskListFieldNames[name] {
		return kindList
	}
	if taskStringFields[name] {
		return kindString
	}
	return kindOther
}

// orderQueries ports GetMixin._get_queries_for_order_field (non-empty and empty value halves).
func orderQueries(spec *classSpec, filter bson.M, orderField string) []bson.M {
	if orderField == "" || strings.HasPrefix(orderField, "-") || strings.Contains(orderField, "[") {
		return nil
	}
	path := fieldPath(orderField)
	kind := kindOther
	if spec == taskClass {
		kind = taskFieldKind(orderField)
	}
	nin := bson.A{nil}
	if kind == kindString {
		nin = bson.A{"", nil}
	}
	nonEmpty := combine(opAnd, filter, bson.M{path: bson.M{"$exists": true}}, bson.M{path: bson.M{"$nin": nin}})
	emptyConds := []bson.M{{path: bson.M{"$exists": false}}, {path: bson.M{"$in": nin}}}
	if kind == kindList {
		nonEmpty = combine(opAnd, nonEmpty, bson.M{path: bson.M{"$not": bson.M{"$size": 0}}})
		emptyConds = append(emptyConds, bson.M{path: bson.M{"$size": 0}})
	}
	empty := combine(opAnd, filter, combine(opOr, emptyConds...))
	return []bson.M{nonEmpty, empty}
}

type findSpec struct {
	filter    bson.M
	sort      bson.D
	proj      bson.M
	collation *options.Collation
	skip      int64
	limit     int64
}

func (r *Repository) find(ctx context.Context, spec *classSpec, f findSpec) ([]bson.M, error) {
	opts := options.Find()
	if !dialect.DocumentDB() { // DocumentDB find does not support allowDiskUse
		opts.SetAllowDiskUse(true)
	}
	if len(f.sort) > 0 {
		opts.SetSort(f.sort)
	}
	if len(f.proj) > 0 {
		opts.SetProjection(f.proj)
	}
	if f.collation != nil {
		opts.SetCollation(f.collation)
	}
	if f.skip > 0 {
		opts.SetSkip(f.skip)
	}
	if f.limit > 0 {
		opts.SetLimit(f.limit)
	}
	cur, err := r.db.Collection(spec.collection).Find(ctx, f.filter, opts)
	if err != nil {
		return nil, toAPIError(err)
	}
	raws, err := decodeAll(ctx, cur)
	if err != nil {
		return nil, toAPIError(err)
	}
	return raws, nil
}

// getManyDicts ports GetMixin._get_many_override_none_ordering.
func (r *Repository) getManyDicts(ctx context.Context, a manyArgs) ([]contract.Document, error) {
	params := a.params
	if params == nil {
		params = map[string]any{}
	}
	searchText, _ := params["search_text"].(string)
	orderBy, err := validateOrderBy(params, searchText != "")
	if err != nil {
		return nil, err
	}
	start, size, err := r.validatePaging(params)
	if err != nil {
		return nil, err
	}
	if size != nil && *size <= 0 {
		return []contract.Document{}, nil
	}

	include, exclude := splitProjection(a.spec, getProjection(params, a.override, a.hasOverride))
	if err := validateProjectionFields(a.spec, append(append([]string(nil), include...), exclude...)); err != nil {
		return nil, err
	}
	proj := bson.M{}
	if len(include) > 0 {
		proj = includeProjection(include)
	} else if len(exclude) > 0 {
		proj = excludeProjection(exclude)
	}
	filter := a.filter
	if searchText != "" {
		filter = combine(opAnd, filter, bson.M{"$text": bson.M{"$search": searchText}})
		proj["_text_score"] = bson.M{"$meta": "textScore"}
	}

	filters := []bson.M{filter}
	collation := a.collation
	sortD := sortSpec(orderBy)
	if len(orderBy) == 0 {
		// The Python query planner scans the (company, name) index for
		// unfiltered lists, so results come back in name order.
		sortD = bson.D{{Key: "company", Value: 1}, {Key: "name", Value: 1}, {Key: "_id", Value: 1}}
	}
	if len(orderBy) > 0 {
		orderField := ""
		for _, f := range orderBy {
			if !strings.HasPrefix(f, "$") {
				orderField = f
				break
			}
		}
		if orderField != "" && collation == nil {
			collation = collationOverride(a.spec, orderField)
		}
		if halves := orderQueries(a.spec, filter, orderField); halves != nil {
			filters = halves
		}
		if orderField != "" && collation == nil {
			collation = collationOverride(a.spec, orderField)
		}
	}

	wanted := topFields(include)
	convert := func(raws []bson.M) []contract.Document {
		docs := make([]contract.Document, 0, len(raws))
		for _, raw := range raws {
			d := toProperDocFor(a.spec, raw, wanted)
			if len(include) > 0 {
				d = projectDict(d, include)
			}
			if len(exclude) > 0 {
				excludeFields(d, exclude)
			}
			docs = append(docs, d)
		}
		return docs
	}

	if start == nil || size == nil || *size == 0 {
		var out []contract.Document
		for _, f := range filters {
			raws, err := r.find(ctx, a.spec, findSpec{filter: f, sort: sortD, proj: proj, collation: collation})
			if err != nil {
				return nil, err
			}
			out = append(out, convert(raws)...)
		}
		if out == nil {
			out = []contract.Document{}
		}
		return out, nil
	}

	ret := []contract.Document{}
	skip, limit := *start, *size
	last := len(filters) - 1
	for i, f := range filters {
		raws, err := r.find(ctx, a.spec, findSpec{filter: f, sort: sortD, proj: proj, collation: collation, skip: int64(skip), limit: int64(limit)})
		if err != nil {
			return nil, err
		}
		added := len(raws)
		ret = append(ret, convert(raws)...)
		if added > 0 {
			skip = 0
			limit = max(0, limit-added)
		} else if i != last {
			countOpts := options.Count()
			if collation != nil {
				countOpts.SetCollation(collation)
			}
			n, err := r.db.Collection(a.spec.collection).CountDocuments(ctx, f, countOpts)
			if err != nil {
				return nil, toAPIError(err)
			}
			skip -= min(skip, int(n))
		}
		if limit <= 0 {
			break
		}
	}
	return ret, nil
}
