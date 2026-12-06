package eventingest

import (
	"fmt"
	"slices"
)

// params reads typed request fields and keeps the first validation error.
type params struct {
	data map[string]any
	err  error
}

func newParams(data map[string]any) *params { return &params{data: data} }

func (p *params) fail(msg string) {
	if p.err == nil {
		p.err = errValidation(msg)
	}
}

func (p *params) str(key string, required bool) string {
	v, ok := p.data[key]
	if !ok || v == nil {
		if required {
			p.fail(fmt.Sprintf("'%s' is a required property", key))
		}
		return ""
	}
	s, ok := v.(string)
	if !ok {
		p.fail(fmt.Sprintf("%v is not of type 'string'", v))
	}
	return s
}

func (p *params) integer(key string, def int) int {
	v, ok := p.data[key]
	if !ok || v == nil {
		return def
	}
	n, ok := toInt64(v)
	if !ok {
		p.fail(fmt.Sprintf("%v is not of type 'integer'", v))
		return def
	}
	return int(n)
}

func (p *params) optionalInt(key string) (int64, bool) {
	v, ok := p.data[key]
	if !ok || v == nil {
		return 0, false
	}
	n, ok := toInt64(v)
	if !ok {
		p.fail(fmt.Sprintf("%v is not of type 'integer'", v))
		return 0, false
	}
	return n, true
}

func (p *params) boolean(key string, def bool) bool {
	v, ok := p.data[key]
	if !ok || v == nil {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		p.fail(fmt.Sprintf("%v is not of type 'boolean'", v))
		return def
	}
	return b
}

func (p *params) enum(key, def string, allowed ...string) string {
	v, ok := p.data[key]
	if !ok || v == nil {
		return def
	}
	s, _ := v.(string)
	if !slices.Contains(allowed, s) {
		p.fail(fmt.Sprintf("%v is not one of %v", v, allowed))
		return def
	}
	return s
}

func (p *params) strList(key string) []string {
	v, ok := p.data[key]
	if !ok || v == nil {
		return nil
	}
	items, ok := v.([]any)
	if !ok {
		if ss, ok := v.([]string); ok {
			return ss
		}
		p.fail(fmt.Sprintf("%v is not of type 'array'", v))
		return nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		s, ok := it.(string)
		if !ok {
			p.fail(fmt.Sprintf("%v is not of type 'string'", it))
			return nil
		}
		out = append(out, s)
	}
	return out
}

// metricVariants reads [{metric, variants}] into a metric -> variants map.
func (p *params) metricVariants(key string) map[string][]string {
	v, ok := p.data[key]
	if !ok || v == nil {
		return nil
	}
	items, ok := v.([]any)
	if !ok {
		p.fail(fmt.Sprintf("%v is not of type 'array'", v))
		return nil
	}
	out := make(map[string][]string, len(items))
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			p.fail(fmt.Sprintf("%v is not of type 'object'", it))
			return nil
		}
		sub := newParams(m)
		metric := sub.str("metric", true)
		variants := sub.strList("variants")
		if sub.err != nil {
			p.err = sub.err
			return nil
		}
		out[metric] = variants
	}
	return out
}
