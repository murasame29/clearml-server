package fileserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActiveContentIsForcedToDownload(t *testing.T) {
	h, root := newTestHandler(t, nil, nil)
	if err := os.WriteFile(filepath.Join(root, "x.html"), []byte("<script>1</script>"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := do(h, httptest.NewRequest(http.MethodGet, "/x.html", nil))
	if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") {
		t.Errorf("disposition = %q", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("content-type = %q", got)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("missing hardening headers: %v", rec.Header())
	}
}

func TestZeroUploadLimitStillBounded(t *testing.T) {
	h, _ := newTestHandler(t, nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(""))
	req.ContentLength = defaultMaxUploadBytes + 1
	if rec := do(h, req); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d", rec.Code)
	}
}
