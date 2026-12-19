package auth

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
)

type fakeGate map[string]contract.Access

func (g fakeGate) Check(_ context.Context, id string) (contract.Access, error) {
	if a, ok := g[id]; ok {
		return a, nil
	}
	return contract.Access{Active: true}, nil
}

func tokenHeader(t *testing.T, a *Authenticator, user string) http.Header {
	t.Helper()
	tok, err := a.Tokens.Create(contract.TokenIdentity{User: user, Company: "c1", Role: contract.RoleUser, UserName: "Bob", CompanyName: "Acme"}, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+tok)
	return h
}

func TestGateRejectsDeactivatedUsersEverywhere(t *testing.T) {
	mem := NewMemory()
	seed(mem)
	a := newAuthenticator(mem, testSettings())
	gate := fakeGate{}
	a.Gate = gate
	ctx := context.Background()

	for name, h := range map[string]http.Header{"api key": basic("KEY", "SECRET"), "token": tokenHeader(t, a, "u1")} {
		if _, err := a.Authenticate(ctx, h, nil); err != nil {
			t.Fatalf("%s must work for an active user: %v", name, err)
		}
	}
	gate["u1"] = contract.Access{Active: false}
	for name, h := range map[string]http.Header{"api key": basic("KEY", "SECRET"), "token": tokenHeader(t, a, "u1")} {
		_, err := a.Authenticate(ctx, h, nil)
		if err == nil || !strings.Contains(err.Error(), "deactivated") {
			t.Fatalf("%s of a deactivated user: got %v", name, err)
		}
	}
	// Impersonating a deactivated user is refused as well.
	h := tokenHeader(t, a, "a1")
	h.Set("X-Clearml-Act-As", "u1")
	a.Gate = fakeGate{"u1": {Active: false}}
	if _, err := a.Authenticate(ctx, h, nil); err == nil {
		t.Fatal("acting as a deactivated user must fail")
	}
}

func TestGateNotBeforeInvalidatesOlderTokensOnly(t *testing.T) {
	mem := NewMemory()
	seed(mem)
	a := newAuthenticator(mem, testSettings())
	old := tokenHeader(t, a, "u1")
	a.Gate = fakeGate{"u1": {Active: true, NotBefore: fixedNow.Add(time.Second)}}
	if _, err := a.Authenticate(context.Background(), old, nil); err == nil {
		t.Fatal("a token issued before NotBefore must be rejected")
	}
	if _, err := a.Authenticate(context.Background(), basic("KEY", "SECRET"), nil); err != nil {
		t.Fatalf("API keys are not subject to NotBefore: %v", err)
	}
	a.Gate = fakeGate{"u1": {Active: true, NotBefore: fixedNow}}
	if _, err := a.Authenticate(context.Background(), old, nil); err != nil {
		t.Fatalf("a token issued at NotBefore is valid: %v", err)
	}
}

func TestTokenRoleComesFromStoredUser(t *testing.T) {
	mem := NewMemory()
	seed(mem)
	a := newAuthenticator(mem, testSettings())
	tok, err := a.Tokens.Create(contract.TokenIdentity{User: "u1", Company: "c1", Role: contract.RoleRoot, UserName: "Bob", CompanyName: "Acme"}, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+tok)
	id, err := a.Authenticate(context.Background(), h, nil)
	if err != nil {
		t.Fatal(err)
	}
	if id.Role == contract.RoleRoot {
		t.Fatalf("token claim granted role %q", id.Role)
	}

	forged, _ := a.Tokens.Create(contract.TokenIdentity{User: "u1", Company: "other", Role: contract.RoleUser}, 0, nil)
	h.Set("Authorization", "Bearer "+forged)
	if _, err := a.Authenticate(context.Background(), h, nil); err == nil {
		t.Fatal("a token with a foreign company claim must be rejected")
	}
}
