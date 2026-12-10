package identity

import "context"

// AccessSync keeps project grants and their cache in step with group changes (docs/auth/rbac.md §1.6).
type AccessSync interface {
	// RenameGroup rewrites the grants of a group whose name changed.
	RenameGroup(ctx context.Context, company, from, to string) error
	// InvalidateUser drops the cached groups of the user.
	InvalidateUser(userID string)
}

// accessMembersChanged tells the access cache that the groups of these users changed.
func (s *Service) accessMembersChanged(userIDs []string) {
	if s.Access == nil {
		return
	}
	for _, id := range userIDs {
		s.Access.InvalidateUser(id)
	}
}

// accessGroupRenamed moves the grants of a renamed group; it does nothing when the name is unchanged.
func (s *Service) accessGroupRenamed(ctx context.Context, company, from, to string) error {
	if s.Access == nil || from == to {
		return nil
	}
	return s.Access.RenameGroup(ctx, company, from, to)
}
