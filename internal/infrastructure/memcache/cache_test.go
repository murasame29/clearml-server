package memcache

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestExpiryIsCheckedOnRead(t *testing.T) {
	ctx := context.Background()
	c := New(10)
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }

	_ = c.SetEx(ctx, "k", "v", time.Minute)
	if v, ok, _ := c.Get(ctx, "k"); !ok || v != "v" {
		t.Fatalf("get = %q, %v", v, ok)
	}
	now = now.Add(time.Minute)
	if _, ok, _ := c.Get(ctx, "k"); ok {
		t.Fatal("entry must expire at its ttl")
	}
}

func TestListsAreCopiedAndKeptApartFromStrings(t *testing.T) {
	ctx := context.Background()
	c := New(10)
	in := []string{"a", "b"}
	_ = c.ListSet(ctx, "l", in, time.Minute)
	in[0] = "changed"
	out, _ := c.ListGet(ctx, "l")
	if !slices.Equal(out, []string{"a", "b"}) {
		t.Fatalf("list = %v", out)
	}
	if _, ok, _ := c.Get(ctx, "l"); ok {
		t.Fatal("a list must not be read as a string")
	}
	_ = c.ListSet(ctx, "l", nil, time.Minute)
	if out, _ := c.ListGet(ctx, "l"); out != nil {
		t.Fatalf("empty ListSet must remove the list, got %v", out)
	}
}

func TestDeleteByPattern(t *testing.T) {
	ctx := context.Background()
	c := New(10)
	for _, k := range []string{"tags_c_Task", "tags_c_p1_Task", "tags_c_Model", "other"} {
		_ = c.SetEx(ctx, k, "x", time.Minute)
	}
	_ = c.DeleteByPattern(ctx, "tags_c_*Task*")
	for k, want := range map[string]bool{"tags_c_Task": false, "tags_c_p1_Task": false, "tags_c_Model": true, "other": true} {
		if _, ok, _ := c.Get(ctx, k); ok != want {
			t.Errorf("%s present = %v, want %v", k, ok, want)
		}
	}
}

func TestGlobMatch(t *testing.T) {
	for _, tc := range []struct {
		pattern, s string
		want       bool
	}{
		{"a*", "abc", true}, {"a*c", "abc", true}, {"a?c", "abc", true}, {"a?c", "ac", false},
		{`a\*`, "a*", true}, {`a\*`, "ab", false}, {"*", "", true}, {"a[b]*", "a[b]x", true},
		{"*b*b", "abab", true}, {"*b", "abc", false}, {"a/*", "a/b/c", true},
	} {
		if got := globMatch(tc.pattern, tc.s); got != tc.want {
			t.Errorf("globMatch(%q, %q) = %v, want %v", tc.pattern, tc.s, got, tc.want)
		}
	}
}

func TestCapacityIsBounded(t *testing.T) {
	ctx := context.Background()
	c := New(3)
	for _, k := range []string{"a", "b", "c", "d", "e"} {
		_ = c.SetEx(ctx, k, "x", time.Minute)
	}
	if len(c.items) != 3 {
		t.Fatalf("size = %d, want 3", len(c.items))
	}
	if _, ok, _ := c.Get(ctx, "e"); !ok {
		t.Fatal("the newest entry must be kept")
	}
}
