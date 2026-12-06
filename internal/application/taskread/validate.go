package taskread

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"github.com/clearml/clearml-server/internal/model"
)

type kind int

const (
	kString kind = iota
	kInteger
	kBoolean
	kStringArray
	kObject
)

var kindNames = map[kind]string{kString: "string", kInteger: "integer", kBoolean: "boolean", kStringArray: "array", kObject: "object"}

// rule describes one request property of the endpoint schema.
type rule struct {
	name    string
	kind    kind
	min     *float64
	enum    []string
	pattern *regexp.Regexp
	since   model.Version
}

//go:fix inline
func minOf(v float64) *float64 { return new(v) }

var taskStatuses = []string{"created", "queued", "in_progress", "stopped", "publishing", "published", "closed", "failed", "completed", "unknown"}

var statusChangedPattern = regexp.MustCompile(`^(>=|>|<=|<)?.*$`)

func v(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }

// getAllRules lists the get_all request properties; exMode switches to the get_all_ex version table.
func getAllRules(ex bool) []rule {
	rules := []rule{
		{name: "id", kind: kStringArray},
		{name: "name", kind: kString},
		{name: "user", kind: kStringArray},
		{name: "project", kind: kStringArray},
		{name: "page", kind: kInteger, min: new(float64(0))},
		{name: "page_size", kind: kInteger, min: new(float64(1))},
		{name: "order_by", kind: kStringArray},
		{name: "type", kind: kStringArray},
		{name: "tags", kind: kStringArray},
		{name: "system_tags", kind: kStringArray},
		{name: "status", kind: kStringArray, enum: taskStatuses},
		{name: "only_fields", kind: kStringArray},
		{name: "parent", kind: kStringArray},
		{name: "status_changed", kind: kStringArray, pattern: statusChangedPattern},
		{name: "search_text", kind: kString},
		{name: "search_hidden", kind: kBoolean, since: v(2, 14)},
		{name: "scroll_id", kind: kString, since: v(2, 15)},
		{name: "refresh_scroll", kind: kBoolean, since: v(2, 15)},
		{name: "size", kind: kInteger, min: new(float64(1)), since: v(2, 15)},
	}
	if ex {
		rules = append(rules,
			rule{name: "include_subprojects", kind: kBoolean, since: v(2, 13)},
			rule{name: "allow_public", kind: kBoolean, since: v(2, 23)},
			rule{name: "filters", kind: kObject, since: v(2, 27)},
		)
	} else {
		rules = append(rules, rule{name: "include_subprojects", kind: kBoolean, since: v(2, 26)})
	}
	return rules
}

func isInteger(x any) bool {
	switch t := x.(type) {
	case float64:
		return t == math.Trunc(t) && !math.IsInf(t, 0)
	case int, int32, int64:
		return true
	case json.Number:
		_, err := t.Int64()
		return err == nil
	}
	return false
}

func numberValue(x any) float64 {
	switch t := x.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int32:
		return float64(t)
	case int64:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	}
	return 0
}

func checkRule(data map[string]any, r rule) error {
	val, present := data[r.name]
	if !present || val == nil {
		return nil
	}
	path := "data." + r.name
	bad := func(msg string) error { return contract.ValidationError(msg) }
	switch r.kind {
	case kString:
		if _, ok := val.(string); !ok {
			return bad(path + " must be string")
		}
	case kInteger:
		if !isInteger(val) {
			return bad(path + " must be integer")
		}
		if r.min != nil && numberValue(val) < *r.min {
			return bad(fmt.Sprintf("%s must be bigger than or equal to %v", path, *r.min))
		}
	case kBoolean:
		if _, ok := val.(bool); !ok {
			return bad(path + " must be boolean")
		}
	case kObject:
		if _, ok := val.(map[string]any); !ok {
			return bad(path + " must be object")
		}
	case kStringArray:
		var items []any
		switch t := val.(type) {
		case []any:
			items = t
		case []string:
			for _, s := range t {
				items = append(items, s)
			}
		case string:
			if r.name == "order_by" {
				return bad(path + " must be array")
			}
			items = []any{t}
		default:
			return bad(path + " must be array")
		}
		for i, item := range items {
			s, isStr := item.(string)
			if !isStr {
				return bad(fmt.Sprintf("%s[%d] must be string", path, i))
			}
			if r.enum != nil && !contains(r.enum, s) {
				quoted := make([]string, len(r.enum))
				for j, e := range r.enum {
					quoted[j] = "'" + e + "'"
				}
				return bad(fmt.Sprintf("%s[%d] must be one of [%s]", path, i, strings.Join(quoted, ", ")))
			}
			if r.pattern != nil && !r.pattern.MatchString(s) {
				return bad(fmt.Sprintf("%s[%d] must match pattern %s", path, i, r.pattern.String()))
			}
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

func validateRules(data map[string]any, rules []rule, version model.Version) error {
	for _, r := range rules {
		if !r.since.IsZero() && version.Compare(r.since) < 0 {
			continue
		}
		if err := checkRule(data, r); err != nil {
			return err
		}
	}
	return nil
}

func requireFields(data map[string]any, names ...string) error {
	var missing []string
	for _, n := range names {
		if _, ok := data[n]; !ok {
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	quoted := make([]string, len(missing))
	for i, m := range missing {
		quoted[i] = "'" + m + "'"
	}
	return contract.ValidationError(fmt.Sprintf("data must contain [%s] properties", strings.Join(quoted, ", ")))
}

// requireIDList validates a required, non-empty array of strings (MultiTaskRequest).
func requireIDList(data map[string]any, name string) ([]string, error) {
	if err := requireFields(data, name); err != nil {
		return nil, err
	}
	if err := checkRule(data, rule{name: name, kind: kStringArray}); err != nil {
		return nil, err
	}
	list, _ := asStringList(data[name])
	if len(list) == 0 {
		return nil, contract.ValidationError("value '[]' length is lower than allowed minimum '1'.")
	}
	return list, nil
}
