package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/application/debug"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/model"
)

func TestServer_DebugPing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path string
		body string
	}{
		{name: "暗黙の最新バージョン", path: "/debug.ping", body: `{"source":"test"}`},
		{name: "明示バージョン", path: "/v2.9/debug.ping", body: `{"value":1}`},
		{name: "旧バージョン", path: "/v1.0/debug.ping", body: `{}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			server := newTestServer(t)
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			recorder := httptest.NewRecorder()

			server.ServeHTTP(recorder, req)

			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
			}
			var response map[string]any
			if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			data := response["data"].(map[string]any)
			if data["msg"] != "ClearML server" {
				t.Errorf("msg = %v", data["msg"])
			}
			meta := response["meta"].(map[string]any)
			if int(meta["result_code"].(float64)) != http.StatusOK {
				t.Errorf("result_code = %v", meta["result_code"])
			}
		})
	}
}

func TestServer_UnknownEndpoint(t *testing.T) {
	t.Parallel()

	server := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/tasks.does_not_exist", strings.NewReader(`{}`))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cfg := config.Config{
		APIServer: config.APIServer{
			MaxVersion:  "2.35",
			CORSOrigins: "*",
		},
	}
	deps := model.Dependencies{
		Config: cfg,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	reg := registry.New()
	if err := debug.Register(reg, deps); err != nil {
		t.Fatalf("register debug endpoint: %v", err)
	}
	server, err := NewServer(reg, deps)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	return server
}
func TestServer_FormValuesAndQuery(t *testing.T) {
	t.Parallel()

	server := newTestServer(t)
	req := httptest.NewRequest(
		http.MethodPost,
		"/debug.ping?flag=true&ratio=1.5&negative=-1",
		strings.NewReader("name=form&count=2"),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	var response map[string]any
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	data := response["data"].(map[string]any)
	if data["name"] != "form" || data["count"] != float64(2) {
		t.Errorf("form values = %#v", data)
	}
	if data["flag"] != true || data["ratio"] != 1.5 {
		t.Errorf("query values = %#v", data)
	}
	if data["negative"] != "-1" {
		t.Errorf("negative = %#v, want string for Python compatibility", data["negative"])
	}
}

func TestServer_NullJSONBody(t *testing.T) {
	t.Parallel()

	server := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/debug.ping", strings.NewReader("null"))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}
