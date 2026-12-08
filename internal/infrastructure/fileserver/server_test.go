package fileserver

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
)

func TestBuildCachesValidatedTokensInMemory(t *testing.T) {
	var validations atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		validations.Add(1)
		_, _ = w.Write([]byte(`{"data":{"valid":true,"company":"c","user":"u"}}`))
	}))
	defer api.Close()
	s := app.Settings{Root: t.TempDir(), Auth: app.AuthSettings{
		Enabled: true, APIServer: api.URL, TokensCacheSec: 60, CookieNames: []string{"clearml_token_basic"},
	}}
	handler := Build(s, nil)

	for range 3 {
		req := httptest.NewRequest(http.MethodGet, "/missing.txt", nil)
		req.Header.Set("Authorization", "Bearer t")
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	if got := validations.Load(); got != 1 {
		t.Fatalf("token validated %d times, want 1", got)
	}
}
