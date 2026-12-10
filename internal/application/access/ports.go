package access

import (
	"context"
	"time"
)

// Roles that bypass project grants (docs/auth/rbac.md §3.6) and the role that is capped at View.
const (
	roleSystem = "system"
	roleRoot   = "root"
	roleAdmin  = "admin"
	roleGuest  = "guest"
)

// IsAdmin reports whether the role has Manage on every project.
func IsAdmin(role string) bool {
	return role == roleAdmin || role == roleSystem || role == roleRoot
}

// Grant gives a group a level on a project and, through the project path, on its descendants.
type Grant struct {
	ID           string
	Company      string
	Project      string
	Group        string
	Level        Level
	Created      time.Time
	CreatedBy    string
	LastModified time.Time
}

// GrantFilter narrows a grant query; empty fields do not filter.
type GrantFilter struct {
	Projects []string
	Group    string
	Level    Level
}

// Node is a project with the IDs of its ancestors, parent last.
type Node struct {
	ID   string
	Name string
	Path []string
}

// GrantStore keeps the grants of the project_access collection.
type GrantStore interface {
	// List returns every grant of the company.
	List(ctx context.Context, company string) ([]Grant, error)
	Find(ctx context.Context, company string, f GrantFilter) ([]Grant, error)
	GetMany(ctx context.Context, company string, ids []string) ([]Grant, error)
	// Upsert creates the grant or overwrites the level of the same (project, group) and returns the stored grant.
	Upsert(ctx context.Context, g Grant) (Grant, error)
	SetLevel(ctx context.Context, company, id string, level Level) (Grant, error)
	Delete(ctx context.Context, company string, ids []string) (int64, error)
	// RenameGroup moves the grants of one group name to another; on a clash the higher level wins.
	RenameGroup(ctx context.Context, company, from, to string) (int64, error)
}

// ProjectSource reads the project tree.
type ProjectSource interface {
	// Subtrees returns the projects with the given IDs and all their descendants.
	Subtrees(ctx context.Context, company string, roots []string) ([]Node, error)
	// Get returns the existing projects among ids.
	Get(ctx context.Context, company string, ids []string) ([]Node, error)
}

// GroupInfo is a group known to the identity store.
type GroupInfo struct {
	Name    string
	Members int
}

// GroupSource reads the group memberships of users.
type GroupSource interface {
	// UserGroups returns the names of the SCIM groups and the SAML groups of the user.
	UserGroups(ctx context.Context, company, userID string) ([]string, error)
	// SCIMGroups lists the SCIM groups of the company.
	SCIMGroups(ctx context.Context, company string) ([]GroupInfo, error)
}
