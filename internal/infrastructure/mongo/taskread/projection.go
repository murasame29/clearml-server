package taskread

import (
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
)

const exclusionPrefix = "-"

type refProjection struct {
	field string
	cls   *classSpec
	only  []string
}

// projectionHelper ports database.projection.ProjectionHelper.
type projectionHelper struct {
	cls           *classSpec
	docProjection []string
	hasProjection bool
	refs          []refProjection
	expand        bool
}

type refInfo struct {
	field string
	cls   *classSpec
	sub   string
}

func (h *projectionHelper) normalize(cls *classSpec, fields map[string]struct{}) []string {
	if _, star := fields["*"]; star {
		delete(fields, "*")
		for _, f := range cls.fields {
			fields[f] = struct{}{}
		}
	}
	out := make([]string, 0, len(fields))
	for f := range fields {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func newProjectionHelper(cls *classSpec, projection []string, expand bool) (*projectionHelper, error) {
	h := &projectionHelper{cls: cls, expand: expand}
	if len(projection) == 0 {
		return h, nil
	}

	docProj := map[string]struct{}{}
	var infos []refInfo
	for _, field := range projection {
		trimmed := strings.TrimLeft(field, exclusionPrefix)
		matched := false
		for _, refField := range cls.sortedRefs() {
			if !strings.HasPrefix(trimmed, refField) || trimmed == refField {
				continue
			}
			sub := trimmed[len(refField):]
			if !strings.HasPrefix(sub, ".") {
				continue
			}
			prefix := ""
			if len(trimmed) > 0 && len(field) > 0 && trimmed[0] != field[0] {
				prefix = exclusionPrefix
			}
			infos = append(infos, refInfo{refField, classByName(cls.refs[refField]), prefix + sub[1:]})
			matched = true
			break
		}
		if matched {
			continue
		}
		orig := field
		if strings.HasSuffix(field, ".*") {
			field = field[:len(field)-2]
		}
		if strings.TrimLeft(field, exclusionPrefix) == "" {
			return nil, contract.InvalidFields("", contract.KV{Key: "field", Value: orig}, contract.KV{Key: "object", Value: cls.name})
		}
		docProj[field] = struct{}{}
	}

	sort.SliceStable(infos, func(i, j int) bool { return infos[i].field < infos[j].field })
	groups := map[string]map[string]struct{}{}
	groupCls := map[string]*classSpec{}
	var order []string
	for _, info := range infos {
		if _, ok := groups[info.field]; !ok {
			groups[info.field] = map[string]struct{}{}
			groupCls[info.field] = info.cls
			order = append(order, info.field)
		}
		if info.sub != "" {
			groups[info.field][info.sub] = struct{}{}
		}
	}
	for _, f := range order {
		h.refs = append(h.refs, refProjection{field: f, cls: groupCls[f], only: h.normalize(groupCls[f], groups[f])})
		delete(docProj, f)
	}

	docList := h.normalize(cls, docProj)
	set := map[string]struct{}{}
	for _, f := range docList {
		set[f] = struct{}{}
	}
	var filtered []string
	for _, f := range docList {
		redundant := false
		for other := range set {
			if other != f && strings.HasPrefix(f, other+".") {
				redundant = true
				break
			}
		}
		if !redundant {
			filtered = append(filtered, f)
		}
	}
	docList = filtered

	var invalid []string
	for _, f := range docList {
		top := strings.TrimLeft(strings.SplitN(f, ".", 2)[0], exclusionPrefix)
		if !cls.hasField(top) {
			invalid = append(invalid, f)
		}
	}
	if len(invalid) > 0 {
		return nil, contract.InvalidFields("", contract.KV{Key: "fields", Value: invalid}, contract.KV{Key: "object", Value: cls.name})
	}

	if len(h.refs) > 0 {
		for _, ref := range h.refs {
			covered := false
			for _, f := range docList {
				if strings.HasPrefix(ref.field, f) {
					covered = true
					break
				}
			}
			if !covered {
				docList = append(docList, ref.field)
			}
		}
		sort.Strings(docList)
	}

	allExclusions := true
	hasID := false
	for _, f := range docList {
		if !strings.HasPrefix(f, exclusionPrefix) {
			allExclusions = false
		}
		if f == "id" {
			hasID = true
		}
	}
	if !allExclusions && !hasID {
		docList = append(docList, "id")
	}
	h.docProjection = docList
	h.hasProjection = true
	return h, nil
}

func searchParts(target any, parts []string, factory func(any) any) []any {
	var parent map[string]any
	for idx, part := range parts {
		switch t := target.(type) {
		case map[string]any:
			val, ok := t[part]
			if !ok {
				return nil
			}
			parent = t
			target = val
		case []any:
			if part != "*" {
				return nil
			}
			var out []any
			for _, item := range t {
				out = append(out, searchParts(item, parts[idx+1:], factory)...)
			}
			return out
		default:
			return nil
		}
	}
	if parent != nil && factory != nil {
		parent[parts[len(parts)-1]] = factory(target)
	}
	return []any{target}
}

func referenceProxy(v any) any {
	if s, ok := v.(string); ok && s != "" {
		return map[string]any{"id": s}
	}
	return map[string]any{}
}

type fetchFunc func(cls *classSpec, projection []string, ids []string) ([]map[string]any, error)

const maxItemsPerFetch = 500

// project joins the referenced documents and expands remaining reference ids.
func (h *projectionHelper) project(results []map[string]any, fetch fetchFunc) error {
	skip := map[string]struct{}{}
	for _, ref := range h.refs {
		skip[ref.field] = struct{}{}
		proxies := map[string]map[string]any{}
		factory := func(v any) any {
			if ref.field == "project" {
				if s, ok := v.(string); !ok || s == "" {
					return nil
				}
			}
			s, ok := v.(string)
			if !ok || s == "" {
				return referenceProxy(v)
			}
			p, found := proxies[s]
			if !found {
				p = map[string]any{"id": s}
				proxies[s] = p
			}
			return p
		}
		seen := map[string]struct{}{}
		var ids []string
		for _, res := range results {
			for _, found := range searchParts(res, h.cls.translatePath(ref.field), factory) {
				if s, ok := found.(string); ok && s != "" {
					if _, dup := seen[s]; !dup {
						seen[s] = struct{}{}
						ids = append(ids, s)
					}
				}
			}
		}
		if len(ids) == 0 {
			continue
		}
		var only []string
		for _, o := range ref.only {
			if o != "" {
				only = append(only, o)
			}
		}
		if len(only) > 0 {
			only = append(only, "id")
			only = dedupe(only)
		}
		for start := 0; start < len(ids); start += maxItemsPerFetch {
			end := min(start+maxItemsPerFetch, len(ids))
			fetched, err := fetch(ref.cls, only, ids[start:end])
			if err != nil {
				return err
			}
			for _, f := range fetched {
				if id, ok := f["id"].(string); ok {
					if p, found := proxies[id]; found {
						for k, v := range f {
							p[k] = v
						}
					}
				}
			}
		}
	}

	if h.expand {
		for _, res := range results {
			for _, refField := range h.cls.sortedRefs() {
				if _, skipped := skip[refField]; skipped {
					continue
				}
				searchParts(res, h.cls.translatePath(refField), func(v any) any {
					if refField == "project" {
						if s, ok := v.(string); !ok || s == "" {
							return nil
						}
					}
					return referenceProxy(v)
				})
			}
		}
	}
	return nil
}

func dedupe(in []string) []string {
	seen := map[string]struct{}{}
	out := in[:0:0]
	for _, s := range in {
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
