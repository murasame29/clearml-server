package auth

import (
	"context"
	"encoding/base64"
	"errors"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"net/http"
	"strings"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func testSettings() contract.Settings {
	return contract.Settings{TokenSecret: "test-secret", DefaultExpirationSec: 3600, MaxExpirationSec: 7200, Environment: "test", ServerVersion: "9.9.9-test"}
}

func newTokens(mem *Memory) *Tokens {
	return &Tokens{Settings: testSettings(), Revocations: mem.RevocationStore(), APIVersion: "2.35", Now: func() time.Time { return fixedNow }}
}

func TestTokenRoundTrip(t *testing.T) {
	tokens := newTokens(NewMemory())
	enc, err := tokens.Create(contract.TokenIdentity{User: "u1", Company: "c1", Role: contract.RoleUser, UserName: "Bob", CompanyName: "Acme"}, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := tokens.Decode(enc)
	if err != nil {
		t.Fatal(err)
	}
	if tok.Identity.User != "u1" || tok.Identity.Role != contract.RoleUser || tok.SessionID == "" {
		t.Fatalf("unexpected token %+v", tok)
	}
	if want := fixedNow.Add(time.Hour).Unix(); tok.Exp != want {
		t.Fatalf("exp = %d, want %d", tok.Exp, want)
	}
	if tok.APIVersion != "2.35" || tok.FeatureSet != "basic" || tok.AuthType != "Bearer" {
		t.Fatalf("missing extra claims: %+v", tok)
	}
}

func TestSystemTokenHasNoExpiry(t *testing.T) {
	tokens := newTokens(NewMemory())
	enc, _ := tokens.Create(contract.TokenIdentity{User: "s", Company: "c", Role: contract.RoleSystem}, 0, nil)
	tok, err := tokens.Decode(enc)
	if err != nil || tok.Exp != 0 {
		t.Fatalf("tok=%+v err=%v", tok, err)
	}
}

func TestTokenValidation(t *testing.T) {
	tokens := newTokens(NewMemory())
	good, _ := tokens.Create(contract.TokenIdentity{User: "u", Company: "c", Role: contract.RoleUser}, 10, nil)
	parts := strings.Split(good, ".")
	tests := []struct {
		name    string
		token   string
		wantErr error
	}{
		{"tampered signature", parts[0] + "." + parts[1] + "." + "AAAA", contract.ErrTokenSignature},
		{"malformed", "abc", contract.ErrTokenFormat},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tokens.Decode(tt.token); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
	t.Run("expired", func(t *testing.T) {
		late := *tokens
		late.Now = func() time.Time { return fixedNow.Add(time.Minute) }
		if _, err := late.Decode(good); !errors.Is(err, contract.ErrTokenExpired) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("wrong secret", func(t *testing.T) {
		other := *tokens
		other.Settings.TokenSecret = "other"
		if _, err := other.Decode(good); !errors.Is(err, contract.ErrTokenSignature) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("missing identity", func(t *testing.T) {
		enc, _ := (&contract.Token{Iat: 1}).Encode("test-secret")
		_, err := tokens.Decode(enc)
		var apiErr *contract.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != 401 || apiErr.Subcode != 30 {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestTokenRevocation(t *testing.T) {
	mem := NewMemory()
	tokens := newTokens(mem)
	enc, _ := tokens.Create(contract.TokenIdentity{User: "u", Company: "c", Role: contract.RoleUser}, 0, nil)
	tok, err := tokens.Authorize(context.Background(), enc)
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Revoke(context.Background(), tok); err != nil {
		t.Fatal(err)
	}
	_, err = tokens.Authorize(context.Background(), enc)
	var apiErr *contract.APIError
	if !errors.As(err, &apiErr) || !strings.Contains(apiErr.Msg, "revoked token") {
		t.Fatalf("err = %v", err)
	}
}

func TestSecretsFormat(t *testing.T) {
	id, _ := NewClientID()
	if len(id) != 30 || strings.ToUpper(id) != id {
		t.Fatalf("bad client id %q", id)
	}
	secret, _ := NewSecretKey()
	if len(secret) < 50 || strings.HasPrefix(secret, "-") {
		t.Fatalf("bad secret %q", secret)
	}
}

func TestSecretHash(t *testing.T) {
	h, err := contract.HashSecret("pw")
	if err != nil {
		t.Fatal(err)
	}
	if !contract.CompareSecretHash("pw", h) || contract.CompareSecretHash("other", h) || contract.CompareSecretHash("pw", "not-base64!") {
		t.Fatal("hash comparison mismatch")
	}
}

func newAuthenticator(mem *Memory, s contract.Settings) *Authenticator {
	return &Authenticator{
		Users: mem, Companies: mem.CompanyStore(), Tokens: newTokens(mem), Settings: s,
		Now: func() time.Time { return fixedNow },
	}
}

func seed(mem *Memory) {
	mem.Companies["c1"] = &contract.Company{ID: "c1", Name: "Acme"}
	mem.Users["u1"] = &contract.User{ID: "u1", Name: "Bob", Company: "c1", Role: contract.RoleUser,
		Credentials: []contract.Credential{{Key: "KEY", Secret: "SECRET"}}}
	mem.Users["a1"] = &contract.User{ID: "a1", Name: "Admin", Company: "c1", Role: contract.RoleAdmin}
}

func basic(key, secret string) http.Header {
	h := http.Header{}
	h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(key+":"+secret)))
	return h
}

func TestAuthenticateBasic(t *testing.T) {
	mem := NewMemory()
	seed(mem)
	a := newAuthenticator(mem, testSettings())
	h := basic("KEY", "SECRET")
	h.Set("X-Clearml-Worker", "worker-1")
	id, err := a.Authenticate(context.Background(), h, nil)
	if err != nil {
		t.Fatal(err)
	}
	if id.UserID != "u1" || id.CompanyName != "Acme" || id.Role != contract.RoleUser {
		t.Fatalf("identity = %+v", id)
	}
	cred := mem.Users["u1"].Credentials[0]
	if cred.LastUsed == nil || !cred.LastUsed.Equal(fixedNow) || cred.LastUsedFrom != "worker-1" {
		t.Fatalf("last used not recorded: %+v", cred)
	}
	if _, err := a.Authenticate(context.Background(), basic("KEY", "BAD"), nil); err == nil {
		t.Fatal("expected invalid credentials error")
	}
}

func TestAuthenticateHeaders(t *testing.T) {
	mem := NewMemory()
	seed(mem)
	a := newAuthenticator(mem, testSettings())
	enc, _ := a.Tokens.Create(contract.TokenIdentity{User: "u1", Company: "c1", Role: contract.RoleUser, UserName: "Bob"}, 0, nil)

	tests := []struct {
		name    string
		headers http.Header
		cookie  *http.Cookie
		wantUID string
		wantSub int
	}{
		{"bearer", http.Header{"Authorization": {"Bearer " + enc}}, nil, "u1", 0},
		{"cookie", http.Header{}, &http.Cookie{Name: "c", Value: enc}, "u1", 0},
		{"none", http.Header{}, nil, "", 20},
		{"bad type", http.Header{"Authorization": {"Digest x"}}, nil, "", 10},
		{"bad token", http.Header{"Authorization": {"Bearer nope"}}, nil, "", 30},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := a.Authenticate(context.Background(), tt.headers, tt.cookie)
			if tt.wantSub == 0 {
				if err != nil || id.UserID != tt.wantUID {
					t.Fatalf("id=%+v err=%v", id, err)
				}
				return
			}
			var apiErr *contract.APIError
			if !errors.As(err, &apiErr) || apiErr.Code != 401 || apiErr.Subcode != tt.wantSub {
				t.Fatalf("err = %v, want subcode %d", err, tt.wantSub)
			}
		})
	}
}

func TestAuthenticateFixedUser(t *testing.T) {
	mem := NewMemory()
	seed(mem)
	s := testSettings()
	s.FixedUsersEnabled = true
	s.DefaultCompany = "c1"
	s.FixedUsersJSON = `[{"username":"john","password":"123456","name":"John"}]`
	fixed := contract.NewFixedUser("john", "123456", "John", "c1", false)
	mem.Users[fixed.ID] = &contract.User{ID: fixed.ID, Name: "John", Company: "c1", Role: contract.RoleUser}
	a := newAuthenticator(mem, s)

	id, err := a.Authenticate(context.Background(), basic("john", "123456"), nil)
	if err != nil || id.UserID != fixed.ID {
		t.Fatalf("id=%+v err=%v", id, err)
	}
	if _, err := a.Authenticate(context.Background(), basic("john", "wrong"), nil); err == nil {
		t.Fatal("expected bad password error")
	}

	hashed, _ := contract.HashSecret("pw")
	s.FixedUsersHashed = true
	s.FixedUsersJSON = `[{"username":"john","password":"` + hashed + `","name":"John"}]`
	a = newAuthenticator(mem, s)
	if _, err := a.Authenticate(context.Background(), basic("john", "pw"), nil); err != nil {
		t.Fatalf("hashed password rejected: %v", err)
	}
}

func TestFixedUsersDuplicateAndGuest(t *testing.T) {
	s := testSettings()
	s.FixedUsersEnabled = true
	s.FixedUsersJSON = `[{"username":"a","password":"1","name":"A"},{"username":"a","password":"2","name":"B"}]`
	if _, err := s.FixedUsers(); err == nil {
		t.Fatal("expected duplicate error")
	}
	s.FixedUsersJSON = ""
	s.GuestEnabled, s.GuestUsername, s.GuestAllowEndpoints = true, "guest", "auth.login"
	users, err := s.FixedUsers()
	if err != nil || len(users) != 1 || users[0].Role != contract.RoleGuest || !s.IsGuestEndpoint("auth.login") {
		t.Fatalf("users=%+v err=%v", users, err)
	}
}

func TestImpersonation(t *testing.T) {
	mem := NewMemory()
	seed(mem)
	a := newAuthenticator(mem, testSettings())
	adminTok, _ := a.Tokens.Create(contract.TokenIdentity{User: "a1", Company: "c1", Role: contract.RoleAdmin, UserName: "Admin"}, 0, nil)
	userTok, _ := a.Tokens.Create(contract.TokenIdentity{User: "u1", Company: "c1", Role: contract.RoleUser, UserName: "Bob"}, 0, nil)

	h := http.Header{"Authorization": {"Bearer " + adminTok}, "X-Clearml-Act-As": {"u1"}}
	id, err := a.Authenticate(context.Background(), h, nil)
	if err != nil || id.UserID != "u1" || id.Role != contract.RoleAdmin || !strings.Contains(id.UserName, "acting as") {
		t.Fatalf("act as: id=%+v err=%v", id, err)
	}
	h = http.Header{"Authorization": {"Bearer " + adminTok}, "X-Clearml-Impersonate-As": {"u1"}}
	id, err = a.Authenticate(context.Background(), h, nil)
	if err != nil || id.Role != contract.RoleUser {
		t.Fatalf("impersonate: id=%+v err=%v", id, err)
	}
	h = http.Header{"Authorization": {"Bearer " + userTok}, "X-Clearml-Act-As": {"a1"}}
	if _, err = a.Authenticate(context.Background(), h, nil); err == nil {
		t.Fatal("regular users must not impersonate")
	}
}

func TestErrorMessageFormat(t *testing.T) {
	err := contract.InvalidUserID("", "id", "x", "company", "c")
	if err.Msg != "invalid user id: id=x, company=c" || err.Code != 400 || err.Subcode != 301 {
		t.Fatalf("unexpected error %+v", err)
	}
	if resp := contract.ErrorResponse(err); resp.Code != 400 || resp.ErrorData["id"] != "x" {
		t.Fatalf("unexpected response %+v", resp)
	}
}

type failingUsers struct {
	contract.UserStore
	err error
}

func (f failingUsers) Get(context.Context, string, string) (*contract.User, error) { return nil, f.err }
func (f failingUsers) FindByCredentials(context.Context, string, string) (*contract.User, error) {
	return nil, f.err
}

type failingCompanies struct{ err error }

func (f failingCompanies) Get(context.Context, string) (*contract.Company, error) { return nil, f.err }

func TestAuthenticateStoreFailureIsNotInvalidCredentials(t *testing.T) {
	down := errors.New("mongo down")
	mem := NewMemory()
	seed(mem)
	t.Run("user lookup", func(t *testing.T) {
		a := newAuthenticator(mem, testSettings())
		a.Users = failingUsers{UserStore: mem, err: down}
		_, err := a.Authenticate(context.Background(), basic("KEY", "SECRET"), nil)
		var apiErr *contract.APIError
		if !errors.Is(err, down) || errors.As(err, &apiErr) {
			t.Fatalf("err = %v, want wrapped store error", err)
		}
	})
	t.Run("company lookup", func(t *testing.T) {
		a := newAuthenticator(mem, testSettings())
		a.Companies = failingCompanies{err: down}
		_, err := a.Authenticate(context.Background(), basic("KEY", "SECRET"), nil)
		var apiErr *contract.APIError
		if !errors.Is(err, down) || errors.As(err, &apiErr) {
			t.Fatalf("err = %v, want wrapped store error", err)
		}
	})
	t.Run("not found stays invalid credentials", func(t *testing.T) {
		a := newAuthenticator(mem, testSettings())
		_, err := a.Authenticate(context.Background(), basic("NOPE", "NOPE"), nil)
		var apiErr *contract.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != 401 {
			t.Fatalf("err = %v, want 401 api error", err)
		}
	})
	t.Run("impersonation lookup", func(t *testing.T) {
		a := newAuthenticator(mem, testSettings())
		adminTok, _ := a.Tokens.Create(contract.TokenIdentity{User: "a1", Company: "c1", Role: contract.RoleAdmin, UserName: "Admin"}, 0, nil)
		a.Users = failingUsers{UserStore: mem, err: down}
		h := http.Header{"Authorization": {"Bearer " + adminTok}, "X-Clearml-Act-As": {"u1"}}
		if _, err := a.Authenticate(context.Background(), h, nil); !errors.Is(err, down) {
			t.Fatalf("err = %v, want wrapped store error", err)
		}
	})
}

func TestTokenExpirationCappedForNonSystem(t *testing.T) {
	tokens := newTokens(NewMemory())
	tokens.Settings.MaxExpirationSec = 3600
	exp := func(role string, sec int64) int64 {
		enc, err := tokens.Create(contract.TokenIdentity{User: "u", Company: "c", Role: role}, sec, nil)
		if err != nil {
			t.Fatal(err)
		}
		tok, err := tokens.Decode(enc)
		if err != nil {
			t.Fatal(err)
		}
		return tok.Exp
	}
	if got, want := exp(contract.RoleUser, 999999), fixedNow.Unix()+3600; got != want {
		t.Errorf("user exp = %d, want %d", got, want)
	}
	if got := exp(contract.RoleSystem, 999999); got != fixedNow.Unix()+999999 {
		t.Errorf("system exp = %d, want uncapped", got)
	}
}
