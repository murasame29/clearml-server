package migration

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
)

func TestTextIndexDefaultKeepsInternalSpec(t *testing.T) {
	m := textIndex("n", bson.M{"_id": 1, "name": 10})
	if keys, ok := m.Keys.(bson.D); !ok || keys[0].Key != "_fts" {
		t.Fatalf("keys = %v", m.Keys)
	}
}

func TestTextIndexDocumentDBUsesScalarFieldKeys(t *testing.T) {
	dialect.UseDocumentDB(true)
	t.Cleanup(func() { dialect.UseDocumentDB(false) })
	m := textIndex("n", bson.M{"_id": 1, "name": 10, "models.input.model": 2, "comment": 10})
	keys, _ := m.Keys.(bson.D)
	if len(keys) != 2 || keys[0] != (bson.E{Key: "comment", Value: "text"}) || keys[1] != (bson.E{Key: "name", Value: "text"}) {
		t.Fatalf("keys = %v", keys)
	}
}
