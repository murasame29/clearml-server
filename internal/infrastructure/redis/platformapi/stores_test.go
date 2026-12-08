package platformapi

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

var now = time.Date(2024, 5, 6, 7, 8, 9, 123000000, time.UTC)

func sorted(values []string) []string {
	out := append([]string{}, values...)
	sort.Strings(out)
	return out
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
