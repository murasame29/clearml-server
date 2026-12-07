package project

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

const (
	scrollKeyPrefix = "<class 'apiserver.database.model.base.GetMixin.GetManyScrollState'>/"
	scrollTTL       = 600 * time.Second
)

var (
	listTypeFields   = map[string]bool{"tags": true, "system_tags": true, "path": true}
	stringTypeFields = map[string]bool{
		"id": true, "name": true, "basename": true, "description": true, "default_output_destination": true,
		"logo_url": true, "logo_blob": true, "company_origin": true, "parent": true, "user": true, "company": true,
	}
)

type manyOpts struct {
	company     string
	params      map[string]any
	extra       domain.Cond
	allowPublic bool
	// hidden is excluded from the listing.
	hidden domain.Cond
	// override replaces the request projection when not nil.
	override []string
	ret      map[string]any
}

type scrollState struct {
	ID       string `json:"_id"`
	Position int    `json:"position"`
}

// getMany ports GetMixin.get_many with dict results and scroll support.
func (s *Service) getMany(ctx context.Context, o manyOpts) ([]domain.Doc, error) {
	q, aerr := buildQuery(o.params)
	if aerr != nil {
		return nil, aerr
	}
	cond := domain.AndOf(q, companyCond(o.company, o.allowPublic), o.extra, o.hidden)

	var state *scrollState
	if _, ok := o.params["scroll_id"]; ok {
		size, aerr := scrollSize(o.params)
		if aerr != nil {
			return nil, aerr
		}
		id, _ := o.params["scroll_id"].(string)
		var err error
		if state, err = s.loadScrollState(ctx, id); err != nil {
			return nil, err
		}
		if refresh, _ := o.params["refresh_scroll"].(bool); refresh {
			if int64(state.Position) > size {
				size = int64(state.Position)
			}
			o.params["size"] = int(size)
			state.Position = 0
		}
		o.params["start"] = state.Position
	}

	docs, err := s.findOrdered(ctx, cond, o)
	if err != nil {
		return nil, err
	}
	if start, ok := o.params["start"]; ok {
		n, _ := toInt(start)
		o.params["start"] = n + len(docs)
	}
	if state != nil {
		state.Position, _ = toInt(o.params["start"])
		raw, _ := json.Marshal(state)
		if err := s.state.Set(ctx, scrollKeyPrefix+state.ID, string(raw), scrollTTL); err != nil {
			return nil, err
		}
		if o.ret != nil {
			o.ret["scroll_id"] = state.ID
		}
	}
	return docs, nil
}

func (s *Service) loadScrollState(ctx context.Context, id string) (*scrollState, error) {
	if id != "" {
		raw, ok, err := s.state.Get(ctx, scrollKeyPrefix+id)
		if err != nil {
			return nil, err
		}
		if ok {
			var st scrollState
			if json.Unmarshal([]byte(raw), &st) == nil && st.ID != "" {
				return &st, nil
			}
		}
	}
	return &scrollState{ID: s.newID()}, nil
}

// orderQueries splits the query so that empty values of the first ascending order field come last.
func orderQueries(cond domain.Cond, order []string) []domain.Cond {
	field := ""
	for _, o := range order {
		if !strings.HasPrefix(o, "$") {
			field = o
			break
		}
	}
	if field == "" || strings.HasPrefix(field, "-") || strings.Contains(field, "[") {
		return []domain.Cond{cond}
	}
	name := strings.TrimPrefix(field, "+")
	nonEmpty := []domain.Cond{cond, domain.Field{Name: name, Op: domain.OpExists, Value: true}}
	empty := []domain.Cond{domain.Field{Name: name, Op: domain.OpExists, Value: false}}
	switch {
	case listTypeFields[name]:
		nonEmpty = append(nonEmpty, domain.Field{Name: name, Op: domain.OpNin, Value: []any{nil}},
			domain.Field{Name: name, Op: domain.OpNotSize, Value: 0})
		empty = append(empty, domain.Field{Name: name, Op: domain.OpIn, Value: []any{nil}},
			domain.Field{Name: name, Op: domain.OpSize, Value: 0})
	case stringTypeFields[name]:
		nonEmpty = append(nonEmpty, domain.Field{Name: name, Op: domain.OpNin, Value: []any{"", nil}})
		empty = append(empty, domain.Field{Name: name, Op: domain.OpIn, Value: []any{"", nil}})
	default:
		nonEmpty = append(nonEmpty, domain.Field{Name: name, Op: domain.OpNin, Value: []any{nil}})
		empty = append(empty, domain.Field{Name: name, Op: domain.OpIn, Value: []any{nil}})
	}
	return []domain.Cond{domain.And(nonEmpty), domain.AndOf(cond, domain.Or(empty))}
}

// findOrdered ports _get_many_override_none_ordering.
func (s *Service) findOrdered(ctx context.Context, cond domain.Cond, o manyOpts) ([]domain.Doc, error) {
	searchText, _ := o.params["search_text"].(string)
	order, aerr := orderBy(o.params, searchText)
	if aerr != nil {
		return nil, aerr
	}
	start, size, hasPaging, aerr := paging(o.params)
	if aerr != nil {
		return nil, aerr
	}
	proj := o.override
	if proj == nil {
		proj = projection(o.params)
	}
	include, exclude := splitProjection(proj)

	queries := []domain.Cond{cond}
	if len(order) > 0 {
		queries = orderQueries(cond, order)
	} else {
		// Match the Python query planner's (company, name) index scan.
		order = []string{"company", "name", "id"}
	}
	var out []domain.Doc
	collect := func(docs []domain.Doc) {
		for _, d := range docs {
			out = append(out, properDict(d, include, exclude))
		}
	}
	base := domain.FindQuery{Sort: sortSpec(order), Include: include, Exclude: exclude, SearchText: searchText}
	if !hasPaging {
		for _, q := range queries {
			fq := base
			fq.Cond = q
			docs, err := s.repo.Find(ctx, domain.KindProject, fq)
			if err != nil {
				return nil, mapRegexErr(err)
			}
			collect(docs)
		}
		return out, nil
	}
	for i, q := range queries {
		fq := base
		fq.Cond, fq.Skip, fq.Limit = q, start, size
		docs, err := s.repo.Find(ctx, domain.KindProject, fq)
		if err != nil {
			return nil, mapRegexErr(err)
		}
		collect(docs)
		added := int64(len(docs))
		if added > 0 {
			start = 0
			size -= added
		} else if i != len(queries)-1 {
			n, err := s.repo.Count(ctx, domain.KindProject, q)
			if err != nil {
				return nil, err
			}
			if n > start {
				n = start
			}
			start -= n
		}
		if size <= 0 {
			break
		}
	}
	return out, nil
}

// getManyWithJoin ports GetMixin.get_many_with_join for projects.
func (s *Service) getManyWithJoin(ctx context.Context, o manyOpts) ([]domain.Doc, error) {
	c := classes["project"]
	parsed, aerr := parseProjection(c, projection(o.params))
	if aerr != nil {
		return nil, aerr
	}
	if parsed.doc != nil {
		o.override = parsed.doc
	}
	docs, err := s.getMany(ctx, o)
	if err != nil {
		return nil, err
	}
	if err := s.join(ctx, o.company, o.allowPublic, c, docs, parsed); err != nil {
		return nil, err
	}
	return docs, nil
}
