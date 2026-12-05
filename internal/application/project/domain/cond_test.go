package domain

import (
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	when := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	doc := Doc{"id": "1", "name": "Alpha", "tags": []any{"a", "b"}, "empty": []any{}, "n": 5, "at": when, "none": nil}
	tests := []struct {
		name string
		cond Cond
		want bool
	}{
		{"nil", nil, true},
		{"eq scalar", Field{Name: "name", Op: OpEq, Value: "Alpha"}, true},
		{"eq contained array item", Field{Name: "tags", Op: OpEq, Value: "a"}, true},
		{"eq exact array", Field{Name: "tags", Op: OpEq, Value: []any{"a", "b"}}, true},
		{"eq empty array", Field{Name: "empty", Op: OpEq, Value: []any{}}, true},
		{"eq null on missing", Field{Name: "missing", Op: OpEq, Value: nil}, true},
		{"eq null on null", Field{Name: "none", Op: OpEq, Value: nil}, true},
		{"eq null on value", Field{Name: "name", Op: OpEq, Value: nil}, false},
		{"ne", Field{Name: "tags", Op: OpNe, Value: "z"}, true},
		{"in", Field{Name: "tags", Op: OpIn, Value: []any{"z", "b"}}, true},
		{"in null matches missing", Field{Name: "missing", Op: OpIn, Value: []any{nil}}, true},
		{"nin", Field{Name: "tags", Op: OpNin, Value: []any{"b"}}, false},
		{"all", Field{Name: "tags", Op: OpAll, Value: []string{"a", "b"}}, true},
		{"all missing item", Field{Name: "tags", Op: OpAll, Value: []any{"a", "c"}}, false},
		{"not all", Field{Name: "tags", Op: OpNotAll, Value: []any{"a", "c"}}, true},
		{"size", Field{Name: "empty", Op: OpSize, Value: 0}, true},
		{"size on missing", Field{Name: "missing", Op: OpSize, Value: 0}, false},
		{"not size on missing", Field{Name: "missing", Op: OpNotSize, Value: 0}, true},
		{"exists", Field{Name: "none", Op: OpExists, Value: true}, true},
		{"not exists", Field{Name: "missing", Op: OpExists, Value: false}, true},
		{"gte", Field{Name: "n", Op: OpGte, Value: 5}, true},
		{"lte false", Field{Name: "n", Op: OpLte, Value: 4}, false},
		{"gte time", Field{Name: "at", Op: OpGte, Value: when.Add(-time.Hour)}, true},
		{"gte on missing", Field{Name: "missing", Op: OpGte, Value: 1}, false},
		{"regex", Field{Name: "name", Op: OpRegex, Value: Regex{Pattern: "^al", IgnoreCase: true}}, true},
		{"regex case", Field{Name: "name", Op: OpRegex, Value: Regex{Pattern: "^al"}}, false},
		{"regex array", Field{Name: "tags", Op: OpRegex, Value: Regex{Pattern: "^b$"}}, true},
		{"and", And{Field{Name: "n", Op: OpGte, Value: 1}, Field{Name: "n", Op: OpLte, Value: 9}}, true},
		{"or", Or{Field{Name: "n", Op: OpEq, Value: 1}, Field{Name: "n", Op: OpEq, Value: 5}}, true},
		{"empty or", Or{}, false},
		{"empty and", And{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Match(doc, tc.cond)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestMatchErrors(t *testing.T) {
	if _, err := Match(Doc{}, Field{Name: "a", Op: OpRegex, Value: Regex{Pattern: "("}}); err == nil {
		t.Fatal("bad regex must fail")
	}
	if _, err := Match(Doc{}, Field{Name: "a", Op: "bogus"}); err == nil {
		t.Fatal("bad operator must fail")
	}
}

func TestAndOf(t *testing.T) {
	if got := AndOf(nil, And{}); len(got.(And)) != 0 {
		t.Fatalf("got %v", got)
	}
	f := Field{Name: "a", Op: OpEq, Value: 1}
	if got := AndOf(nil, f); got != Cond(f) {
		t.Fatalf("single child must be unwrapped, got %v", got)
	}
}
