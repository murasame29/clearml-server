package taskread

import (
	"bytes"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func sampleTaskBSON(t *testing.T) []byte {
	t.Helper()
	when := time.Date(2026, 1, 2, 3, 4, 5, 678000000, time.UTC)
	oid, _ := bson.ObjectIDFromHex("65a1b2c3d4e5f60718293a4b")
	dec, _ := bson.ParseDecimal128("1.50")
	raw, err := bson.Marshal(bson.D{
		{Key: "_id", Value: "t1"},
		{Key: "name", Value: "n"},
		{Key: "started", Value: when},
		{Key: "last_iteration", Value: int32(7)},
		{Key: "big", Value: int64(1 << 40)},
		{Key: "ratio", Value: 0.1},
		{Key: "oid", Value: oid},
		{Key: "dec", Value: dec},
		{Key: "null", Value: nil},
		{Key: "tags", Value: bson.A{"a", "b"}},
		{Key: "last_metrics", Value: bson.D{{Key: "m", Value: bson.D{{Key: "v", Value: bson.D{{Key: "value", Value: 1.5}, {Key: "x", Value: bson.A{bson.D{{Key: "k", Value: when}}}}}}}}}},
		{Key: "execution", Value: bson.D{{Key: "artifacts", Value: bson.D{{Key: "a", Value: bson.D{{Key: "key", Value: "a"}}}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The pooled bson.Unmarshal path must produce what Cursor.All (NewDecoder over NewDocumentReader) produced.
func TestUnmarshalMatchesCursorDecoder(t *testing.T) {
	raw := sampleTaskBSON(t)
	var viaDecoder bson.M
	if err := bson.NewDecoder(bson.NewDocumentReader(bytes.NewReader(raw))).Decode(&viaDecoder); err != nil {
		t.Fatal(err)
	}
	var viaUnmarshal bson.M
	if err := bson.Unmarshal(raw, &viaUnmarshal); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(viaDecoder, viaUnmarshal) {
		t.Fatalf("decoded documents differ:\n%#v\n%#v", viaDecoder, viaUnmarshal)
	}
}

// copyNormalize is the previous copying implementation of normalize.
func copyNormalize(v any) any {
	switch t := v.(type) {
	case bson.M:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = copyNormalize(val)
		}
		return out
	case bson.D:
		out := make(map[string]any, len(t))
		for _, e := range t {
			out[e.Key] = copyNormalize(e.Value)
		}
		return out
	case bson.A:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = copyNormalize(val)
		}
		return out
	}
	return normalize(v)
}

func TestNormalizeInPlaceMatchesCopy(t *testing.T) {
	raw := sampleTaskBSON(t)
	var a, b bson.M
	if err := bson.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	if err := bson.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	want := copyNormalize(a)
	got := normalize(b)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalize differs:\n got  %#v\n want %#v", got, want)
	}
	if _, ok := got.(map[string]any)["last_metrics"].(map[string]any)["m"].(map[string]any); !ok {
		t.Fatal("nested documents must become map[string]any")
	}
}

// normalize mutates its input, so it must only be fed freshly decoded documents. Pin that contract:
// maps and slices are converted in place (same backing storage), which is what callers rely on to avoid copies.
func TestNormalizeMutatesInput(t *testing.T) {
	inner := bson.M{"t": bson.DateTime(0)}
	list := bson.A{bson.ObjectID{}, inner}
	root := bson.M{"inner": inner, "list": list}
	got := normalize(root).(map[string]any)
	if reflect.ValueOf(got).Pointer() != reflect.ValueOf(root).Pointer() {
		t.Fatal("normalize must reuse the input map")
	}
	if _, ok := root["list"].([]any)[0].(string); !ok {
		t.Fatal("input slice elements must be rewritten in place")
	}
	if _, ok := inner["t"].(bson.DateTime); ok {
		t.Fatal("nested input map must be rewritten in place")
	}
}

// Filling defaults only for the projected top-level fields must not change the projected document.
func TestToProperDocForMatchesFullDefaults(t *testing.T) {
	includes := [][]string{
		{"id", "name"},
		{"id", "name", "status", "type", "project", "user", "started", "last_update", "tags", "last_metrics"},
		{"execution.queue", "script.binary", "models.input.model", "output"},
		{"execution", "script", "models", "hyperparams", "configuration", "runtime", "container"},
		{"execution.artifacts", "execution.parameters", "last_iteration", "system_tags", "report_assets"},
		{"metric_stats", "unique_metrics", "execution.model_labels", "models.output"},
		{"execution.queue", "execution.parameters", "script.repository", "script.requirements", "models.input", "models.output.model"},
		{"models", "execution.docker_cmd", "script"},
	}
	sparse, err := bson.Marshal(bson.D{{Key: "_id", Value: "x"}, {Key: "execution", Value: nil}, {Key: "output", Value: "not a map"},
		{Key: "script", Value: bson.D{{Key: "binary", Value: "bash"}}}, {Key: "defaults", Value: bson.D{}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, cls := range []*classSpec{taskClass, projectClass, queueClass, modelClass, userClass, companyClass} {
		for _, include := range append(includes, []string{"defaults.stats_option", "preferences", "featured", "path", "entries", "metadata", "uri", "design"}) {
			for _, raw := range [][]byte{sampleTaskBSON(t), sparse} {
				var a, b bson.M
				_ = bson.Unmarshal(raw, &a)
				_ = bson.Unmarshal(raw, &b)
				want := projectDict(toProperDoc(cls, a), include)
				got := projectDict(toProperDocFor(cls, b, topFields(include)), include)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s %v:\n got  %#v\n want %#v", cls.name, include, got, want)
				}
			}
		}
	}
}

func BenchmarkToProperDoc(b *testing.B) {
	raw := sampleTaskBSON(&testing.T{})
	b.ReportAllocs()
	for b.Loop() {
		var doc bson.M
		_ = bson.Unmarshal(raw, &doc)
		_ = toProperDoc(taskClass, doc)
	}
}
