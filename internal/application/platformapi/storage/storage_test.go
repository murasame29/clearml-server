package storage

import (
	"context"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/application/platformapi/testutil"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/model"
)

type fakeRepo struct {
	doc     *port.StorageSettings
	update  *port.StorageUpdate
	reset   []string
	company string
}

func (f *fakeRepo) Get(_ context.Context, company string) (*port.StorageSettings, error) {
	f.company = company
	return f.doc, nil
}

func (f *fakeRepo) Set(_ context.Context, _ string, u port.StorageUpdate) (int, error) {
	f.update = &u
	return 1, nil
}

func (f *fakeRepo) Reset(_ context.Context, _ string, keys []string) (int, error) {
	f.reset = keys
	return 1, nil
}

func newHarness(t *testing.T, repo *fakeRepo, env map[string]string) model.Registry {
	t.Helper()
	svc := &Service{
		Settings: settings.Load(config.Config{}, func(k string) string { return env[k] }),
		Repo:     repo,
		Getenv:   func(k string) string { return env[k] },
	}
	return testutil.NewRegistry(t, svc.Register)
}

func call(t *testing.T, reg model.Registry, name string, data map[string]any) *model.Response {
	t.Helper()
	return testutil.Call(t, reg, name, testutil.Latest, &model.Request{Data: data})
}

func TestGetSettingsDefaults(t *testing.T) {
	repo := &fakeRepo{}
	reg := newHarness(t, repo, map[string]string{
		"AWS_ACCESS_KEY_ID": "AKIA", "AWS_DEFAULT_REGION": "eu-west-1",
		"AZURE_STORAGE_ACCOUNT": "acct", "AZURE_STORAGE_KEY": "azkey",
	})
	resp := call(t, reg, "storage.get_settings", nil)
	if resp.Code != 200 || repo.company != "company-1" {
		t.Fatalf("code=%d company=%q", resp.Code, repo.company)
	}
	settings := testutil.Data(t, resp)["settings"].(map[string]any)
	aws := settings["aws"].(map[string]any)
	if aws["key"] != "AKIA" || aws["region"] != "eu-west-1" || aws["use_credentials_chain"] != false || len(aws["buckets"].([]any)) != 0 {
		t.Fatalf("aws %v", aws)
	}
	google := settings["google"].(map[string]any)
	if google["project"] != nil || google["credentials_json"] != nil {
		t.Fatalf("google %v", google)
	}
	containers := settings["azure"].(map[string]any)["containers"].([]any)
	if len(containers) != 1 || containers[0].(map[string]any)["account_name"] != "acct" {
		t.Fatalf("azure %v", containers)
	}
	if settings["last_update"] != nil {
		t.Fatalf("last_update %v", settings["last_update"])
	}
}

func TestGetSettingsFromDatabase(t *testing.T) {
	updated := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	yes := true
	repo := &fakeRepo{doc: &port.StorageSettings{
		LastUpdate: &updated,
		AWS: &port.AWSSettings{Key: "k", Secret: "s", Region: "us-east-1", UseCredentialsChain: &yes, Buckets: []port.AWSBucket{
			{Bucket: "'my-bucket/'", Key: "bk", Secret: "bs"},
			{Bucket: "invalid-no-credentials"},
		}},
		Google: &port.GoogleSettings{Project: "p", CredentialsJSON: "{}", Buckets: []port.GoogleBucket{{Bucket: "gb", Subdir: "dir/"}}},
		Azure:  &port.AzureSettings{Containers: []port.AzureContainer{{AccountName: "a", AccountKey: "k"}}},
	}}
	reg := newHarness(t, repo, map[string]string{"AWS_ACCESS_KEY_ID": "ignored"})
	settings := testutil.Data(t, call(t, reg, "storage.get_settings", nil))["settings"].(map[string]any)

	aws := settings["aws"].(map[string]any)
	buckets := aws["buckets"].([]any)
	if aws["key"] != "k" || aws["use_credentials_chain"] != true || len(buckets) != 1 {
		t.Fatalf("aws %v", aws)
	}
	bucket := buckets[0].(map[string]any)
	if bucket["bucket"] != "my-bucket" || bucket["multipart"] != true || bucket["secure"] != true || bucket["verify"] != nil || bucket["profile"] != "" {
		t.Fatalf("bucket %v", bucket)
	}
	google := settings["google"].(map[string]any)
	gbucket := google["buckets"].([]any)[0].(map[string]any)
	if google["project"] != "p" || gbucket["subdir"] != "dir" || gbucket["project"] != nil {
		t.Fatalf("google %v", google)
	}
	container := settings["azure"].(map[string]any)["containers"].([]any)[0].(map[string]any)
	if container["container_name"] != nil || container["use_default_credential"] != false {
		t.Fatalf("container %v", container)
	}
	if settings["last_update"] != "2024-01-02T03:04:05+00:00" {
		t.Fatalf("last_update %v", settings["last_update"])
	}
}

func TestSetSettings(t *testing.T) {
	t.Run("applies request model defaults", func(t *testing.T) {
		repo := &fakeRepo{}
		reg := newHarness(t, repo, nil)
		resp := call(t, reg, "storage.set_settings", map[string]any{
			"aws":    map[string]any{"key": "k", "buckets": []any{map[string]any{"bucket": "b", "verify": false}}},
			"google": map[string]any{"project": "p", "credentials_json": `{"a": 1}`},
		})
		if resp.Code != 200 || testutil.Data(t, resp)["updated"] != float64(1) {
			t.Fatalf("response %+v", resp)
		}
		if repo.update == nil || repo.update.Azure != nil {
			t.Fatalf("update %+v", repo.update)
		}
		aws := repo.update.AWS
		bucket := aws.Buckets[0]
		if *aws.UseCredentialsChain || !*bucket.Multipart || !*bucket.Secure || *bucket.Verify || *bucket.UseCredentialsChain {
			t.Fatalf("defaults not applied: %+v", aws)
		}
	})
	tests := []struct {
		name string
		data map[string]any
	}{
		{"no settings", map[string]any{}},
		{"invalid google json", map[string]any{"google": map[string]any{"credentials_json": "{broken"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepo{}
			resp := call(t, newHarness(t, repo, nil), "storage.set_settings", tt.data)
			if resp.Code != 400 || resp.Subcode != 12 || repo.update != nil {
				t.Fatalf("got (%d,%d) update=%v", resp.Code, resp.Subcode, repo.update)
			}
		})
	}
}

func TestResetSettings(t *testing.T) {
	repo := &fakeRepo{}
	reg := newHarness(t, repo, nil)
	resp := call(t, reg, "storage.reset_settings", map[string]any{"keys": []any{"aws", "azure"}})
	if resp.Code != 200 || testutil.Data(t, resp)["updated"] != float64(1) || len(repo.reset) != 2 {
		t.Fatalf("response %+v reset=%v", resp, repo.reset)
	}
	bad := call(t, reg, "storage.reset_settings", map[string]any{"keys": []any{"s3"}})
	if bad.Code != 400 || bad.Subcode != 12 {
		t.Fatalf("got (%d,%d)", bad.Code, bad.Subcode)
	}
}

func TestEndpointsAreInternalAndAuthorized(t *testing.T) {
	reg := testutil.NewRegistry(t, func(r model.Registry) error { return Register(r, model.Dependencies{}) })
	endpoints := reg.List()
	if len(endpoints) != 3 {
		t.Fatalf("registered %d endpoints", len(endpoints))
	}
	for _, e := range endpoints {
		if !e.Internal || !e.Authorize || e.MinVersion != (model.Version{Major: 1}) {
			t.Errorf("%s: internal=%v authorize=%v version=%s", e.Name, e.Internal, e.Authorize, e.MinVersion)
		}
	}
	resp := testutil.Call(t, reg, "storage.get_settings", testutil.Latest, nil)
	if resp.Code != 500 {
		t.Fatalf("missing repository must fail, got %d", resp.Code)
	}
}
