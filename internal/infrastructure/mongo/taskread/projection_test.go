package taskread

import (
	"reflect"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestProjectionHelperParse(t *testing.T) {
	h, err := newProjectionHelper(taskClass, []string{"name", "project.name", "project.parent.name", "-user.name", "execution.queue.name", "tags.*"}, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"execution.queue", "id", "name", "project", "tags", "user"}
	got := append([]string(nil), h.docProjection...)
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("doc projection = %v, want %v", got, want)
	}
	refs := map[string]refProjection{}
	for _, r := range h.refs {
		refs[r.field] = r
	}
	if r := refs["project"]; r.cls != projectClass || !reflect.DeepEqual(r.only, []string{"name", "parent.name"}) {
		t.Errorf("project ref: %+v", r)
	}
	if r := refs["user"]; r.cls != userClass || !reflect.DeepEqual(r.only, []string{"-name"}) {
		t.Errorf("user ref: %+v", r)
	}
	if r := refs["execution.queue"]; r.cls != queueClass || !reflect.DeepEqual(r.only, []string{"name"}) {
		t.Errorf("queue ref: %+v", r)
	}
}

func TestProjectionHelperStarExpandsReferenceFields(t *testing.T) {
	h, err := newProjectionHelper(taskClass, []string{"project.*"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.refs) != 1 || !reflect.DeepEqual(h.refs[0].only, func() []string {
		out := append([]string(nil), projectClass.fields...)
		sort.Strings(out)
		return out
	}()) {
		t.Errorf("project.* must expand to every project field: %+v", h.refs)
	}
}

func TestProjectionHelperExactReferenceAndNestedFields(t *testing.T) {
	h, err := newProjectionHelper(taskClass, []string{"project", "execution", "execution.parameters"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.refs) != 0 {
		t.Errorf("a bare reference field is not joined: %+v", h.refs)
	}
	got := append([]string(nil), h.docProjection...)
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"execution", "id", "project"}) {
		t.Errorf("nested field must collapse into its parent: %v", got)
	}
}

func TestProjectionHelperExclusionOnly(t *testing.T) {
	h, err := newProjectionHelper(taskClass, []string{"-script", "-hyperparams"}, false)
	if err != nil {
		t.Fatal(err)
	}
	got := append([]string(nil), h.docProjection...)
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"-hyperparams", "-script"}) {
		t.Errorf("exclusion-only projections do not add id: %v", got)
	}
}

func TestProjectionHelperEmptyProjection(t *testing.T) {
	h, err := newProjectionHelper(taskClass, nil, true)
	if err != nil || h.hasProjection || h.docProjection != nil {
		t.Fatalf("empty projection: %+v %v", h, err)
	}
}

func TestProjectionHelperErrors(t *testing.T) {
	_, err := newProjectionHelper(taskClass, []string{"name", "bogus", "other.x"}, true)
	e := apiErr(t, err)
	if e.Code != 400 || e.Subcode != 14 || e.Msg != "fields not defined for object: fields=(bogus, other.x), object=Task" {
		t.Errorf("unknown fields: %d/%d %q", e.Code, e.Subcode, e.Msg)
	}
	_, err = newProjectionHelper(taskClass, []string{"-"}, true)
	if e := apiErr(t, err); e.Subcode != 14 || e.Msg != "fields not defined for object: field=-, object=Task" {
		t.Errorf("bare exclusion prefix: %q", e.Msg)
	}
}

func TestProjectJoinsAndExpandsReferences(t *testing.T) {
	h, err := newProjectionHelper(taskClass, []string{"name", "project.name", "models.input.model.name", "parent"}, true)
	if err != nil {
		t.Fatal(err)
	}
	results := []map[string]any{
		{
			"id": "t1", "name": "one", "project": "p1", "parent": "t0", "company": "c1", "user": "u1",
			"models":    map[string]any{"input": []any{map[string]any{"name": "in", "model": "m1"}}},
			"execution": map[string]any{"queue": "q1"},
		},
		{"id": "t2", "name": "two", "project": "p1", "company": "", "user": "u1"},
		{"id": "t3", "name": "three", "project": "gone"},
		{"id": "t4", "name": "four"},
	}
	var calls []string
	fetch := func(cls *classSpec, projection []string, ids []string) ([]map[string]any, error) {
		sorted := append([]string(nil), ids...)
		sort.Strings(sorted)
		calls = append(calls, cls.name+":"+join(projection)+":"+join(sorted))
		switch cls.name {
		case "Project":
			return []map[string]any{{"id": "p1", "name": "proj one"}}, nil
		case "Model":
			return []map[string]any{{"id": "m1", "name": "model one"}}, nil
		}
		return nil, nil
	}
	if err := h.project(results, fetch); err != nil {
		t.Fatal(err)
	}

	sort.Strings(calls)
	wantCalls := []string{"Model:id,name:m1", "Project:id,name:gone,p1"}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("fetch calls = %v, want %v", calls, wantCalls)
	}

	if got := results[0]["project"]; !reflect.DeepEqual(got, map[string]any{"id": "p1", "name": "proj one"}) {
		t.Errorf("project join: %v", got)
	}
	if got := results[1]["project"]; !reflect.DeepEqual(got, map[string]any{"id": "p1", "name": "proj one"}) {
		t.Errorf("shared reference: %v", got)
	}
	if got := results[2]["project"]; !reflect.DeepEqual(got, map[string]any{"id": "gone"}) {
		t.Errorf("unresolved reference keeps its id: %v", got)
	}
	input := results[0]["models"].(map[string]any)["input"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(input["model"], map[string]any{"id": "m1", "name": "model one"}) {
		t.Errorf("models.input.model join: %v", input["model"])
	}
	if got := results[0]["parent"]; !reflect.DeepEqual(got, map[string]any{"id": "t0"}) {
		t.Errorf("exact reference field is expanded: %v", got)
	}
	if got := results[0]["company"]; !reflect.DeepEqual(got, map[string]any{"id": "c1"}) {
		t.Errorf("company expanded: %v", got)
	}
	if got := results[1]["company"]; !reflect.DeepEqual(got, map[string]any{}) {
		t.Errorf("public company expands to an empty object: %v", got)
	}
	if got := results[0]["user"]; !reflect.DeepEqual(got, map[string]any{"id": "u1"}) {
		t.Errorf("user expanded: %v", got)
	}
	if got := results[0]["execution"].(map[string]any)["queue"]; !reflect.DeepEqual(got, map[string]any{"id": "q1"}) {
		t.Errorf("execution.queue expanded: %v", got)
	}
	if _, ok := results[3]["project"]; ok {
		t.Errorf("absent references stay absent: %v", results[3])
	}
}

func join(in []string) string {
	out := ""
	for i, s := range in {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

func TestProjectWithoutExpansion(t *testing.T) {
	h, _ := newProjectionHelper(taskClass, nil, false)
	results := []map[string]any{{"id": "t1", "project": "p1"}}
	if err := h.project(results, nil); err != nil {
		t.Fatal(err)
	}
	if results[0]["project"] != "p1" {
		t.Errorf("references must stay plain ids: %v", results[0])
	}
}

func TestProjectFetchesInChunks(t *testing.T) {
	h, _ := newProjectionHelper(taskClass, []string{"project.name"}, true)
	var results []map[string]any
	for i := 0; i < maxItemsPerFetch+1; i++ {
		results = append(results, map[string]any{"id": "t", "project": "p" + strconv.Itoa(i)})
	}
	var sizes []int
	fetch := func(_ *classSpec, _ []string, ids []string) ([]map[string]any, error) {
		sizes = append(sizes, len(ids))
		return nil, nil
	}
	if err := h.project(results, fetch); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sizes, []int{maxItemsPerFetch, 1}) {
		t.Errorf("chunk sizes: %v", sizes)
	}
}

func TestTranslatePath(t *testing.T) {
	if got := taskClass.translatePath("models.input.model"); !reflect.DeepEqual(got, []string{"models", "input", "*", "model"}) {
		t.Errorf("models.input.model: %v", got)
	}
	if got := queueClass.translatePath("entries.task"); !reflect.DeepEqual(got, []string{"entries", "*", "task"}) {
		t.Errorf("entries.task: %v", got)
	}
	if got := taskClass.translatePath("execution.queue"); !reflect.DeepEqual(got, []string{"execution", "queue"}) {
		t.Errorf("execution.queue: %v", got)
	}
}

func TestProjectDictAndExclude(t *testing.T) {
	data := map[string]any{
		"id": "t1", "name": "n",
		"execution": map[string]any{"parameters": map[string]any{"a": "1"}, "framework": "x"},
		"models":    map[string]any{"input": []any{map[string]any{"name": "i", "model": "m"}, map[string]any{"name": "j", "model": "n"}}},
	}
	got := projectDict(data, []string{"id", "execution.parameters", "models.input.model", "missing.path"})
	want := map[string]any{
		"id":        "t1",
		"execution": map[string]any{"parameters": map[string]any{"a": "1"}},
		"models":    map[string]any{"input": []any{map[string]any{"model": "m"}, map[string]any{"model": "n"}}},
		"missing":   nil,
	}
	delete(got, "missing")
	delete(want, "missing")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("projectDict = %#v, want %#v", got, want)
	}

	excludeFields(data, []string{"execution.framework", "name", "nope.deeper"})
	if _, ok := data["name"]; ok {
		t.Errorf("name must be removed")
	}
	if _, ok := data["execution"].(map[string]any)["framework"]; ok {
		t.Errorf("nested exclusion failed: %v", data)
	}
}

func TestToProperDocAppliesDefaults(t *testing.T) {
	created := bson.NewDateTimeFromTime(time.Date(2021, 1, 2, 3, 4, 5, 0, time.UTC))
	raw := bson.M{
		"_id":         "t1",
		"company":     "",
		"name":        "task",
		"created":     created,
		"execution":   bson.M{"framework": "pytorch", "artifacts": bson.M{"h": bson.M{"key": "k", "type": "t"}}},
		"extra":       "unknown field",
		"_cls":        "Task",
		"hyperparams": bson.M{"Args": bson.M{"lr": bson.M{"section": "Args", "name": "lr", "value": "1"}}},
	}
	d := toProperDoc(taskClass, raw)
	if d["id"] != "t1" || d["status"] != "created" || d["company"] != "" {
		t.Errorf("basic fields: %v", d)
	}
	for _, k := range []string{"_id", "_cls", "extra"} {
		if _, ok := d[k]; ok {
			t.Errorf("%s must be stripped", k)
		}
	}
	if !reflect.DeepEqual(d["created"], contract.JSONTime(created.Time())) {
		t.Errorf("created: %v", d["created"])
	}
	for _, k := range []string{"tags", "system_tags", "report_assets"} {
		if !reflect.DeepEqual(d[k], []any{}) {
			t.Errorf("%s default: %v", k, d[k])
		}
	}
	if d["last_iteration"] != int32(0) || !reflect.DeepEqual(d["output"], map[string]any{}) {
		t.Errorf("scalar defaults: %v %v", d["last_iteration"], d["output"])
	}
	exec := d["execution"].(map[string]any)
	if exec["test_split"] != int32(0) || !reflect.DeepEqual(exec["parameters"], map[string]any{}) || exec["framework"] != "pytorch" {
		t.Errorf("execution defaults: %v", exec)
	}
	art := exec["artifacts"].(map[string]any)["h"].(map[string]any)
	if art["mode"] != "output" || !reflect.DeepEqual(art["display_data"], []any{}) {
		t.Errorf("artifact defaults: %v", art)
	}
	script := d["script"].(map[string]any)
	if script["binary"] != "python" || script["repository"] != "" || script["entry_point"] != "" {
		t.Errorf("script defaults: %v", script)
	}
	if !reflect.DeepEqual(d["models"], map[string]any{"input": []any{}, "output": []any{}}) {
		t.Errorf("models defaults: %v", d["models"])
	}
	if _, ok := d["active_duration"]; ok {
		t.Errorf("fields without defaults stay absent")
	}
}

func TestNormalizeBSONValues(t *testing.T) {
	oid := bson.NewObjectID()
	got := normalize(bson.M{
		"a": bson.D{{Key: "k", Value: bson.A{int32(1), bson.M{"x": oid}}}},
		"n": nil,
	})
	want := map[string]any{
		"a": map[string]any{"k": []any{int32(1), map[string]any{"x": oid.Hex()}}},
		"n": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("normalize = %#v, want %#v", got, want)
	}
}

func TestExcludedDefaultsAreRemovedFromTaskDocs(t *testing.T) {
	d := toProperDoc(taskClass, bson.M{"_id": "t1", "company": "c"})
	excludeFields(d, taskClass.exclude)
	for _, k := range taskClass.exclude {
		if _, ok := d[k]; ok {
			t.Errorf("%s must be excluded", k)
		}
	}
}
