// Package identity holds the SSO and SCIM managed identity of a user: provisioning, role mapping and the access gate.
package identity

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Sources of an identity.
const (
	SourceSCIM = "scim"
	SourceSAML = "saml"
)

// SAMLLink binds a user to the subject an identity provider asserts for it.
type SAMLLink struct {
	Provider string
	Subject  string
	// Groups are the group names of the latest login through this provider.
	Groups []string
}

// Membership values: what makes the identity belong to its company (docs/auth/rbac.md §1.3).
const (
	MembershipSCIM      = "scim"
	MembershipSAMLGroup = "saml-group"
	MembershipBoth      = "both"
)

// Identity is the SSO/SCIM state of a user. Its ID is the auth user ID.
type Identity struct {
	ID      string
	Company string
	// PersonID is shared by the identities of one person in different companies; empty means the ID itself.
	PersonID string
	// Email is kept here when the auth user cannot hold it because another company's user already has it.
	Email string
	// LastLogin is the latest SAML sign-in, used to pick the company after login.
	LastLogin time.Time
	// Membership is empty for identities created before multi-company support; MembershipKind derives it.
	Membership string
	// SCIMActive is the provisioning-level active flag; Active is the effective company membership.
	SCIMActive   bool
	Active       bool
	Deleted      bool
	UserName     string
	ExternalID   string
	Source       string
	SAML         []SAMLLink
	NotBefore    time.Time
	Created      time.Time
	LastModified time.Time
	Version      int64
	DeletedAt    time.Time
	DeletedEmail string
}

// Person returns the ID that ties the identities of one person together.
func (i *Identity) Person() string {
	if i.PersonID != "" {
		return i.PersonID
	}
	return i.ID
}

// Secondary reports whether the auth user of this identity has no e-mail of its own.
func (i *Identity) Secondary() bool { return i.PersonID != "" && i.PersonID != i.ID }

// MembershipKind returns what makes the identity belong to its company.
func (i *Identity) MembershipKind() string {
	switch {
	case i.Membership != "":
		return i.Membership
	case i.Source == SourceSAML:
		return MembershipSAMLGroup
	case i.Source == SourceSCIM+"+"+SourceSAML:
		return MembershipBoth
	}
	return MembershipSCIM
}

// Link returns the link of the provider, if any.
func (i *Identity) Link(provider string) (*SAMLLink, bool) {
	for n := range i.SAML {
		if i.SAML[n].Provider == provider {
			return &i.SAML[n], true
		}
	}
	return nil, false
}

// Group is a SCIM group.
type Group struct {
	ID           string
	Company      string
	DisplayName  string
	ExternalID   string
	Members      []string
	Created      time.Time
	LastModified time.Time
	Version      int64
}

// Store keeps identities. Get methods return model.ErrNotFound; writes return model.ErrDuplicate on a unique index violation.
type Store interface {
	Get(ctx context.Context, id string) (*Identity, error)
	GetByUserName(ctx context.Context, company, userName string) (*Identity, error)
	GetByExternalID(ctx context.Context, company, externalID string) (*Identity, error)
	GetBySAML(ctx context.Context, provider, subject string) (*Identity, error)
	// ListBySAML returns every identity (one per company) bound to the subject that is not deleted.
	ListBySAML(ctx context.Context, provider, subject string) ([]*Identity, error)
	// ListByPerson returns the identities of the person that are not deleted, including the one whose ID is personID.
	ListByPerson(ctx context.Context, personID string) ([]*Identity, error)
	// List returns the identities of the company that are not deleted, ordered by user name.
	List(ctx context.Context, company string) ([]*Identity, error)
	// Insert stamps Created, LastModified and Version.
	Insert(ctx context.Context, ident *Identity) error
	// Update writes the mutable fields and bumps Version and LastModified. With invalidate the store also sets NotBefore to now;
	// with Deleted it stamps DeletedAt.
	Update(ctx context.Context, ident *Identity, invalidate bool) error
}

// RevocationTime is the NotBefore for a revocation at now. Token iat has second precision, so it rounds up
// to make tokens issued earlier in the same second invalid too (docs/auth/sso-scim.md §4.6).
func RevocationTime(now time.Time) time.Time {
	nb := now.Truncate(time.Second)
	if nb.Before(now) {
		nb = nb.Add(time.Second)
	}
	return nb
}

// GroupStore keeps SCIM groups.
type GroupStore interface {
	Get(ctx context.Context, id string) (*Group, error)
	GetByName(ctx context.Context, company, displayName string) (*Group, error)
	List(ctx context.Context, company string) ([]*Group, error)
	Insert(ctx context.Context, g *Group) error
	Update(ctx context.Context, g *Group) error
	Delete(ctx context.Context, id string) error
	// RemoveMember drops the user from every group and returns the IDs of the groups that changed.
	RemoveMember(ctx context.Context, company, userID string) ([]string, error)
}

// ConflictError reports a violated uniqueness constraint on a SCIM attribute.
type ConflictError struct{ Attribute string }

func (e *ConflictError) Error() string { return fmt.Sprintf("%s is already in use", e.Attribute) }

// InvalidError reports a value that cannot be stored.
type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

var (
	// ErrUserDisabled is returned when a deactivated or deleted user signs in.
	ErrUserDisabled = errors.New("user is deactivated")
	// ErrNotProvisioned is returned when the user is unknown and just-in-time provisioning is off.
	ErrNotProvisioned = errors.New("user is not provisioned")
	// ErrLinkConflict is returned when the user exists but cannot be bound to the asserted subject.
	ErrLinkConflict = errors.New("user cannot be linked to the identity provider subject")
)
