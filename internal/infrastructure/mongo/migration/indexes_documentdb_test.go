package migration

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestDocumentDBTextIndexFitsDocumentDBLimits(t *testing.T) {
	cases := []struct {
		name        string
		weights     bson.M
		wantKeys    int
		wantWeights bool
	}{
		{"three weights are kept", bson.M{"_id": 1, "name": 10, "id": 10, "description": 10}, 3, true},
		{"more than three drops weights but keeps fields", bson.M{"_id": 1, "name": 10, "id": 10, "comment": 10, "report": 10, "models.input.model": 2}, 4, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			idx := documentDBTextIndex("ix", c.weights)

			opts := &options.IndexOptions{}
			for _, set := range idx.Options.List() {
				_ = set(opts)
			}
			if got := len(idx.Keys.(bson.D)); got != c.wantKeys {
				t.Fatalf("keys = %d, want %d", got, c.wantKeys)
			}
			if (opts.Weights != nil) != c.wantWeights {
				t.Fatalf("weights set = %v, want %v", opts.Weights != nil, c.wantWeights)
			}
			if opts.DefaultLanguage != nil {
				t.Fatal("default_language must not be set; DocumentDB rejects it")
			}
		})
	}
}
