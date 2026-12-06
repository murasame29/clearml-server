package organization

import (
	"errors"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestListFieldQuery(t *testing.T) {
	tests := []struct {
		name string
		in   []any
		want bson.M
	}{
		{"single include", []any{"a"}, bson.M{"tags": bson.M{"$in": []string{"a"}}}},
		{"legacy exclude", []any{"a", "-b"}, bson.M{"$and": []bson.M{
			{"tags": bson.M{"$in": []string{"a"}}}, {"tags": bson.M{"$nin": []string{"b"}}}}}},
		{"all operator", []any{"__$all", "a", "b"}, bson.M{"tags": bson.M{"$all": []string{"a", "b"}}}},
		{"not operator", []any{"__$not", "a"}, bson.M{"tags": bson.M{"$nin": []string{"a"}}}},
		{"duplicates removed", []any{"a", "a"}, bson.M{"tags": bson.M{"$in": []string{"a"}}}},
		{"null means empty", []any{nil}, bson.M{"$or": []bson.M{
			{"tags": bson.M{"$exists": false}}, {"tags": bson.A{}}, {"tags": nil}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ListFieldQuery("tags", tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v\nwant %#v", got, tt.want)
			}
		})
	}
}

func TestListFieldQueryErrors(t *testing.T) {
	tests := []struct {
		name string
		in   []any
	}{
		{"unsupported operator", []any{"__$bad"}},
		{"dangling not", []any{"__$not"}},
		{"non string", []any{1.0}},
		{"empty exclude", []any{"-"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ListFieldQuery("tags", tt.in)
			var apiErr *apierr.Error
			if !errors.As(err, &apiErr) || apiErr.Code != 400 || apiErr.Subcode != 16 {
				t.Fatalf("want 400/16 error, got %v", err)
			}
		})
	}
}

func TestListFilterQuery(t *testing.T) {
	got, err := ListFilterQuery("tags", map[string]any{
		"any": map[string]any{"include": []any{"a", "b"}},
		"all": map[string]any{"exclude": []any{"c"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := bson.M{"$and": []bson.M{
		{"tags": bson.M{"$in": []string{"a", "b"}}},
		{"tags": bson.M{"$nin": []string{"c"}}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
	if _, err := ListFilterQuery("tags", map[string]any{"op": "xor", "any": map[string]any{}}); err == nil {
		t.Fatal("expected invalid operator error")
	}
	if _, err := ListFilterQuery("tags", "bad"); err == nil {
		t.Fatal("expected error for non-dict filter")
	}
}

func TestRangeFieldQuery(t *testing.T) {
	got, err := RangeFieldQuery("created", []any{"2024-01-02", nil})
	if err != nil {
		t.Fatal(err)
	}
	want := bson.M{"created": bson.M{"$gte": time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
	got, err = RangeFieldQuery("last_iteration", []any{nil, 5.0})
	if err != nil {
		t.Fatal(err)
	}
	want = bson.M{"$or": []bson.M{
		{"last_iteration": bson.M{"$lte": 5.0}},
		{"last_iteration": nil},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
	for _, bad := range []any{[]any{nil, nil}, []any{"a"}, "x"} {
		if _, err := RangeFieldQuery("created", bad); err == nil {
			t.Fatalf("expected error for %v", bad)
		}
	}
}

func TestBuildQuery(t *testing.T) {
	params := map[string]any{
		"name":        "abc",
		"type":        []any{"report"},
		"unknown":     "ignored",
		"_any_":       map[string]any{"fields": []any{"name", "comment"}, "pattern": "x"},
		"last_update": []any{">=2024-01-01", "<=2024-02-01"},
	}
	got, err := BuildQuery("co", params, TaskOptions, true)
	if err != nil {
		t.Fatal(err)
	}
	and, ok := got["$and"].([]bson.M)
	if !ok {
		t.Fatalf("expected $and, got %#v", got)
	}
	last := and[len(and)-1]
	if !reflect.DeepEqual(last, bson.M{"company": bson.M{"$in": []string{"co", ""}}}) {
		t.Fatalf("missing permission clause: %#v", last)
	}
	contains := func(c bson.M) bool {
		for _, x := range and {
			if reflect.DeepEqual(x, c) {
				return true
			}
		}
		return false
	}
	if !contains(bson.M{"name": bson.M{"$regex": "abc"}}) {
		t.Fatal("name pattern clause missing")
	}
	if !contains(bson.M{"type": bson.M{"$in": []string{"report"}}}) {
		t.Fatal("type list clause missing")
	}
	if !contains(bson.M{"$or": []bson.M{
		{"name": bson.M{"$regex": "x", "$options": "i"}},
		{"comment": bson.M{"$regex": "x", "$options": "i"}},
	}}) {
		t.Fatal("multi field clause missing")
	}
	if !contains(bson.M{"last_update": bson.M{
		"$gte": time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), "$lte": time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)}}) {
		t.Fatal("datetime clause missing")
	}
}

func TestBuildQueryPermissions(t *testing.T) {
	got, err := BuildQuery("co", nil, TaskOptions, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, bson.M{"company": "co"}) {
		t.Fatalf("got %#v", got)
	}
	if _, err := BuildQuery("co", map[string]any{"filters": "bad"}, TaskOptions, false); err == nil {
		t.Fatal("expected error for bad filters")
	}
	_, err = BuildQuery("co", map[string]any{"_all_": map[string]any{"fields": []any{"name"}}}, TaskOptions, false)
	if err == nil {
		t.Fatal("expected error for multi field without pattern or datetime")
	}
}
