package httpx

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/model"
)

func TestHandle(t *testing.T) {
	tests := []struct {
		name    string
		fn      Func
		code    int
		subcode int
		data    any
	}{
		{"nil data becomes empty object", func(context.Context, *model.Request) (any, error) { return nil, nil }, 200, 0, map[string]any{}},
		{"data", func(context.Context, *model.Request) (any, error) { return map[string]any{"a": 1}, nil }, 200, 0, map[string]any{"a": 1}},
		{"api error", func(context.Context, *model.Request) (any, error) { return nil, apierr.InvalidWorkerID("worker", "w") }, 400, 1001, nil},
		{"plain error", func(context.Context, *model.Request) (any, error) { return nil, errors.New("boom") }, 500, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := Handle(tt.fn)(context.Background(), &model.Request{})
			if resp.Code != tt.code || resp.Subcode != tt.subcode {
				t.Fatalf("got (%d,%d)", resp.Code, resp.Subcode)
			}
			if tt.data != nil {
				if m, ok := resp.Data.(map[string]any); !ok || len(m) != len(tt.data.(map[string]any)) {
					t.Fatalf("data %v", resp.Data)
				}
			}
		})
	}
}

func TestDecode(t *testing.T) {
	type payload struct {
		Name  string   `json:"name"`
		Count int      `json:"count"`
		Tags  []string `json:"tags"`
	}
	var ok payload
	if err := Decode(&model.Request{Data: map[string]any{"name": "n", "count": 3, "tags": []any{"a"}, "extra": true}}, &ok); err != nil {
		t.Fatal(err)
	}
	if ok.Name != "n" || ok.Count != 3 || len(ok.Tags) != 1 {
		t.Fatalf("decoded %+v", ok)
	}
	err := Decode(&model.Request{Data: map[string]any{"count": "x"}}, &payload{})
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != 400 || apiErr.Subcode != 12 {
		t.Fatalf("expected a validation error, got %v", err)
	}
	var empty payload
	if err := Decode(&model.Request{}, &empty); err != nil {
		t.Fatalf("nil data must decode: %v", err)
	}
}

func TestRealIP(t *testing.T) {
	tests := []struct {
		name string
		req  *model.Request
		want string
	}{
		{"forwarded for wins", &model.Request{Headers: http.Header{"X-Forwarded-For": {"1.1.1.1"}, "X-Real-Ip": {"2.2.2.2"}}, RemoteAddr: "3.3.3.3:80"}, "1.1.1.1"},
		{"real ip", &model.Request{Headers: http.Header{"X-Real-Ip": {"2.2.2.2"}}, RemoteAddr: "3.3.3.3:80"}, "2.2.2.2"},
		{"remote address without port", &model.Request{Headers: http.Header{}, RemoteAddr: "3.3.3.3:80"}, "3.3.3.3"},
		{"remote address without separator", &model.Request{Headers: http.Header{}, RemoteAddr: "local"}, "local"},
		{"untrackable", &model.Request{Headers: http.Header{}}, "untrackable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RealIP(tt.req); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

type stubAuth struct {
	identity *model.Identity
	err      error
	cookie   *http.Cookie
}

func (s *stubAuth) Authenticate(_ context.Context, _ http.Header, c *http.Cookie) (*model.Identity, error) {
	s.cookie = c
	return s.identity, s.err
}

func TestOptionalIdentity(t *testing.T) {
	preset := &model.Identity{UserID: "preset"}
	fetched := &model.Identity{UserID: "fetched"}
	headers := http.Header{"Cookie": {"sess=abc; other=1"}}

	if got := OptionalIdentity(context.Background(), &model.Request{Identity: preset}, &stubAuth{identity: fetched}, "sess"); got != preset {
		t.Fatal("an existing identity must be kept")
	}
	auth := &stubAuth{identity: fetched}
	if got := OptionalIdentity(context.Background(), &model.Request{Headers: headers}, auth, "sess"); got != fetched {
		t.Fatalf("got %v", got)
	}
	if auth.cookie == nil || auth.cookie.Value != "abc" {
		t.Fatalf("cookie %v", auth.cookie)
	}
	if got := OptionalIdentity(context.Background(), &model.Request{}, &stubAuth{err: errors.New("bad")}, "sess"); got != nil {
		t.Fatal("failed authentication must yield no identity")
	}
	if got := OptionalIdentity(context.Background(), &model.Request{}, nil, "sess"); got != nil {
		t.Fatal("no authenticator must yield no identity")
	}
}

func TestRequireIdentity(t *testing.T) {
	if _, err := RequireIdentity(&model.Request{}); err == nil {
		t.Fatal("expected an error without identity")
	}
	identity := &model.Identity{UserID: "u"}
	if got, err := RequireIdentity(&model.Request{Identity: identity}); err != nil || got != identity {
		t.Fatalf("got %v, %v", got, err)
	}
}
