package asyncjob

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	fsapp "github.com/clearml/clearml-server/internal/application/fileserver"
)

// TokenSource issues bearer tokens for the fileserver.
type TokenSource interface {
	Token(ctx context.Context, expiration time.Duration) (string, error)
}

// FileserverConfig mirrors services.async_urls_delete.fileserver settings.
type FileserverConfig struct {
	Host            string
	URLPrefixes     []string
	Timeout         time.Duration
	TokenExpiration time.Duration
	HTTPClient      *http.Client
	// FlatPaths matches a fileserver with auth disabled, which stores files without a company folder.
	FlatPaths bool
	// InternalSecret is the shared secret that authorizes cross-company deletes.
	InternalSecret string
}

type urlPrefix struct{ host, path string }

// FileserverStorage deletes files through the fileserver delete_many endpoint.
type FileserverStorage struct {
	cfg      FileserverConfig
	host     string
	prefixes []urlPrefix
	tokens   TokenSource
}

func NewFileserverStorage(cfg FileserverConfig, tokens TokenSource) *FileserverStorage {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 300 * time.Second
	}
	if cfg.TokenExpiration <= 0 {
		cfg.TokenExpiration = 600 * time.Second
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{}
	}
	host := strings.TrimRight(cfg.Host, "/")
	prefixes := make([]urlPrefix, 0, len(cfg.URLPrefixes)+1)
	found := false
	for _, p := range cfg.URLPrefixes {
		pp := parsePrefix(p)
		prefixes = append(prefixes, pp)
		if pp.host == host {
			found = true
		}
	}
	if !found {
		prefixes = append(prefixes, urlPrefix{host: host})
	}
	return &FileserverStorage{cfg: cfg, host: host, prefixes: prefixes, tokens: tokens}
}

func parsePrefix(prefix string) urlPrefix {
	u, err := url.Parse(prefix)
	if err != nil {
		return urlPrefix{}
	}
	var host string
	if u.Scheme != "" {
		host = u.Scheme + "://" + u.Host
	}
	return urlPrefix{host: host, path: strings.TrimRight(u.EscapedPath(), "/")}
}

func (s *FileserverStorage) Name() string { return "Fileserver" }

// resolve returns the fileserver-relative path and whether the URL belongs to the fileserver.
func (s *FileserverStorage) resolve(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	var urlHost string
	if u.Scheme != "" {
		urlHost = u.Scheme + "://" + u.Host
	}
	path := u.EscapedPath()
	for _, p := range s.prefixes {
		if p.host != "" && urlHost != p.host {
			continue
		}
		if p.path != "" && !strings.HasPrefix(path, p.path+"/") {
			continue
		}
		return path[len(p.path):], true
	}
	return "", false
}

// GroupURLs rewrites matching URLs to fileserver-relative paths. Others go to the empty base.
func (s *FileserverStorage) GroupURLs(urls []URL) []Group {
	var valid, invalid []URL
	for _, u := range urls {
		if rel, ok := s.resolve(u.URL); ok {
			u.URL = rel
			valid = append(valid, u)
		} else {
			invalid = append(invalid, u)
		}
	}
	var groups []Group
	if len(invalid) > 0 {
		groups = append(groups, Group{URLs: invalid})
	}
	if len(valid) > 0 {
		groups = append(groups, Group{Base: s.host, URLs: valid})
	}
	return groups
}

func (s *FileserverStorage) NewClient(ctx context.Context, base string, _ []URL) (Client, error) {
	if base == "" {
		return nil, errors.New("fileserver host not configured")
	}
	token, err := s.tokens.Token(ctx, s.cfg.TokenExpiration)
	if err != nil {
		return nil, err
	}
	c := &fileserverClient{http: s.cfg.HTTPClient, token: token, timeout: s.cfg.Timeout, deleteURL: base + "/delete_many", flat: s.cfg.FlatPaths, secret: s.cfg.InternalSecret}
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("fileserver check failed: %s", resp.Status)
	}
	return c, nil
}

type fileserverClient struct {
	http      *http.Client
	token     string
	timeout   time.Duration
	deleteURL string
	flat      bool
	secret    string
}

func (c *fileserverClient) ChunkSize() int { return 10000 }

// Path pins the URL to its owner's fileserver directory: "<company>/<path>".
func (c *fileserverClient) Path(u URL) (string, error) {
	path := strings.Trim(u.URL, "/")
	if path == "" {
		return "", errors.New("Empty path")
	}
	if decoded, err := url.PathUnescape(path); err != nil || slices.Contains(strings.Split(decoded, "/"), "..") {
		return "", errors.New("Path escapes the company folder")
	}
	if c.flat {
		return path, nil
	}
	if !validCompanyID(u.Company) {
		return "", errors.New("Invalid company")
	}
	return u.Company + "/" + path, nil
}

func validCompanyID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func (c *fileserverClient) DeleteMany(ctx context.Context, paths []string) ([]string, map[string][]string, error) {
	body, err := json.Marshal(map[string][]string{"files": paths})
	if err != nil {
		return nil, nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.deleteURL, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(fsapp.HeaderInternalSecret, c.secret)
	req.Header.Set(fsapp.HeaderAuthMode, strconv.FormatBool(!c.flat))
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, nil, fmt.Errorf("fileserver delete_many failed: %s", resp.Status)
	}
	var data struct {
		Deleted map[string]json.RawMessage `json:"deleted"`
		Errors  map[string][]string        `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, nil, fmt.Errorf("decode delete_many response: %w", err)
	}
	deleted := make([]string, 0, len(data.Deleted))
	for p := range data.Deleted {
		deleted = append(deleted, p)
	}
	return deleted, data.Errors, nil
}
