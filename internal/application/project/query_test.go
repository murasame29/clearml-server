package project

import (
	"reflect"
	"testing"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

func matchIDs(t *testing.T, docs []domain.Doc, c domain.Cond) []string {
	t.Helper()
	var out []string
	for _, d := range docs {
		ok, err := domain.Match(d, c)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			out = append(out, d["id"].(string))
		}
	}
	return out
}

func TestListFieldCond(t *testing.T) {
	docs := []domain.Doc{
		{"id": "1", "tags": []any{"a", "b"}},
		{"id": "2", "tags": []any{"b"}},
		{"id": "3", "tags": []any{}},
		{"id": "4"},
	}
	tests := []struct {
		name string
		data []any
		want []string
	}{
		{"any", []any{"a", "b"}, []string{"1", "2"}},
		{"legacy exclude", []any{"-a"}, []string{"2", "3", "4"}},
		{"not operator", []any{"__$not", "b"}, []string{"3", "4"}},
		{"all", []any{"__$all", "a", "b"}, []string{"1"}},
		{"empty marker", []any{nil}, []string{"3", "4"}},
		{"value or empty", []any{"a", nil}, []string{"1", "3", "4"}},
		{"reset operator keeps global and", []any{"__$all", "a", "__$nop", "b"}, []string{"1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := listFieldCond("tags", tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if got := matchIDs(t, docs, c); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestListFieldCondErrors(t *testing.T) {
	for name, data := range map[string][]any{
		"number":        {1},
		"dangling not":  {"__$not"},
		"bad operator":  {"__$bogus"},
		"empty exclude": {"-"},
		"double not":    {"__$not", "__$all"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := listFieldCond("tags", data); err == nil || err.code != 400 || err.subcode != 16 {
				t.Fatalf("expected fields value error, got %v", err)
			}
		})
	}
}

func TestListFilterCond(t *testing.T) {
	docs := []domain.Doc{
		{"id": "1", "tags": []any{"a", "b"}},
		{"id": "2", "tags": []any{"b"}},
		{"id": "3", "tags": []any{}},
	}
	tests := []struct {
		name   string
		filter map[string]any
		want   []string
	}{
		{"any include", map[string]any{"any": map[string]any{"include": []any{"a"}}}, []string{"1"}},
		{"all include", map[string]any{"all": map[string]any{"include": []any{"a", "b"}}}, []string{"1"}},
		{"all exclude", map[string]any{"all": map[string]any{"exclude": []any{"a"}}}, []string{"2", "3"}},
		{"any with empty", map[string]any{"any": map[string]any{"include": []any{"a", nil}}}, []string{"1", "3"}},
		{"and of parts", map[string]any{
			"any": map[string]any{"include": []any{"a", "b"}},
			"all": map[string]any{"exclude": []any{"a"}},
		}, []string{"2"}},
		{"or of parts", map[string]any{
			"op":  "or",
			"any": map[string]any{"include": []any{"a"}},
			"all": map[string]any{"include": []any{"b"}, "exclude": []any{"a"}},
		}, []string{"1", "2"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := listFilterCond("tags", tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			if got := matchIDs(t, docs, c); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
	if _, err := listFilterCond("tags", map[string]any{"op": "xor"}); err == nil || err.subcode != 12 {
		t.Fatalf("invalid op must be a validation error, got %v", err)
	}
	if _, err := listFilterCond("tags", map[string]any{"bogus": 1}); err == nil {
		t.Fatal("unknown key must be rejected")
	}
	if _, err := listFilterCond("tags", "str"); err == nil {
		t.Fatal("non dict filter must be rejected")
	}
}

func TestRangeCond(t *testing.T) {
	docs := []domain.Doc{{"id": "1", "n": 5}, {"id": "2", "n": 10}, {"id": "3"}}
	c, err := rangeCond("n", []any{6, nil})
	if err != nil {
		t.Fatal(err)
	}
	if got := matchIDs(t, docs, c); !reflect.DeepEqual(got, []string{"2"}) {
		t.Fatalf("got %v", got)
	}
	c, _ = rangeCond("n", []any{nil, 6})
	if got := matchIDs(t, docs, c); !reflect.DeepEqual(got, []string{"1", "3"}) {
		t.Fatalf("open min must include missing values, got %v", got)
	}
	for _, bad := range []any{[]any{1}, []any{nil, nil}, "x"} {
		if _, err := rangeCond("n", bad); err == nil {
			t.Fatalf("%v must be rejected", bad)
		}
	}
}

func TestBuildQuery(t *testing.T) {
	docs := []domain.Doc{
		{"id": "1", "name": "Alpha", "description": "first", "tags": []any{"x"}},
		{"id": "2", "name": "beta", "description": "second", "tags": []any{}},
	}
	tests := []struct {
		name   string
		params map[string]any
		want   []string
	}{
		{"pattern is case sensitive", map[string]any{"name": "alpha"}, nil},
		{"pattern", map[string]any{"name": "^A"}, []string{"1"}},
		{"ids", map[string]any{"id": []any{"2"}}, []string{"2"}},
		{"filters object", map[string]any{"filters": map[string]any{"tags": map[string]any{"any": map[string]any{"include": []any{"x"}}}}}, []string{"1"}},
		{"filters override plain list", map[string]any{"tags": []any{"zzz"}, "filters": map[string]any{"tags": map[string]any{"any": map[string]any{"include": []any{"x"}}}}}, []string{"1"}},
		{"any pattern", map[string]any{"_any_": map[string]any{"fields": []any{"name", "description"}, "pattern": "SECOND"}}, []string{"2"}},
		{"all pattern", map[string]any{"_all_": map[string]any{"fields": []any{"name", "description"}, "pattern": "E"}}, []string{"2"}},
		{"nil values ignored", map[string]any{"name": nil, "tags": nil}, []string{"1", "2"}},
		{"unknown params ignored", map[string]any{"page": 1, "whatever": "x"}, []string{"1", "2"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := buildQuery(tc.params)
			if err != nil {
				t.Fatal(err)
			}
			if got := matchIDs(t, docs, c); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
	if _, err := buildQuery(map[string]any{"_any_": map[string]any{"fields": []any{"name"}}}); err == nil || err.subcode != 12 {
		t.Fatalf("missing pattern must be a validation error, got %v", err)
	}
	if _, err := buildQuery(map[string]any{"_any_": map[string]any{"fields": []any{"name"}, "datetime": "x"}}); err == nil || err.subcode != 16 {
		t.Fatalf("datetime query must fail, got %v", err)
	}
	if _, err := buildQuery(map[string]any{"_any_": map[string]any{"fields": []any{"bogus"}, "pattern": "x"}}); err == nil || err.subcode != 14 {
		t.Fatalf("unknown field must fail, got %v", err)
	}
	if _, err := buildQuery(map[string]any{"filters": "x"}); err == nil {
		t.Fatal("non dict filters must fail")
	}
}

func TestPaging(t *testing.T) {
	tests := []struct {
		name        string
		params      map[string]any
		start, size int64
		has         bool
		errSubcode  int
	}{
		{"defaults", map[string]any{}, 0, 500, true, 0},
		{"page", map[string]any{"page": 2, "page_size": 10}, 20, 10, true, 0},
		{"page size capped", map[string]any{"page_size": 9999}, 0, 500, true, 0},
		{"negative page", map[string]any{"page": -1}, 0, 0, false, 12},
		{"zero page size", map[string]any{"page_size": 0}, 0, 0, false, 12},
		{"scroll", map[string]any{"start": 4, "size": 3}, 4, 3, true, 0},
		{"scroll without size", map[string]any{"start": 4}, 0, 0, false, 12},
		{"null page size", map[string]any{"page_size": nil}, 0, 0, false, 11},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start, size, has, err := paging(tc.params)
			if tc.errSubcode != 0 {
				if err == nil || err.subcode != tc.errSubcode {
					t.Fatalf("expected subcode %d, got %v", tc.errSubcode, err)
				}
				return
			}
			if err != nil || start != tc.start || size != tc.size || has != tc.has {
				t.Fatalf("got %d %d %v %v", start, size, has, err)
			}
		})
	}
}

func TestOrderByAndProjection(t *testing.T) {
	got, err := orderBy(map[string]any{"order_by": []any{"-name"}}, "")
	if err != nil || !reflect.DeepEqual(got, []string{"-name", "id"}) {
		t.Fatalf("got %v %v", got, err)
	}
	got, _ = orderBy(map[string]any{"order_by": "-id"}, "")
	if !reflect.DeepEqual(got, []string{"-id"}) {
		t.Fatalf("id must not be duplicated: %v", got)
	}
	got, _ = orderBy(map[string]any{"order_by": []any{"@text_score"}}, "q")
	if !reflect.DeepEqual(got, []string{"$text_score", "id"}) {
		t.Fatalf("got %v", got)
	}
	if got, _ := orderBy(map[string]any{}, ""); got != nil {
		t.Fatalf("no order expected: %v", got)
	}
	inc, exc := splitProjection([]string{"name", "-tags", "path"})
	if !reflect.DeepEqual(inc, []string{"name", "path"}) || !reflect.DeepEqual(exc, []string{"company_origin", "logo_blob", "tags"}) {
		t.Fatalf("include %v exclude %v", inc, exc)
	}
}

func TestParseProjection(t *testing.T) {
	c := classes["project"]
	p, err := parseProjection(c, []string{"name", "user.name", "user.avatar", "-parent.description", "company"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.ref["user"], []string{"avatar", "name"}) || !reflect.DeepEqual(p.ref["parent"], []string{"-description"}) {
		t.Fatalf("ref projection %v", p.ref)
	}
	want := map[string]bool{"name": true, "company": true, "user": true, "parent": true, "id": true}
	if len(p.doc) != len(want) {
		t.Fatalf("doc projection %v", p.doc)
	}
	for _, f := range p.doc {
		if !want[f] {
			t.Fatalf("unexpected %q in %v", f, p.doc)
		}
	}
	if _, err := parseProjection(c, []string{"nope"}); err == nil || err.subcode != 14 {
		t.Fatalf("invalid field must fail, got %v", err)
	}
	if _, err := parseProjection(c, []string{".*"}); err == nil {
		t.Fatal("empty field must fail")
	}
	if p, _ := parseProjection(c, nil); p.doc != nil {
		t.Fatal("empty projection must stay empty")
	}
	p, _ = parseProjection(c, []string{"*"})
	if len(p.doc) < len(projectFields) {
		t.Fatalf("star must expand: %v", p.doc)
	}
}

func TestMatchConditions(t *testing.T) {
	got, err := matchConditions("c1", []string{"p1"}, map[string]any{
		"system_tags": []any{"-archived", "x"},
		"tags":        map[string]any{"any": map[string]any{"include": []any{"a"}, "exclude": []any{"b"}}},
	}, []string{"u1"}, "project")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"company":     map[string]any{"$in": []any{"", "c1"}},
		"project":     map[string]any{"$in": []any{"p1"}},
		"user":        map[string]any{"$in": []any{"u1"}},
		"system_tags": map[string]any{"$nin": []any{"archived"}, "$in": []any{"x"}},
	}
	or, ok := got["$or"].([]any)
	if !ok || len(or) != 2 {
		t.Fatalf("tags with several operators must become $or: %v", got)
	}
	delete(got, "$or")
	if !reflect.DeepEqual(got["company"], want["company"]) || !reflect.DeepEqual(got["user"], want["user"]) {
		t.Fatalf("got %v", got)
	}
	if !reflect.DeepEqual(got["system_tags"], map[string]any{"$nin": []any{"archived"}, "$in": []any{"x"}}) {
		t.Fatalf("system tags %v", got["system_tags"])
	}

	for name, filter := range map[string]map[string]any{
		"empty list": {"tags": []any{}},
		"number":     {"tags": 1},
		"non string": {"tags": []any{1}},
		"empty dict": {"tags": map[string]any{}},
	} {
		if _, err := matchConditions("c1", []string{"p"}, filter, nil, "project"); err == nil || err.subcode != 12 {
			t.Errorf("%s: expected validation error, got %v", name, err)
		}
	}
}

func TestStatsFilter(t *testing.T) {
	f, hidden := statsFilter(nil, "pipeline", []string{"t"}, nil, false)
	if !hidden || !reflect.DeepEqual(f["system_tags"], []any{"pipeline"}) || !reflect.DeepEqual(f["type"], []any{"controller"}) ||
		!reflect.DeepEqual(f["tags"], []any{"t"}) {
		t.Fatalf("pipeline filter %v", f)
	}
	f, hidden = statsFilter(nil, "dataset", nil, nil, true)
	if !hidden || len(f) != 0 {
		t.Fatalf("dataset filter %v", f)
	}
	f, _ = statsFilter(map[string]any{"a": []any{"b"}}, "report", nil, nil, false)
	if len(f) != 1 {
		t.Fatalf("explicit filter must win: %v", f)
	}
}

func TestAddStateToFilter(t *testing.T) {
	got := addStateToFilter(map[string]any{"system_tags": []any{"archived", "x", "-archived"}, "a": 1})
	if !reflect.DeepEqual(got["system_tags"], []any{"x", "-archived"}) || got["a"] != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestValidateProjectName(t *testing.T) {
	n, loc, err := validateProjectName(" a // b /c ", true)
	if err != nil || n != "a/b/c" || loc != "a/b" {
		t.Fatalf("got %q %q %v", n, loc, err)
	}
	if _, _, err := validateProjectName("//", true); err == nil || err.subcode != 407 {
		t.Fatalf("empty name must fail: %v", err)
	}
	if n, loc, err := validateProjectName("", false); err != nil || n != "" || loc != "" {
		t.Fatal("optional empty name must pass")
	}
	if projectDepth("a//b/") != 2 {
		t.Fatal("depth must skip empty segments")
	}
}

func TestPartitionTagsForOldClients(t *testing.T) {
	user, system := partitionTags([]string{"a", "archived", "-public"}, nil)
	if !reflect.DeepEqual(user, []string{"a"}) || !reflect.DeepEqual(system, []string{"archived", "-public"}) {
		t.Fatalf("user %v system %v", user, system)
	}
}

func TestErrorMessagesMatchPython(t *testing.T) {
	if got := errInvalidProjectID("x").message(); got != "invalid project id: id=x" {
		t.Fatal(got)
	}
	if got := errNoWritePermission("p").message(); got != "forbidden (modification not allowed) (cannot modify public project(s), ids=('p',))" {
		t.Fatal(got)
	}
	if got := errPathExceedsMax(10).message(); got != "Project path exceed the maximum allowed depth: max_depth=10" {
		t.Fatal(got)
	}
}
