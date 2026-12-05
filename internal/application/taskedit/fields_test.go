package taskedit

import (
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/model"
)

func TestEscapeKeyRoundTrip(t *testing.T) {
	cases := map[string]string{
		"plain":    "plain",
		"a.b":      "a%2Eb",
		"$x":       "%24x",
		"a__b":     "a%_%_b",
		"_lead":    "%_lead",
		"50%":      "50%%",
		"  spaced": "spaced",
	}
	for in, want := range cases {
		t.Run(in, func(t *testing.T) {
			got, err := escapeKey(in)
			if err != nil || got != want {
				t.Fatalf("escapeKey(%q) = %q, %v; want %q", in, got, err, want)
			}
			if back := unescapeKey(got); back != strings.TrimSpace(in) {
				t.Fatalf("unescapeKey(%q) = %q, want %q", got, back, strings.TrimSpace(in))
			}
		})
	}
	if _, err := escapeKey("  "); err == nil {
		t.Fatal("empty key must be rejected")
	}
}

func TestValidateStatusChange(t *testing.T) {
	cases := []struct {
		from, to string
		ok       bool
	}{
		{"created", "queued", true},
		{"created", "published", false},
		{"stopped", "published", true},
		{"publishing", "published", true},
		{"published", "created", false},
		{"completed", "in_progress", true},
	}
	for _, tc := range cases {
		err := validateStatusChange(tc.from, tc.to)
		if (err == nil) != tc.ok {
			t.Errorf("%s -> %s: err = %v, want ok=%v", tc.from, tc.to, err, tc.ok)
		}
	}
	if err := validateStatusChange("unknown", "created"); err == nil {
		t.Error("unknown status must fail")
	}
}

func TestParamsPrepareForSaveLegacy(t *testing.T) {
	fields := map[string]any{"execution": map[string]any{
		"parameters": map[string]any{"lr": 1, "TF_DEFINE/dropout": 0.5},
		"model_desc": map[string]any{"net": "cfg"},
	}}
	if err := paramsPrepareForSave(fields, nil); err != nil {
		t.Fatal(err)
	}
	assertEqual(t, "default section", dig(t, fields, "hyperparams.Args.lr.value"), "1")
	assertEqual(t, "legacy type", dig(t, fields, "hyperparams.Args.lr.type"), "legacy")
	assertEqual(t, "tf section", dig(t, fields, "hyperparams.TF_DEFINE.dropout.value"), "0.5")
	assertEqual(t, "configuration", dig(t, fields, "configuration.net.value"), "cfg")
	if _, ok := nestedGet(fields, "execution", "parameters"); ok {
		t.Fatal("legacy parameters must be removed")
	}

	previous := map[string]any{"hyperparams": map[string]any{
		"Args":  map[string]any{"old": map[string]any{"name": "old", "type": "legacy", "section": "Args", "value": "1"}, "keep": map[string]any{"name": "keep", "section": "Args", "value": "2"}},
		"Extra": map[string]any{"gone": map[string]any{"name": "gone", "type": "legacy", "section": "Extra", "value": "3"}},
	}}
	replace := map[string]any{"execution": map[string]any{"parameters": map[string]any{"new": "9"}}}
	if err := paramsPrepareForSave(replace, previous); err != nil {
		t.Fatal(err)
	}
	args := dig(t, replace, "hyperparams.Args").(map[string]any)
	if _, ok := args["old"]; ok {
		t.Fatal("previous legacy param must be replaced")
	}
	if _, ok := args["keep"]; !ok || args["new"] == nil {
		t.Fatalf("expected keep and new in %v", args)
	}
	if _, ok := replace["hyperparams"].(map[string]any)["Extra"]; ok {
		t.Fatal("empty section must be dropped")
	}
	if previous["hyperparams"].(map[string]any)["Args"].(map[string]any)["old"] == nil {
		t.Fatal("previous task data must not be mutated")
	}

	bad := map[string]any{"hyperparams": map[string]any{"": map[string]any{"a": map[string]any{}}}}
	if err := paramsPrepareForSave(bad, nil); err == nil {
		t.Fatal("empty section name must fail")
	}
	tf := map[string]any{"execution": map[string]any{"parameters": map[string]any{"TF_DEFINE/": "x"}}}
	if err := paramsPrepareForSave(tf, nil); err == nil {
		t.Fatal("empty TF_DEFINE name must fail")
	}
}

func TestConformTaskDataForOldVersions(t *testing.T) {
	data := func() map[string]any {
		return map[string]any{
			"tags":        []any{"b"},
			"system_tags": []any{"z", "a"},
			"models": map[string]any{
				"input":  []any{map[string]any{"name": "i", "model": "in1"}},
				"output": []any{map[string]any{"name": "o", "model": "out1"}, map[string]any{"name": "o2", "model": "out2"}},
			},
			"container":   map[string]any{"image": "img", "arguments": "--x"},
			"hyperparams": map[string]any{"Args": map[string]any{"a%2Eb": map[string]any{"name": "a.b", "type": "legacy", "section": "Args", "value": "1"}}},
			"execution": map[string]any{"artifacts": map[string]any{
				"2": map[string]any{"key": "b"}, "1": map[string]any{"key": "a"},
			}},
		}
	}
	c := &call{version: model.Version{Major: 2, Minor: 2}}
	d := data()
	conformTaskData(c, d)
	assertEqual(t, "merged tags", d["tags"], "[a b z]")
	assertEqual(t, "system tags sorted", d["system_tags"], "[a z]")
	assertEqual(t, "execution model", dig(t, d, "execution.model"), "in1")
	assertEqual(t, "output model", dig(t, d, "output.model"), "out2")
	assertEqual(t, "docker cmd", dig(t, d, "execution.docker_cmd"), "img --x")
	assertEqual(t, "legacy params", dig(t, d, "execution.parameters"), "map[a.b:1]")
	assertEqual(t, "artifacts sorted", dig(t, d, "execution.artifacts"), "[map[key:a] map[key:b]]")

	c.version = model.Version{Major: 2, Minor: 35}
	d = data()
	conformTaskData(c, d)
	assertEqual(t, "tags untouched", d["tags"], "[b]")
	if _, ok := nestedGet(d, "execution", "docker_cmd"); ok {
		t.Fatal("docker_cmd must not be set for new versions")
	}
	if _, ok := nestedGet(d, "execution", "parameters"); ok {
		t.Fatal("legacy params must not be set for new versions")
	}
}

func TestOldVersionCreateCompat(t *testing.T) {
	e := newEnv(t)
	e.models.put(map[string]any{"_id": "mm", "company": testCompany})
	resp := e.callVersion("tasks.create", model.Version{Major: 2, Minor: 2}, `{"name":"abc","type":"training","tags":["archived","mine"],
		"execution":{"model":"mm","docker_cmd":"img --flag"}}`)
	if resp.Code != 200 {
		t.Fatalf("create: %d %s", resp.Code, resp.Message)
	}
	doc := e.tasks.get(resp.Data.(map[string]any)["id"].(string))
	input := dig(t, doc, "models.input").([]any)[0].(map[string]any)
	assertEqual(t, "input model", input["model"], "mm")
	assertEqual(t, "input model name", input["name"], "Input Model")
	assertEqual(t, "container image", dig(t, doc, "container.image"), "img")
	assertEqual(t, "container args", dig(t, doc, "container.arguments"), "--flag")
	assertEqual(t, "system tags split", doc["system_tags"], "[archived]")
	assertEqual(t, "user tags", doc["tags"], "[mine]")
}

func TestParseFromCallTypeChecks(t *testing.T) {
	e := newEnv(t)
	cases := map[string]string{
		"list number": `{"name":"abc","type":"training","tags":3}`,
		"dict number": `{"name":"abc","type":"training","container":3}`,
		"dict string": `{"name":"abc","type":"training","hyperparams":"abc"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			resp := e.fail("tasks.validate", body, 400, 16)
			if !strings.Contains(resp.Message, "field=") {
				t.Fatalf("message should name the field: %s", resp.Message)
			}
		})
	}
}

func TestSafeUpdateDictOnlyKeepsUserFields(t *testing.T) {
	got := safeUpdateDict(map[string]any{"name": "n", "status": "x", "tags": []any{"a"}, "output__error": "e", "project": "p"})
	if len(got) != 4 {
		t.Fatalf("unexpected fields: %v", got)
	}
	if _, ok := got["status"]; ok {
		t.Fatal("status must be filtered")
	}
}
