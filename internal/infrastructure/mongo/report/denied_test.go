package report

import (
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestDeniedExtra(t *testing.T) {
	if got := deniedExtra(nil, nil); got != nil {
		t.Fatalf("nil extra without denied = %v", got)
	}
	hidden := taskDataExtra(map[string]any{})
	if got := deniedExtra(hidden, nil); !reflect.DeepEqual(got, hidden) {
		t.Fatalf("denied=nil changed the extra: %v", got)
	}
	want := bson.M{"project": bson.M{"$nin": []string{"p1"}}}
	if got := deniedExtra(nil, []string{"p1"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	got := deniedExtra(hidden, []string{"p1"})
	if !reflect.DeepEqual(got, bson.M{"$and": []bson.M{hidden, want}}) {
		t.Fatalf("got %v", got)
	}
}

func TestTagsFilterExcludesDeniedProjects(t *testing.T) {
	got := tagsFilter("c1", []string{"p1"})
	want := bson.M{"company": "c1", "type": "report", "project": bson.M{"$nin": []string{"p1"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := tagsFilter("c1", nil); !reflect.DeepEqual(got, bson.M{"company": "c1", "type": "report"}) {
		t.Fatalf("got %v", got)
	}
}
