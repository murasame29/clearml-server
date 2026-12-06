// Package contract holds the auth domain types and ports shared by the application and infrastructure.
package contract

import (
	"context"
	"slices"
	"time"
)

const (
	RoleSystem    = "system"
	RoleRoot      = "root"
	RoleAdmin     = "admin"
	RoleSuperuser = "superuser"
	RoleUser      = "user"
	RoleAnnotator = "annotator"
	RoleGuest     = "guest"
)

func AllRoles() []string {
	return []string{RoleSystem, RoleRoot, RoleAdmin, RoleSuperuser, RoleUser, RoleAnnotator, RoleGuest}
}

func IsSystemRole(role string) bool { return role == RoleSystem || role == RoleRoot }

func IsValidRole(role string) bool {
	return slices.Contains(AllRoles(), role)
}

// IsCompanyRole reports whether role is a non-system role.
func IsCompanyRole(role string) bool { return IsValidRole(role) && !IsSystemRole(role) }

type Credential struct {
	Key          string
	Secret       string
	Label        string
	Created      *time.Time
	LastUsed     *time.Time
	LastUsedFrom string
}

// User is a document of the auth database.
type User struct {
	ID          string
	Name        string
	Created     *time.Time
	Validated   *time.Time
	Role        string
	Company     string
	Credentials []Credential
	Email       string
	Autocreated bool
}

type Company struct {
	ID   string
	Name string
}

// BackendUser is a document of the backend database "user" collection.
type BackendUser struct {
	ID               string
	Company          string
	Name             string
	FamilyName       string
	GivenName        string
	Avatar           string
	Preferences      string
	CreatedInVersion string
	Created          *time.Time
}

// UserStore accesses the auth database users. An empty company matches any company.
type UserStore interface {
	Get(ctx context.Context, id, company string) (*User, error)
	FindByCredentials(ctx context.Context, key, secret string) (*User, error)
	Insert(ctx context.Context, user *User) error
	Delete(ctx context.Context, id, company string) (int64, error)
	// AddCredential stamps the credential's created time and returns it.
	AddCredential(ctx context.Context, id, company string, cred Credential) (int64, time.Time, error)
	SetCredentialLabel(ctx context.Context, id, company, key, label string) (int64, error)
	PullCredential(ctx context.Context, id, company, key string) (int64, error)
	TouchCredential(ctx context.Context, id, key string, at time.Time, from string) error
	SetRole(ctx context.Context, id, company, role string) (matched, modified int64, err error)
	SetName(ctx context.Context, id, name string) error
}

type CompanyStore interface {
	Get(ctx context.Context, id string) (*Company, error)
}

// ListQuery describes a users.get_all style listing.
type ListQuery struct {
	Company    string
	IDs        []string
	NameRegex  string
	OrderBy    []string
	Page       *int
	PageSize   *int
	Projection []string
}

// BackendUserStore accesses backend database users.
type BackendUserStore interface {
	Insert(ctx context.Context, user *BackendUser) error
	Exists(ctx context.Context, id string) (bool, error)
	Delete(ctx context.Context, id string) (int64, error)
	Get(ctx context.Context, id, company string) (*BackendUser, error)
	List(ctx context.Context, q ListQuery) ([]map[string]any, error)
	UpdateFields(ctx context.Context, company, id string, fields map[string]any) (int64, error)
	SetPreferences(ctx context.Context, company, id, preferences string) (int64, error)
	ActiveUserIDs(ctx context.Context, company string, projectIDs, userIDs []string) ([]string, error)
}

// RevocationStore keeps revoked token session IDs until the token expiry.
type RevocationStore interface {
	IsRevoked(ctx context.Context, sessionID string) (bool, error)
	Revoke(ctx context.Context, sessionID string, expiresAt time.Time, now time.Time) error
}

// TokenIdentity is the identity claim of a token.
type TokenIdentity struct {
	User        string `json:"user,omitempty"`
	Company     string `json:"company,omitempty"`
	Role        string `json:"role,omitempty"`
	UserName    string `json:"user_name,omitempty"`
	CompanyName string `json:"company_name,omitempty"`
}

// TokenService issues and validates tokens.
type TokenService interface {
	Create(identity TokenIdentity, expirationSec int64, entities map[string][]string) (string, error)
	Decode(encoded string) (*Token, error)
	Authorize(ctx context.Context, encoded string) (*Token, error)
	IsRevoked(ctx context.Context, token *Token) (bool, error)
	Revoke(ctx context.Context, token *Token) error
}

// Access is the sign-in state of a user that the SSO and SCIM layers manage.
type Access struct {
	Active bool
	// NotBefore invalidates every token issued before it (zero means no limit).
	NotBefore time.Time
}

// AccessGate tells whether a user may authenticate. A user it does not manage is active.
type AccessGate interface {
	Check(ctx context.Context, userID string) (Access, error)
}
