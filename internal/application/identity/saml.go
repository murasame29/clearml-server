package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

func newGroupID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// SAMLLogin is a verified assertion reduced to what provisioning needs.
type SAMLLogin struct {
	Provider    string
	Company     string
	Subject     string
	Email       string
	DisplayName string
	GivenName   string
	FamilyName  string
	Groups      []string
	// JIT allows creating the user on first sign-in.
	JIT         bool
	DefaultRole string
	// LinkByEmail allows linking an existing, not yet SAML-linked user by e-mail. The e-mail is IdP-asserted,
	// so enable it only for an IdP that verifies e-mail ownership.
	LinkByEmail bool
	// GroupCompanies is not empty when the provider maps groups to companies; Company is then only the
	// fallback of UnmappedGroups.
	GroupCompanies GroupCompanies
	UnmappedGroups string
}

// SAMLResult identifies the user that signed in.
type SAMLResult struct {
	UserID  string
	Company string
	Created bool
	// Companies is the number of companies the person can use after this login (multi-company providers only).
	Companies int
}

// provisionOpts adjusts how a missing user is created or linked.
type provisionOpts struct {
	// role overrides the role from the provider mapping.
	role string
	// person is the person ID of the identities the user already has in other companies.
	person string
}

// LoginSAML finds, links or creates the user of a verified assertion and refreshes its name and groups.
func (s *Service) LoginSAML(ctx context.Context, in SAMLLogin) (*SAMLResult, error) {
	if len(in.GroupCompanies) > 0 {
		return s.loginSAMLMulti(ctx, in)
	}
	ident, err := s.Identities.GetBySAML(ctx, in.Provider, in.Subject)
	created := false
	switch {
	case err == nil:
	case errors.Is(err, model.ErrNotFound):
		ident, created, err = s.linkOrCreate(ctx, in, provisionOpts{})
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("look up saml subject: %w", err)
	}
	if ident.Deleted || !ident.Active {
		return nil, ErrUserDisabled
	}
	if err := s.refreshSAML(ctx, ident, in, created); err != nil {
		return nil, err
	}
	return &SAMLResult{UserID: ident.ID, Company: ident.Company, Created: created}, nil
}

func (s *Service) linkOrCreate(ctx context.Context, in SAMLLogin, opts provisionOpts) (*Identity, bool, error) {
	// NameID is never matched against user names: it is attacker-influenced on some IdPs and is not an e-mail proof.
	if in.LinkByEmail && in.Email != "" {
		ident, err := s.Identities.GetByUserName(ctx, in.Company, in.Email)
		switch {
		case errors.Is(err, model.ErrNotFound):
			return s.createOrReject(ctx, in, opts)
		case err != nil:
			return nil, false, fmt.Errorf("look up user name: %w", err)
		case ident.Deleted:
			return s.createOrReject(ctx, in, opts)
		case len(ident.SAML) > 0:
			// Already bound to some identity provider (maybe another): do not rebind.
			return nil, false, ErrLinkConflict
		}
		ident.SAML = append(ident.SAML, SAMLLink{Provider: in.Provider, Subject: in.Subject})
		ident.Source = SourceSCIM + "+" + SourceSAML
		ident.Membership = MembershipBoth
		if opts.person != "" && opts.person != ident.ID {
			ident.PersonID = opts.person
		}
		if err := s.Identities.Update(ctx, ident, false); err != nil {
			if errors.Is(err, model.ErrDuplicate) {
				return nil, false, ErrLinkConflict
			}
			return nil, false, fmt.Errorf("link identity: %w", err)
		}
		return ident, false, nil
	}
	return s.createOrReject(ctx, in, opts)
}

func (s *Service) createOrReject(ctx context.Context, in SAMLLogin, opts provisionOpts) (*Identity, bool, error) {
	if !in.JIT {
		return nil, false, ErrNotProvisioned
	}
	return s.createSAMLUser(ctx, in, opts)
}

func (s *Service) createSAMLUser(ctx context.Context, in SAMLLogin, opts provisionOpts) (*Identity, bool, error) {
	userName := in.Email
	if userName == "" {
		userName = in.Subject
	}
	name := firstNonEmpty(in.DisplayName, strings.TrimSpace(in.GivenName+" "+in.FamilyName), in.Email, in.Subject)
	role := in.DefaultRole
	if mapping := s.Settings.SAMLRoles[in.Provider].Mapping; len(mapping) > 0 {
		role, _ = ResolveRole(in.DefaultRole, RoleSource{Mapping: mapping, Groups: in.Groups})
	}
	if opts.role != "" {
		role = opts.role
	}
	// A person's second user cannot hold the e-mail: the auth e-mail is unique.
	authEmail, identEmail := in.Email, ""
	if opts.person != "" {
		authEmail, identEmail = "", in.Email
	}
	id, err := s.Creator.CreateUser(ctx, name, in.Company, role, authEmail, in.FamilyName, in.GivenName, "")
	if isUniqueError(err) {
		return nil, false, ErrLinkConflict
	}
	if err != nil {
		return nil, false, fmt.Errorf("create user: %w", err)
	}
	ident := &Identity{
		ID: id, Company: in.Company, Active: true, UserName: userName, Source: SourceSAML,
		SAML:     []SAMLLink{{Provider: in.Provider, Subject: in.Subject}},
		PersonID: firstNonEmpty(opts.person, id), Email: identEmail, Membership: MembershipSAMLGroup,
	}
	if err := s.Identities.Insert(ctx, ident); err != nil {
		s.rollbackUser(ctx, id, in.Company)
		if errors.Is(err, model.ErrDuplicate) {
			return nil, false, ErrLinkConflict
		}
		return nil, false, fmt.Errorf("store identity: %w", err)
	}
	return ident, true, nil
}

func (s *Service) refreshSAML(ctx context.Context, ident *Identity, in SAMLLogin, created bool) error {
	link, _ := ident.Link(in.Provider)
	link.Groups = in.Groups
	if err := s.Identities.Update(ctx, ident, false); err != nil {
		return fmt.Errorf("store identity: %w", err)
	}
	if !created {
		if err := s.refreshName(ctx, ident, in); err != nil {
			return err
		}
	}
	groups, err := s.Groups.List(ctx, ident.Company)
	if err != nil {
		return fmt.Errorf("load groups: %w", err)
	}
	if _, err := s.applyRole(ctx, ident, firstNonEmpty(in.DefaultRole, s.Settings.DefaultRole), groups); err != nil {
		return err
	}
	return nil
}

func (s *Service) refreshName(ctx context.Context, ident *Identity, in SAMLLogin) error {
	name := firstNonEmpty(in.DisplayName, strings.TrimSpace(in.GivenName+" "+in.FamilyName))
	if name == "" {
		return nil
	}
	au, err := s.Users.Get(ctx, ident.ID, ident.Company)
	if err != nil {
		return err
	}
	if au.Name == name {
		return nil
	}
	return s.updateNames(ctx, ident.Company, ident.ID, au.Name, UserAttrs{DisplayName: name, GivenName: in.GivenName, FamilyName: in.FamilyName}, false)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
