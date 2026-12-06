package modelfamily

import (
	"encoding/json"
	"errors"
	app "github.com/clearml/clearml-server/internal/application/modelfamily"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func d(kv ...any) bson.D {
	out := bson.D{}
	for i := 0; i < len(kv); i += 2 {
		out = append(out, bson.E{Key: kv[i].(string), Value: kv[i+1]})
	}
	return out
}

func wantAPIError(t *testing.T, err error, code, subcode int) *app.APIError {
	t.Helper()
	var apiErr *app.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("want app.APIError, got %v", err)
	}
	if apiErr.Code != code || apiErr.Subcode != subcode {
		t.Fatalf("got %d/%d %q, want %d/%d", apiErr.Code, apiErr.Subcode, apiErr.Msg, code, subcode)
	}
	return apiErr
}

func TestListFieldQuery(t *testing.T) {
	for _, tc := range []struct {
		name string
		data any
		want bson.D
	}{
		{"single value", []any{"a"}, d("tags", d("$in", []any{"a"}))},
		{"scalar value", "a", d("tags", d("$in", []any{"a"}))},
		{"duplicates collapse", []any{"a", "a", "b"}, d("tags", d("$in", []any{"a", "b"}))},
		{"legacy exclude", []any{"-a"}, d("tags", d("$nin", []any{"a"}))},
		{"include and exclude", []any{"a", "-b"}, d("$and", []bson.D{d("tags", d("$in", []any{"a"})), d("tags", d("$nin", []any{"b"}))})},
		{"not operator", []any{"__$not", "a"}, d("tags", d("$nin", []any{"a"}))},
		{"all operator", []any{"__$all", "a", "b"}, d("tags", d("$all", []any{"a", "b"}))},
		{"any operator", []any{"__$any", "a", "b"}, d("tags", d("$in", []any{"a", "b"}))},
		{"minus is literal after operator", []any{"__$and", "-a"}, d("tags", d("$all", []any{"-a"}))},
		{"reset restores legacy", []any{"__$and", "__$nop", "-a"}, d("tags", d("$nin", []any{"a"}))},
		{"or global", []any{"__$or", "a", "__$and", "b"}, d("$or", []bson.D{d("tags", d("$in", []any{"a"})), d("tags", d("$all", []any{"b"}))})},
		{"empty allowed", []any{nil}, d("$or", []bson.D{
			d("tags", d("$exists", false)), d("tags", bson.A{}), d("tags", nil)})},
		{"value or empty", []any{"a", nil}, d("$or", []bson.D{
			d("tags", d("$in", []any{"a"})), d("tags", d("$exists", false)), d("tags", bson.A{}), d("tags", nil)})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := listFieldQuery("tags", tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %v\nwant %v", got, tc.want)
			}
		})
	}

	id, _ := listFieldQuery("id", []any{"x"})
	if !reflect.DeepEqual(id, d("_id", d("$in", []any{"x"}))) {
		t.Fatalf("id query = %v", id)
	}
}

func TestListFieldQueryErrors(t *testing.T) {
	for name, data := range map[string][]any{
		"unknown operator": {"__$bad", "a"},
		"dangling not":     {"__$not"},
		"not before op":    {"__$not", "__$and"},
		"empty exclude":    {"-"},
		"non string":       {float64(3)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := listFieldQuery("tags", data)
			wantAPIError(t, err, 400, 16)
		})
	}
}

func TestListFilterQuery(t *testing.T) {
	got, err := listFilterQuery("tags", map[string]any{
		"any": map[string]any{"include": []any{"a", "b"}, "exclude": []any{"c"}},
		"all": map[string]any{"include": []any{"d"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := d("$and", []bson.D{
		d("$or", []bson.D{d("tags", d("$in", []any{"a", "b"})), d("tags", d("$not", d("$all", []any{"c"})))}),
		d("tags", d("$all", []any{"d"})),
	})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}

	got, err = listFilterQuery("system_tags", map[string]any{"op": "or",
		"any": map[string]any{"include": []any{nil}}, "all": map[string]any{"exclude": []any{"x", nil}}})
	if err != nil {
		t.Fatal(err)
	}
	want = d("$or", []bson.D{
		d("system_tags", d("$size", 0)),
		d("$and", []bson.D{d("system_tags", d("$not", d("$size", 0))), d("system_tags", d("$nin", []any{"x"}))}),
	})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}

	_, err = listFilterQuery("tags", "text")
	wantAPIError(t, err, 400, 12)
	_, err = listFilterQuery("tags", map[string]any{"op": "xor"})
	wantAPIError(t, err, 400, 12)
}

func TestRangeAndDatetimeQueries(t *testing.T) {
	got, err := rangeQuery("last_iteration", []any{float64(1), float64(5)})
	if err != nil {
		t.Fatal(err)
	}
	if want := d("last_iteration", d("$gte", int64(1), "$lte", int64(5))); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	got, _ = rangeQuery("last_iteration", []any{nil, float64(5)})
	want := d("$or", []bson.D{d("last_iteration", d("$lte", int64(5))), d("last_iteration", nil)})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	_, err = rangeQuery("last_iteration", []any{nil, nil})
	wantAPIError(t, err, 400, 12)
	_, err = rangeQuery("last_iteration", []any{float64(1)})
	wantAPIError(t, err, 400, 12)

	created, err := rangeQuery("created", []any{"2024-01-02T03:04:05", nil})
	if err != nil {
		t.Fatal(err)
	}
	ts := bson.NewDateTimeFromTime(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC))
	if want := d("created", d("$gte", ts)); !reflect.DeepEqual(created, want) {
		t.Fatalf("got %v want %v", created, want)
	}

	dates, err := datesQuery("last_update", []any{">=2024-01-01", "<2024-02-01"})
	if err != nil {
		t.Fatal(err)
	}
	from := bson.NewDateTimeFromTime(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	to := bson.NewDateTimeFromTime(time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC))
	if want := d("last_update", d("$gte", from, "$lt", to)); !reflect.DeepEqual(dates, want) {
		t.Fatalf("got %v want %v", dates, want)
	}
	plain, err := datesQuery("last_update", []any{"2024-01-01", "2024-02-01"})
	if err != nil {
		t.Fatal(err)
	}
	if want := d("last_update", d("$gte", from, "$lte", to)); !reflect.DeepEqual(plain, want) {
		t.Fatalf("got %v want %v", plain, want)
	}
}

func TestBuildFilter(t *testing.T) {
	filter, err := buildFilter(app.ListParams{Company: "c1", AllowPublic: true, IDs: []string{"m1"}, Params: map[string]any{
		"name":        "res.*",
		"ready":       true,
		"tags":        []any{"a"},
		"framework":   []any{"PyTorch"},
		"created":     []any{nil, "2024-01-01"},
		"unsupported": "ignored",
		"page":        float64(2),
	}}, "")
	if err != nil {
		t.Fatal(err)
	}
	conds, ok := filter[0].Value.([]bson.D)
	if filter[0].Key != "$and" || !ok {
		t.Fatalf("filter = %v", filter)
	}
	has := func(want bson.D) bool {
		for _, c := range conds {
			if reflect.DeepEqual(c, want) {
				return true
			}
		}
		return false
	}
	for _, want := range []bson.D{
		d("name", bson.Regex{Pattern: "res.*"}),
		d("ready", true),
		d("tags", d("$in", []any{"a"})),
		d("framework", d("$in", []any{"PyTorch"})),
		d("company", d("$in", []string{"c1", ""})),
		d("_id", d("$in", []string{"m1"})),
	} {
		if !has(want) {
			t.Errorf("missing condition %v in %v", want, conds)
		}
	}
	for _, c := range conds {
		if strings.Contains(strings.ToLower(bsonString(c)), "unsupported") {
			t.Errorf("unsupported field leaked into the query: %v", c)
		}
	}

	private, _ := buildFilter(app.ListParams{Company: "c1"}, "")
	if !reflect.DeepEqual(private, d("company", "c1")) {
		t.Fatalf("private filter = %v", private)
	}
	withText, _ := buildFilter(app.ListParams{Company: "c1"}, "hello")
	if !strings.Contains(bsonString(withText), "$text") {
		t.Fatalf("text query missing: %v", withText)
	}
}

func bsonString(v any) string {
	raw, err := bson.MarshalExtJSON(bson.D{{Key: "v", Value: v}}, false, false)
	if err != nil {
		return err.Error()
	}
	return string(raw)
}

func TestBuildFilterMultiFieldAndErrors(t *testing.T) {
	filter, err := buildFilter(app.ListParams{Company: "c", Params: map[string]any{
		"_any_": map[string]any{"fields": []any{"name", "comment"}, "pattern": "x"},
	}}, "")
	if err != nil {
		t.Fatal(err)
	}
	any1 := d("$or", []bson.D{d("name", bson.Regex{Pattern: "x", Options: "i"}), d("comment", bson.Regex{Pattern: "x", Options: "i"})})
	if want := d("$and", []bson.D{any1, d("company", "c")}); !reflect.DeepEqual(filter, want) {
		t.Fatalf("got %v want %v", filter, want)
	}

	_, err = buildFilter(app.ListParams{Params: map[string]any{"_all_": map[string]any{"fields": []any{"name"}}}}, "")
	wantAPIError(t, err, 400, 12)
	_, err = buildFilter(app.ListParams{Params: map[string]any{"name": "("}}, "")
	wantAPIError(t, err, 400, 21)
	_, err = buildFilter(app.ListParams{Params: map[string]any{"filters": "bad"}}, "")
	wantAPIError(t, err, 400, 16)
	_, err = buildFilter(app.ListParams{Params: map[string]any{"last_update": []any{nil, "x"}}}, "")
	wantAPIError(t, err, 400, 16)
}

func TestLastMetricsValuesAreNumeric(t *testing.T) {
	filter, err := buildFilter(app.ListParams{Params: map[string]any{"last_metrics.a.b.value": []any{"1.5", nil}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := d("last_metrics.a.b.value", d("$gte", 1.5)); !strings.Contains(bsonString(filter), bsonString(want)[len(`{"v":`):len(bsonString(want))-1]) {
		t.Fatalf("got %v want %v", filter, want)
	}
}

func TestPaging(t *testing.T) {
	for _, tc := range []struct {
		name         string
		params       map[string]any
		skip, limit  int64
		paged        bool
		code, subcod int
	}{
		{"defaults", map[string]any{}, 0, 500, true, 0, 0},
		{"page and size", map[string]any{"page": float64(2), "page_size": float64(10)}, 20, 10, true, 0, 0},
		{"json number paging", map[string]any{"page": json.Number("2"), "page_size": json.Number("10")}, 20, 10, true, 0, 0},
		{"non integer size", map[string]any{"page_size": "x"}, 0, 0, false, 400, 12},
		{"size capped", map[string]any{"page_size": float64(5000)}, 0, 500, true, 0, 0},
		{"scroll", map[string]any{"start": float64(30), "size": float64(15)}, 30, 15, true, 0, 0},
		{"null page size", map[string]any{"page_size": nil}, 0, 0, false, 400, 11},
		{"negative page", map[string]any{"page": float64(-1)}, 0, 0, false, 400, 12},
		{"zero page size", map[string]any{"page_size": float64(0)}, 0, 0, false, 400, 12},
		{"scroll without size", map[string]any{"start": float64(1)}, 0, 0, false, 400, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			skip, limit, paged, err := paging(tc.params)
			if tc.code != 0 {
				wantAPIError(t, err, tc.code, tc.subcod)
				return
			}
			if err != nil || skip != tc.skip || limit != tc.limit || paged != tc.paged {
				t.Fatalf("got %d %d %v %v", skip, limit, paged, err)
			}
		})
	}
}

func TestOrderBy(t *testing.T) {
	got, err := orderBy(map[string]any{"order_by": []any{"-created", "name"}})
	if err != nil || !reflect.DeepEqual(got, []string{"-created", "name", "id"}) {
		t.Fatalf("got %v %v", got, err)
	}
	got, _ = orderBy(map[string]any{"order_by": []any{"-id"}})
	if !reflect.DeepEqual(got, []string{"-id"}) {
		t.Fatalf("got %v", got)
	}
	got, _ = orderBy(map[string]any{"order_by": "name", "search_text": "x"})
	if !reflect.DeepEqual(got, []string{"name", "id"}) {
		t.Fatalf("got %v", got)
	}
	got, _ = orderBy(map[string]any{"order_by": []any{"@text_score"}, "search_text": "x"})
	if !reflect.DeepEqual(got, []string{"$text_score", "id"}) {
		t.Fatalf("got %v", got)
	}
	_, err = orderBy(map[string]any{"order_by": []any{"@text_score"}})
	wantAPIError(t, err, 400, 16)
	if got, _ := orderBy(map[string]any{}); got != nil {
		t.Fatalf("no ordering expected, got %v", got)
	}

	if want := d("created", -1, "_id", 1); !reflect.DeepEqual(sortSpec([]string{"-created", "id"}), want) {
		t.Fatalf("sort spec = %v", sortSpec([]string{"-created", "id"}))
	}
	if collationFor([]string{"-metadata.a.value"}) == nil || collationFor([]string{"name"}) != nil {
		t.Fatal("collation must apply to metadata and last_metrics paths only")
	}
}

func TestEmptyOrderQueries(t *testing.T) {
	base := d("company", "c")
	nonEmpty, empty, ok := emptyOrderQueries(base, "name")
	if !ok {
		t.Fatal("ascending order must split queries")
	}
	if !strings.Contains(bsonString(nonEmpty), `"$nin":["",null]`) || !strings.Contains(bsonString(empty), `"$exists":false`) {
		t.Fatalf("name queries: %s / %s", bsonString(nonEmpty), bsonString(empty))
	}
	_, emptyTags, _ := emptyOrderQueries(base, "tags")
	if !strings.Contains(bsonString(emptyTags), `"$size":0`) {
		t.Fatalf("list field must compare to an empty array: %s", bsonString(emptyTags))
	}
	if _, _, ok := emptyOrderQueries(base, "-name"); ok {
		t.Fatal("descending order must not split")
	}
	if _, _, ok := emptyOrderQueries(base, ""); ok {
		t.Fatal("no field must not split")
	}
}

func TestProjection(t *testing.T) {
	include, exclude := splitProjection([]string{"id", "name", "-comment", "ui_cache"})
	if !reflect.DeepEqual(include, []string{"id", "name", "ui_cache"}) || !reflect.DeepEqual(exclude, []string{"comment", "company_origin", "unique_metrics"}) {
		t.Fatalf("include=%v exclude=%v", include, exclude)
	}

	p, err := parseJoinProjection([]string{"name", "project.name", "-task.status", "last_metrics.*", "metadata.*"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.refs["project"], []string{"name"}) || !reflect.DeepEqual(p.refs["task"], []string{"-status"}) {
		t.Fatalf("refs = %v", p.refs)
	}
	for _, want := range []string{"name", "project", "task", "last_metrics", "metadata", "id"} {
		if !contains(p.include, want) {
			t.Errorf("include %v lacks %q", p.include, want)
		}
	}

	p, err = parseJoinProjection([]string{"-last_metrics"})
	if err != nil || contains(p.include, "id") || !contains(p.exclude, "last_metrics") {
		t.Fatalf("exclusion only projection: %+v %v", p, err)
	}
	p, err = parseJoinProjection([]string{"*"})
	if err != nil || !contains(p.include, "ui_cache") || len(p.exclude) != 0 {
		t.Fatalf("star projection must include hidden fields: %+v %v", p, err)
	}
	if p, _ := parseJoinProjection(nil); len(p.include) != 0 {
		t.Fatalf("empty projection = %+v", p)
	}

	_, err = parseJoinProjection([]string{"bogus"})
	wantAPIError(t, err, 400, 14)
	_, err = parseJoinProjection([]string{".*"})
	wantAPIError(t, err, 400, 14)

	proj := mongoProjection(projection{include: []string{"id", "name"}, exclude: []string{"name"}}, true)
	if !strings.Contains(bsonString(proj), `"_id":1`) || strings.Contains(bsonString(proj), `"name"`) || !strings.Contains(bsonString(proj), "textScore") {
		t.Fatalf("projection = %s", bsonString(proj))
	}
	if !reflect.DeepEqual(mongoProjection(projection{exclude: []string{"ui_cache"}}, false), d("ui_cache", 0)) {
		t.Fatal("exclusion projection mismatch")
	}
}

func TestDefaultsAndDocConversion(t *testing.T) {
	doc := app.Doc{}
	applyDefaults(doc)
	for _, k := range []string{"tags", "system_tags", "uri", "design", "labels", "metadata", "last_metrics", "last_iteration"} {
		if _, ok := doc[k]; !ok {
			t.Errorf("default %s missing", k)
		}
	}
	doc = app.Doc{"tags": []any{"x"}}
	applyDefaults(doc)
	if !reflect.DeepEqual(doc["tags"], []any{"x"}) {
		t.Fatal("defaults must not override values")
	}

	ts := time.Date(2024, 3, 4, 5, 6, 7, 123000000, time.UTC)
	out := toDoc(bson.M{"_id": "m1", "_text_score": 1.0, "created": bson.NewDateTimeFromTime(ts), "n": int32(4),
		"nested": bson.D{{Key: "when", Value: ts}}, "list": bson.A{bson.M{"a": int32(1)}}})
	if out["id"] != "m1" || out["created"] != "2024-03-04T05:06:07.123000+00:00" || out["n"] != int64(4) {
		t.Fatalf("doc = %v", out)
	}
	if _, ok := out["_text_score"]; ok {
		t.Fatal("private keys must be dropped")
	}
	if out["nested"].(map[string]any)["when"] != "2024-03-04T05:06:07.123000+00:00" {
		t.Fatalf("nested = %v", out["nested"])
	}
	if app.FormatTime(ts.Truncate(time.Second)) != "2024-03-04T05:06:07+00:00" {
		t.Fatal("whole seconds have no fraction")
	}

	raw := toRaw(app.Doc{"id": "x", "n": float64(3), "f": 1.5, "when": ts, "m": map[string]any{"k": float64(2)}})
	if raw["_id"] != "x" || raw["n"] != int64(3) || raw["f"] != 1.5 {
		t.Fatalf("raw = %v", raw)
	}
	if _, ok := raw["when"].(bson.DateTime); !ok {
		t.Fatalf("time must be stored as a BSON date: %T", raw["when"])
	}
	if raw["m"].(map[string]any)["k"] != int64(2) {
		t.Fatalf("nested number = %v", raw["m"])
	}
}

func TestUpdateOpsAndFilterBSON(t *testing.T) {
	company := "c1"
	f := app.UpdateFilter{Company: &company, IDs: []string{"a"}, Eq: map[string]any{"company_origin": "c1"}}
	got := updateFilterBSON(f)
	if len(got) != 3 || got[0].Key != "_id" || got[1].Key != "company" || got[2].Key != "company_origin" {
		t.Fatalf("filter = %v", got)
	}
	if len(updateFilterBSON(app.UpdateFilter{})) != 0 {
		t.Fatal("empty filter must match everything")
	}
	ops := updateOpsBSON(app.UpdateOps{Set: map[string]any{"a": float64(1)}, Unset: []string{"b"}, AddToSet: map[string]any{"t": "x"}}, time.Time{})
	keys := []string{}
	for _, e := range ops {
		keys = append(keys, e.Key)
	}
	if !reflect.DeepEqual(keys, []string{"$set", "$unset", "$addToSet"}) {
		t.Fatalf("operators = %v", keys)
	}
	if len(updateOpsBSON(app.UpdateOps{}, time.Time{})) != 0 {
		t.Fatal("empty ops must produce no update")
	}
	stamped := updateOpsBSON(app.UpdateOps{Now: []string{"last_change"}}, time.UnixMilli(5))
	if len(stamped) != 1 || stamped[0].Key != "$set" {
		t.Fatalf("now-only ops = %v", stamped)
	}
}

func TestAPIErrorFormatting(t *testing.T) {
	e := app.InvalidModelID("no such public or company model", "id", "m1", "company", "c1")
	if e.Msg != "invalid model id (no such public or company model): id=m1, company=c1" || e.Code != 400 || e.Subcode != 201 {
		t.Fatalf("error = %+v", e)
	}
	if e.Data["id"] != "m1" {
		t.Fatalf("data = %v", e.Data)
	}
	e = app.MissingRequiredFields("exactly one field is required", "fields", []string{"uri", "override_model_id"})
	if !strings.HasSuffix(e.Msg, "fields=(uri, override_model_id)") {
		t.Fatalf("msg = %q", e.Msg)
	}
	if e := app.NoWritePermission("cannot modify public task(s), ids=(t1,)"); e.Code != 403 || e.Subcode != 21 {
		t.Fatalf("error = %+v", e)
	}
	if e := app.ModelIsReady("", "ok", true, "none", nil); !strings.HasSuffix(e.Msg, "ok=True, none=None") {
		t.Fatalf("msg = %q", e.Msg)
	}
	if len(newID()) != 32 || newID() == newID() {
		t.Fatal("ids must be unique 32 char hex strings")
	}
}

func TestParseTime(t *testing.T) {
	for _, in := range []string{"2024-01-02T03:04:05Z", "2024-01-02T03:04:05.5", "2024-01-02 03:04:05", "2024-01-02"} {
		if _, err := app.ParseTime(in); err != nil {
			t.Errorf("app.ParseTime(%q): %v", in, err)
		}
	}
	if _, err := app.ParseTime("yesterday"); err == nil {
		t.Error("invalid time must fail")
	}
}
