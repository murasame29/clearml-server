package modelfamily

import (
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	app "github.com/clearml/clearml-server/internal/application/modelfamily"
)

func ninCond(denied ...string) bson.D {
	return d("project", d("$nin", denied))
}

func TestBuildFilterExcludesDeniedProjects(t *testing.T) {
	denied := []string{"p1", "p2"}
	got, err := buildFilter(app.ListParams{Company: "c1", AllowPublic: true, DeniedProjects: denied}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := d("$and", []bson.D{
		d("company", d("$in", []string{"c1", ""})),
		ninCond(denied...),
	})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestBuildFilterKeepsCompanyAndDeniedInOneAnd(t *testing.T) {
	got, err := buildFilter(app.ListParams{
		Company: "c1", DeniedProjects: []string{"p1"}, IDs: []string{"m1"},
		Params: map[string]any{"ready": true},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := d("$and", []bson.D{
		d("ready", true),
		d("company", "c1"),
		ninCond("p1"),
		d("_id", d("$in", []string{"m1"})),
	})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestBuildFilterWithoutDeniedIsUnchanged(t *testing.T) {
	for _, denied := range [][]string{nil, {}} {
		base, _ := buildFilter(app.ListParams{Company: "c1", AllowPublic: true}, "")
		got, _ := buildFilter(app.ListParams{Company: "c1", AllowPublic: true, DeniedProjects: denied}, "")
		if !reflect.DeepEqual(got, base) {
			t.Fatalf("denied=%v changed the filter: %v", denied, got)
		}
	}
}

func TestWithDenied(t *testing.T) {
	base := frameworksFilter("c1", []string{"p1"})
	if got := withDenied(base, nil); !reflect.DeepEqual(got, frameworksFilter("c1", []string{"p1"})) {
		t.Fatalf("nil denied changed the filter: %v", got)
	}
	got := withDenied(frameworksFilter("c1", nil), []string{"p9"})
	want := append(frameworksFilter("c1", nil), ninCond("p9")...)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
