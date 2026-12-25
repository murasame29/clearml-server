package identity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	auth "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

// UserCreator creates the auth and backend user documents.
type UserCreator interface {
	CreateUser(ctx context.Context, name, company, role, email, family, given, avatar string) (string, error)
}

// UserAdmin is the part of the auth user store that provisioning needs.
type UserAdmin interface {
	Get(ctx context.Context, id, company string) (*auth.User, error)
	GetMany(ctx context.Context, company string, ids []string) ([]*auth.User, error)
	Delete(ctx context.Context, id, company string) (int64, error)
	SetRole(ctx context.Context, id, company, role string) (matched, modified int64, err error)
	SetName(ctx context.Context, id, name string) error
	// SetEmail stores the address; an empty address removes it. It returns model.ErrDuplicate when another user has it.
	SetEmail(ctx context.Context, id, email string) error
	ClearCredentials(ctx context.Context, id string) error
}

// ProviderRoles are the role settings of one SAML provider.
type ProviderRoles struct {
	Mapping     RoleMapping
	DefaultRole string
}

// Settings configures provisioning.
type Settings struct {
	// DefaultRole is the role of users created through SCIM.
	DefaultRole string
	// SCIMRoles maps SCIM group names to roles.
	SCIMRoles RoleMapping
	// SAMLRoles holds the role mapping of each SAML provider by ID.
	SAMLRoles map[string]ProviderRoles
	// GroupCompanies enables SCIM group-driven multi-company provisioning.
	GroupCompanies GroupCompanies
	// MaxMembers bounds the members of one group.
	MaxMembers int
}

// Service provisions and updates users on behalf of the identity providers.
type Service struct {
	Identities Store
	Groups     GroupStore
	Users      UserAdmin
	Backend    auth.BackendUserStore
	Creator    UserCreator
	Gate       *Gate
	Settings   Settings
	// Access is nil unless RBAC is enabled.
	Access AccessSync
	// Now is the clock for last_login; it defaults to time.Now.
	Now func() time.Time
}

// UserAttrs are the user attributes SCIM and SAML can set.
type UserAttrs struct {
	UserName    string
	ExternalID  string
	DisplayName string
	GivenName   string
	FamilyName  string
	Email       string
	Active      bool
}

// GroupRef names a group a user belongs to.
type GroupRef struct{ ID, DisplayName string }

// User is an identity together with the auth and backend user fields.
type User struct {
	Identity
	Name       string
	GivenName  string
	FamilyName string
	Email      string
	Role       string
	Groups     []GroupRef
}

func (s *Service) invalidate(id string) {
	if s.Gate != nil {
		s.Gate.Invalidate(id)
	}
	if s.Access != nil {
		s.Access.InvalidateUser(id)
	}
}

func validateAttrs(a *UserAttrs) error {
	a.UserName = strings.TrimSpace(a.UserName)
	if a.UserName == "" {
		return &InvalidError{Message: "userName is required"}
	}
	a.Email = strings.TrimSpace(a.Email)
	if a.DisplayName = strings.TrimSpace(a.DisplayName); a.DisplayName == "" {
		a.DisplayName = strings.TrimSpace(a.GivenName + " " + a.FamilyName)
	}
	if a.DisplayName == "" {
		a.DisplayName = a.UserName
	}
	return nil
}

func isUniqueError(err error) bool {
	return errors.Is(err, model.ErrDuplicate) || apierr.ExpectedUniqueData.Is(err)
}

// CreateUser provisions a user for SCIM.
func (s *Service) CreateUser(ctx context.Context, company string, a UserAttrs) (*User, error) {
	if err := validateAttrs(&a); err != nil {
		return nil, err
	}
	if err := s.checkUnique(ctx, company, "", a); err != nil {
		return nil, err
	}
	id, err := s.Creator.CreateUser(ctx, a.DisplayName, company, s.Settings.DefaultRole, a.Email, a.FamilyName, a.GivenName, "")
	if isUniqueError(err) {
		return nil, &ConflictError{Attribute: "emails"}
	}
	if err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}
	active := a.Active
	if s.scimMultiCompany() {
		active = false
	}
	ident := &Identity{
		ID: id, Company: company, Active: active, SCIMActive: a.Active, UserName: a.UserName, ExternalID: a.ExternalID, Source: SourceSCIM,
	}
	if s.scimMultiCompany() {
		ident.PersonID, ident.Membership = id, MembershipSCIM
	}
	if err := s.Identities.Insert(ctx, ident); err != nil {
		s.rollbackUser(ctx, id, company)
		if errors.Is(err, model.ErrDuplicate) {
			return nil, &ConflictError{Attribute: "userName"}
		}
		return nil, fmt.Errorf("store identity: %w", err)
	}
	return s.GetUser(ctx, company, id)
}

func (s *Service) rollbackUser(ctx context.Context, id, company string) {
	_, _ = s.Users.Delete(ctx, id, company)
	_, _ = s.Backend.Delete(ctx, id)
}

// checkUnique verifies userName and externalId against the other live identities of the company.
func (s *Service) checkUnique(ctx context.Context, company, self string, a UserAttrs) error {
	other, err := s.Identities.GetByUserName(ctx, company, a.UserName)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return fmt.Errorf("look up user name: %w", err)
	}
	if err == nil && other.ID != self && !other.Deleted {
		return &ConflictError{Attribute: "userName"}
	}
	return nil
}

// GetUser returns a user that is not deleted.
func (s *Service) GetUser(ctx context.Context, company, id string) (*User, error) {
	ident, err := s.Identities.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if ident.Company != company || ident.Deleted {
		return nil, model.ErrNotFound
	}
	users, err := s.hydrate(ctx, company, []*Identity{ident})
	if err != nil {
		return nil, err
	}
	return users[0], nil
}

// FindUser looks one user up by id, userName or externalId; a missing user is model.ErrNotFound.
func (s *Service) FindUser(ctx context.Context, company, attr, value string) (*User, error) {
	var ident *Identity
	var err error
	switch strings.ToLower(attr) {
	case "id":
		ident, err = s.Identities.Get(ctx, value)
	case "username":
		ident, err = s.Identities.GetByUserName(ctx, company, value)
	case "externalid":
		ident, err = s.Identities.GetByExternalID(ctx, company, value)
	default:
		return nil, &InvalidError{Message: "unsupported attribute " + attr}
	}
	if err != nil {
		return nil, err
	}
	if ident.Company != company || ident.Deleted {
		return nil, model.ErrNotFound
	}
	users, err := s.hydrate(ctx, company, []*Identity{ident})
	if err != nil {
		return nil, err
	}
	return users[0], nil
}

// ListUsers returns every live user of the company ordered by user name.
func (s *Service) ListUsers(ctx context.Context, company string) ([]*User, error) {
	idents, err := s.Identities.List(ctx, company)
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, company, idents)
}

func (s *Service) hydrate(ctx context.Context, company string, idents []*Identity) ([]*User, error) {
	if len(idents) == 0 {
		return nil, nil
	}
	ids := make([]string, len(idents))
	for i, ident := range idents {
		ids[i] = ident.ID
	}
	authUsers, err := s.Users.GetMany(ctx, company, ids)
	if err != nil {
		return nil, fmt.Errorf("load users: %w", err)
	}
	byID := make(map[string]*auth.User, len(authUsers))
	for _, u := range authUsers {
		byID[u.ID] = u
	}
	backend, err := s.Backend.List(ctx, auth.ListQuery{Company: company, IDs: ids})
	if err != nil {
		return nil, fmt.Errorf("load backend users: %w", err)
	}
	names := make(map[string][2]string, len(backend))
	for _, b := range backend {
		id, _ := b["id"].(string)
		given, _ := b["given_name"].(string)
		family, _ := b["family_name"].(string)
		names[id] = [2]string{given, family}
	}
	groups, err := s.Groups.List(ctx, company)
	if err != nil {
		return nil, fmt.Errorf("load groups: %w", err)
	}
	memberOf := map[string][]GroupRef{}
	for _, g := range groups {
		for _, m := range g.Members {
			memberOf[m] = append(memberOf[m], GroupRef{ID: g.ID, DisplayName: g.DisplayName})
		}
	}
	out := make([]*User, 0, len(idents))
	for _, ident := range idents {
		u := &User{Identity: *ident, Groups: memberOf[ident.ID]}
		if s.scimMultiCompany() {
			u.Active = ident.SCIMActive
		}
		if au := byID[ident.ID]; au != nil {
			u.Name, u.Email, u.Role = au.Name, au.Email, au.Role
		}
		if u.Email == "" {
			u.Email = ident.Email
		}
		u.GivenName, u.FamilyName = names[ident.ID][0], names[ident.ID][1]
		out = append(out, u)
	}
	return out, nil
}

// UpdateUser replaces the attributes of a user (SCIM PUT and PATCH).
func (s *Service) UpdateUser(ctx context.Context, company, id string, a UserAttrs) (*User, error) {
	if err := validateAttrs(&a); err != nil {
		return nil, err
	}
	ident, err := s.Identities.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if ident.Company != company || ident.Deleted {
		return nil, model.ErrNotFound
	}
	if err := s.checkUnique(ctx, company, id, a); err != nil {
		return nil, err
	}
	au, err := s.Users.Get(ctx, id, company)
	if err != nil {
		return nil, err
	}
	if ident.Secondary() {
		ident.Email = a.Email
	} else if a.Email != au.Email {
		if err := s.Users.SetEmail(ctx, id, a.Email); err != nil {
			if isUniqueError(err) {
				return nil, &ConflictError{Attribute: "emails"}
			}
			return nil, fmt.Errorf("set email: %w", err)
		}
	}
	if err := s.updateNames(ctx, company, id, au.Name, a, true); err != nil {
		return nil, err
	}
	invalidate := ident.Active && !a.Active
	ident.UserName, ident.ExternalID = a.UserName, a.ExternalID
	if s.scimMultiCompany() {
		ident.SCIMActive = a.Active
		if len(ident.SAML) > 0 {
			ident.Source, ident.Membership = SourceSCIM+"+"+SourceSAML, MembershipBoth
		} else {
			ident.Source, ident.Membership = SourceSCIM, MembershipSCIM
		}
	} else {
		ident.Active = a.Active
	}
	if err := s.Identities.Update(ctx, ident, invalidate); err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return nil, &ConflictError{Attribute: "userName"}
		}
		return nil, fmt.Errorf("store identity: %w", err)
	}
	s.invalidate(id)
	if s.scimMultiCompany() {
		if err := s.syncSCIMPerson(ctx, company, id); err != nil {
			return nil, err
		}
	}
	return s.GetUser(ctx, company, id)
}

// updateNames writes the display name and, when clearEmpty is set, also empty given and family names.
func (s *Service) updateNames(ctx context.Context, company, id, current string, a UserAttrs, clearEmpty bool) error {
	if a.DisplayName != current {
		if err := s.Users.SetName(ctx, id, a.DisplayName); err != nil {
			return fmt.Errorf("set name: %w", err)
		}
	}
	fields := map[string]any{"name": a.DisplayName}
	if clearEmpty || a.GivenName != "" {
		fields["given_name"] = a.GivenName
	}
	if clearEmpty || a.FamilyName != "" {
		fields["family_name"] = a.FamilyName
	}
	if _, err := s.Backend.UpdateFields(ctx, company, id, fields); err != nil {
		return fmt.Errorf("update backend user: %w", err)
	}
	return nil
}

// DeleteUser logically deletes the user: sign-in stops, API keys and the e-mail are released, history stays.
func (s *Service) DeleteUser(ctx context.Context, company, id string) error {
	ident, err := s.Identities.Get(ctx, id)
	if err != nil {
		return err
	}
	if ident.Company != company || ident.Deleted {
		return model.ErrNotFound
	}
	targets := []*Identity{}
	if !ident.Secondary() {
		siblings, err := s.Identities.ListByPerson(ctx, ident.Person())
		if err != nil {
			return fmt.Errorf("list person identities: %w", err)
		}
		for _, sibling := range siblings {
			if sibling.ID != ident.ID && !sibling.Deleted {
				targets = append(targets, sibling)
			}
		}
	}
	// Primary last: a failed retry stays reachable because the primary is still not deleted.
	targets = append(targets, ident)
	for _, target := range targets {
		if err := s.deleteIdentity(ctx, target); err != nil {
			return err
		}
	}
	return nil
}

// deleteIdentity clears credentials, memberships and sessions of one company identity.
func (s *Service) deleteIdentity(ctx context.Context, ident *Identity) error {
	id, company := ident.ID, ident.Company
	au, err := s.Users.Get(ctx, id, company)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return err
	}
	if au != nil {
		ident.DeletedEmail = au.Email
		if err := s.Users.ClearCredentials(ctx, id); err != nil {
			return fmt.Errorf("clear credentials: %w", err)
		}
		if err := s.Users.SetEmail(ctx, id, ""); err != nil {
			return fmt.Errorf("release email: %w", err)
		}
	}
	ident.Active, ident.Deleted, ident.SAML = false, true, nil
	if err := s.Identities.Update(ctx, ident, true); err != nil {
		return fmt.Errorf("store identity: %w", err)
	}
	if _, err := s.Groups.RemoveMember(ctx, company, id); err != nil {
		return fmt.Errorf("remove from groups: %w", err)
	}
	s.invalidate(id)
	return nil
}

// GroupAttrs are the SCIM group attributes.
type GroupAttrs struct {
	DisplayName string
	ExternalID  string
	Members     []string
}

func (s *Service) normalizeGroup(ctx context.Context, company string, a *GroupAttrs) error {
	if a.DisplayName = strings.TrimSpace(a.DisplayName); a.DisplayName == "" {
		return &InvalidError{Message: "displayName is required"}
	}
	seen := map[string]bool{}
	members := make([]string, 0, len(a.Members))
	for _, m := range a.Members {
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		members = append(members, m)
	}
	if max := s.Settings.MaxMembers; max > 0 && len(members) > max {
		return &InvalidError{Message: fmt.Sprintf("a group can have at most %d members", max)}
	}
	for _, m := range members {
		ident, err := s.Identities.Get(ctx, m)
		if errors.Is(err, model.ErrNotFound) || (err == nil && (ident.Company != company || ident.Deleted)) {
			return &InvalidError{Message: fmt.Sprintf("member %q does not exist", m)}
		}
		if err != nil {
			return err
		}
	}
	a.Members = members
	return nil
}

// CreateGroup creates a group and recomputes the roles of its members.
func (s *Service) CreateGroup(ctx context.Context, company string, a GroupAttrs) (*Group, error) {
	if err := s.normalizeGroup(ctx, company, &a); err != nil {
		return nil, err
	}
	g := &Group{ID: newGroupID(), Company: company, DisplayName: a.DisplayName, ExternalID: a.ExternalID, Members: a.Members}
	if err := s.Groups.Insert(ctx, g); err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return nil, &ConflictError{Attribute: "displayName"}
		}
		return nil, fmt.Errorf("store group: %w", err)
	}
	s.accessMembersChanged(g.Members)
	if s.scimMultiCompany() {
		if err := s.syncSCIMMembers(ctx, company, g.Members); err != nil {
			return nil, err
		}
	} else if err := s.recomputeRoles(ctx, company, g.Members); err != nil {
		return nil, err
	}
	return g, nil
}

// GetGroup returns a group of the company.
func (s *Service) GetGroup(ctx context.Context, company, id string) (*Group, error) {
	g, err := s.Groups.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if g.Company != company {
		return nil, model.ErrNotFound
	}
	return g, nil
}

// ListGroups returns the groups of the company ordered by name.
func (s *Service) ListGroups(ctx context.Context, company string) ([]*Group, error) {
	return s.Groups.List(ctx, company)
}

// UpdateGroup replaces the attributes and members of a group and recomputes the roles of everyone affected.
func (s *Service) UpdateGroup(ctx context.Context, company, id string, a GroupAttrs) (*Group, error) {
	g, err := s.GetGroup(ctx, company, id)
	if err != nil {
		return nil, err
	}
	if err := s.normalizeGroup(ctx, company, &a); err != nil {
		return nil, err
	}
	affected := symmetricDiff(g.Members, a.Members)
	if !strings.EqualFold(g.DisplayName, a.DisplayName) {
		affected = union(g.Members, a.Members)
	}
	oldName := g.DisplayName
	g.DisplayName, g.ExternalID, g.Members = a.DisplayName, a.ExternalID, a.Members
	if err := s.Groups.Update(ctx, g); err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return nil, &ConflictError{Attribute: "displayName"}
		}
		return nil, fmt.Errorf("store group: %w", err)
	}
	if err := s.accessGroupRenamed(ctx, company, oldName, g.DisplayName); err != nil {
		return nil, fmt.Errorf("rename group grants: %w", err)
	}
	s.accessMembersChanged(affected)
	if s.scimMultiCompany() {
		if err := s.syncSCIMMembers(ctx, company, affected); err != nil {
			return nil, err
		}
	} else if err := s.recomputeRoles(ctx, company, affected); err != nil {
		return nil, err
	}
	return g, nil
}

// DeleteGroup removes a group and recomputes the roles of its members.
func (s *Service) DeleteGroup(ctx context.Context, company, id string) error {
	g, err := s.GetGroup(ctx, company, id)
	if err != nil {
		return err
	}
	if err := s.Groups.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	s.accessMembersChanged(g.Members)
	if s.scimMultiCompany() {
		return s.syncSCIMMembers(ctx, company, g.Members)
	}
	return s.recomputeRoles(ctx, company, g.Members)
}

func symmetricDiff(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	for _, x := range b {
		if !slices.Contains(a, x) {
			out = append(out, x)
		}
	}
	return out
}

func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// recomputeRoles applies the group to role mappings to the users.
func (s *Service) recomputeRoles(ctx context.Context, company string, userIDs []string) error {
	if len(userIDs) == 0 || !s.rolesManaged() {
		return nil
	}
	groups, err := s.Groups.List(ctx, company)
	if err != nil {
		return fmt.Errorf("load groups: %w", err)
	}
	for _, id := range userIDs {
		ident, err := s.Identities.Get(ctx, id)
		if errors.Is(err, model.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := s.applyRole(ctx, ident, s.Settings.DefaultRole, groups); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) rolesManaged() bool {
	if len(s.Settings.SCIMRoles) > 0 {
		return true
	}
	for _, p := range s.Settings.SAMLRoles {
		if len(p.Mapping) > 0 {
			return true
		}
	}
	return false
}

// applyRole recomputes the role of the identity from its SCIM groups and the SAML groups of its links.
// It reports whether the role changed.
func (s *Service) applyRole(ctx context.Context, ident *Identity, defaultRole string, groups []*Group) (bool, error) {
	var scimGroups []string
	for _, g := range groups {
		if slices.Contains(g.Members, ident.ID) {
			scimGroups = append(scimGroups, g.DisplayName)
		}
	}
	sources := []RoleSource{{Mapping: s.Settings.SCIMRoles, Groups: scimGroups}}
	for _, link := range ident.SAML {
		sources = append(sources, RoleSource{Mapping: s.Settings.SAMLRoles[link.Provider].Mapping, Groups: link.Groups})
	}
	role, managed := ResolveRole(defaultRole, sources...)
	if !managed {
		return false, nil
	}
	au, err := s.Users.Get(ctx, ident.ID, ident.Company)
	if err != nil {
		return false, err
	}
	if auth.IsSystemRole(au.Role) || au.Role == role {
		return false, nil
	}
	if _, _, err := s.Users.SetRole(ctx, ident.ID, ident.Company, role); err != nil {
		return false, fmt.Errorf("set role: %w", err)
	}
	if err := s.Identities.Update(ctx, ident, true); err != nil {
		return false, fmt.Errorf("store identity: %w", err)
	}
	s.invalidate(ident.ID)
	return true, nil
}
