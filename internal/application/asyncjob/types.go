// Package asyncjob implements the async URL deletion job (port of apiserver/jobs/async_urls_delete.py).
package asyncjob

import (
	"context"
	"time"
)

// Storage types and deletion statuses as stored in the url_to_delete collection.
const (
	StorageFileserver = "fileserver"
	StorageS3         = "s3"
	StorageAzure      = "azure"
	StorageGS         = "gs"

	StatusCreated  = "created"
	StatusRetrying = "retrying"
	StatusFailed   = "failed"
)

// URL is a url_to_delete document.
type URL struct {
	ID              string
	Company         string
	User            string
	URL             string
	StorageType     string
	Status          string
	RetryCount      int
	LastFailureTime *time.Time
}

// Query selects URLs that are eligible for a deletion attempt.
type Query struct {
	Now          time.Time
	MaxRetries   int
	RetryTimeout time.Duration
	// StorageTypes limits the lookup to these types. Ignored when StorageType is set.
	StorageTypes []string
	Company      string
	StorageType  string
}

// Repository persists deletion state.
type Repository interface {
	// Next returns the eligible URL with the lowest retry count, or nil.
	Next(ctx context.Context, q Query) (*URL, error)
	// List returns eligible URLs ordered by url, at most limit.
	List(ctx context.Context, q Query, limit int) ([]URL, error)
	// MarkRetryFailed records a failed attempt, and fails entries that reached maxRetries.
	MarkRetryFailed(ctx context.Context, ids []string, reason string, maxRetries int) error
	MarkFailed(ctx context.Context, ids []string, reason string) error
	Delete(ctx context.Context, ids []string) error
}

// Client deletes paths from a single storage location.
type Client interface {
	ChunkSize() int
	Path(url URL) (string, error)
	// DeleteMany returns deleted paths and failed paths grouped by failure reason.
	DeleteMany(ctx context.Context, paths []string) (deleted []string, failed map[string][]string, err error)
}

// Group is a set of URLs resolved to the same storage base. An empty Base marks unresolvable URLs.
type Group struct {
	Base string
	URLs []URL
}

// Storage resolves URLs to deletion clients.
type Storage interface {
	Name() string
	GroupURLs(urls []URL) []Group
	NewClient(ctx context.Context, base string, urls []URL) (Client, error)
}
