package prepopulate

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestUpgradeTask(t *testing.T) {
	doc := bson.M{
		"_id": "task1",
		"execution": bson.M{
			"parameters": bson.M{"General/lr": 0.1},
			"model_desc": bson.M{"arch": "resnet"},
			"artifacts": bson.A{
				bson.M{"key": "data", "mode": "output", "uri": "s3://bucket/data"},
			},
			"model":      "model-in",
			"docker_cmd": "nvidia/cuda --network host",
		},
		"output": bson.M{"model": "model-out"},
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := upgradeTask(doc, now); err != nil {
		t.Fatal(err)
	}

	if got := doc["hyperparams"].(map[string]any)["Args"].(map[string]any)["General/lr"]; got == nil {
		t.Fatal("legacy parameter was not migrated")
	}
	if _, ok := doc["execution"].(map[string]any)["parameters"]; !ok {
		t.Fatal("execution.parameters default missing")
	}
	container := doc["container"].(map[string]any)
	if container["image"] != "nvidia/cuda" || container["arguments"] != "--network host" {
		t.Fatalf("container = %v", container)
	}
	models := doc["models"].(map[string]any)
	input := models["input"].([]any)
	output := models["output"].([]any)
	if len(input) != 1 || input[0].(map[string]any)["model"] != "model-in" {
		t.Fatalf("input models = %v", input)
	}
	if len(output) != 1 || output[0].(map[string]any)["model"] != "model-out" {
		t.Fatalf("output models = %v", output)
	}
	artifacts := doc["execution"].(map[string]any)["artifacts"].(map[string]any)
	if len(artifacts) != 1 {
		t.Fatalf("artifacts = %v", artifacts)
	}
	if _, ok := doc["report_assets"]; !ok {
		t.Fatal("report_assets default missing")
	}
}

func TestUpgradeModel(t *testing.T) {
	doc := bson.M{"metadata": bson.A{
		bson.M{"key": "a.b", "value": "1"},
		bson.M{"key": "__x", "value": "2"},
	}}
	if err := upgradeModel(doc); err != nil {
		t.Fatal(err)
	}
	metadata := doc["metadata"].(map[string]any)
	if _, ok := metadata["a%2Eb"]; !ok {
		t.Fatalf("metadata = %v", metadata)
	}
	if _, ok := metadata["%_%_x"]; !ok {
		t.Fatalf("metadata = %v", metadata)
	}
	if _, ok := doc["last_iteration"]; !ok {
		t.Fatal("last_iteration default missing")
	}
}

func TestUpgradeProject(t *testing.T) {
	doc := bson.M{"name": "parent/child"}
	upgradeProject(doc)
	if doc["basename"] != "child" {
		t.Fatalf("basename = %v", doc["basename"])
	}
	if _, ok := doc["path"]; !ok {
		t.Fatal("path default missing")
	}
}

func TestJSONLines(t *testing.T) {
	raw := []byte("[\n{\"a\":1},\n{\"b\":2}\n]\n")
	lines := jsonLines(raw)
	if len(lines) != 2 || lines[0] != `{"a":1}` || lines[1] != `{"b":2}` {
		t.Fatalf("lines = %#v", lines)
	}
}
