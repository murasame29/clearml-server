package identity_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	authc "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/application/identity"
)

const companyB = "c2"

func multiEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t, identity.Settings{})
	e.mem.Companies[companyB] = &authc.Company{ID: companyB, Name: "Beta"}
	e.svc.Now = func() time.Time { return e.now }
	return e
}

func multiLogin(groups ...string) identity.SAMLLogin {
	gc, err := identity.NewGroupCompanies(map[string]identity.GroupCompanyGrant{
		"ml-team-a":  {Company: company, Role: "user"},
		"ml-viewers": {Company: company, Role: "guest"},
		"ml-team-b":  {Company: companyB, Role: "admin"},
	})
	if err != nil {
		panic(err)
	}
	in := samlLogin("grace@example.com")
	in.LinkByEmail = true
	in.GroupCompanies, in.UnmappedGroups, in.Groups = gc, identity.UnmappedDeny, groups
	return in
}

func TestResolveGroupCompanies(t *testing.T) {
	in := multiLogin()
	got := in.GroupCompanies.Resolve([]string{"ML-Viewers", "ml-team-a", "ml-team-b", "other"})
	if len(got) != 2 || got[company] != "user" || got[companyB] != "admin" {
		t.Fatalf("Resolve = %v, want the strongest role per company", got)
	}
	if _, err := identity.NewGroupCompanies(map[string]identity.GroupCompanyGrant{"g": {Company: "c", Role: "root"}}); err == nil {
		t.Fatal("a system role must be rejected")
	}
	if _, err := identity.NewGroupCompanies(map[string]identity.GroupCompanyGrant{"g": {Role: "user"}}); err == nil {
		t.Fatal("a company is required")
	}
}

func TestMultiCompanyLoginCreatesOneUserPerCompany(t *testing.T) {
	e := multiEnv(t)
	ctx := context.Background()
	res, err := e.svc.LoginSAML(ctx, multiLogin("ml-team-a", "ml-team-b"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Companies != 2 || res.Company != company || !res.Created {
		t.Fatalf("result %+v: want the first company by ID and two companies", res)
	}
	companies, err := e.svc.PersonCompanies(ctx, res.UserID)
	if err != nil || len(companies) != 2 {
		t.Fatalf("PersonCompanies = %+v, %v", companies, err)
	}
	if companies[0].Role != "user" || companies[1].Role != "admin" || companies[0].UserID == companies[1].UserID {
		t.Fatalf("each company needs its own user and role: %+v", companies)
	}
	first, _ := e.store.Get(ctx, companies[0].UserID)
	second, _ := e.store.Get(ctx, companies[1].UserID)
	if first.Person() != second.Person() || !second.Secondary() || first.Secondary() {
		t.Fatalf("person IDs: first=%q second=%q", first.Person(), second.Person())
	}
	au, _ := e.mem.Get(ctx, second.ID, companyB)
	if au.Email != "" || second.Email != "grace@example.com" {
		t.Fatalf("the second user keeps the e-mail on the identity: auth=%q identity=%q", au.Email, second.Email)
	}
	if first.MembershipKind() != identity.MembershipSAMLGroup {
		t.Fatalf("membership = %q", first.MembershipKind())
	}
	users, err := e.svc.ListUsers(ctx, companyB)
	if err != nil || len(users) != 1 || users[0].Email != "grace@example.com" {
		t.Fatalf("the e-mail must be filled in from the identity: %+v, %v", users, err)
	}
}

func TestMultiCompanyLoginPicksLatestSignIn(t *testing.T) {
	e := multiEnv(t)
	ctx := context.Background()
	res, _ := e.svc.LoginSAML(ctx, multiLogin("ml-team-a", "ml-team-b"))
	companies, _ := e.svc.PersonCompanies(ctx, res.UserID)
	e.now = e.now.Add(time.Minute)
	id, err := e.svc.SwitchCompany(ctx, res.UserID, companyB)
	if err != nil || id != companies[1].UserID {
		t.Fatalf("SwitchCompany = %q, %v", id, err)
	}
	e.now = e.now.Add(time.Minute)
	again, err := e.svc.LoginSAML(ctx, multiLogin("ml-team-a", "ml-team-b"))
	if err != nil || again.Company != companyB || again.Created {
		t.Fatalf("the next login must open the company used last: %+v, %v", again, err)
	}
	if _, err := e.svc.SwitchCompany(ctx, res.UserID, "unknown"); !errors.Is(err, identity.ErrNotMember) {
		t.Fatalf("got %v, want ErrNotMember", err)
	}
}

func TestMultiCompanyLoginDropsMembershipWhenGroupIsGone(t *testing.T) {
	e := multiEnv(t)
	ctx := context.Background()
	res, _ := e.svc.LoginSAML(ctx, multiLogin("ml-team-a", "ml-team-b"))
	companies, _ := e.svc.PersonCompanies(ctx, res.UserID)
	e.now = e.now.Add(10 * time.Second)
	if _, err := e.svc.LoginSAML(ctx, multiLogin("ml-team-a")); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.gate.Check(ctx, companies[1].UserID); a.Active || a.NotBefore.IsZero() {
		t.Fatalf("the company left must be closed and its tokens revoked: %+v", a)
	}
	if a, _ := e.gate.Check(ctx, companies[0].UserID); !a.Active {
		t.Fatal("the other company must stay usable")
	}
	au, _ := e.mem.Get(ctx, companies[1].UserID, companyB)
	if au == nil {
		t.Fatal("the user and its data must be kept")
	}
	left, _ := e.svc.PersonCompanies(ctx, res.UserID)
	if len(left) != 1 {
		t.Fatalf("PersonCompanies = %+v, want one", left)
	}
	if _, err := e.svc.SwitchCompany(ctx, res.UserID, companyB); !errors.Is(err, identity.ErrNotMember) {
		t.Fatalf("got %v, want ErrNotMember after the group is gone", err)
	}
	// Rejoining the group reactivates the same user.
	e.now = e.now.Add(10 * time.Second)
	if _, err := e.svc.LoginSAML(ctx, multiLogin("ml-team-a", "ml-team-b")); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.gate.Check(ctx, companies[1].UserID); !a.Active {
		t.Fatal("the same user must come back")
	}
}

func TestMultiCompanyLoginKeepsScimMemberships(t *testing.T) {
	e := multiEnv(t)
	ctx := context.Background()
	scimUser, err := e.svc.CreateUser(ctx, companyB, attrs("grace@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	// The SCIM user of company B is found by user name and linked.
	in := multiLogin("ml-team-b")
	res, err := e.svc.LoginSAML(ctx, in)
	if err != nil || res.UserID != scimUser.ID {
		t.Fatalf("the SCIM user must be linked: %+v, %v", res, err)
	}
	ident, _ := e.store.Get(ctx, scimUser.ID)
	if ident.MembershipKind() != identity.MembershipBoth {
		t.Fatalf("membership = %q, want both", ident.MembershipKind())
	}
	e.now = e.now.Add(10 * time.Second)
	// All groups gone: the SAML-only memberships close, a SCIM one stays, and the login is refused.
	if _, err := e.svc.LoginSAML(ctx, multiLogin()); !errors.Is(err, identity.ErrNotProvisioned) {
		t.Fatalf("got %v, want ErrNotProvisioned", err)
	}
	if a, _ := e.gate.Check(ctx, scimUser.ID); !a.Active {
		t.Fatal("a SCIM membership is only closed by SCIM")
	}
}

func TestMultiCompanyUnmappedGroups(t *testing.T) {
	e := multiEnv(t)
	ctx := context.Background()
	if _, err := e.svc.LoginSAML(ctx, multiLogin("nobody")); !errors.Is(err, identity.ErrNotProvisioned) {
		t.Fatalf("deny: got %v", err)
	}
	in := multiLogin("nobody")
	in.UnmappedGroups = identity.UnmappedProviderCompany
	res, err := e.svc.LoginSAML(ctx, in)
	if err != nil || res.Company != company || e.role(res.UserID) != "user" {
		t.Fatalf("provider_company: %+v, %v", res, err)
	}
}

func TestMultiCompanyRoleFollowsGroups(t *testing.T) {
	e := multiEnv(t)
	ctx := context.Background()
	res, _ := e.svc.LoginSAML(ctx, multiLogin("ml-team-a"))
	if got := e.role(res.UserID); got != "user" {
		t.Fatalf("role = %s", got)
	}
	e.now = e.now.Add(time.Second)
	if _, err := e.svc.LoginSAML(ctx, multiLogin("ml-viewers")); err != nil {
		t.Fatal(err)
	}
	if got := e.role(res.UserID); got != "guest" {
		t.Fatalf("role = %s, want guest after the group changed", got)
	}
}

func TestMultiCompanyDisabledByScimStaysDisabled(t *testing.T) {
	e := multiEnv(t)
	ctx := context.Background()
	scimUser, _ := e.svc.CreateUser(ctx, company, attrs("grace@example.com"))
	if _, err := e.svc.LoginSAML(ctx, multiLogin("ml-team-a")); err != nil {
		t.Fatal(err)
	}
	a := attrs("grace@example.com")
	a.Active = false
	if _, err := e.svc.UpdateUser(ctx, company, scimUser.ID, a); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.LoginSAML(ctx, multiLogin("ml-team-a")); !errors.Is(err, identity.ErrUserDisabled) {
		t.Fatalf("got %v, want ErrUserDisabled", err)
	}
}

func TestPersonCompaniesWithoutIdentity(t *testing.T) {
	e := multiEnv(t)
	got, err := e.svc.PersonCompanies(context.Background(), "local")
	if err != nil || got != nil {
		t.Fatalf("got %+v, %v; a user without an identity has no companies list", got, err)
	}
}

func TestSecondaryEmailUpdateStaysOnIdentity(t *testing.T) {
	e := multiEnv(t)
	ctx := context.Background()
	res, _ := e.svc.LoginSAML(ctx, multiLogin("ml-team-a", "ml-team-b"))
	companies, _ := e.svc.PersonCompanies(ctx, res.UserID)
	a := identity.UserAttrs{UserName: "grace@example.com", Email: "grace@example.com", Active: true}
	if _, err := e.svc.UpdateUser(ctx, companyB, companies[1].UserID, a); err != nil {
		t.Fatalf("a SCIM update of the second user must not collide on the e-mail: %v", err)
	}
	au, _ := e.mem.Get(ctx, companies[1].UserID, companyB)
	if au.Email != "" {
		t.Fatalf("auth e-mail = %q, want none", au.Email)
	}
}

func TestGroupCompaniesAcceptsSingleAndListGrants(t *testing.T) {
	var raw identity.GroupCompanies
	if err := json.Unmarshal([]byte(`{"intern":{"company":"c1","role":"user"},"employee":[{"company":"c1"},{"company":"c2","role":"user"}]}`), &raw); err != nil {
		t.Fatal(err)
	}
	groups, err := identity.NewGroupCompanies(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := groups.Resolve([]string{"employee"}); len(got) != 2 || got[company] != "user" || got[companyB] != "user" {
		t.Fatalf("employee grants = %v", got)
	}
	if _, err := identity.NewGroupCompanies(identity.GroupCompanies{"employee": {{Company: company}, {Company: company}}}); err == nil {
		t.Fatal("duplicate company grants must be rejected")
	}
}

func TestSCIMGroupsSynchronizeCompanyMemberships(t *testing.T) {
	groups, err := identity.NewGroupCompanies(identity.GroupCompanies{
		"clearml-intern":   {{Company: company, Role: "user"}},
		"clearml-employee": {{Company: company, Role: "user"}, {Company: companyB, Role: "user"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := multiEnv(t)
	e.svc.Settings.GroupCompanies = groups
	ctx := context.Background()

	employee, err := e.svc.CreateUser(ctx, company, attrs("employee@example.com"))
	if err != nil || !employee.Active {
		t.Fatalf("create employee = %+v, %v", employee, err)
	}
	if access, _ := e.gate.Check(ctx, employee.ID); access.Active {
		t.Fatal("a user without a mapped group must not be able to sign in")
	}
	group, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "clearml-employee", Members: []string{employee.ID}})
	if err != nil {
		t.Fatal(err)
	}
	members, err := e.svc.PersonCompanies(ctx, employee.ID)
	if err != nil || len(members) != 2 || members[0].Role != "user" || members[1].Role != "user" {
		t.Fatalf("employee memberships = %+v, %v", members, err)
	}

	if _, err := e.svc.UpdateGroup(ctx, company, group.ID, identity.GroupAttrs{DisplayName: group.DisplayName}); err != nil {
		t.Fatal(err)
	}
	if members, _ := e.svc.PersonCompanies(ctx, employee.ID); len(members) != 0 {
		t.Fatalf("removed employee memberships = %+v", members)
	}
	if _, err := e.svc.UpdateGroup(ctx, company, group.ID, identity.GroupAttrs{DisplayName: group.DisplayName, Members: []string{employee.ID}}); err != nil {
		t.Fatal(err)
	}
	if members, _ := e.svc.PersonCompanies(ctx, employee.ID); len(members) != 2 {
		t.Fatalf("reactivated employee memberships = %+v", members)
	}

	a := attrs("employee@example.com")
	a.Active = false
	if _, err := e.svc.UpdateUser(ctx, company, employee.ID, a); err != nil {
		t.Fatal(err)
	}
	if members, _ := e.svc.PersonCompanies(ctx, employee.ID); len(members) != 0 {
		t.Fatalf("deactivated memberships = %+v", members)
	}
	a.Active = true
	if _, err := e.svc.UpdateUser(ctx, company, employee.ID, a); err != nil {
		t.Fatal(err)
	}
	if members, _ := e.svc.PersonCompanies(ctx, employee.ID); len(members) != 2 {
		t.Fatalf("reactivated memberships = %+v", members)
	}

	intern, err := e.svc.CreateUser(ctx, company, attrs("intern@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "clearml-intern", Members: []string{intern.ID}}); err != nil {
		t.Fatal(err)
	}
	if members, _ := e.svc.PersonCompanies(ctx, intern.ID); len(members) != 1 || members[0].Company != company {
		t.Fatalf("intern memberships = %+v", members)
	}
}

func TestSCIMDeleteDeprovisionsEveryCompanyOfThePerson(t *testing.T) {
	groups, err := identity.NewGroupCompanies(identity.GroupCompanies{
		"clearml-employee": {{Company: company, Role: "user"}, {Company: companyB, Role: "user"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := multiEnv(t)
	e.svc.Settings.GroupCompanies = groups
	ctx := context.Background()
	employee, err := e.svc.CreateUser(ctx, company, attrs("leaver@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "clearml-employee", Members: []string{employee.ID}}); err != nil {
		t.Fatal(err)
	}
	members, err := e.svc.PersonCompanies(ctx, employee.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("memberships = %+v, %v", members, err)
	}

	if err := e.svc.DeleteUser(ctx, company, employee.ID); err != nil {
		t.Fatal(err)
	}
	for _, m := range members {
		if access, _ := e.gate.Check(ctx, m.UserID); access.Active {
			t.Errorf("identity %s in %s is still active after SCIM DELETE", m.UserID, m.Company)
		}
	}
}

type failingClear struct {
	identity.UserAdmin
	fail map[string]bool
}

func (f *failingClear) ClearCredentials(ctx context.Context, id string) error {
	if f.fail[id] {
		return errors.New("injected failure")
	}
	return f.UserAdmin.ClearCredentials(ctx, id)
}

func TestSCIMDeleteRetryAfterPartialFailure(t *testing.T) {
	groups, err := identity.NewGroupCompanies(identity.GroupCompanies{
		"clearml-employee": {{Company: company, Role: "user"}, {Company: companyB, Role: "user"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := multiEnv(t)
	e.svc.Settings.GroupCompanies = groups
	ctx := context.Background()
	employee, err := e.svc.CreateUser(ctx, company, attrs("partial@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: "clearml-employee", Members: []string{employee.ID}}); err != nil {
		t.Fatal(err)
	}
	members, err := e.svc.PersonCompanies(ctx, employee.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("memberships = %+v, %v", members, err)
	}
	fail := &failingClear{UserAdmin: e.svc.Users, fail: map[string]bool{}}
	for _, m := range members {
		if m.UserID != employee.ID {
			fail.fail[m.UserID] = true
		}
	}
	e.svc.Users = fail

	if err := e.svc.DeleteUser(ctx, company, employee.ID); err == nil {
		t.Fatal("expected the injected failure")
	}
	fail.fail = map[string]bool{}
	if err := e.svc.DeleteUser(ctx, company, employee.ID); err != nil {
		t.Fatalf("retry must succeed, got %v", err)
	}
	for _, m := range members {
		if access, _ := e.gate.Check(ctx, m.UserID); access.Active {
			t.Errorf("identity %s in %s is still active after retry", m.UserID, m.Company)
		}
	}
}
