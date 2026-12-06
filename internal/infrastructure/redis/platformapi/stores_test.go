package platformapi

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

var now = time.Date(2024, 5, 6, 7, 8, 9, 123000000, time.UTC)

func workerEntry(company, user, id string, tags, systemTags, queues []string) *port.Worker {
	return &port.Worker{
		Key: WorkerKey(company, user, id), ID: id, User: &port.IDName{ID: user, Name: "U"}, Company: &port.IDName{ID: company, Name: "C"},
		Queues: queues, RegisterTime: port.NewTime(now), RegisterTimeout: 600, LastActivityTime: port.NewTime(now),
		Tags: tags, SystemTags: systemTags,
	}
}

func sorted(values []string) []string {
	out := append([]string{}, values...)
	sort.Strings(out)
	return out
}

func TestWorkerStoreRoundTrip(t *testing.T) {
	fake, client := newFakeRedis(t)
	store := NewWorkerStore(client, func() time.Time { return now })
	ctx := context.Background()
	entry := workerEntry("c1", "u1", "w1", []string{"gpu"}, []string{"sys"}, []string{"q1"})
	if err := store.Save(ctx, entry, "c1", 0); err != nil {
		t.Fatal(err)
	}
	if fake.ttls[entry.Key] != 600*time.Second {
		t.Fatalf("ttl %v", fake.ttls[entry.Key])
	}
	expiry := float64(now.Unix() + 600)
	for _, key := range []string{"workers_c1", "workers.tags_c1_gpu", "workers.systemtags_c1_sys"} {
		if fake.zsets[key][entry.Key] != expiry {
			t.Errorf("%s score %v, want %v", key, fake.zsets[key][entry.Key], expiry)
		}
	}
	var stored map[string]any
	if err := json.Unmarshal([]byte(fake.strings[entry.Key]), &stored); err != nil {
		t.Fatal(err)
	}
	if stored["register_time"] != "2024-05-06T07:08:09.123000+00:00" || stored["tags"].([]any)[0] != "gpu" {
		t.Fatalf("stored %v", stored)
	}
	got, err := store.Get(ctx, entry.Key)
	if err != nil || !reflect.DeepEqual(got, entry) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if missing, err := store.Get(ctx, "nope"); err != nil || missing != nil {
		t.Fatalf("missing key: %v, %v", missing, err)
	}
	if deleted, _ := store.Delete(ctx, entry.Key); !deleted {
		t.Fatal("delete must report the removed key")
	}
	if deleted, _ := store.Delete(ctx, entry.Key); deleted {
		t.Fatal("second delete must report nothing removed")
	}
}

func TestWorkerStoreReadsPythonEntries(t *testing.T) {
	fake, client := newFakeRedis(t)
	store := NewWorkerStore(client, func() time.Time { return now })
	fake.strings["worker_c1_u1_py"] = `{"key": "worker_c1_u1_py", "id": "py", "user": {"id": "u1", "name": "U"}, "company": {"id": "c1"},
		"ip": "1.2.3.4", "task": {"id": "t", "name": "n"}, "queue": "q1", "queues": ["q1"],
		"register_time": "2024-01-02T03:04:05.250+00:00", "register_timeout": 30,
		"last_activity_time": "2024-01-02T03:04:05", "last_report_time": "2024-01-02T03:04:06Z", "tags": [], "system_tags": []}`
	got, err := store.Get(context.Background(), "worker_c1_u1_py")
	if err != nil {
		t.Fatal(err)
	}
	if got.IP != "1.2.3.4" || got.Task.ID != "t" || got.Queue != "q1" || got.RegisterTimeout != 30 || got.LastReportTime == nil {
		t.Fatalf("entry %+v", got)
	}
	fake.strings["worker_c1_u1_bad"] = `{"id": 5}`
	if _, err := store.Get(context.Background(), "worker_c1_u1_bad"); err == nil {
		t.Fatal("malformed entries must fail")
	}
}

func TestWorkerStoreKeys(t *testing.T) {
	_, client := newFakeRedis(t)
	store := NewWorkerStore(client, func() time.Time { return now })
	ctx := context.Background()
	for _, w := range []*port.Worker{
		workerEntry("c1", "u1", "gpu-1", []string{"gpu", "a"}, nil, []string{"q1"}),
		workerEntry("c1", "u2", "gpu-2", []string{"gpu"}, []string{"sys"}, nil),
		workerEntry("c1", "u1", "cpu-1", []string{"cpu"}, nil, []string{"q2"}),
		workerEntry("c2", "u1", "other", []string{"gpu"}, nil, nil),
	} {
		if err := store.Save(ctx, w, w.Company.ID, 0); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name   string
		filter port.WorkerFilter
		want   []string
	}{
		{"all of company", port.WorkerFilter{CompanyID: "c1"}, []string{"worker_c1_u1_cpu-1", "worker_c1_u1_gpu-1", "worker_c1_u2_gpu-2"}},
		{"glob pattern", port.WorkerFilter{CompanyID: "c1", Pattern: "gpu-*"}, []string{"worker_c1_u1_gpu-1", "worker_c1_u2_gpu-2"}},
		{"include tag", port.WorkerFilter{CompanyID: "c1", Tags: []string{"gpu"}}, []string{"worker_c1_u1_gpu-1", "worker_c1_u2_gpu-2"}},
		{"include two tags is a union", port.WorkerFilter{CompanyID: "c1", Tags: []string{"cpu", "a"}}, []string{"worker_c1_u1_cpu-1", "worker_c1_u1_gpu-1"}},
		{"exclude tag", port.WorkerFilter{CompanyID: "c1", Tags: []string{"-gpu"}}, []string{"worker_c1_u1_cpu-1"}},
		{"include and exclude", port.WorkerFilter{CompanyID: "c1", Tags: []string{"gpu", "-a"}}, []string{"worker_c1_u2_gpu-2"}},
		{"system tag", port.WorkerFilter{CompanyID: "c1", SystemTags: []string{"sys"}}, []string{"worker_c1_u2_gpu-2"}},
		{"tags and system tags intersect", port.WorkerFilter{CompanyID: "c1", Tags: []string{"gpu"}, SystemTags: []string{"sys"}}, []string{"worker_c1_u2_gpu-2"}},
		{"tag with pattern", port.WorkerFilter{CompanyID: "c1", Tags: []string{"gpu"}, Pattern: "gpu-1"}, []string{"worker_c1_u1_gpu-1"}},
		{"unknown tag", port.WorkerFilter{CompanyID: "c1", Tags: []string{"nope"}}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keys, err := store.Keys(ctx, tt.filter)
			if err != nil {
				t.Fatal(err)
			}
			if got := sorted(keys); !reflect.DeepEqual(got, sorted(tt.want)) && !(len(got) == 0 && len(tt.want) == 0) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWorkerStoreKeysDropsExpiredTagIndexEntries(t *testing.T) {
	fake, client := newFakeRedis(t)
	store := NewWorkerStore(client, func() time.Time { return now })
	fake.zsets["workers.tags_c1_gpu"] = map[string]float64{"worker_c1_u1_old": float64(now.Unix() - 1), "worker_c1_u1_live": float64(now.Unix() + 100)}
	keys, err := store.Keys(context.Background(), port.WorkerFilter{CompanyID: "c1", Tags: []string{"gpu"}})
	if err != nil || len(keys) != 1 || keys[0] != "worker_c1_u1_live" {
		t.Fatalf("keys %v, %v", keys, err)
	}
	if _, ok := fake.zsets["workers.tags_c1_gpu"]["worker_c1_u1_old"]; ok {
		t.Fatal("expired index entry must be removed")
	}
	if _, err := store.Keys(context.Background(), port.WorkerFilter{CompanyID: "c1", Tags: []string{"gpu"}, Pattern: "("}); err == nil {
		t.Fatal("invalid patterns must fail")
	}
}

func TestQueueHasWorkers(t *testing.T) {
	_, client := newFakeRedis(t)
	store := NewWorkerStore(client, func() time.Time { return now })
	ctx := context.Background()
	if err := store.Save(ctx, workerEntry("c1", "u1", "w1", nil, nil, []string{"q1"}), "c1", 0); err != nil {
		t.Fatal(err)
	}
	for queue, want := range map[string]bool{"q1": true, "q2": false} {
		if got, err := store.QueueHasWorkers(ctx, "c1", queue); err != nil || got != want {
			t.Errorf("%s: got %v, %v", queue, got, err)
		}
	}
	if got, _ := store.QueueHasWorkers(ctx, "c2", "q1"); got {
		t.Error("workers of another company must not count")
	}
}

func servingEntry(company, id string, url *string) *port.ServingContainer {
	return &port.ServingContainer{
		ContainerID: id, EndpointName: "ep", ModelName: "m", EndpointURL: url, Tags: []string{}, SystemTags: []string{}, Reference: []port.ReferenceItem{},
		Key: ContainerKey(company, id), CompanyID: company, RegisterTime: port.NewTime(now), RegisterTimeout: 30, LastActivityTime: port.NewTime(now),
	}
}

func TestServingStore(t *testing.T) {
	fake, client := newFakeRedis(t)
	store := NewServingStore(client, func() time.Time { return now }, nil)
	ctx := context.Background()
	url := "http://a"
	withURL, loading := servingEntry("c1", "c-url", &url), servingEntry("c1", "c-loading", nil)
	for _, e := range []*port.ServingContainer{withURL, loading, servingEntry("c2", "other", &url)} {
		if err := store.Save(ctx, e, 0); err != nil {
			t.Fatal(err)
		}
	}
	if fake.zsets["serving_url_c1_http://a"][withURL.Key] != float64(now.Unix()+30) || fake.zsets["serving_url_c1_None"][loading.Key] == 0 {
		t.Fatalf("url indexes %v", fake.zsets)
	}
	if fake.ttls["serving_url_c1_http://a"] != time.Hour {
		t.Fatalf("url index ttl %v, want the one hour minimum", fake.ttls["serving_url_c1_http://a"])
	}

	got, err := store.Get(ctx, withURL.Key)
	if err != nil || !reflect.DeepEqual(got, withURL) {
		t.Fatalf("got %+v, %v", got, err)
	}
	all, err := store.All(ctx, "c1")
	if err != nil || len(all) != 2 {
		t.Fatalf("all %v, %v", all, err)
	}
	forURL, err := store.ForURL(ctx, "c1", &url)
	if err != nil || len(forURL) != 1 || forURL[0].ContainerID != "c-url" {
		t.Fatalf("for url %v, %v", forURL, err)
	}
	forLoading, err := store.ForURL(ctx, "c1", nil)
	if err != nil || len(forLoading) != 1 || forLoading[0].ContainerID != "c-loading" {
		t.Fatalf("loading %v, %v", forLoading, err)
	}

	if err := store.RemoveFromURL(ctx, "c1", &url, withURL.Key); err != nil {
		t.Fatal(err)
	}
	if forURL, _ := store.ForURL(ctx, "c1", &url); len(forURL) != 0 {
		t.Fatalf("entry still indexed: %v", forURL)
	}
}

func TestServingStoreForURLCleansMissingAndExpired(t *testing.T) {
	fake, client := newFakeRedis(t)
	store := NewServingStore(client, func() time.Time { return now }, nil)
	ctx := context.Background()
	url := "http://a"
	live := servingEntry("c1", "live", &url)
	if err := store.Save(ctx, live, 0); err != nil {
		t.Fatal(err)
	}
	urlKey := URLKey("c1", &url)
	fake.zsets[urlKey]["serving_container_c1_gone"] = float64(now.Unix() + 100)
	fake.zsets[urlKey]["serving_container_c1_expired"] = float64(now.Unix() - 5)

	entries, err := store.ForURL(ctx, "c1", &url)
	if err != nil || len(entries) != 1 || entries[0].ContainerID != "live" {
		t.Fatalf("entries %v, %v", entries, err)
	}
	if _, ok := fake.zsets[urlKey]["serving_container_c1_gone"]; ok {
		t.Fatal("index entries without a container must be removed")
	}
	if _, ok := fake.zsets[urlKey]["serving_container_c1_expired"]; ok {
		t.Fatal("expired index entries must be removed")
	}
	if none, err := store.ForURL(ctx, "c1", new("http://unknown")); err != nil || len(none) != 0 {
		t.Fatalf("unknown url: %v, %v", none, err)
	}
}

//go:fix inline
func ptr(s string) *string { return new(s) }

func TestServingStoreSkipsMalformedEntries(t *testing.T) {
	fake, client := newFakeRedis(t)
	store := NewServingStore(client, func() time.Time { return now }, nil)
	fake.strings[ContainerKey("c1", "bad")] = `{"container_id": 7}`
	if err := store.Save(context.Background(), servingEntry("c1", "ok", new("u")), 0); err != nil {
		t.Fatal(err)
	}
	all, err := store.All(context.Background(), "c1")
	if err != nil || len(all) != 1 || all[0].ContainerID != "ok" {
		t.Fatalf("all %v, %v", all, err)
	}
}

func TestURLKeyRendersMissingURLAsNone(t *testing.T) {
	if got := URLKey("c", nil); got != "serving_url_c_None" {
		t.Fatalf("got %q", got)
	}
	if got := URLKey("c", new("")); got != "serving_url_c_" {
		t.Fatalf("got %q", got)
	}
}

func TestTokenRevoker(t *testing.T) {
	fake, client := newFakeRedis(t)
	fake.zsets["revoked_tokens"] = map[string]float64{"expired": 10, "valid": 5000}
	revoker := NewTokenRevoker(client)
	if err := revoker.Revoke(context.Background(), "s1", 9000, 100); err != nil {
		t.Fatal(err)
	}
	if fake.zsets["revoked_tokens"]["s1"] != 9000 || fake.zsets["revoked_tokens"]["valid"] != 5000 {
		t.Fatalf("zset %v", fake.zsets["revoked_tokens"])
	}
	if _, ok := fake.zsets["revoked_tokens"]["expired"]; ok {
		t.Fatal("tokens expired before now must be dropped")
	}
}

func TestWorkerStoreSaveStampsTimes(t *testing.T) {
	_, client := newFakeRedis(t)
	store := NewWorkerStore(client, func() time.Time { return now.Add(time.Hour) })
	entry := workerEntry("c1", "u1", "w1", nil, nil, nil)
	if err := store.Save(context.Background(), entry, "c1", port.StampRegister|port.StampActivity|port.StampReport); err != nil {
		t.Fatal(err)
	}
	want := now.Add(time.Hour)
	if !entry.RegisterTime.Equal(want) || !entry.LastActivityTime.Equal(want) || entry.LastReportTime == nil || !entry.LastReportTime.Equal(want) {
		t.Fatalf("times %v %v %v", entry.RegisterTime, entry.LastActivityTime, entry.LastReportTime)
	}
}
