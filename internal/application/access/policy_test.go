package access

import (
	"context"
	"testing"
)

func TestDisabledAllowsEverything(t *testing.T) {
	var p Policy = Disabled{}
	if p.Enabled() {
		t.Fatal("Disabled must report Enabled() == false")
	}
	if lvl, err := p.Level(context.Background(), nil, "p1"); err != nil || lvl != Manage {
		t.Fatalf("Level = %v, %v; want manage", lvl, err)
	}
	if d, err := p.DeniedProjects(context.Background(), nil); err != nil || d != nil {
		t.Fatalf("DeniedProjects = %v, %v; want nil", d, err)
	}
	if d, err := p.ListableDenied(context.Background(), nil); err != nil || d != nil {
		t.Fatalf("ListableDenied = %v, %v; want nil", d, err)
	}
}

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]Level{"view": View, "EDIT": Edit, " manage ": Manage} {
		if got, ok := ParseLevel(in); !ok || got != want {
			t.Errorf("ParseLevel(%q) = %v, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "none", "admin"} {
		if _, ok := ParseLevel(in); ok {
			t.Errorf("ParseLevel(%q) must fail", in)
		}
	}
	if Edit.String() != "edit" || Level(9).String() != "none" {
		t.Error("String mismatch")
	}
}
