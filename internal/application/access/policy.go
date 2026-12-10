// Package access decides what a caller may do with a project. The design is docs/auth/rbac.md.
package access

import (
	"context"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

// Level is the effective permission on a project. The zero value is None.
type Level int

// Levels are ordered: a higher level includes everything below it.
const (
	None Level = iota
	View
	Edit
	Manage
)

var levelNames = [...]string{"none", "view", "edit", "manage"}

// String returns the wire name of the level.
func (l Level) String() string {
	if l < None || int(l) >= len(levelNames) {
		return levelNames[None]
	}
	return levelNames[l]
}

// ParseLevel parses a wire name. None is not a valid grant, so only view, edit and manage are accepted.
func ParseLevel(s string) (Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "view":
		return View, true
	case "edit":
		return Edit, true
	case "manage":
		return Manage, true
	}
	return None, false
}

// Min returns the lower of two levels.
func Min(a, b Level) Level {
	if a < b {
		return a
	}
	return b
}

// Policy answers access questions for one caller. Callers skip all work when Enabled is false.
type Policy interface {
	// Enabled is false for the no-op policy.
	Enabled() bool
	Level(ctx context.Context, id *model.Identity, projectID string) (Level, error)
	// DeniedProjects returns the project IDs the caller cannot read (nil means no restriction).
	DeniedProjects(ctx context.Context, id *model.Identity) ([]string, error)
	// ListableDenied is DeniedProjects minus the ancestors of readable projects, which stay visible by name.
	ListableDenied(ctx context.Context, id *model.Identity) ([]string, error)
}

// Disabled is the policy when RBAC is off: everything is allowed and nothing is filtered.
type Disabled struct{}

var _ Policy = Disabled{}

// Enabled reports false.
func (Disabled) Enabled() bool { return false }

// Level always returns Manage.
func (Disabled) Level(context.Context, *model.Identity, string) (Level, error) { return Manage, nil }

// DeniedProjects returns nil.
func (Disabled) DeniedProjects(context.Context, *model.Identity) ([]string, error) { return nil, nil }

// ListableDenied returns nil.
func (Disabled) ListableDenied(context.Context, *model.Identity) ([]string, error) { return nil, nil }
