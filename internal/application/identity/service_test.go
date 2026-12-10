package identity_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/auth"
	authc "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/application/identity/identitytest"
	infra "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/model"
)

const company = "c1"

var base = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

type env struct {
	t     *testing.T
	mem   *infra.Memory
	store *identitytest.Store
	svc   *identity.Service
	gate  *identity.Gate
	now   time.Time
}

func newEnv(t *testing.T, settings identity.Settings) *env {
	t.Helper()
	e := &env{t: t, now: base}
	clock := func() time.Time { return e.now }
	mem := infra.NewMemory()
	mem.Now = clock
	mem.Companies[company] = &authc.Company{ID: company, Name: "Acme"}
	e.mem = mem
	e.store = identitytest.New(clock)
	e.gate = &identity.Gate{Store: e.store, Now: clock}
	if settings.DefaultRole == "" {
		settings.DefaultRole = authc.RoleUser
	}
	creator := &auth.Service{Users: mem, Companies: mem.CompanyStore(), Backend: mem.BackendStore(), Settings: authc.Settings{ServerVersion: "9.9.9-test"}}
	e.svc = &identity.Service{
		Identities: e.store, Groups: e.store.Groups(), Users: mem, Backend: mem.BackendStore(), Creator: creator,
		Gate: e.gate, Settings: settings,
	}
	return e
}

func mustMapping(t *testing.T, raw map[string]string) identity.RoleMapping {
	t.Helper()
	m, err := identity.NewRoleMapping(raw)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (e *env) role(id string) string {
	e.t.Helper()
	u, err := e.mem.Get(context.Background(), id, company)
	if err != nil {
		e.t.Fatal(err)
	}
	return u.Role
}

func attrs(name string) identity.UserAttrs {
	return identity.UserAttrs{UserName: name, Email: name, GivenName: "Ada", FamilyName: "Lovelace", Active: true}
}

func TestResolveRole(t *testing.T) {
	m := mustMapping(t, map[string]string{"Admins": "admin", "ml": "superuser", "viewers": "guest"})
	cases := []struct {
		groups []string
		want   string
	}{
		{[]string{"ML", "viewers"}, "superuser"},
		{[]string{"admins", "ml"}, "admin"},
		{[]string{"other"}, "user"},
		{nil, "user"},
	}
	for _, c := range cases {
		got, managed := identity.ResolveRole("user", identity.RoleSource{Mapping: m, Groups: c.groups})
		if got != c.want || !managed {
			t.Errorf("ResolveRole(%v) = %q, %v; want %q, true", c.groups, got, managed, c.want)
		}
	}
	if role, managed := identity.ResolveRole("user", identity.RoleSource{Groups: []string{"admins"}}); managed || role != "" {
		t.Errorf("without a mapping the role must stay unmanaged, got %q, %v", role, managed)
	}
}

func TestRoleMappingRejectsSystemRoles(t *testing.T) {
	for _, role := range []string{"root", "system", "nope"} {
		if _, err := identity.NewRoleMapping(map[string]string{"g": role}); err == nil {
			t.Errorf("role %q must be rejected", role)
		}
	}
}

func TestCreateUserAndUniqueness(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	u, err := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != "user" || !u.Active || u.Email != "ada@example.com" || u.GivenName != "Ada" || u.Name != "Ada Lovelace" {
		t.Fatalf("unexpected user %+v", u)
	}
	_, err = e.svc.CreateUser(ctx, company, identity.UserAttrs{UserName: "ADA@example.com", Active: true})
	var conflict *identity.ConflictError
	if !errors.As(err, &conflict) || conflict.Attribute != "userName" {
		t.Fatalf("duplicate userName: got %v", err)
	}
	_, err = e.svc.CreateUser(ctx, company, identity.UserAttrs{UserName: "other", Email: "ada@example.com", Active: true})
	if !errors.As(err, &conflict) || conflict.Attribute != "emails" {
		t.Fatalf("duplicate email: got %v", err)
	}
	if _, err := e.svc.CreateUser(ctx, company, identity.UserAttrs{}); err == nil {
		t.Fatal("userName is required")
	}
}

func TestDeactivateInvalidatesSessionsAndReactivationKeepsCredentials(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	u, _ := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	if _, _, err := e.mem.AddCredential(ctx, u.ID, company, authc.Credential{Key: "K", Secret: "S"}); err != nil {
		t.Fatal(err)
	}
	access, _ := e.gate.Check(ctx, u.ID)
	if !access.Active {
		t.Fatal("new user must be active")
	}
	e.now = e.now.Add(10 * time.Second)
	a := attrs("ada@example.com")
	a.Active = false
	if _, err := e.svc.UpdateUser(ctx, company, u.ID, a); err != nil {
		t.Fatal(err)
	}
	access, _ = e.gate.Check(ctx, u.ID)
	if access.Active || access.NotBefore.IsZero() || !access.NotBefore.After(base) {
		t.Fatalf("deactivated access = %+v", access)
	}
	a.Active = true
	if _, err := e.svc.UpdateUser(ctx, company, u.ID, a); err != nil {
		t.Fatal(err)
	}
	access, _ = e.gate.Check(ctx, u.ID)
	if !access.Active || access.NotBefore.IsZero() {
		t.Fatalf("reactivated access = %+v: old tokens must stay invalid", access)
	}
	au, _ := e.mem.Get(ctx, u.ID, company)
	if len(au.Credentials) != 1 {
		t.Fatal("deactivation must not delete API keys")
	}
}

func TestGateCachesUntilInvalidated(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	e.gate.TTL = time.Minute
	ctx := context.Background()
	u, _ := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	if a, _ := e.gate.Check(ctx, u.ID); !a.Active {
		t.Fatal("active expected")
	}
	ident, _ := e.store.Get(ctx, u.ID)
	ident.Active = false
	_ = e.store.Update(ctx, ident, false)
	if a, _ := e.gate.Check(ctx, u.ID); !a.Active {
		t.Fatal("a cached decision must be reused within the TTL")
	}
	e.gate.Invalidate(u.ID)
	if a, _ := e.gate.Check(ctx, u.ID); a.Active {
		t.Fatal("the decision must be refreshed after Invalidate")
	}
	if a, _ := e.gate.Check(ctx, "unmanaged"); !a.Active {
		t.Fatal("a user without an identity is active")
	}
}

func TestDeleteIsLogical(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	u, _ := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	_, _, _ = e.mem.AddCredential(ctx, u.ID, company, authc.Credential{Key: "K", Secret: "S"})
	g, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "team", Members: []string{u.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteUser(ctx, company, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.GetUser(ctx, company, u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("deleted user must be gone, got %v", err)
	}
	au, err := e.mem.Get(ctx, u.ID, company)
	if err != nil {
		t.Fatal("the auth user must be kept for history")
	}
	if len(au.Credentials) != 0 || au.Email != "" {
		t.Fatalf("API keys and email must be released: %+v", au)
	}
	if a, _ := e.gate.Check(ctx, u.ID); a.Active {
		t.Fatal("deleted user must not sign in")
	}
	if got, _ := e.svc.GetGroup(ctx, company, g.ID); len(got.Members) != 0 {
		t.Fatalf("members = %v", got.Members)
	}
	again, err := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	if err != nil || again.ID == u.ID {
		t.Fatalf("the userName and email must be reusable: %v", err)
	}
}

func TestGroupRolesFollowMembership(t *testing.T) {
	e := newEnv(t, identity.Settings{SCIMRoles: mustMapping(t, map[string]string{"clearml-admins": "admin"})})
	ctx := context.Background()
	u, _ := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	g, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "ClearML-Admins", Members: []string{u.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.role(u.ID); got != "admin" {
		t.Fatalf("role = %s, want admin", got)
	}
	access, _ := e.gate.Check(ctx, u.ID)
	if access.NotBefore.IsZero() {
		t.Fatal("a role change must invalidate existing tokens")
	}
	if _, err := e.svc.UpdateGroup(ctx, company, g.ID, identity.GroupAttrs{DisplayName: "ClearML-Admins"}); err != nil {
		t.Fatal(err)
	}
	if got := e.role(u.ID); got != "user" {
		t.Fatalf("role = %s, want user after removal", got)
	}
	if _, err := e.svc.UpdateGroup(ctx, company, g.ID, identity.GroupAttrs{DisplayName: "ClearML-Admins", Members: []string{"nobody"}}); err == nil {
		t.Fatal("unknown members must be rejected")
	}
}

func TestEmptyMappingNeverChangesRoles(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	u, _ := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	if _, _, err := e.mem.SetRole(ctx, u.ID, company, "superuser"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "g", Members: []string{u.ID}}); err != nil {
		t.Fatal(err)
	}
	if got := e.role(u.ID); got != "superuser" {
		t.Fatalf("role = %s, a missing mapping must not change roles", got)
	}
}

func samlLogin(subject string) identity.SAMLLogin {
	return identity.SAMLLogin{
		Provider: "kc", Company: company, Subject: subject, Email: subject, DisplayName: "Grace Hopper",
		GivenName: "Grace", FamilyName: "Hopper", JIT: true, DefaultRole: "user",
	}
}

func TestSAMLJustInTimeProvisioning(t *testing.T) {
	e := newEnv(t, identity.Settings{SAMLRoles: map[string]identity.ProviderRoles{
		"kc": {Mapping: mustMapping(t, map[string]string{"admins": "admin"}), DefaultRole: "user"},
	}})
	ctx := context.Background()
	in := samlLogin("grace@example.com")
	in.Groups = []string{"admins"}
	res, err := e.svc.LoginSAML(ctx, in)
	if err != nil || !res.Created {
		t.Fatalf("first login: %+v, %v", res, err)
	}
	if got := e.role(res.UserID); got != "admin" {
		t.Fatalf("role = %s, want admin from the SAML group", got)
	}
	in.Groups = nil
	in.DisplayName = "Rear Admiral Grace Hopper"
	again, err := e.svc.LoginSAML(ctx, in)
	if err != nil || again.Created || again.UserID != res.UserID {
		t.Fatalf("second login: %+v, %v", again, err)
	}
	if got := e.role(res.UserID); got != "user" {
		t.Fatalf("role = %s, want user once the group is gone", got)
	}
	au, _ := e.mem.Get(ctx, res.UserID, company)
	if au.Name != "Rear Admiral Grace Hopper" {
		t.Fatalf("name = %q, want the refreshed display name", au.Name)
	}
}

func TestSAMLWithoutMappingKeepsManualRole(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	res, err := e.svc.LoginSAML(ctx, samlLogin("grace@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = e.mem.SetRole(ctx, res.UserID, company, "superuser")
	if _, err := e.svc.LoginSAML(ctx, samlLogin("grace@example.com")); err != nil {
		t.Fatal(err)
	}
	if got := e.role(res.UserID); got != "superuser" {
		t.Fatalf("role = %s, the IdP must not change a role without a mapping", got)
	}
}

func TestSAMLJITDisabledAndLinking(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	in := samlLogin("grace@example.com")
	in.JIT = false
	if _, err := e.svc.LoginSAML(ctx, in); !errors.Is(err, identity.ErrNotProvisioned) {
		t.Fatalf("got %v, want ErrNotProvisioned", err)
	}
	scim, err := e.svc.CreateUser(ctx, company, attrs("Grace@Example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.LoginSAML(ctx, in); !errors.Is(err, identity.ErrNotProvisioned) {
		t.Fatalf("without link_by_email the SCIM user must not be taken over: %v", err)
	}
	in.LinkByEmail = true
	res, err := e.svc.LoginSAML(ctx, in)
	if err != nil || res.UserID != scim.ID || res.Created {
		t.Fatalf("a SCIM provisioned user must be linked by userName: %+v, %v", res, err)
	}
	other := in
	other.Subject = "someone-else"
	other.Email = "grace@example.com"
	if _, err := e.svc.LoginSAML(ctx, other); !errors.Is(err, identity.ErrLinkConflict) {
		t.Fatalf("a second subject for the same user must not be linked: %v", err)
	}
}

func TestSAMLNeverLinksByNameID(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	if _, err := e.svc.CreateUser(ctx, company, attrs("victim@example.com")); err != nil {
		t.Fatal(err)
	}
	in := samlLogin("victim@example.com")
	in.Email = "attacker@example.net"
	in.JIT, in.LinkByEmail = false, true
	if _, err := e.svc.LoginSAML(ctx, in); !errors.Is(err, identity.ErrNotProvisioned) {
		t.Fatalf("a NameID equal to another user's name must not link: %v", err)
	}
}

func TestSAMLDoesNotRebindUserLinkedToAnotherProvider(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	if _, err := e.svc.CreateUser(ctx, company, attrs("grace@example.com")); err != nil {
		t.Fatal(err)
	}
	first := samlLogin("grace@example.com")
	first.LinkByEmail = true
	if _, err := e.svc.LoginSAML(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.Provider, second.Subject = "other-idp", "g-2"
	if _, err := e.svc.LoginSAML(ctx, second); !errors.Is(err, identity.ErrLinkConflict) {
		t.Fatalf("got %v, want ErrLinkConflict for a user already linked to another provider", err)
	}
}

func TestSAMLDoesNotLinkLocalUsersByEmail(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	e.mem.Users["local"] = &authc.User{ID: "local", Name: "Local", Company: company, Role: "admin", Email: "grace@example.com"}
	if _, err := e.svc.LoginSAML(ctx, samlLogin("grace@example.com")); !errors.Is(err, identity.ErrLinkConflict) {
		t.Fatalf("got %v, want ErrLinkConflict: an IdP must not take over a local account by e-mail", err)
	}
	if len(e.mem.Users) != 1 {
		t.Fatal("no user may be left behind after the failure")
	}
}

func TestSAMLRejectsDisabledUser(t *testing.T) {
	e := newEnv(t, identity.Settings{})
	ctx := context.Background()
	res, _ := e.svc.LoginSAML(ctx, samlLogin("grace@example.com"))
	a := attrs("grace@example.com")
	a.Active = false
	if _, err := e.svc.UpdateUser(ctx, company, res.UserID, a); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.LoginSAML(ctx, samlLogin("grace@example.com")); !errors.Is(err, identity.ErrUserDisabled) {
		t.Fatalf("got %v, want ErrUserDisabled", err)
	}
}

func TestSystemRolesAreNeverChanged(t *testing.T) {
	e := newEnv(t, identity.Settings{SCIMRoles: mustMapping(t, map[string]string{"g": "guest"})})
	ctx := context.Background()
	u, _ := e.svc.CreateUser(ctx, company, attrs("ada@example.com"))
	_, _, _ = e.mem.SetRole(ctx, u.ID, company, "root")
	if _, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "other", Members: []string{u.ID}}); err != nil {
		t.Fatal(err)
	}
	if got := e.role(u.ID); got != "root" {
		t.Fatalf("role = %s, a system role must be left alone", got)
	}
}
