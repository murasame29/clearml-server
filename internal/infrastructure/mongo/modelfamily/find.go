package modelfamily

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	app "github.com/clearml/clearml-server/internal/application/modelfamily"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	scrollKeyPrefix = "<class 'apiserver.database.model.base.GetMixin.GetManyScrollState'>/"
	scrollTTL       = 600 * time.Second
	textScoreField  = "$text_score"
)

var numericCollation = &options.Collation{Locale: "en_US", NumericOrdering: true}

// Store implements the persistence ports used by the models.* endpoints.
type Store struct {
	db    *mongo.Database
	state *sharedstate.Store
	tags  TagsCache
	now   func() time.Time
}

// TagsCache is the process-local tags cache that InvalidateTags clears.
type TagsCache interface {
	DeleteByPattern(ctx context.Context, pattern string) error
}

// New creates a Store over the backend database db. tags may be nil when no tags are cached.
func New(db *mongo.Database, tags TagsCache, now clock.NowFunc) *Store {
	return &Store{db: db, state: sharedstate.New(db, now.Now), tags: tags, now: now.Now}
}

func (s *Store) coll(name string) *mongo.Collection { return s.db.Collection(name) }

type projection struct {
	include []string
	exclude []string
	refs    map[string][]string // reference field -> referenced doc projection
}

func asStringList(v any, field string) ([]string, error) {
	if v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok {
		if s, isStr := v.(string); isStr {
			return []string{s}, nil
		}
		return nil, app.FieldsValueError("invalid value type, list expected", "field", field)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, app.FieldsValueError("invalid value type, string expected", "field", field, "value", fmt.Sprint(item))
		}
		out = append(out, s)
	}
	return out, nil
}

func requestedProjection(params map[string]any) ([]string, error) {
	if v, ok := params["projection"]; ok && v != nil {
		if list, err := asStringList(v, "projection"); err != nil || len(list) > 0 {
			return list, err
		}
	}
	return asStringList(params["only_fields"], "only_fields")
}

func isModelField(name string) bool {
	return slices.Contains(modelFields, name)
}

// parseJoinProjection ports ProjectionHelper._parse_projection for the Model class.
func parseJoinProjection(fields []string) (projection, error) {
	p := projection{refs: map[string][]string{}}
	if len(fields) == 0 {
		p.include, p.exclude = splitProjection(nil)
		return p, nil
	}
	doc := map[string]bool{}
	refSub := map[string][]string{}
	for _, field := range fields {
		bare := strings.TrimLeft(field, "-")
		neg := bare != field
		matched := false
		for ref := range referenceFields {
			if bare == ref || !strings.HasPrefix(bare, ref+".") {
				continue
			}
			sub := bare[len(ref)+1:]
			if neg {
				sub = "-" + sub
			}
			refSub[ref] = append(refSub[ref], sub)
			matched = true
			break
		}
		if matched {
			continue
		}
		orig := field
		field = strings.TrimSuffix(field, ".*")
		if strings.TrimLeft(field, "-") == "" {
			return p, app.InvalidFields("", "field", orig, "object", "Model")
		}
		doc[field] = true
	}
	for ref, subs := range refSub {
		set := map[string]bool{}
		for _, s := range subs {
			if s != "" {
				set[s] = true
			}
		}
		if set["*"] {
			delete(set, "*")
			set = map[string]bool{}
		}
		p.refs[ref] = sortedKeys(set)
		delete(doc, ref)
	}
	if doc["*"] {
		delete(doc, "*")
		for _, f := range modelFields {
			doc[f] = true
		}
	}
	list := sortedKeys(doc)
	var invalid []string
	for _, f := range list {
		top := strings.TrimLeft(strings.SplitN(f, ".", 2)[0], "-")
		if !isModelField(top) {
			invalid = append(invalid, f)
		}
	}
	if len(invalid) > 0 {
		return p, app.InvalidFields("", "fields", invalid, "object", "Model")
	}
	present := map[string]bool{}
	for _, f := range list {
		present[f] = true
	}
	for ref := range p.refs {
		covered := false
		for f := range present {
			if strings.HasPrefix(ref, f) {
				covered = true
			}
		}
		if !covered {
			list = append(list, ref)
			present[ref] = true
		}
	}
	list = dropNested(list)
	allExclusions := true
	for _, f := range list {
		if !strings.HasPrefix(f, "-") {
			allExclusions = false
		}
	}
	if !allExclusions && !present["id"] {
		list = append(list, "id")
	}
	p.include, p.exclude = splitProjection(list)
	return p, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dropNested(fields []string) []string {
	var out []string
	for _, f := range fields {
		nested := false
		for _, other := range fields {
			if other != f && strings.HasPrefix(f, other+".") {
				nested = true
			}
		}
		if !nested {
			out = append(out, f)
		}
	}
	return out
}

// splitProjection ports GetMixin.split_projection.
func splitProjection(fields []string) (include, exclude []string) {
	excl := map[string]bool{}
	for _, f := range fields {
		if strings.HasPrefix(f, "-") {
			excl[strings.TrimLeft(f, "-")] = true
		} else {
			include = append(include, f)
		}
	}
	for _, f := range excludeByDefault {
		excl[f] = true
	}
	for _, f := range include {
		delete(excl, f)
	}
	return include, sortedKeys(excl)
}

func mongoProjection(p projection, textScore bool) bson.D {
	proj := bson.D{}
	if len(p.include) > 0 {
		skip := map[string]bool{}
		for _, e := range p.exclude {
			skip[e] = true
		}
		for _, f := range p.include {
			if !skip[f] {
				proj = append(proj, bson.E{Key: dbField(f), Value: 1})
			}
		}
	} else {
		for _, f := range p.exclude {
			proj = append(proj, bson.E{Key: dbField(f), Value: 0})
		}
	}
	if textScore {
		proj = append(proj, bson.E{Key: "_text_score", Value: bson.D{{Key: "$meta", Value: "textScore"}}})
	}
	return proj
}

func intParam(params map[string]any, key string) (int64, bool, error) {
	v, ok := params[key]
	if !ok {
		return 0, false, nil
	}
	if v == nil {
		return 0, true, nil
	}
	switch t := v.(type) {
	case float64:
		return int64(t), true, nil
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n, true, nil
		}
	}
	return 0, true, app.ValidationError(fmt.Sprintf("%s must be an integer", key), "field", key)
}

// paging ports GetMixin.validate_paging. It returns skip, limit and whether paging applies.
func paging(params map[string]any) (int64, int64, bool, error) {
	if _, ok := params["start"]; ok {
		start, _, err := intParam(params, "start")
		if err != nil {
			return 0, 0, false, err
		}
		size, err := scrollSize(params)
		return start, size, true, err
	}
	page, hasPage, err := intParam(params, "page")
	if err != nil {
		return 0, 0, false, err
	}
	if !hasPage {
		page = 0
		hasPage = true
	}
	if page < 0 {
		return 0, 0, false, app.ValidationError("page must be >=0", "field", "page")
	}
	pageSize := int64(maxPageSize)
	pageSizeSet := true
	if v, ok := params["page_size"]; ok {
		if v == nil {
			pageSizeSet = false
		} else {
			n, _, err := intParam(params, "page_size")
			if err != nil {
				return 0, 0, false, err
			}
			if n < 1 {
				return 0, 0, false, app.ValidationError("page_size must be >0", "field", "page_size")
			}
			pageSize = n
		}
	}
	if pageSizeSet {
		if pageSize > maxPageSize {
			pageSize = maxPageSize
		}
		return page * pageSize, pageSize, true, nil
	}
	return 0, 0, false, app.MissingRequiredFields("page_size is required when page is requested", "field", "page_size")
}

func scrollSize(params map[string]any) (int64, error) {
	f, ok := params["size"].(float64)
	if !ok || f < 1 {
		return 0, app.ValidationError("Integer size parameter greater than 1 should be provided when working with scroll")
	}
	return int64(f), nil
}

const maxPageSize = 500

// orderBy ports GetMixin.validate_order_by.
func orderBy(params map[string]any) ([]string, error) {
	raw := params["order_by"]
	list, err := asStringList(raw, "order_by")
	if err != nil || len(list) == 0 {
		return nil, err
	}
	searchText, _ := params["search_text"].(string)
	hasID := false
	out := make([]string, len(list))
	for i, f := range list {
		if f == "@text_score" {
			f = textScoreField
		}
		if f == textScoreField && searchText == "" {
			return nil, app.FieldsValueError("text score cannot be used in order_by when search text is not used")
		}
		hasID = hasID || f == "id" || f == "-id"
		out[i] = f
	}
	if !hasID {
		out = append(out, "id")
	}
	return out, nil
}

func sortSpec(fields []string) bson.D {
	spec := bson.D{}
	for _, f := range fields {
		dir := 1
		if strings.HasPrefix(f, "-") {
			dir = -1
			f = f[1:]
		}
		if f == textScoreField {
			spec = append(spec, bson.E{Key: "_text_score", Value: bson.D{{Key: "$meta", Value: "textScore"}}})
			continue
		}
		spec = append(spec, bson.E{Key: dbField(f), Value: dir})
	}
	return spec
}

func collationFor(fields []string) *options.Collation {
	for _, f := range fields {
		f = strings.TrimPrefix(f, "-")
		if strings.HasPrefix(f, "metadata.") || strings.HasPrefix(f, "last_metrics.") {
			return numericCollation
		}
	}
	return nil
}

func paramKeys(params map[string]any) []string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	return keys
}

// emptyOrderQueries ports GetMixin._get_queries_for_order_field.
func emptyOrderQueries(filter bson.D, field string) (bson.D, bson.D, bool) {
	if field == "" || strings.HasPrefix(field, "-") || strings.Contains(field, "[") {
		return nil, nil, false
	}
	path := dbField(field)
	var empty any
	isList := arrayFields[field]
	if stringFields[field] {
		empty = ""
	}
	nin := bson.A{nil}
	if empty != nil {
		nin = bson.A{empty, nil}
	}
	exists := bson.D{{Key: path, Value: bson.D{{Key: "$exists", Value: true}, {Key: "$nin", Value: nin}}}}
	missing := []bson.D{
		{{Key: path, Value: bson.D{{Key: "$exists", Value: false}}}},
		{{Key: path, Value: bson.D{{Key: "$in", Value: nin}}}},
	}
	if isList {
		exists = bson.D{{Key: "$and", Value: []bson.D{exists, {{Key: path, Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$size", Value: 0}}}}}}}}}
		missing = append(missing, bson.D{{Key: path, Value: bson.D{{Key: "$size", Value: 0}}}})
	}
	nonEmpty := bson.D{{Key: "$and", Value: []bson.D{filter, exists}}}
	emptyQ := bson.D{{Key: "$and", Value: []bson.D{filter, {{Key: "$or", Value: missing}}}}}
	return nonEmpty, emptyQ, true
}

func (s *Store) runFind(ctx context.Context, filter bson.D, proj bson.D, sortFields []string, collation *options.Collation, skip, limit int64) ([]bson.M, error) {
	opts := options.Find()
	if len(proj) > 0 {
		opts.SetProjection(proj)
	}
	if len(sortFields) > 0 {
		opts.SetSort(sortSpec(sortFields))
	}
	if collation != nil {
		opts.SetCollation(collation)
	}
	if !dialect.DocumentDB() { // DocumentDB find does not support allowDiskUse
		opts.SetAllowDiskUse(true)
	}
	if skip > 0 {
		opts.SetSkip(skip)
	}
	if limit > 0 {
		opts.SetLimit(limit)
	}
	cur, err := s.coll("model").Find(ctx, filter, opts)
	if err != nil {
		return nil, translateMongoErr(err)
	}
	var raw []bson.M
	if err := cur.All(ctx, &raw); err != nil {
		return nil, translateMongoErr(err)
	}
	return raw, nil
}

func translateMongoErr(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*app.APIError](err); ok {
		return err
	}
	return app.InternalError("", "err", err.Error())
}

// fetchModels ports GetMixin._get_many_override_none_ordering.
func (s *Store) fetchModels(ctx context.Context, filter bson.D, params map[string]any, p projection) ([]app.Doc, error) {
	order, err := orderBy(params)
	if err != nil {
		return nil, err
	}
	skip, size, paged, err := paging(params)
	if err != nil {
		return nil, err
	}
	if paged && size <= 0 {
		return nil, nil
	}
	searchText, _ := params["search_text"].(string)
	proj := mongoProjection(p, searchText != "")
	collation := collationFor(paramKeys(params))
	filters := []bson.D{filter}
	if len(order) > 0 {
		var first string
		for _, f := range order {
			if !strings.HasPrefix(f, "$") {
				first = f
				break
			}
		}
		if nonEmpty, empty, ok := emptyOrderQueries(filter, first); ok {
			filters = []bson.D{nonEmpty, empty}
		}
		if collation == nil && first != "" {
			collation = collationFor([]string{first})
		}
	} else {
		// The Python planner scans (company, last_update) for model lists.
		order = []string{"company", "last_update", "id"}
	}
	var raws []bson.M
	remaining := size
	for i, q := range filters {
		var part []bson.M
		if !paged {
			part, err = s.runFind(ctx, q, proj, order, collation, 0, 0)
		} else {
			part, err = s.runFind(ctx, q, proj, order, collation, skip, remaining)
		}
		if err != nil {
			return nil, err
		}
		raws = append(raws, part...)
		if !paged {
			continue
		}
		if len(part) > 0 {
			skip = 0
			remaining -= int64(len(part))
		} else if i != len(filters)-1 {
			cnt, cerr := s.coll("model").CountDocuments(ctx, q)
			if cerr != nil {
				return nil, translateMongoErr(cerr)
			}
			if skip < cnt {
				cnt = skip
			}
			skip -= cnt
		}
		if remaining <= 0 {
			break
		}
	}
	docs := make([]app.Doc, 0, len(raws))
	for _, raw := range raws {
		doc := toDoc(raw)
		if len(p.include) == 0 {
			applyDefaults(doc)
		} else if !contains(p.include, "id") {
			delete(doc, "id")
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

func contains(list []string, v string) bool {
	return slices.Contains(list, v)
}

// applyDefaults fills the mongoengine field defaults missing from a fully loaded document.
func applyDefaults(doc app.Doc) {
	defaults := map[string]func() any{
		"tags":           func() any { return []any{} },
		"system_tags":    func() any { return []any{} },
		"uri":            func() any { return "" },
		"design":         func() any { return app.Doc{} },
		"labels":         func() any { return app.Doc{} },
		"metadata":       func() any { return app.Doc{} },
		"last_metrics":   func() any { return app.Doc{} },
		"last_iteration": func() any { return int64(0) },
	}
	for k, f := range defaults {
		if _, ok := doc[k]; !ok {
			doc[k] = f()
		}
	}
}

// List ports Model.get_many and Model.get_many_with_join including scroll support.
func (s *Store) List(ctx context.Context, p app.ListParams) (app.ListResult, error) {
	params := map[string]any{}
	maps.Copy(params, p.Params)
	var result app.ListResult
	var state *scrollState
	if scrollID, ok := params["scroll_id"]; ok {
		size, err := scrollSize(params)
		if err != nil {
			return result, err
		}
		id, _ := scrollID.(string)
		if state, err = s.loadScroll(ctx, id); err != nil {
			return result, err
		}
		if refresh, _ := params["refresh_scroll"].(bool); refresh {
			if state.Position > size {
				size = state.Position
			}
			params["size"] = float64(size)
			state.Position = 0
		}
		params["start"] = float64(state.Position)
	}
	ctrl := params
	if p.FilterOnly {
		ctrl = map[string]any{}
		for _, k := range []string{"start", "size"} {
			if v, ok := params[k]; ok {
				ctrl[k] = v
			}
		}
	}
	fields, err := requestedProjection(ctrl)
	if err != nil {
		return result, err
	}
	var proj projection
	if p.Join {
		if proj, err = parseJoinProjection(fields); err != nil {
			return result, err
		}
	} else {
		proj.include, proj.exclude = splitProjection(fields)
	}
	if p.IncludeHidden && len(proj.include) == 0 {
		proj.exclude = nil
	}
	searchText, _ := ctrl["search_text"].(string)
	filter, err := buildFilter(app.ListParams{Company: p.Company, AllowPublic: p.AllowPublic, Params: params, IDs: p.IDs, DeniedProjects: p.DeniedProjects}, searchText)
	if err != nil {
		return result, err
	}
	docs, err := s.fetchModels(ctx, filter, ctrl, proj)
	if err != nil {
		return result, err
	}
	if p.Join {
		if err := s.joinReferences(ctx, p, docs, proj); err != nil {
			return result, err
		}
	}
	result.Docs = docs
	if state != nil {
		start, _, _ := intParam(ctrl, "start")
		state.Position = start + int64(len(docs))
		if err := s.saveScroll(ctx, state); err != nil {
			return result, err
		}
		result.ScrollID = state.ID
	}
	return result, nil
}

type scrollState struct {
	ID       string `json:"_id"`
	Position int64  `json:"position"`
}

func (s *Store) loadScroll(ctx context.Context, id string) (*scrollState, error) {
	if id == "" {
		return &scrollState{ID: newID()}, nil
	}
	raw, found, err := s.state.Get(ctx, scrollKeyPrefix+id)
	if err != nil {
		return nil, fmt.Errorf("load scroll state: %w", err)
	}
	if !found {
		return &scrollState{ID: newID()}, nil
	}
	var st scrollState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil, fmt.Errorf("decode scroll state: %w", err)
	}
	if st.ID == "" {
		return &scrollState{ID: newID()}, nil
	}
	return &st, nil
}

func (s *Store) saveScroll(ctx context.Context, st *scrollState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("encode scroll state: %w", err)
	}
	if err := s.state.Set(ctx, scrollKeyPrefix+st.ID, string(raw), scrollTTL); err != nil {
		return fmt.Errorf("save scroll state: %w", err)
	}
	return nil
}

// withDenied excludes the denied projects from a filter on a collection that has a project field.
func withDenied(filter bson.D, denied []string) bson.D {
	if len(denied) == 0 {
		return filter
	}
	return append(filter, bson.E{Key: "project", Value: bson.D{{Key: "$nin", Value: denied}}})
}

func joinFilter(p app.ListParams, ids []string) bson.D {
	filter := bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}
	companies := []string{p.Company}
	if p.AllowPublic && p.Company != "" {
		companies = append(companies, "")
	}
	return append(filter, bson.E{Key: "company", Value: bson.D{{Key: "$in", Value: companies}}})
}

// joinReferences expands reference ids, joining referenced documents for projected sub-fields.
func (s *Store) joinReferences(ctx context.Context, p app.ListParams, docs []app.Doc, proj projection) error {
	joined := map[string]map[string]app.Doc{}
	for ref, sub := range proj.refs {
		coll := referenceFields[ref]
		if coll == "company" {
			continue
		}
		idSet := map[string]bool{}
		for _, d := range docs {
			if id, ok := d[ref].(string); ok && id != "" {
				idSet[id] = true
			}
		}
		if len(idSet) == 0 {
			continue
		}
		ids := sortedKeys(idSet)
		inc, exc := splitRefProjection(sub)
		filter := joinFilter(p, ids)
		if coll == "task" || coll == "model" {
			filter = withDenied(filter, p.DeniedProjects)
		}
		pr := bson.D{}
		if len(inc) > 0 {
			pr = append(pr, bson.E{Key: "_id", Value: 1})
			for _, f := range inc {
				pr = append(pr, bson.E{Key: dbField(f), Value: 1})
			}
		} else {
			for _, f := range exc {
				pr = append(pr, bson.E{Key: dbField(f), Value: 0})
			}
		}
		opts := options.Find()
		if len(pr) > 0 {
			opts.SetProjection(pr)
		}
		cur, err := s.coll(coll).Find(ctx, filter, opts)
		if err != nil {
			return translateMongoErr(err)
		}
		var raws []bson.M
		if err := cur.All(ctx, &raws); err != nil {
			return translateMongoErr(err)
		}
		byID := map[string]app.Doc{}
		for _, raw := range raws {
			d := toDoc(raw)
			if id, ok := d["id"].(string); ok {
				byID[id] = d
			}
		}
		joined[ref] = byID
	}
	for _, d := range docs {
		for ref := range referenceFields {
			value, ok := d[ref].(string)
			if !ok {
				continue
			}
			proxy := app.Doc{}
			if value != "" {
				proxy["id"] = value
				if found, ok := joined[ref][value]; ok {
					maps.Copy(proxy, found)
				}
			}
			d[ref] = proxy
		}
	}
	return nil
}

func splitRefProjection(sub []string) (include, exclude []string) {
	for _, f := range sub {
		if strings.HasPrefix(f, "-") {
			exclude = append(exclude, strings.TrimLeft(f, "-"))
		} else {
			include = append(include, f)
		}
	}
	return include, exclude
}
