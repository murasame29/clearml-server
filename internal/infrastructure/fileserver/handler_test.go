package fileserver

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
)

func newTestHandler(t *testing.T, mutate func(*app.Settings), auth *app.Authenticator) (http.Handler, string) {
	t.Helper()
	root := t.TempDir()
	s := app.Settings{Root: root, CacheTimeoutSec: 300, AllowBatchDelete: true, ServerHeader: "clearml", CORSOrigins: []string{"*"}}
	if auth != nil {
		s.Auth.Enabled = true
	}
	if mutate != nil {
		mutate(&s)
	}
	return NewHandler(&Handler{Settings: s, Auth: auth, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}), root
}

func do(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func multipartBody(t *testing.T, files map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, content := range files {
		fw, err := mw.CreateFormFile(name, "ignored.bin")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(content))
	}
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestPingAndServerHeader(t *testing.T) {
	h, _ := newTestHandler(t, nil, nil)
	rec := do(h, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 200 || rec.Body.String() != "OK" || rec.Header().Get("Server") != "clearml" {
		t.Fatalf("got %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Server"))
	}
	if rec := do(h, httptest.NewRequest(http.MethodPut, "/", nil)); rec.Code != 405 {
		t.Errorf("PUT / = %d", rec.Code)
	}
}

func TestContentEncodingRejected(t *testing.T) {
	h, _ := newTestHandler(t, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Content-Encoding", "gzip")
	rec := do(h, req)
	if rec.Code != 415 || rec.Body.String() != "Content encoding is not supported (gzip)" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestUploadDownloadDelete(t *testing.T) {
	h, root := newTestHandler(t, nil, nil)

	body, ct := multipartBody(t, map[string]string{"/proj/a/file.txt": "hello"})
	req := httptest.NewRequest(http.MethodPost, "/", body)
	req.Header.Set("Content-Type", ct)
	rec := do(h, req)
	if rec.Code != 200 || rec.Body.String() != `["proj/a/file.txt"]` {
		t.Fatalf("upload = %d %q", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(filepath.Join(root, "proj/a/file.txt")); string(b) != "hello" {
		t.Fatalf("stored %q", b)
	}

	rec = do(h, httptest.NewRequest(http.MethodGet, "/proj/a/file.txt?download", nil))
	if rec.Code != 200 || rec.Body.String() != "hello" {
		t.Fatalf("download = %d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Disposition"); got != "attachment; filename=file.txt" {
		t.Errorf("disposition %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=300" {
		t.Errorf("cache-control %q", got)
	}
	etag := rec.Header().Get("ETag")
	req = httptest.NewRequest(http.MethodGet, "/proj/a/file.txt", nil)
	req.Header.Set("If-None-Match", etag)
	if rec = do(h, req); rec.Code != 304 {
		t.Errorf("conditional = %d", rec.Code)
	}

	if rec = do(h, httptest.NewRequest(http.MethodGet, "/proj/missing", nil)); rec.Code != 404 {
		t.Errorf("missing = %d", rec.Code)
	}
	if rec = do(h, httptest.NewRequest(http.MethodGet, "/proj/a", nil)); rec.Code != 404 {
		t.Errorf("dir = %d", rec.Code)
	}

	rec = do(h, httptest.NewRequest(http.MethodDelete, "/proj/a/file.txt", nil))
	if rec.Code != 200 || rec.Body.String() != `"proj/a/file.txt"` {
		t.Fatalf("delete = %d %q", rec.Code, rec.Body.String())
	}
	rec = do(h, httptest.NewRequest(http.MethodDelete, "/proj/a/file.txt", nil))
	if rec.Code != 404 || rec.Body.String() != "File proj/a/file.txt not found" {
		t.Errorf("delete again = %d %q", rec.Code, rec.Body.String())
	}
}

func TestPathTraversal(t *testing.T) {
	h, root := newTestHandler(t, nil, nil)
	if err := os.WriteFile(filepath.Join(filepath.Dir(root), "secret.txt"), []byte("s"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		req := httptest.NewRequest(method, "/x", nil)
		req.URL.Path = "/../secret.txt"
		if rec := do(h, req); rec.Code != 404 {
			t.Errorf("%s traversal = %d", method, rec.Code)
		}
	}

	body, ct := multipartBody(t, map[string]string{"../evil.txt": "x"})
	req := httptest.NewRequest(http.MethodPost, "/", body)
	req.Header.Set("Content-Type", ct)
	if rec := do(h, req); rec.Code != 404 {
		t.Errorf("upload traversal = %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "evil.txt")); !os.IsNotExist(err) {
		t.Error("file written outside root")
	}
}

func TestUploadLimit(t *testing.T) {
	h, _ := newTestHandler(t, func(s *app.Settings) { s.MaxUploadBytes = 100 }, nil)
	body, ct := multipartBody(t, map[string]string{"big": strings.Repeat("x", 1000)})
	req := httptest.NewRequest(http.MethodPost, "/", body)
	req.Header.Set("Content-Type", ct)
	if rec := do(h, req); rec.Code != 413 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestBatchDelete(t *testing.T) {
	h, root := newTestHandler(t, nil, nil)
	if err := os.MkdirAll(filepath.Join(root, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "d", "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	post := func(h http.Handler, body string) *httptest.ResponseRecorder {
		return do(h, httptest.NewRequest(http.MethodPost, "/delete_many", strings.NewReader(body)))
	}

	rec := post(h, `{"files": ["d", "nope"]}`)
	want := `{"deleted": {"d": "d"}, "errors": {"Not found": ["nope"]}}`
	if rec.Code != 200 || rec.Body.String() != want {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if rec := post(h, `{}`); rec.Code != 400 || rec.Body.String() != "Json payload is missing" {
		t.Errorf("empty = %d %q", rec.Code, rec.Body.String())
	}
	if rec := post(h, `{"files": []}`); rec.Code != 400 || rec.Body.String() != "files are missing" {
		t.Errorf("no files = %d %q", rec.Code, rec.Body.String())
	}
	if rec := post(h, `nope`); rec.Code != 400 {
		t.Errorf("bad json = %d", rec.Code)
	}

	disabled, _ := newTestHandler(t, func(s *app.Settings) { s.AllowBatchDelete = false }, nil)
	if rec := post(disabled, `{"files": ["d"]}`); rec.Code != 405 {
		t.Errorf("disabled = %d", rec.Code)
	}
}

func TestNoBrowserCaching(t *testing.T) {
	h, root := newTestHandler(t, func(s *app.Settings) { s.DisableBrowserCaching = true }, nil)
	_ = os.WriteFile(filepath.Join(root, "f"), []byte("x"), 0o644)
	rec := do(h, httptest.NewRequest(http.MethodGet, "/f", nil))
	if rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("Pragma") != "no-cache" || rec.Header().Get("Expires") != "0" {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestCORS(t *testing.T) {
	h, _ := newTestHandler(t, nil, nil)
	req := httptest.NewRequest(http.MethodOptions, "/f", nil)
	req.Header.Set("Origin", "http://example.com")
	req.Header.Set("Access-Control-Request-Method", "DELETE")
	rec := do(h, req)
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(rec.Header().Get("Access-Control-Allow-Methods"), "DELETE") {
		t.Fatalf("preflight = %d %v", rec.Code, rec.Header())
	}
}

func TestGzip(t *testing.T) {
	h, root := newTestHandler(t, func(s *app.Settings) { s.Compress = true }, nil)
	content := strings.Repeat(`{"a": 1}`, 200)
	_ = os.WriteFile(filepath.Join(root, "data.json"), []byte(content), 0o644)
	req := httptest.NewRequest(http.MethodGet, "/data.json", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := do(h, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("headers = %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(zr); string(b) != content {
		t.Error("body mismatch")
	}
}

type fakeValidator struct {
	calls int
	err   error
}

func (f *fakeValidator) ValidateToken(context.Context, string) (app.TokenInfo, error) {
	f.calls++
	return app.TokenInfo{Company: "c"}, f.err
}

type memCache map[string]string

func (m memCache) Get(_ context.Context, k string) (string, bool, error) {
	v, ok := m[k]
	return v, ok, nil
}
func (m memCache) Set(_ context.Context, k, v string, _ time.Duration) error {
	m[k] = v
	return nil
}

func TestAuth(t *testing.T) {
	val := &fakeValidator{}
	cache := memCache{}
	auth := &app.Authenticator{Validator: val, Cache: cache, CookieNames: []string{"clearml_token_basic"}, CacheTTL: time.Minute}
	h, root := newTestHandler(t, nil, auth)
	_ = os.MkdirAll(filepath.Join(root, "c"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "c", "f"), []byte("x"), 0o644)

	if rec := do(h, httptest.NewRequest(http.MethodGet, "/", nil)); rec.Code != 200 {
		t.Errorf("anonymous ping = %d", rec.Code)
	}
	if rec := do(h, httptest.NewRequest(http.MethodGet, "/f", nil)); rec.Code != 401 {
		t.Errorf("no token = %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/f", nil)
	req.Header.Set("Authorization", "Basic abc")
	if rec := do(h, req); rec.Code != 401 || rec.Body.String() != "Only bearer token authorization is supported" {
		t.Errorf("basic = %d %q", rec.Code, rec.Body.String())
	}

	for range 2 {
		req = httptest.NewRequest(http.MethodGet, "/f", nil)
		req.AddCookie(&http.Cookie{Name: "clearml_token_basic", Value: "tok"})
		if rec := do(h, req); rec.Code != 200 {
			t.Fatalf("cookie auth = %d", rec.Code)
		}
	}
	if val.calls != 1 {
		t.Errorf("validator calls = %d, want 1 (cached)", val.calls)
	}

	val.err = &app.AuthError{Status: 401, Message: "bad token"}
	req = httptest.NewRequest(http.MethodDelete, "/f", nil)
	req.Header.Set("Authorization", "Bearer other")
	if rec := do(h, req); rec.Code != 401 || rec.Body.String() != "bad token" {
		t.Errorf("invalid = %d %q", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "c", "f")); err != nil {
		t.Error("file deleted despite failed auth")
	}
}

func TestAPIValidator(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/auth.validate_token" || u != "k" || p != "s" || !strings.Contains(string(b), `"tok"`) {
			w.WriteHeader(400)
			return
		}
		_, _ = io.WriteString(w, `{"data": {"valid": true, "company": "acme", "user": "bob"}}`)
	}))
	defer api.Close()
	v := &APIValidator{Host: api.URL, UserKey: "k", UserSecret: "s"}
	info, err := v.ValidateToken(context.Background(), "tok")
	if err != nil || info.Company != "acme" || info.User == nil || *info.User != "bob" {
		t.Fatalf("got %+v, %v", info, err)
	}
}

func TestUploadOverLimitKeepsExistingFile(t *testing.T) {
	h, root := newTestHandler(t, func(s *app.Settings) { s.MaxUploadBytes = 100 }, nil)
	target := filepath.Join(root, "keep")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	body, ct := multipartBody(t, map[string]string{"keep": strings.Repeat("x", 1000)})
	req := httptest.NewRequest(http.MethodPost, "/", body)
	req.ContentLength = -1
	req.Header.Set("Content-Type", ct)
	if rec := do(h, req); rec.Code != 413 {
		t.Fatalf("got %d", rec.Code)
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Fatalf("existing file = %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(root, ".upload-*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
