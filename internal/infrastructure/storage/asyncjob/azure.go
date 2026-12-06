package asyncjob

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	app "github.com/clearml/clearml-server/internal/application/asyncjob"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

type azureResolved struct {
	base       string
	account    string
	accountURL string
	container  string
	key        string
	blob       string
}

// AzureStorage deletes blobs from Azure Blob Storage.
type AzureStorage struct {
	settings *port.AzureSettings
}

func NewAzureStorage(settings *port.AzureSettings) *AzureStorage {
	if settings == nil {
		settings = &port.AzureSettings{}
	}
	return &AzureStorage{settings: settings}
}

func (s *AzureStorage) Name() string { return "Azure" }

func (s *AzureStorage) GroupURLs(urls []app.URL) []app.Group {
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

func (s *AzureStorage) NewClient(_ context.Context, base string, urls []app.URL) (app.Client, error) {
	if base == "" {
		return nil, fmt.Errorf("Azure container is not configured")
	}
	var resolved azureResolved
	var ok bool
	if len(urls) > 0 {
		resolved, ok = s.resolve(urls[0].URL)
	}
	if !ok {
		return nil, fmt.Errorf("invalid Azure configuration for %s", base)
	}
	accountURL := resolved.accountURL
	if resolved.key == "" {
		return nil, fmt.Errorf("missing account key for Azure account: %s", resolved.account)
	}
	credential, err := azblob.NewSharedKeyCredential(resolved.account, resolved.key)
	if err != nil {
		return nil, fmt.Errorf("new client: new shared key credential: %w", err)
	}
	client, err := azblob.NewClientWithSharedKeyCredential(accountURL, credential, nil)
	if err != nil {
		return nil, fmt.Errorf("new client: new client with shared key credential: %w", err)
	}
	return &azureClient{client: client, container: resolved.container}, nil
}

func (s *AzureStorage) resolve(raw string) (azureResolved, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "azure" || parsed.Host == "" {
		return azureResolved{}, false
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	container := ""
	if len(segments) > 0 {
		container = segments[0]
	}
	blob := strings.Join(segments[1:], "/")
	host := parsed.Host
	account, _, _ := strings.Cut(host, ".")
	key := ""
	for _, candidate := range s.settings.Containers {
		if candidate.AccountName != "" && candidate.AccountName != account {
			continue
		}
		if candidate.ContainerName != "" && candidate.ContainerName != container {
			continue
		}
		if candidate.AccountName != "" {
			account = candidate.AccountName
		}
		if candidate.ContainerName != "" {
			container = candidate.ContainerName
		}
		key = candidate.AccountKey
		break
	}
	if account == "" || container == "" {
		return azureResolved{}, false
	}
	accountURL := "https://" + host + "/"
	if !strings.Contains(host, ".") {
		accountURL = "https://" + account + ".blob.core.windows.net/"
	}
	return azureResolved{
		base:       "azure://" + account + "/" + container,
		account:    account,
		accountURL: accountURL,
		container:  container,
		key:        key,
		blob:       blob,
	}, true
}

type azureClient struct {
	client    *azblob.Client
	container string
}

func (c *azureClient) ChunkSize() int { return 256 }

func (c *azureClient) Path(u app.URL) (string, error) {
	parsed, err := url.Parse(u.URL)
	if err != nil {
		return "", fmt.Errorf("path: parse: %w", err)
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) <= 1 {
		return "", fmt.Errorf("no path found following container name")
	}
	return strings.Join(segments[1:], "/"), nil
}

func (c *azureClient) DeleteMany(ctx context.Context, paths []string) ([]string, map[string][]string, error) {
	var deleted []string
	failed := map[string][]string{}
	for _, path := range paths {
		_, err := c.client.DeleteBlob(ctx, c.container, path, nil)
		if err != nil {
			failed[err.Error()] = append(failed[err.Error()], path)
			continue
		}
		deleted = append(deleted, path)
	}
	return deleted, failed, nil
}
