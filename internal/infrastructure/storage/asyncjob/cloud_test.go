package asyncjob

import (
	"testing"

	app "github.com/clearml/clearml-server/internal/application/asyncjob"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

func TestS3Storage_ResolveAndGroup(t *testing.T) {
	t.Parallel()

	storage := NewS3Storage(&port.AWSSettings{
		Key:    "key",
		Secret: "secret",
		Buckets: []port.AWSBucket{{
			Bucket: "bucket",
			Host:   "minio.local",
		}},
	})
	resolved, ok := storage.resolve("s3://bucket/path/file.bin")
	if !ok {
		t.Fatal("resolve failed")
	}
	if resolved.base != "https://minio.local/bucket" || resolved.key != "path/file.bin" {
		t.Fatalf("resolved = %#v", resolved)
	}
	groups := storage.GroupURLs([]app.URL{{URL: "s3://bucket/path/file.bin"}, {URL: "https://other/file"}})
	if len(groups) != 2 || groups[0].Base != "" || groups[1].Base != "https://minio.local/bucket" {
		t.Fatalf("groups = %#v", groups)
	}
}

func TestAzureStorage_ResolveAndPath(t *testing.T) {
	t.Parallel()

	storage := NewAzureStorage(&port.AzureSettings{Containers: []port.AzureContainer{{
		AccountName: "account", AccountKey: "key", ContainerName: "container",
	}}})
	resolved, ok := storage.resolve("azure://account/container/path/blob.bin")
	if !ok {
		t.Fatal("resolve failed")
	}
	if resolved.base != "azure://account/container" || resolved.blob != "path/blob.bin" {
		t.Fatalf("resolved = %#v", resolved)
	}
	client := &azureClient{}
	path, err := client.Path(app.URL{URL: "azure://account/container/path/blob.bin"})
	if err != nil || path != "path/blob.bin" {
		t.Fatalf("path = %q, err = %v", path, err)
	}
}

func TestGoogleStorage_Resolve(t *testing.T) {
	t.Parallel()

	storage := NewGoogleStorage(&port.GoogleSettings{
		Project: "project",
		Buckets: []port.GoogleBucket{{Bucket: "bucket", CredentialsJSON: `{"type":"service_account"}`}},
	})
	resolved, ok := storage.resolve("gs://bucket/path/object")
	if !ok {
		t.Fatal("resolve failed")
	}
	if resolved.base != "gs://bucket" || resolved.key != "path/object" || resolved.project != "project" {
		t.Fatalf("resolved = %#v", resolved)
	}
}
