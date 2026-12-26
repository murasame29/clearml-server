package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMutatesState(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"tasks.delete": true, "tasks.delete_many": true, "tasks.reset": true, "tasks.enqueue": true,
		"auth.revoke_credentials": true, "tasks.get_all": false, "projects.get_all_ex": false,
		"debug.ping": false, "tasks.ping": true, "events.scalar_metrics_iter_histogram": false,
		"auth.login": false,
	}
	for name, want := range cases {
		if got := mutatesState(name); got != want {
			t.Errorf("mutatesState(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestServer_RejectsOversizedAnonymousBody(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)
	body := `{"source":"` + strings.Repeat("a", 2<<20) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/debug.ping", strings.NewReader(body))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusRequestEntityTooLarge)
	}
}
