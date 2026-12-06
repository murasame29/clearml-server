package webserver

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"index.html":       "<html>app</html>",
		"favicon.ico":      "ico",
		"static/js/app.js": "js",
		".env":             "secret",
	}
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h, err := NewHandler(root, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return h
}

func TestServe(t *testing.T) {
	h := newTestHandler(t)
	tests := []struct {
		name, method, path string
		code               int
		body, cache        string
	}{
		{"index", "GET", "/", 200, "<html>app</html>", "no-cache"},
		{"spa fallback", "GET", "/projects/123/experiments", 200, "<html>app</html>", "no-cache"},
		{"hashed asset", "GET", "/static/js/app.js", 200, "js", immutableCache},
		{"root file", "GET", "/favicon.ico", 200, "ico", "no-cache"},
		{"missing asset", "GET", "/static/js/missing.js", 404, "", ""},
		{"dotfile", "GET", "/.env", 404, "", ""},
		{"traversal", "GET", "/../../etc/passwd", 200, "<html>app</html>", "no-cache"},
		{"method", "POST", "/", 405, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.code {
				t.Fatalf("status = %d, want %d", rec.Code, tt.code)
			}
			if tt.body != "" && rec.Body.String() != tt.body {
				t.Errorf("body = %q", rec.Body.String())
			}
			if tt.cache != "" && rec.Header().Get("Cache-Control") != tt.cache {
				t.Errorf("cache = %q", rec.Header().Get("Cache-Control"))
			}
			if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") == "" {
				t.Errorf("missing security headers: %v", rec.Header())
			}
		})
	}
}

func TestNewHandlerMissingRoot(t *testing.T) {
	if _, err := NewHandler(filepath.Join(t.TempDir(), "nope"), nil); err == nil {
		t.Fatal("expected error")
	}
}
