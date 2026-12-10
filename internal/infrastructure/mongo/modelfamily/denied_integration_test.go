package modelfamily

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	app "github.com/clearml/clearml-server/internal/application/modelfamily"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
)

// TestListHidesDeniedProjects needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestListHidesDeniedProjects(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("backend_modelfam_denied")
	defer db.Drop(ctx)

	for i, m := range []bson.M{
		{"_id": "m1", "company": "c1", "project": "p1", "framework": "PyTorch"},
		{"_id": "m2", "company": "c1", "project": "p2", "framework": "TensorFlow"},
		{"_id": "m3", "company": "c1", "project": "p2", "framework": "TensorFlow"},
		{"_id": "m4", "company": "c1", "framework": "Keras"},
		{"_id": "m5", "company": "c1", "project": nil, "framework": "ONNX"},
		{"_id": "m6", "company": "", "project": "p2", "framework": "Public"},
	} {
		m["name"], m["last_update"] = "model", time.Unix(int64(1700000000+i), 0).UTC()
		if _, err := db.Collection("model").InsertOne(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	store := New(db, nil, clock.NowFunc(time.Now))
	ids := func(res app.ListResult) []string {
		var out []string
		for _, d := range res.Docs {
			out = append(out, d["id"].(string))
		}
		return out
	}
	list := func(denied []string, params map[string]any) []string {
		res, err := store.List(ctx, app.ListParams{
			Company: "c1", AllowPublic: true, DeniedProjects: denied,
			Params: params,
		})
		if err != nil {
			t.Fatal(err)
		}
		return ids(res)
	}
	order := map[string]any{"order_by": []any{"id"}, "only_fields": []any{"id"}}

	if got, want := list(nil, order), []string{"m1", "m2", "m3", "m4", "m5", "m6"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("unrestricted = %v, want %v", got, want)
	}
	if got, want := list([]string{"p2"}, order), []string{"m1", "m4", "m5"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("denied p2 = %v, want %v", got, want)
	}

	page := map[string]any{"order_by": []any{"id"}, "only_fields": []any{"id"}, "page": 1.0, "page_size": 2.0}
	if got, want := list([]string{"p2"}, page), []string{"m5"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("page 1 = %v, want %v", got, want)
	}

	fw, err := store.Frameworks(ctx, "c1", nil, []string{"p2"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Keras", "ONNX", "PyTorch"}; !sameSet(fw, want) {
		t.Fatalf("frameworks = %v, want %v", fw, want)
	}
}

func sameSet(a, b []string) bool {
	m := map[string]int{}
	for _, s := range a {
		m[s]++
	}
	for _, s := range b {
		m[s]--
	}
	for _, n := range m {
		if n != 0 {
			return false
		}
	}
	return true
}
