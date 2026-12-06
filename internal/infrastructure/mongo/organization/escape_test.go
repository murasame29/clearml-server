package organization

import (
	"reflect"
	"testing"
)

func TestEscapeKeyRoundTrip(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{"a.b", "a%2Eb"},
		{"$x", "%24x"},
		{"a__b", "a%_%_b"},
		{"_lead", "%_lead"},
		{"100%", "100%%"},
		{" padded ", "padded"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := EscapeKey(tt.in)
			if err != nil || got != tt.want {
				t.Fatalf("EscapeKey(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
			}
			if back := UnescapeKey(got); back != trim(tt.in) {
				t.Fatalf("UnescapeKey(%q) = %q; want %q", got, back, trim(tt.in))
			}
		})
	}
	if _, err := EscapeKey("  "); err == nil {
		t.Fatal("expected error for empty key")
	}
}

func trim(s string) string {
	if s == " padded " {
		return "padded"
	}
	return s
}

func TestEscapeTaskPaths(t *testing.T) {
	got, err := EscapeTaskPaths([]string{"execution.parameters.lr", "-hyperparams.Args.a%2Eb", "name"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"hyperparams.Args.lr", "-hyperparams.Args.a%2Eb", "name"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if _, err := EscapeTaskPaths([]string{"hyperparams.a.b.c.d"}); err == nil {
		t.Fatal("expected error for too many path parts")
	}
	if _, err := EscapeMetadataPaths([]string{"metadata"}); err != nil {
		t.Fatalf("path without prefix dot must be untouched: %v", err)
	}
	if _, err := EscapeMetadataPaths([]string{"metadata.a.b.c"}); err == nil {
		t.Fatal("expected error for too many metadata parts")
	}
}

func TestEscapeQuery(t *testing.T) {
	in := map[string]any{
		"hyperparams.Args.lr": []any{"1"},
		"only_fields":         []any{"name", "execution.parameters.lr"},
		"order_by":            "-execution.parameters.lr",
	}
	got, err := EscapeQuery(in, EscapeTaskPaths)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["only_fields"]; ok {
		t.Fatal("only_fields must be replaced by projection")
	}
	if !reflect.DeepEqual(got["projection"], []any{"name", "hyperparams.Args.lr"}) {
		t.Fatalf("projection = %#v", got["projection"])
	}
	if !reflect.DeepEqual(got["order_by"], []any{"-hyperparams.Args.lr"}) {
		t.Fatalf("order_by = %#v", got["order_by"])
	}
	if _, ok := got["hyperparams.Args.lr"]; !ok {
		t.Fatal("query key lost")
	}
}

func TestConformTask(t *testing.T) {
	doc := map[string]any{
		"tags":        []any{"b", "a"},
		"system_tags": []any{"z", "y"},
		"hyperparams": map[string]any{"Ar%2Egs": map[string]any{"l%2Er": map[string]any{"value": "1"}}},
		"execution": map[string]any{
			"model_labels": map[string]any{"a%2Eb": 1},
			"artifacts": map[string]any{
				"x": map[string]any{"key": "zz"}, "y": map[string]any{"key": "aa"},
			},
		},
		"container": map[string]any{"im%2Eage": "x"},
	}
	ConformTask(doc)
	if !reflect.DeepEqual(doc["tags"], []any{"a", "b"}) || !reflect.DeepEqual(doc["system_tags"], []any{"y", "z"}) {
		t.Fatalf("tags not sorted: %v %v", doc["tags"], doc["system_tags"])
	}
	hp := doc["hyperparams"].(map[string]any)
	if _, ok := hp["Ar.gs"].(map[string]any)["l.r"]; !ok {
		t.Fatalf("hyperparams not unescaped: %#v", hp)
	}
	exec := doc["execution"].(map[string]any)
	if _, ok := exec["model_labels"].(map[string]any)["a.b"]; !ok {
		t.Fatalf("model_labels not unescaped: %#v", exec["model_labels"])
	}
	arts := exec["artifacts"].([]any)
	if arts[0].(map[string]any)["key"] != "aa" || arts[1].(map[string]any)["key"] != "zz" {
		t.Fatalf("artifacts not sorted by key: %#v", arts)
	}
	if _, ok := doc["container"].(map[string]any)["im.age"]; !ok {
		t.Fatalf("container not unescaped: %#v", doc["container"])
	}
}

func TestConformModel(t *testing.T) {
	doc := map[string]any{"tags": []any{"b", "a"}, "metadata": map[string]any{"k%2E1": map[string]any{"key": "k.1"}}}
	ConformModel(doc)
	if _, ok := doc["metadata"].(map[string]any)["k.1"]; !ok {
		t.Fatalf("metadata not unescaped: %#v", doc["metadata"])
	}
	if !reflect.DeepEqual(doc["tags"], []any{"a", "b"}) {
		t.Fatalf("tags = %v", doc["tags"])
	}
}
