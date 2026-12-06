package prepopulate

import "testing"

func TestFeaturedMatcher(t *testing.T) {
	order, err := ParseFeaturedOrder(`[{"id":"p1"},{"name":"Second"},{"name_regex":"Demo"}]`)
	if err != nil {
		t.Fatal(err)
	}
	m, err := newFeaturedMatcher(order, 9999)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id, name string
		want     int
	}{
		{"p1", "x", 0},
		{"p2", "Second", 1},
		{"p3", "Demo project", 2},
		{"p4", "My Demo", 9999},
	} {
		if got := m.index(c.id, c.name); got != c.want {
			t.Errorf("index(%s,%s) = %d, want %d", c.id, c.name, got, c.want)
		}
	}
}

func TestParseFeaturedOrderEmpty(t *testing.T) {
	if order, err := ParseFeaturedOrder(""); err != nil || order != nil {
		t.Fatalf("order=%v err=%v", order, err)
	}
}
