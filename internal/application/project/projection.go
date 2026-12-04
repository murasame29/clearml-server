package project

import (
	"context"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

const joinChunk = 500

// class describes a document type for projection and reference joins.
type class struct {
	name    string
	kind    domain.Kind
	fields  map[string]bool
	refs    map[string]string // reference field -> class key
	exclude []string
}

var classes = map[string]*class{}

func init() {
	classes["company"] = &class{name: "Company", kind: domain.KindCompany,
		fields: map[string]bool{"id": true, "name": true, "defaults": true}}
	classes["user"] = &class{name: "User", kind: domain.KindUser,
		fields: map[string]bool{"id": true, "company": true, "name": true, "family_name": true, "given_name": true,
			"avatar": true, "preferences": true, "created_in_version": true, "created": true},
		refs: map[string]string{"company": "company"}, exclude: []string{"preferences"}}
	classes["project"] = &class{name: "Project", kind: domain.KindProject, fields: projectFields,
		refs:    map[string]string{"company": "company", "parent": "project", "user": "user"},
		exclude: excludedByDefault}
}

func (c *class) refNames() []string {
	names := make([]string, 0, len(c.refs))
	for k := range c.refs {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

func (c *class) allFields() []string {
	out := make([]string, 0, len(c.fields))
	for f := range c.fields {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// parsedProjection is the result of splitting a projection into own and joined fields.
type parsedProjection struct {
	doc      []string
	ref      map[string][]string
	refOrder []string
}

func normalizeFields(c *class, fields map[string]bool) []string {
	if fields["*"] {
		delete(fields, "*")
		for f := range c.fields {
			fields[f] = true
		}
	}
	out := make([]string, 0, len(fields))
	for f := range fields {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// parseProjection ports ProjectionHelper._parse_projection.
func parseProjection(c *class, projection []string) (*parsedProjection, *apiError) {
	p := &parsedProjection{ref: map[string][]string{}}
	if len(projection) == 0 {
		return p, nil
	}
	docSet := map[string]bool{}
	refSub := map[string]map[string]bool{}
	for _, field := range projection {
		trimmed := strings.TrimLeft(field, "-")
		matched := false
		for _, ref := range c.refNames() {
			if !strings.HasPrefix(trimmed, ref) || trimmed == ref {
				continue
			}
			sub := trimmed[len(ref):]
			if !strings.HasPrefix(sub, ".") {
				continue
			}
			prefix := ""
			if trimmed[0] != field[0] {
				prefix = "-"
			}
			if refSub[ref] == nil {
				refSub[ref] = map[string]bool{}
			}
			refSub[ref][prefix+sub[1:]] = true
			matched = true
			break
		}
		if matched {
			continue
		}
		orig := field
		field = strings.TrimSuffix(field, ".*")
		if strings.TrimLeft(field, "-") == "" {
			return nil, errInvalidFields("", "field", orig, "object", c.name)
		}
		docSet[field] = true
	}
	for ref, subs := range refSub {
		p.refOrder = append(p.refOrder, ref)
		subs := subs
		delete(subs, "")
		p.ref[ref] = normalizeFields(c, subs)
	}
	sort.Strings(p.refOrder)
	for ref := range p.ref {
		delete(docSet, ref)
	}
	doc := normalizeFields(c, docSet)

	set := map[string]bool{}
	for _, f := range doc {
		set[f] = true
	}
	var filtered []string
	for _, f := range doc {
		nested := false
		for other := range set {
			if other != f && strings.HasPrefix(f, other+".") {
				nested = true
				break
			}
		}
		if !nested {
			filtered = append(filtered, f)
		}
	}
	doc = filtered

	var invalid []string
	for _, f := range doc {
		if !c.fields[strings.TrimLeft(strings.SplitN(f, ".", 2)[0], "-")] {
			invalid = append(invalid, f)
		}
	}
	if len(invalid) > 0 {
		return nil, errInvalidFields("", "fields", invalid, "object", c.name)
	}
	if len(p.ref) > 0 {
		have := map[string]bool{}
		for _, f := range doc {
			have[f] = true
		}
		for _, ref := range p.refOrder {
			if have[ref] {
				continue
			}
			skip := false
			for f := range have {
				if strings.HasPrefix(ref, f) {
					skip = true
					break
				}
			}
			if !skip {
				doc = append(doc, ref)
				have[ref] = true
			}
		}
	}
	allExclusions := true
	hasID := false
	for _, f := range doc {
		if !strings.HasPrefix(f, "-") {
			allExclusions = false
		}
		if f == "id" {
			hasID = true
		}
	}
	if !allExclusions && !hasID {
		doc = append(doc, "id")
	}
	p.doc = doc
	return p, nil
}

type proxy = map[string]any

// join resolves reference fields of the results according to the projection (ProjectionHelper.project).
func (s *Service) join(ctx context.Context, company string, allowPublic bool, c *class, results []domain.Doc, p *parsedProjection) error {
	proxies := map[string]map[string]proxy{}
	for _, ref := range p.refOrder {
		byID := map[string]proxy{}
		var ids []string
		for _, res := range results {
			v, ok := res[ref]
			if !ok {
				continue
			}
			id, _ := v.(string)
			px := proxy{}
			if id != "" {
				px["id"] = id
				if existing, ok := byID[id]; ok {
					px = existing
				} else {
					byID[id] = px
					ids = append(ids, id)
				}
			}
			res[ref] = px
		}
		proxies[ref] = byID
		if len(ids) == 0 {
			continue
		}
		rc := classes[c.refs[ref]]
		only := p.ref[ref]
		var include []string
		if len(only) > 0 {
			include = uniqueStrings(append([]string{"id"}, only...))
			if _, err := parseProjection(rc, include); err != nil {
				return err
			}
		}
		for start := 0; start < len(ids); start += joinChunk {
			end := start + joinChunk
			if end > len(ids) {
				end = len(ids)
			}
			docs, err := s.findRefDocs(ctx, company, allowPublic, rc, ids[start:end], include)
			if err != nil {
				return err
			}
			for _, d := range docs {
				if px, ok := byID[str(d, "id")]; ok {
					for k, v := range d {
						px[k] = v
					}
				}
			}
		}
	}
	for _, res := range results {
		for _, ref := range c.refNames() {
			if _, joined := p.ref[ref]; joined {
				continue
			}
			if v, ok := res[ref]; ok {
				res[ref] = expandRef(v)
			}
		}
	}
	return nil
}

func expandRef(v any) map[string]any {
	if id, _ := v.(string); id != "" {
		return map[string]any{"id": id}
	}
	return map[string]any{}
}

func (s *Service) findRefDocs(ctx context.Context, company string, allowPublic bool, rc *class, ids, include []string) ([]domain.Doc, error) {
	conds := []domain.Cond{inCond("id", ids)}
	switch rc.kind {
	case domain.KindProject, domain.KindUser:
		conds = append(conds, companyCond(company, allowPublic))
	}
	docs, err := s.repo.Find(ctx, rc.kind, domain.FindQuery{Cond: domain.AndOf(conds...), Limit: 500, Include: include})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Doc, 0, len(docs))
	for _, d := range docs {
		inc, exc := splitFor(rc, include)
		d = properDictFor(rc, d, inc, exc)
		for _, ref := range rc.refNames() {
			if v, ok := d[ref]; ok {
				d[ref] = expandRef(v)
			}
		}
		out = append(out, d)
	}
	return out, nil
}

func splitFor(c *class, projection []string) (include, exclude []string) {
	inc, exc := splitProjection(projection)
	if c.name != "Project" {
		exc = nil
		set := map[string]bool{}
		for _, f := range inc {
			set[f] = true
		}
		for _, f := range c.exclude {
			if !set[f] {
				exc = append(exc, f)
			}
		}
		for _, f := range projection {
			if strings.HasPrefix(f, "-") {
				exc = append(exc, strings.TrimLeft(f, "-"))
			}
		}
	}
	return inc, exc
}

func properDictFor(c *class, d domain.Doc, include, exclude []string) domain.Doc {
	if c.name == "Project" {
		return properDict(d, include, exclude)
	}
	out := copyMap(d)
	for k := range out {
		if strings.HasPrefix(k, "_") {
			delete(out, k)
		}
	}
	if len(include) > 0 {
		keep := map[string]bool{}
		for _, f := range include {
			keep[f] = true
		}
		for k := range out {
			if !keep[k] {
				delete(out, k)
			}
		}
	}
	for _, f := range exclude {
		delete(out, f)
	}
	return out
}
