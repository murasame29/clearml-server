package organization

import (
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
)

func workloadsPipelineJSON(t *testing.T) string {
	t.Helper()
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	p := WorkloadsParams{Now: now, BreakdownKeys: []string{"project"}}
	raw, err := bson.MarshalExtJSON(bson.M{"p": DefaultWorkloadsConfig().pipeline(p, []string{"a"}, now.Add(-time.Hour), now, "UTC")}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestWorkloadsPipelineUsesRemoveOnMongoDB(t *testing.T) {
	if got := workloadsPipelineJSON(t); !strings.Contains(got, "$$REMOVE") {
		t.Fatalf("expected $$REMOVE in the default pipeline: %s", got)
	}
}

func TestWorkloadsPipelineAvoidsRemoveOnDocumentDB(t *testing.T) {
	dialect.UseDocumentDB(true)
	t.Cleanup(func() { dialect.UseDocumentDB(false) })
	got := workloadsPipelineJSON(t)
	if strings.Contains(got, "$$REMOVE") {
		t.Fatalf("DocumentDB pipeline must not use $$REMOVE: %s", got)
	}
	for _, field := range []string{`"queues":0`, `"started":0`, `"_id":0`} {
		if !strings.Contains(got, field) {
			t.Fatalf("missing exclusion %s in %s", field, got)
		}
	}
}
