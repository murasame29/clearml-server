package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOriginAllowed(t *testing.T) {
	t.Parallel()
	s := newTestServer(t)
	s.opts.Config.APIServer.SessionCookieName = "sess"
	s.opts.Config.APIServer.CORSOrigins = "https://ui.example.com, *"
	tests := []struct {
		name, method, origin, host string
		cookie, bearer             bool
		want                       bool
	}{
		{"foreign origin with cookie", http.MethodPost, "https://evil.example", "api.example.com", true, false, false},
		{"same host other port", http.MethodPost, "http://api.example.com:8080", "api.example.com", true, false, true},
		{"listed origin", http.MethodPost, "https://ui.example.com", "api.example.com", true, false, true},
		{"foreign origin with bearer", http.MethodPost, "https://evil.example", "api.example.com", true, true, true},
		{"foreign origin without cookie", http.MethodPost, "https://evil.example", "api.example.com", false, false, true},
		{"no origin header", http.MethodPost, "", "api.example.com", true, false, true},
		{"safe method", http.MethodGet, "https://evil.example", "api.example.com", true, false, true},
		{"malformed origin", http.MethodPost, "http://[::1", "api.example.com", true, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := httptest.NewRequest(tt.method, "/tasks.edit", nil)
			r.Host = tt.host
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			if tt.cookie {
				r.AddCookie(&http.Cookie{Name: "sess", Value: "tok"})
			}
			if tt.bearer {
				r.Header.Set("Authorization", "Bearer x")
			}
			if got := s.originAllowed(r); got != tt.want {
				t.Errorf("originAllowed = %v, want %v", got, tt.want)
			}
		})
	}
}
