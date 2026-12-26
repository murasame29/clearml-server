package asyncjob

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	fsapp "github.com/clearml/clearml-server/internal/application/fileserver"
)

type memRepo struct {
	mu      sync.Mutex
	urls    map[string]*URL
	reasons map[string]string
}

func newMemRepo(urls ...URL) *memRepo {
	r := &memRepo{urls: map[string]*URL{}, reasons: map[string]string{}}
	for _, u := range urls {
		r.urls[u.ID] = &u
	}
	return r
}

func (r *memRepo) eligible(q Query) []URL {
	var res []URL
	for _, u := range r.urls {
		if u.Status == StatusFailed || u.RetryCount >= q.MaxRetries {
			continue
		}
		if u.LastFailureTime != nil && !u.LastFailureTime.Before(q.Now.Add(-q.RetryTimeout)) {
			continue
		}
		if q.StorageType != "" {
			if u.StorageType != q.StorageType || u.Company != q.Company {
				continue
			}
		} else if !slices.Contains(q.StorageTypes, u.StorageType) {
			continue
		}
		res = append(res, *u)
	}
	return res
}

func (r *memRepo) Next(_ context.Context, q Query) (*URL, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.eligible(q)
	if len(list) == 0 {
		return nil, nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].RetryCount < list[j].RetryCount })
	return &list[0], nil
}

func (r *memRepo) List(_ context.Context, q Query, limit int) ([]URL, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.eligible(q)
	sort.Slice(list, func(i, j int) bool { return list[i].URL < list[j].URL })
	return list[:min(limit, len(list))], nil
}

func (r *memRepo) MarkRetryFailed(_ context.Context, ids []string, reason string, maxRetries int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for _, id := range ids {
		u := r.urls[id]
		u.RetryCount++
		u.LastFailureTime = &now
		r.reasons[id] = reason
		if u.RetryCount >= maxRetries {
			u.Status = StatusFailed
		}
	}
	return nil
}

func (r *memRepo) MarkFailed(_ context.Context, ids []string, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for _, id := range ids {
		r.urls[id].Status = StatusFailed
		r.urls[id].LastFailureTime = &now
		r.reasons[id] = reason
	}
	return nil
}

func (r *memRepo) Delete(_ context.Context, ids []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		delete(r.urls, id)
	}
	return nil
}

type staticToken struct{}

func (staticToken) Token(context.Context, time.Duration) (string, error) { return "tok", nil }

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newFileserver(t *testing.T, handler func(files []string) map[string]any) (*httptest.Server, *[][]string) {
	t.Helper()
	var calls [][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet {
			return
		}
		var body struct{ Files []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, body.Files)
		_ = json.NewEncoder(w).Encode(handler(body.Files))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestFileserverResolve(t *testing.T) {
	s := NewFileserverStorage(FileserverConfig{
		Host:        "http://fs:8081/",
		URLPrefixes: []string{"https://files.example.com/", "/data/", "https://other.example.com/base"},
	}, staticToken{})

	tests := []struct {
		name, url, want string
		ok              bool
	}{
		{"empty", "", "", false},
		{"matching host", "https://files.example.com/a/b.txt", "/a/b.txt", true},
		{"internal host fallback", "http://fs:8081/x/y", "/x/y", true},
		{"path-only prefix matches any host", "http://anything/data/a.bin", "/a.bin", true},
		{"prefix with path", "https://other.example.com/base/dir/f", "/dir/f", true},
		{"unknown host without prefix", "s3://bucket/key", "", false},
		{"encoded path kept", "https://files.example.com/a%20b/c", "/a%20b/c", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := s.resolve(tc.url)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("resolve(%q) = (%q, %v), want (%q, %v)", tc.url, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestDeleteURLsDecisions(t *testing.T) {
	srv, calls := newFileserver(t, func(files []string) map[string]any {
		deleted := map[string]any{}
		errs := map[string][]string{}
		for _, f := range files {
			switch f {
			case "c/ok/1", "c/dup/file":
				deleted[f] = map[string]any{}
			case "c/missing/1":
				errs["Not found"] = append(errs["Not found"], f)
			}
			// "silent/1" is neither deleted nor reported.
		}
		return map[string]any{"deleted": deleted, "errors": errs}
	})
	storage := NewFileserverStorage(FileserverConfig{Host: srv.URL, URLPrefixes: []string{"https://files.example.com/"}, HTTPClient: srv.Client()}, staticToken{})

	mk := func(id, u string) URL { return URL{ID: id, Company: "c", StorageType: StorageFileserver, URL: u} }
	repo := newMemRepo(
		mk("ok", "https://files.example.com/ok/1"),
		mk("dup1", "https://files.example.com/dup/file"),
		mk("dup2", srv.URL+"/dup/file"),
		mk("missing", "https://files.example.com/missing/1"),
		mk("silent", "https://files.example.com/silent/1"),
		mk("foreign", "https://elsewhere.example.com/x"),
		mk("emptypath", "https://files.example.com/"),
		mk("escape", "https://files.example.com/a/../../other/x"),
		mk("escape2", "https://files.example.com/%2e%2e/other/x"),
	)
	d := &Deleter{Repo: repo, Logger: discardLogger(), MaxRetries: 3}
	q := Query{Now: time.Now(), MaxRetries: 3, RetryTimeout: time.Minute, Company: "c", StorageType: StorageFileserver}
	if err := d.DeleteURLs(context.Background(), q, storage); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"ok", "dup1", "dup2"} {
		if _, ok := repo.urls[id]; ok {
			t.Errorf("%s should be deleted", id)
		}
	}
	for id, wantReason := range map[string]string{"missing": "Not found", "silent": "Not succeeded"} {
		u := repo.urls[id]
		if u == nil || u.RetryCount != 1 || u.Status == StatusFailed || repo.reasons[id] != wantReason {
			t.Errorf("%s: want one retry with %q, got %+v / %q", id, wantReason, u, repo.reasons[id])
		}
	}
	if repo.urls["foreign"].Status != StatusFailed {
		t.Error("url outside fileserver prefixes must be failed immediately")
	}
	if repo.urls["emptypath"].Status != StatusFailed || repo.reasons["emptypath"] != "Empty path" {
		t.Errorf("empty path must fail immediately, got %+v reason %q", repo.urls["emptypath"], repo.reasons["emptypath"])
	}
	for _, id := range []string{"escape", "escape2"} {
		if repo.urls[id].Status != StatusFailed {
			t.Errorf("%s: path leaving the company folder must fail immediately", id)
		}
	}
	if len(*calls) != 1 || len((*calls)[0]) != 5 {
		t.Errorf("want one delete_many call with 5 paths, got %v", *calls)
	}
}

func TestDeleteURLsRetryLimit(t *testing.T) {
	srv, _ := newFileserver(t, func(files []string) map[string]any {
		return map[string]any{"deleted": map[string]any{}, "errors": map[string][]string{"Not found": files}}
	})
	storage := NewFileserverStorage(FileserverConfig{Host: srv.URL, HTTPClient: srv.Client()}, staticToken{})
	repo := newMemRepo(URL{ID: "a", Company: "c", StorageType: StorageFileserver, URL: srv.URL + "/a", RetryCount: 2})
	d := &Deleter{Repo: repo, Logger: discardLogger(), MaxRetries: 3}
	q := Query{Now: time.Now(), MaxRetries: 3, RetryTimeout: time.Minute, Company: "c", StorageType: StorageFileserver}
	if err := d.DeleteURLs(context.Background(), q, storage); err != nil {
		t.Fatal(err)
	}
	if u := repo.urls["a"]; u.RetryCount != 3 || u.Status != StatusFailed {
		t.Fatalf("url must be failed after reaching max retries, got %+v", u)
	}
}

func TestDeleteURLsServerErrorRetries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	storage := NewFileserverStorage(FileserverConfig{Host: srv.URL, HTTPClient: srv.Client()}, staticToken{})
	repo := newMemRepo(URL{ID: "a", Company: "c", StorageType: StorageFileserver, URL: srv.URL + "/a"})
	d := &Deleter{Repo: repo, Logger: discardLogger(), MaxRetries: 3}
	q := Query{Now: time.Now(), MaxRetries: 3, RetryTimeout: time.Minute, Company: "c", StorageType: StorageFileserver}
	if err := d.DeleteURLs(context.Background(), q, storage); err != nil {
		t.Fatal(err)
	}
	if u := repo.urls["a"]; u == nil || u.RetryCount != 1 || u.Status == StatusFailed {
		t.Fatalf("server error must count as a retry, got %+v", u)
	}
}

func TestRunnerSkipsRecentFailuresAndStopsOnCancel(t *testing.T) {
	srv, calls := newFileserver(t, func(files []string) map[string]any {
		d := map[string]any{}
		for _, f := range files {
			d[f] = map[string]any{}
		}
		return map[string]any{"deleted": d}
	})
	recent := time.Now()
	repo := newMemRepo(
		URL{ID: "a", Company: "c", StorageType: StorageFileserver, URL: srv.URL + "/a"},
		URL{ID: "recent", Company: "c", StorageType: StorageFileserver, URL: srv.URL + "/r", LastFailureTime: &recent},
		URL{ID: "s3", Company: "c", StorageType: "s3", URL: "s3://b/k"},
	)
	r := &Runner{
		Repo: repo, Logger: discardLogger(), MaxRetries: 3, RetryTimeout: time.Hour, IdleSleep: time.Millisecond,
		Storages: map[string]func(string) (Storage, error){
			StorageFileserver: func(string) (Storage, error) {
				return NewFileserverStorage(FileserverConfig{Host: srv.URL, HTTPClient: srv.Client()}, staticToken{}), nil
			},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- r.Run(ctx) }()
	deadline := time.After(5 * time.Second)
	for {
		repo.mu.Lock()
		_, exists := repo.urls["a"]
		repo.mu.Unlock()
		if !exists {
			break
		}
		select {
		case <-deadline:
			t.Fatal("url was not deleted in time")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not stop after cancel")
	}
	if repo.urls["recent"] == nil || repo.urls["s3"] == nil {
		t.Fatal("recently failed and unsupported-storage urls must stay untouched")
	}
	if len(*calls) != 1 {
		t.Fatalf("want a single delete call, got %v", *calls)
	}
}

func TestFileserverClientPathFlatWhenAuthDisabled(t *testing.T) {
	flat := &fileserverClient{flat: true}
	if got, err := flat.Path(URL{Company: "c", URL: "/a/b"}); err != nil || got != "a/b" {
		t.Fatalf("flat path = %q, %v", got, err)
	}
	if _, err := flat.Path(URL{Company: "c", URL: "/a/../b"}); err == nil {
		t.Fatal("flat path must still reject parent segments")
	}
	scoped := &fileserverClient{}
	if got, _ := scoped.Path(URL{Company: "c", URL: "/a/b"}); got != "c/a/b" {
		t.Fatalf("scoped path = %q", got)
	}
}

func TestFileserverClientSendsInternalHeaders(t *testing.T) {
	var secret, mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret, mode = r.Header.Get(fsapp.HeaderInternalSecret), r.Header.Get(fsapp.HeaderAuthMode)
		_, _ = w.Write([]byte(`{"deleted":{},"errors":{}}`))
	}))
	defer srv.Close()
	for _, flat := range []bool{false, true} {
		c := &fileserverClient{http: srv.Client(), timeout: time.Second, deleteURL: srv.URL, flat: flat, secret: "s3"}
		if _, _, err := c.DeleteMany(context.Background(), []string{"a"}); err != nil {
			t.Fatal(err)
		}
		if secret != "s3" || mode != strconv.FormatBool(!flat) {
			t.Fatalf("flat=%v headers secret=%q mode=%q", flat, secret, mode)
		}
	}
}
