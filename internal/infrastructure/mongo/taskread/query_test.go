package taskread

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func inCond(field string, vals ...any) bson.M {
	return bson.M{field: bson.M{"$in": append([]any(nil), vals...)}}
}

func apiErr(t *testing.T, err error) *contract.Error {
	t.Helper()
	var e *contract.Error
	if !errors.As(err, &e) {
		t.Fatalf("want *contract.Error, got %T: %v", err, err)
	}
	return e
}

func TestListFieldQuery(t *testing.T) {
	tests := []struct {
		name string
		data any
		want bson.M
	}{
		{"single value", "a", inCond("tags", "a")},
		{"include list", []any{"a", "b", "a"}, inCond("tags", "a", "b")},
		{"legacy exclude", []any{"-a"}, bson.M{"tags": bson.M{"$nin": []any{"a"}}}},
		{"mixed include exclude", []any{"a", "-b"}, bson.M{"$and": []bson.M{
			inCond("tags", "a"), {"tags": bson.M{"$nin": []any{"b"}}},
		}}},
		{"all operator", []any{"__$all", "a", "b"}, bson.M{"tags": bson.M{"$all": []any{"a", "b"}}}},
		{"or operator", []any{"__$or", "a", "b"}, inCond("tags", "a", "b")},
		{"not operator", []any{"__$not", "a"}, bson.M{"tags": bson.M{"$nin": []any{"a"}}}},
		{"operator disables legacy minus", []any{"__$all", "-a"}, bson.M{"tags": bson.M{"$all": []any{"-a"}}}},
		{"reset restores context", []any{"__$all", "a", "__$nop", "b"}, bson.M{"$and": []bson.M{
			{"tags": bson.M{"$all": []any{"a"}}}, inCond("tags", "b"),
		}}},
		{"none allows empty", []any{nil}, bson.M{"$or": []bson.M{
			{"tags": bson.M{"$exists": false}}, {"tags": bson.A{}}, {"tags": nil},
		}}},
		{"value or empty", []any{"a", nil}, bson.M{"$or": []bson.M{
			inCond("tags", "a"), {"tags": bson.M{"$exists": false}}, {"tags": bson.A{}}, {"tags": nil},
		}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := listFieldQuery("tags", tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %#v\nwant %#v", got, tc.want)
			}
		})
	}
}

func TestListFieldQueryIDMapsToMongoID(t *testing.T) {
	got, err := listFieldQuery("id", []any{"t1"})
	if err != nil || !reflect.DeepEqual(got, inCond("_id", "t1")) {
		t.Fatalf("got %#v, %v", got, err)
	}
}

func TestListFieldQueryErrors(t *testing.T) {
	tests := []struct {
		name string
		data any
		msg  string
	}{
		{"non string", []any{5.0}, "invalid value for fields (invalid value type, string expected): field=tags, value=5"},
		{"unsupported operator", []any{"__$xor"}, "invalid value for fields (Unsupported operator): field=tags, operator=__$xor"},
		{"dangling not", []any{"__$not"}, "invalid value for fields (Value is expected after): operator=__$not"},
		{"operator after not", []any{"__$not", "__$all"}, "invalid value for fields (Value is expected after): field=tags, operator=__$not"},
		{"bare minus", []any{"-"}, "invalid value for fields (Missing value after the exclude prefix -): field=tags, value="},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := listFieldQuery("tags", tc.data)
			e := apiErr(t, err)
			if e.Code != 400 || e.Subcode != 16 || e.Msg != tc.msg {
				t.Fatalf("got %d/%d %q, want 400/16 %q", e.Code, e.Subcode, e.Msg, tc.msg)
			}
		})
	}
}

func TestListFilterQuery(t *testing.T) {
	got, err := listFilterQuery("tags", map[string]any{
		"any": map[string]any{"include": []any{"a", "b"}, "exclude": []any{"c"}},
		"all": map[string]any{"include": []any{"d"}, "exclude": []any{nil}},
		"op":  "or",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := bson.M{"$or": []bson.M{
		{"$or": []bson.M{
			inCond("tags", "a", "b"),
			{"tags": bson.M{"$not": bson.M{"$all": []any{"c"}}}},
		}},
		{"$and": []bson.M{
			{"tags": bson.M{"$all": []any{"d"}}},
			{"tags": bson.M{"$not": bson.M{"$size": 0}}},
		}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}

	if _, err := listFilterQuery("tags", "x"); apiErr(t, err).Msg != "validation error (invalid filter for field, dictionary expected): field=tags, value=x" {
		t.Errorf("non dict filter: %v", err)
	}
	if _, err := listFilterQuery("tags", map[string]any{"op": "xor"}); apiErr(t, err).Code != 400 {
		t.Errorf("bad op must be rejected: %v", err)
	}
	if q, err := listFilterQuery("tags", map[string]any{}); err != nil || len(q) != 0 {
		t.Errorf("empty filter: %v %v", q, err)
	}
}

func TestRangeFieldQuery(t *testing.T) {
	got, err := rangeFieldQuery("last_iteration", []any{1.0, 5.0})
	want := bson.M{"last_iteration": bson.M{"$gte": 1.0, "$lte": 5.0}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("closed range: %#v %v", got, err)
	}

	got, err = rangeFieldQuery("last_iteration", []any{nil, 5.0})
	want = bson.M{"$or": []bson.M{
		{"last_iteration": bson.M{"$lte": 5.0}},
		{"last_iteration": nil},
	}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("open min range: %#v %v", got, err)
	}

	got, err = rangeFieldQuery("created", []any{"2020-01-02T03:04:05Z", nil})
	ts := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err != nil || !reflect.DeepEqual(got, bson.M{"created": bson.M{"$gte": ts}}) {
		t.Fatalf("datetime coercion: %#v %v", got, err)
	}

	for _, bad := range []any{[]any{1.0}, "x", []any{nil, nil}} {
		if _, err := rangeFieldQuery("created", bad); apiErr(t, err).Subcode != 12 {
			t.Errorf("range %v must fail with validation error", bad)
		}
	}
}

func TestDatesQuery(t *testing.T) {
	ts := time.Date(2021, 5, 6, 0, 0, 0, 0, time.UTC)
	got, err := datesQuery("last_update", []any{">=2021-05-06", "<2021-05-07"})
	want := bson.M{"last_update": bson.M{"$gte": ts, "$lt": ts.AddDate(0, 0, 1)}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("modifiers: %#v %v", got, err)
	}

	got, err = datesQuery("last_update", []any{"2021-05-06", "2021-05-07"})
	want = bson.M{"last_update": bson.M{"$gte": ts, "$lte": ts.AddDate(0, 0, 1)}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("plain pair is a range: %#v %v", got, err)
	}

	got, err = datesQuery("last_update", "garbage")
	if err != nil || len(got) != 0 {
		t.Fatalf("unparsable dates are skipped: %#v %v", got, err)
	}
	if _, err := datesQuery("last_update", []any{5.0}); apiErr(t, err).Subcode != 16 {
		t.Errorf("non string date must fail with fields value error")
	}
}

func TestBuildTaskFilter(t *testing.T) {
	params := map[string]any{
		"name":                      "foo.*",
		"comment":                   "",
		"tags":                      []any{"a", "-b"},
		"status":                    []any{"queued"},
		"hyperparams.Args.lr.value": []any{"0.1"},
		"last_metrics.m.v.value":    []any{"1", "2"},
		"status_changed":            []any{">2021-01-01"},
		"runtime.k":                 "v",
		"page":                      1.0,
		"order_by":                  []any{"name"},
		"unknown":                   "ignored",
		"_any_":                     map[string]any{"fields": []any{"name", "comment"}, "pattern": "x"},
		"filters":                   map[string]any{"type": map[string]any{"any": map[string]any{"include": []any{"training"}}}},
	}
	filter, err := buildTaskFilter(params)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := params["filters"]; !ok {
		t.Fatal("input params must not be mutated")
	}
	parts, _ := filter["$and"].([]bson.M)
	has := func(want bson.M) bool {
		for _, p := range parts {
			if reflect.DeepEqual(p, want) {
				return true
			}
		}
		return false
	}
	ts := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, want := range []bson.M{
		inCond("status", "queued"),
		inCond("hyperparams.Args.lr.value", "0.1"),
		{"last_metrics.m.v.value": bson.M{"$gte": 1.0, "$lte": 2.0}},
		inCond("type", "training"),
		{"status_changed": bson.M{"$gt": ts}},
		{"$and": []bson.M{inCond("tags", "a"), {"tags": bson.M{"$nin": []any{"b"}}}}},
		{"$or": []bson.M{
			{"name": bson.Regex{Pattern: "x", Options: "i"}},
			{"comment": bson.Regex{Pattern: "x", Options: "i"}},
		}},
	} {
		if !has(want) {
			t.Errorf("missing condition %#v in %#v", want, parts)
		}
	}
	plain := bson.M{"name": bson.Regex{Pattern: "foo.*"}, "runtime.k": "v"}
	if !has(plain) {
		t.Errorf("missing plain conditions %#v in %#v", plain, parts)
	}
}

func TestBuildTaskFilterEmpty(t *testing.T) {
	filter, err := buildTaskFilter(map[string]any{"page_size": 10.0})
	if err != nil || len(filter) != 0 {
		t.Fatalf("got %#v %v", filter, err)
	}
}

func TestBuildTaskFilterErrors(t *testing.T) {
	tests := []struct {
		name   string
		params map[string]any
		msg    string
	}{
		{"filters not dict", map[string]any{"filters": "x"}, "invalid value for fields (invalid value type, string expected): field=x, value=x"},
		{"bad multi field", map[string]any{"_all_": map[string]any{"fields": []any{"name"}}},
			"invalid value for fields (failed parsing query field): error=incorrect field format: field=_all_, field=_all_"},
		{"range needs pair", map[string]any{"created": []any{"2020-01-01"}}, "validation error (Min and max values should be specified for range field created)"},
		{"bad tags value", map[string]any{"tags": []any{1.0}}, "invalid value for fields (invalid value type, string expected): field=tags, value=1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := buildTaskFilter(tc.params)
			if e := apiErr(t, err); e.Msg != tc.msg {
				t.Fatalf("got %q, want %q", e.Msg, tc.msg)
			}
		})
	}
}

func TestValidatePaging(t *testing.T) {
	r := &Repository{maxPageSize: 500}
	ptr := func(i int) *int { return &i }
	tests := []struct {
		name        string
		params      map[string]any
		start, size *int
		msg         string
	}{
		{"defaults to max page size", map[string]any{}, ptr(0), ptr(500), ""},
		{"page and size", map[string]any{"page": 2.0, "page_size": 10.0}, ptr(20), ptr(10), ""},
		{"size capped", map[string]any{"page_size": 5000.0}, ptr(0), ptr(500), ""},
		{"scroll start", map[string]any{"start": 30.0, "size": 10.0}, ptr(30), ptr(10), ""},
		{"null page and size disable paging", map[string]any{"page": nil, "page_size": nil}, nil, nil, ""},
		{"negative page", map[string]any{"page": -1.0}, nil, nil, "validation error (page must be >=0): field=page"},
		{"zero page size", map[string]any{"page_size": 0.0}, nil, nil, "validation error (page_size must be >0): field=page_size"},
		{"page without size", map[string]any{"page": 1.0, "page_size": nil}, nil, nil, "missing required fields (page_size is required when page is requested): field=page_size"},
		{"scroll without size", map[string]any{"start": 0.0}, nil, nil, "validation error (Integer size parameter greater than 1 should be provided when working with scroll)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start, size, err := r.validatePaging(tc.params)
			if tc.msg != "" {
				if e := apiErr(t, err); e.Msg != tc.msg {
					t.Fatalf("got %q, want %q", e.Msg, tc.msg)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(start, tc.start) || !reflect.DeepEqual(size, tc.size) {
				t.Fatalf("got %v %v %v", start, size, err)
			}
		})
	}
}

func TestValidateOrderBy(t *testing.T) {
	got, err := validateOrderBy(map[string]any{"order_by": []any{"-created"}}, false)
	if err != nil || !reflect.DeepEqual(got, []string{"-created", "id"}) {
		t.Fatalf("id appended: %v %v", got, err)
	}
	got, _ = validateOrderBy(map[string]any{"order_by": []any{"-id"}}, false)
	if !reflect.DeepEqual(got, []string{"-id"}) {
		t.Fatalf("id kept: %v", got)
	}
	got, _ = validateOrderBy(map[string]any{}, false)
	if got != nil {
		t.Fatalf("no ordering: %v", got)
	}
	got, err = validateOrderBy(map[string]any{"order_by": []any{"@text_score"}}, true)
	if err != nil || !reflect.DeepEqual(got, []string{"$text_score", "id"}) {
		t.Fatalf("text score: %v %v", got, err)
	}
	if _, err := validateOrderBy(map[string]any{"order_by": []any{"@text_score"}}, false); apiErr(t, err).Subcode != 16 {
		t.Fatalf("text score without search must fail")
	}
}

func TestSortSpec(t *testing.T) {
	got := sortSpec([]string{"-created", "name", "+id", "$text_score"})
	want := bson.D{
		{Key: "created", Value: -1}, {Key: "name", Value: 1}, {Key: "_id", Value: 1},
		{Key: "_text_score", Value: bson.M{"$meta": "textScore"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestSplitProjectionAndMongoProjection(t *testing.T) {
	include, exclude := splitProjection(taskClass, []string{"name", "execution", "execution.parameters", "unique_metrics"})
	if !reflect.DeepEqual(include, []string{"name", "execution", "execution.parameters", "unique_metrics"}) {
		t.Errorf("include: %v", include)
	}
	if !reflect.DeepEqual(exclude, []string{"company_origin", "enqueue_status"}) {
		t.Errorf("default excludes minus explicitly included: %v", exclude)
	}
	if got := includeProjection(include); !reflect.DeepEqual(got, bson.M{"name": 1, "execution": 1, "unique_metrics": 1}) {
		t.Errorf("nested paths must collapse: %v", got)
	}
	if got := includeProjection([]string{"id", "tags"}); !reflect.DeepEqual(got, bson.M{"_id": 1, "tags": 1}) {
		t.Errorf("id maps to _id: %v", got)
	}

	include, exclude = splitProjection(taskClass, []string{"-script", "-execution.artifacts"})
	if include != nil || !reflect.DeepEqual(exclude, []string{"company_origin", "enqueue_status", "execution.artifacts", "script", "unique_metrics"}) {
		t.Errorf("exclude only: %v %v", include, exclude)
	}
	if got := excludeProjection(exclude); got["script"] != 0 || got["company_origin"] != 0 {
		t.Errorf("exclude projection: %v", got)
	}

	if err := validateProjectionFields(taskClass, []string{"name", "execution.parameters"}); err != nil {
		t.Errorf("valid fields: %v", err)
	}
	e := apiErr(t, validateProjectionFields(taskClass, []string{"bogus.x"}))
	if e.Code != 400 || e.Subcode != 14 || e.Msg != `Lookup error (probably an invalid field name or unsupported nested field): err=Cannot resolve field "bogus"` {
		t.Errorf("unknown field: %d/%d %q", e.Code, e.Subcode, e.Msg)
	}
}

func TestGetProjectionSources(t *testing.T) {
	if got := getProjection(map[string]any{"projection": []any{"a"}, "only_fields": []any{"b"}}, nil, false); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("projection wins: %v", got)
	}
	if got := getProjection(map[string]any{"only_fields": []any{"b"}}, nil, false); !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("only_fields fallback: %v", got)
	}
	if got := getProjection(map[string]any{"projection": []any{"a"}}, []string{"z"}, true); !reflect.DeepEqual(got, []string{"z"}) {
		t.Errorf("override: %v", got)
	}
}

func TestOrderQueries(t *testing.T) {
	base := bson.M{"company": "c"}
	got := orderQueries(taskClass, base, "name")
	if len(got) != 2 {
		t.Fatalf("string field halves: %v", got)
	}
	wantNon := bson.M{"$and": []bson.M{base, {"name": bson.M{"$exists": true}}, {"name": bson.M{"$nin": bson.A{"", nil}}}}}
	wantEmpty := bson.M{"$and": []bson.M{base, {"$or": []bson.M{
		{"name": bson.M{"$exists": false}}, {"name": bson.M{"$in": bson.A{"", nil}}},
	}}}}
	if !reflect.DeepEqual(got[0], wantNon) || !reflect.DeepEqual(got[1], wantEmpty) {
		t.Errorf("string halves:\n%#v\n%#v", got[0], got[1])
	}

	list := orderQueries(taskClass, base, "tags")
	if !reflect.DeepEqual(list[0], bson.M{"$and": []bson.M{
		{"$and": []bson.M{base, {"tags": bson.M{"$exists": true}}, {"tags": bson.M{"$nin": bson.A{nil}}}}},
		{"tags": bson.M{"$not": bson.M{"$size": 0}}},
	}}) {
		t.Errorf("list non-empty half: %#v", list[0])
	}
	if got := orderQueries(taskClass, base, "id"); got[0]["$and"].([]bson.M)[1]["_id"] == nil {
		t.Errorf("id maps to _id: %v", got[0])
	}
	for _, f := range []string{"", "-created", "a[0]"} {
		if got := orderQueries(taskClass, base, f); got != nil {
			t.Errorf("order field %q must not be split", f)
		}
	}
}

func TestCollationOverride(t *testing.T) {
	for _, f := range []string{"hyperparams.Args.lr.value", "-last_metrics.a.b.value", "execution.parameters.x"} {
		c := collationOverride(taskClass, f)
		if c == nil || c.Locale != "en_US" || !c.NumericOrdering {
			t.Errorf("%s must use numeric collation: %v", f, c)
		}
	}
	if collationOverride(taskClass, "name") != nil {
		t.Error("plain fields have no collation")
	}
}

func TestParseDateTime(t *testing.T) {
	for in, want := range map[string]time.Time{
		"2020-01-02T03:04:05Z":             time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
		"2020-01-02T03:04:05.123456+00:00": time.Date(2020, 1, 2, 3, 4, 5, 123456000, time.UTC),
		"2020-01-02T03:04:05":              time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
		"2020-01-02T05:04:05+02:00":        time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
		"2020-01-02":                       time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC),
	} {
		got, ok := parseDateTime(in)
		if !ok || !got.Equal(want) {
			t.Errorf("parseDateTime(%q) = %v %v, want %v", in, got, ok, want)
		}
	}
	if _, ok := parseDateTime("not a date"); ok {
		t.Error("garbage must not parse")
	}
}
