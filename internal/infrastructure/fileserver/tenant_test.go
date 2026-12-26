package fileserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
)

type tenantValidator map[string]app.TokenInfo

func (v tenantValidator) ValidateToken(_ context.Context, token string) (app.TokenInfo, error) {
	if info, ok := v[token]; ok {
		return info, nil
	}
	return app.TokenInfo{}, &app.AuthError{Status: http.StatusUnauthorized}
}

func tenantHandler(t *testing.T) (http.Handler, string) {
	t.Helper()
	auth := &app.Authenticator{
		Validator: tenantValidator{
			"a":   {Company: "compA"},
			"b":   {Company: "compB"},
			"bad": {Company: "../x"},
			"sys": {Company: "compA", Role: "system"},
		},
		CacheTTL: time.Minute,
	}
	return newTestHandler(t, func(s *app.Settings) { s.Auth.InternalDeleteSecret = internalSecret }, auth)
}

const internalSecret = "worker-only-secret"

func withToken(r *http.Request, token string) *http.Request {
	r.Header.Set("Authorization", "Bearer "+token)
	return r
}

func TestTenantIsolation(t *testing.T) {
	h, root := tenantHandler(t)
	body, ct := multipartBody(t, map[string]string{"p/t/file.txt": "secret"})
	req := withToken(httptest.NewRequest(http.MethodPost, "/", body), "a")
	req.Header.Set("Content-Type", ct)
	if rec := do(h, req); rec.Code != 200 {
		t.Fatalf("upload = %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(root, "compA", "p", "t", "file.txt")); err != nil {
		t.Fatalf("file not stored under the company folder: %v", err)
	}

	if rec := do(h, withToken(httptest.NewRequest(http.MethodGet, "/p/t/file.txt", nil), "a")); rec.Code != 200 || rec.Body.String() != "secret" {
		t.Errorf("owner download = %d", rec.Code)
	}
	if rec := do(h, withToken(httptest.NewRequest(http.MethodGet, "/p/t/file.txt", nil), "b")); rec.Code != 404 {
		t.Errorf("other tenant download = %d, want 404", rec.Code)
	}
	if rec := do(h, withToken(httptest.NewRequest(http.MethodGet, "/compA/p/t/file.txt", nil), "b")); rec.Code != 404 {
		t.Errorf("other tenant download by company path = %d, want 404", rec.Code)
	}
	if rec := do(h, withToken(httptest.NewRequest(http.MethodDelete, "/p/t/file.txt", nil), "b")); rec.Code != 404 {
		t.Errorf("other tenant delete = %d, want 404", rec.Code)
	}
	del := withToken(httptest.NewRequest(http.MethodPost, "/delete_many", strings.NewReader(`{"files":["p","compA/p","../compA/p"]}`)), "b")
	if rec := do(h, del); rec.Code != 200 {
		t.Errorf("delete_many = %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(root, "compA", "p", "t", "file.txt")); err != nil {
		t.Errorf("other tenant removed the file: %v", err)
	}
	if rec := do(h, withToken(httptest.NewRequest(http.MethodGet, "/p/t/file.txt", nil), "bad")); rec.Code != 403 {
		t.Errorf("unsafe company id = %d, want 403", rec.Code)
	}
}

func TestInternalBatchDeleteNeedsCompanyPrefix(t *testing.T) {
	h, root := tenantHandler(t)
	for _, c := range []string{"compA", "compB"} {
		_ = os.MkdirAll(filepath.Join(root, c, "p"), 0o755)
		_ = os.WriteFile(filepath.Join(root, c, "p", "f"), []byte("x"), 0o644)
	}
	exists := func(c string) bool {
		_, err := os.Stat(filepath.Join(root, c, "p", "f"))
		return err == nil
	}
	post := func(token, files string) {
		req := withToken(httptest.NewRequest(http.MethodPost, "/delete_many", strings.NewReader(`{"files":[`+files+`]}`)), token)
		if token == "sys" {
			req.Header.Set(app.HeaderInternalSecret, internalSecret)
			req.Header.Set(app.HeaderAuthMode, "true")
		}
		rec := do(h, req)
		if rec.Code != 200 {
			t.Fatalf("delete_many = %d", rec.Code)
		}
	}

	post("sys", `"compA","compB","compA/.","compA//","./compA","compA/./","compA/../compB/p/f","compB/%2e%2e/compA/p/f"`)
	if !exists("compA") || !exists("compB") {
		t.Fatal("whole-company or traversal entries must be refused")
	}
	post("sys", `"compB/p/f"`)
	if exists("compB") || !exists("compA") {
		t.Error("internal caller must delete exactly the named company path")
	}
	post("a", `"compB/p/f"`)
	if !exists("compA") {
		t.Error("tenant entries stay inside the tenant folder")
	}
}

func TestSystemRoleWithoutWorkerSecretStaysInOwnCompany(t *testing.T) {
	h, root := tenantHandler(t)
	_ = os.MkdirAll(filepath.Join(root, "compB", "p"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "compB", "p", "f"), []byte("x"), 0o644)
	for _, secret := range []string{"", "wrong"} {
		req := withToken(httptest.NewRequest(http.MethodPost, "/delete_many", strings.NewReader(`{"files":["compB/p/f"]}`)), "sys")
		if secret != "" {
			req.Header.Set(app.HeaderInternalSecret, secret)
		}
		do(h, req)
		if _, err := os.Stat(filepath.Join(root, "compB", "p", "f")); err != nil {
			t.Fatalf("web system user deleted another company's file (secret %q): %v", secret, err)
		}
	}
}

func TestInternalDeleteDisabledWithoutConfiguredSecret(t *testing.T) {
	auth := &app.Authenticator{Validator: tenantValidator{"sys": {Company: "compA", Role: "system"}}, CacheTTL: time.Minute}
	h, root := newTestHandler(t, nil, auth)
	_ = os.MkdirAll(filepath.Join(root, "compB", "p"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "compB", "p", "f"), []byte("x"), 0o644)
	req := withToken(httptest.NewRequest(http.MethodPost, "/delete_many", strings.NewReader(`{"files":["compB/p/f"]}`)), "sys")
	do(h, req)
	if _, err := os.Stat(filepath.Join(root, "compB", "p", "f")); err != nil {
		t.Fatalf("empty configured secret must not enable internal delete: %v", err)
	}
}

func TestBatchDeleteRejectsAuthModeMismatch(t *testing.T) {
	h, root := tenantHandler(t)
	_ = os.MkdirAll(filepath.Join(root, "compB", "p"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "compB", "p", "f"), []byte("x"), 0o644)
	req := withToken(httptest.NewRequest(http.MethodPost, "/delete_many", strings.NewReader(`{"files":["compB/p/f"]}`)), "sys")
	req.Header.Set(app.HeaderInternalSecret, internalSecret)
	req.Header.Set(app.HeaderAuthMode, "false")
	if rec := do(h, req); rec.Code != http.StatusConflict {
		t.Fatalf("auth mode mismatch = %d, want 409", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(root, "compB", "p", "f")); err != nil {
		t.Fatalf("file deleted despite mode mismatch: %v", err)
	}

	flat, _ := newTestHandler(t, nil, nil)
	req = httptest.NewRequest(http.MethodPost, "/delete_many", strings.NewReader(`{"files":["x"]}`))
	req.Header.Set(app.HeaderAuthMode, "true")
	if rec := do(flat, req); rec.Code != http.StatusConflict {
		t.Fatalf("auth-on worker against auth-off fileserver = %d, want 409", rec.Code)
	}
}

func TestInternalRequestWithBadCredentialsIsForbidden(t *testing.T) {
	cases := map[string]struct {
		token, secret string
		noSecretCfg   bool
	}{
		"secret mismatch":   {"sys", "wrong", false},
		"role mismatch":     {"a", internalSecret, false},
		"secret not set":    {"sys", internalSecret, true},
		"empty secret sent": {"sys", "", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			auth := &app.Authenticator{Validator: tenantValidator{"a": {Company: "compA"}, "sys": {Company: "compA", Role: "system"}}, CacheTTL: time.Minute}
			h, root := newTestHandler(t, func(s *app.Settings) {
				if !c.noSecretCfg {
					s.Auth.InternalDeleteSecret = internalSecret
				}
			}, auth)
			for _, co := range []string{"compA", "compB"} {
				_ = os.MkdirAll(filepath.Join(root, co, "p"), 0o755)
				_ = os.WriteFile(filepath.Join(root, co, "p", "f"), []byte("x"), 0o644)
			}
			req := withToken(httptest.NewRequest(http.MethodPost, "/delete_many", strings.NewReader(`{"files":["p","compB/p"]}`)), c.token)
			req.Header.Set(app.HeaderInternalSecret, c.secret)
			req.Header.Set(app.HeaderAuthMode, "true")
			if rec := do(h, req); rec.Code != http.StatusForbidden {
				t.Fatalf("code = %d, want 403", rec.Code)
			}
			for _, co := range []string{"compA", "compB"} {
				if _, err := os.Stat(filepath.Join(root, co, "p", "f")); err != nil {
					t.Errorf("%s file removed: %v", co, err)
				}
			}
		})
	}
}
