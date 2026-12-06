package identity

import (
	"fmt"
	"strings"

	auth "github.com/clearml/clearml-server/internal/application/auth/contract"
)

// rolePriority ranks the roles a group can grant, strongest first.
var rolePriority = []string{auth.RoleAdmin, auth.RoleSuperuser, auth.RoleUser, auth.RoleAnnotator, auth.RoleGuest}

// RoleMapping maps a lower-cased group name to a company role.
type RoleMapping map[string]string

// NewRoleMapping validates a group to role table. System roles cannot be granted by a group.
func NewRoleMapping(raw map[string]string) (RoleMapping, error) {
	m := make(RoleMapping, len(raw))
	for group, role := range raw {
		if !validGrant(role) {
			return nil, fmt.Errorf("group %q: role %q cannot be granted by a group", group, role)
		}
		name := strings.ToLower(strings.TrimSpace(group))
		if name == "" {
			return nil, fmt.Errorf("empty group name in role mapping")
		}
		m[name] = role
	}
	return m, nil
}

func validGrant(role string) bool {
	for _, r := range rolePriority {
		if r == role {
			return true
		}
	}
	return false
}

// ValidRole reports whether role can be a default role of provisioned users.
func ValidRole(role string) bool { return validGrant(role) }

func (m RoleMapping) strongest(groups []string, best int) int {
	for _, g := range groups {
		role, ok := m[strings.ToLower(strings.TrimSpace(g))]
		if !ok {
			continue
		}
		for rank, r := range rolePriority {
			if r == role && rank < best {
				best = rank
			}
		}
	}
	return best
}

// RoleSource is one group list together with the mapping that interprets it.
type RoleSource struct {
	Mapping RoleMapping
	Groups  []string
}

// ResolveRole picks the strongest role granted by any source. managed is false when no source has a mapping,
// in which case the identity provider does not decide the role.
func ResolveRole(defaultRole string, sources ...RoleSource) (role string, managed bool) {
	best := len(rolePriority)
	for _, s := range sources {
		if len(s.Mapping) == 0 {
			continue
		}
		managed = true
		best = s.Mapping.strongest(s.Groups, best)
	}
	if !managed {
		return "", false
	}
	if best == len(rolePriority) {
		return defaultRole, true
	}
	return rolePriority[best], true
}
