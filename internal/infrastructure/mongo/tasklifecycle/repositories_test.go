package tasklifecycle

import (
	"regexp"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/clearml/clearml-server/internal/application/tasklifecycle/domain"
)

func TestBuildUpdate(t *testing.T) {
	at := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	doc := BuildUpdate(domain.Update{
		Set:   map[string]any{"status": "queued", "started": at},
		Unset: []string{"completed"},
		Pull:  map[string]any{"system_tags": "development"},
		Min:   map[string]any{"started": at},
	})
	raw, err := bson.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Set   bson.M `bson:"$set"`
		Unset bson.M `bson:"$unset"`
		Pull  bson.M `bson:"$pull"`
		Min   bson.M `bson:"$min"`
	}
	if err := bson.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Set) != 2 || len(out.Unset) != 1 || len(out.Min) != 1 {
		t.Fatalf("unexpected update %+v", out)
	}
	if out.Set["status"] != "queued" || out.Pull["system_tags"] != "development" {
		t.Fatalf("unexpected update %+v", out)
	}
	if len(BuildUpdate(domain.Update{})) != 0 {
		t.Fatal("empty update must produce no operators")
	}
}

func TestTaskDocToDomain(t *testing.T) {
	var doc taskDoc
	raw, err := bson.Marshal(bson.M{
		"_id": "t1", "company": "c", "status": "queued", "system_tags": bson.A{"development"},
		"execution": bson.M{"queue": "q1", "artifacts": bson.M{
			"a": bson.M{"mode": "input", "uri": "s3://x"},
			"b": bson.M{"uri": "s3://y"},
		}},
		"models": bson.M{"output": bson.A{bson.M{"model": "m1"}}, "input": bson.A{bson.M{"model": "m0"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := bson.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	task := doc.toDomain()
	if task.ID != "t1" || task.Queue != "q1" || len(task.OutputModels) != 1 || task.OutputModels[0] != "m1" || task.InputModels[0] != "m0" {
		t.Fatalf("task = %+v", task)
	}
	if task.Artifacts["a"].Mode != "input" || task.Artifacts["b"].Mode != "output" || task.Artifacts["b"].URI != "s3://y" {
		t.Fatalf("artifacts = %+v", task.Artifacts)
	}
}

func TestNewID(t *testing.T) {
	id, err := NewID()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{12}4[0-9a-f]{3}[89ab][0-9a-f]{15}$`).MatchString(id) {
		t.Fatalf("id = %s", id)
	}
}

func TestURLStorageAndFolders(t *testing.T) {
	s := NewURLScheduler(nil, nil, nil)
	cases := map[string]string{
		"s3://b/k": "s3", "gs://b/k": "gs", "azure://c/b": "azure",
		"https://files/x/y.bin": "fileserver", "ftp://x": "",
	}
	for u, want := range cases {
		if got := s.storageType(u); got != want {
			t.Fatalf("storageType(%s) = %q, want %q", u, got, want)
		}
	}
	if got := folderOf("https://files.example/a/b/c.bin?x=1#f"); got != "https://files.example/a/b" {
		t.Fatalf("folder = %q", got)
	}
	if got := folderOf("https://files.example/c.bin"); got != "" {
		t.Fatalf("folder = %q", got)
	}
}

func TestURLStorageHonorsFileserverPrefixes(t *testing.T) {
	cases := []struct {
		name     string
		prefixes []string
		url      string
		want     string
	}{
		{"configured prefix matches", []string{"http://files:8081"}, "http://files:8081/a/b.png", "fileserver"},
		{"other host is not scheduled", []string{"http://files:8081"}, "http://other/a/b.png", ""},
		{"empty list disables fileserver", []string{}, "http://files:8081/a/b.png", ""},
		{"empty list keeps cloud storages", []string{}, "s3://b/k", "s3"},
		{"nil selects http and https", nil, "https://any/a.png", "fileserver"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NewURLScheduler(nil, c.prefixes, nil).storageType(c.url); got != c.want {
				t.Fatalf("storageType(%s) = %q, want %q", c.url, got, c.want)
			}
		})
	}
}

func TestScheduleReturnsTakenURLs(t *testing.T) {
	s := NewURLScheduler(nil, []string{"http://files"}, nil)
	for _, u := range []string{"http://other/a.png", "ftp://x/y"} {
		if s.storageType(u) != "" {
			t.Fatalf("%s must not be taken", u)
		}
	}
	got, err := s.Schedule(t.Context(), "c", "u", "t", []string{"http://other/a.png"}, false)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}
