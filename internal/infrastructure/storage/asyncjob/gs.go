package asyncjob

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"cloud.google.com/go/storage"
	app "github.com/clearml/clearml-server/internal/application/asyncjob"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"google.golang.org/api/option"
)

type googleResolved struct {
	base        string
	bucket      string
	key         string
	project     string
	credentials string
}

// GoogleStorage deletes objects from Google Cloud Storage.
type GoogleStorage struct {
	settings *port.GoogleSettings
}

func NewGoogleStorage(settings *port.GoogleSettings) *GoogleStorage {
	if settings == nil {
		settings = &port.GoogleSettings{}
	}
	return &GoogleStorage{settings: settings}
}

func (s *GoogleStorage) Name() string { return "Google Storage" }

func (s *GoogleStorage) GroupURLs(urls []app.URL) []app.Group {
	groups := map[string][]app.URL{}
	for _, item := range urls {
		resolved, ok := s.resolve(item.URL)
		if !ok {
			groups[""] = append(groups[""], item)
			continue
		}
		groups[resolved.base] = append(groups[resolved.base], item)
	}
	return orderedGroups(groups)
}

func (s *GoogleStorage) NewClient(ctx context.Context, base string, urls []app.URL) (app.Client, error) {
	if base == "" {
		return nil, fmt.Errorf("Google Storage bucket is not configured")
	}
	var resolved googleResolved
	var ok bool
	if len(urls) > 0 {
		resolved, ok = s.resolve(urls[0].URL)
	}
	if !ok {
		return nil, fmt.Errorf("invalid Google Storage configuration for %s", base)
	}
	var opts []option.ClientOption
	if resolved.credentials != "" {
		if json.Valid([]byte(resolved.credentials)) {
			opts = append(opts, option.WithCredentialsJSON([]byte(resolved.credentials)))
		} else {
			opts = append(opts, option.WithCredentialsFile(resolved.credentials))
		}
	}
	client, err := storage.NewClient(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("new client: %w", err)
	}
	return &googleClient{bucket: client.Bucket(resolved.bucket)}, nil
}

func (s *GoogleStorage) resolve(raw string) (googleResolved, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "gs" || parsed.Host == "" {
		return googleResolved{}, false
	}
	bucket := parsed.Host
	resolved := googleResolved{
		base:        "gs://" + bucket,
		bucket:      bucket,
		key:         strings.TrimPrefix(parsed.Path, "/"),
		project:     s.settings.Project,
		credentials: s.settings.CredentialsJSON,
	}
	for _, candidate := range s.settings.Buckets {
		if candidate.Bucket != "" && candidate.Bucket != bucket {
			continue
		}
		if candidate.Bucket != "" {
			resolved.bucket = candidate.Bucket
			resolved.base = "gs://" + candidate.Bucket
		}
		if candidate.Project != "" {
			resolved.project = candidate.Project
		}
		if candidate.CredentialsJSON != "" {
			resolved.credentials = candidate.CredentialsJSON
		}
		break
	}
	return resolved, true
}

type googleClient struct {
	bucket *storage.BucketHandle
}

func (c *googleClient) ChunkSize() int { return 100 }

func (c *googleClient) Path(u app.URL) (string, error) {
	parsed, err := url.Parse(u.URL)
	if err != nil {
		return "", fmt.Errorf("path: parse: %w", err)
	}
	path := strings.TrimPrefix(parsed.Path, "/")
	if path == "" {
		return "", fmt.Errorf("empty Google Storage object name")
	}
	return path, nil
}

func (c *googleClient) DeleteMany(ctx context.Context, paths []string) ([]string, map[string][]string, error) {
	var deleted []string
	failed := map[string][]string{}
	for _, path := range paths {
		if err := c.bucket.Object(path).Delete(ctx); err != nil {
			failed[err.Error()] = append(failed[err.Error()], path)
			continue
		}
		deleted = append(deleted, path)
	}
	return deleted, failed, nil
}
