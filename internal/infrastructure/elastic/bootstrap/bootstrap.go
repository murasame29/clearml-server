// Package bootstrap applies the Elasticsearch index templates shipped with ClearML.
package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Apply installs component and index templates for the events and workers clusters.
func Apply(ctx context.Context, client *http.Client, eventsURL, workersURL string) error {
	root := templateRoot()
	if root == "" {
		return nil
	}
	if err := applyCluster(ctx, client, eventsURL, filepath.Join(root, "events")); err != nil {
		return fmt.Errorf("apply events templates: %w", err)
	}
	if err := applyCluster(ctx, client, workersURL, filepath.Join(root, "workers")); err != nil {
		return fmt.Errorf("apply workers templates: %w", err)
	}
	return nil
}

func templateRoot() string {
	if value := os.Getenv("CLEARML_ES_TEMPLATE_DIR"); value != "" {
		return value
	}
	candidates := []string{"/opt/clearml/apiserver/elastic/index_templates"}
	if _, file, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates, filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "apiserver", "elastic", "index_templates"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return ""
}

func applyCluster(ctx context.Context, client *http.Client, baseURL, dir string) error {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	componentDir := filepath.Join(dir, "component_templates")
	if err := applyTemplates(ctx, client, baseURL, "_component_template", componentDir); err != nil {
		return err
	}
	return applyTemplates(ctx, client, baseURL, "_index_template", dir)
}

func applyTemplates(ctx context.Context, client *http.Client, baseURL, endpoint, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("apply templates: read dir: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("apply templates: read file: %w", err)
		}
		template := strings.TrimSuffix(name, ".json")
		if err := putTemplate(ctx, client, baseURL, endpoint, template, body); err != nil {
			return err
		}
	}
	return nil
}

func putTemplate(ctx context.Context, client *http.Client, baseURL, endpoint, name string, body []byte) error {
	url := strings.TrimRight(baseURL, "/") + "/" + endpoint + "/" + name
	var lastErr error
	for attempt := range 5 {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("put template: new request with context: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
		} else {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode < 300 {
				return nil
			}
			lastErr = fmt.Errorf("%s returned %s", url, resp.Status)
			if resp.StatusCode < 500 {
				return lastErr
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for elasticsearch: %w", ctx.Err())
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
	return lastErr
}
