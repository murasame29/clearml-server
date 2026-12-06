package scim

import (
	"context"
	"errors"
	"sort"
	"strings"

	filter "github.com/scim2/filter-parser/v2"

	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/model"
)

const (
	defaultCount = 100
	// defaultMaxResults bounds count when the configuration leaves it unset.
	defaultMaxResults = 200
)

// Service answers SCIM requests for one company at a time. Methods take the base URL that links in meta.location are built from.
type Service struct {
	Identity   *identity.Service
	MaxResults int
}

func (s *Service) maxResults() int {
	if s.MaxResults > 0 {
		return s.MaxResults
	}
	return defaultMaxResults
}

// Page is the paging window of a list request.
type Page struct {
	StartIndex int
	Count      int
	// CountSet is false when the client sent no count.
	CountSet bool
}

func (s *Service) window(p Page, total int) (from, to, start, count int) {
	start = max(p.StartIndex, 1)
	count = defaultCount
	if p.CountSet {
		count = max(p.Count, 0)
	}
	count = min(count, s.maxResults())
	from = min(start-1, total)
	to = min(from+count, total)
	return from, to, start, count
}

func listResponse(resources []map[string]any, total, start int) map[string]any {
	if resources == nil {
		resources = []map[string]any{}
	}
	return map[string]any{
		"schemas": []string{SchemaListResponse}, "totalResults": total, "startIndex": start,
		"itemsPerPage": len(resources), "Resources": resources,
	}
}

// ListUsers returns the users that match the filter, ordered by userName.
func (s *Service) ListUsers(ctx context.Context, company, base, rawFilter string, page Page) (map[string]any, error) {
	var users []*identity.User
	expr, err := s.parseOptional(rawFilter)
	if err != nil {
		return nil, err
	}
	if attr, value, ok := simpleEquality(expr); ok && (attr == "username" || attr == "externalid" || attr == "id") {
		u, err := s.Identity.FindUser(ctx, company, attr, value)
		switch {
		case err == nil:
			if !exactMatch(attr, u, value) {
				break
			}
			users = []*identity.User{u}
		case !errors.Is(err, model.ErrNotFound):
			return nil, fromIdentity("User", value, err)
		}
	} else {
		all, err := s.Identity.ListUsers(ctx, company)
		if err != nil {
			return nil, err
		}
		for _, u := range all {
			if expr == nil || evalOn(expr, resourceLookup(userResource(u, base))) {
				users = append(users, u)
			}
		}
	}
	sort.SliceStable(users, func(i, j int) bool { return strings.ToLower(users[i].UserName) < strings.ToLower(users[j].UserName) })
	from, to, start, _ := s.window(page, len(users))
	out := make([]map[string]any, 0, to-from)
	for _, u := range users[from:to] {
		out = append(out, userResource(u, base))
	}
	return listResponse(out, len(users), start), nil
}

func (s *Service) parseOptional(raw string) (filter.Expression, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	return parseFilter(raw)
}

// simpleEquality recognizes `attr eq "value"` without sub-attributes, the form IdPs use to look a user up.
func simpleEquality(expr filter.Expression) (attr, value string, ok bool) {
	e, isAttr := expr.(*filter.AttributeExpression)
	if !isAttr || e.Operator != filter.EQ || e.AttributePath.SubAttribute != nil || e.AttributePath.URIPrefix != nil {
		return "", "", false
	}
	v, isString := e.CompareValue.(string)
	return strings.ToLower(e.AttributePath.AttributeName), v, isString
}

// exactMatch re-checks the case rules the store lookup cannot express (id and externalId are case sensitive).
func exactMatch(attr string, u *identity.User, value string) bool {
	switch attr {
	case "id":
		return u.ID == value
	case "externalid":
		return u.ExternalID == value
	}
	return true
}

// GetUser returns one user.
func (s *Service) GetUser(ctx context.Context, company, base, id string) (map[string]any, error) {
	u, err := s.Identity.GetUser(ctx, company, id)
	if err != nil {
		return nil, fromIdentity("User", id, err)
	}
	return userResource(u, base), nil
}

// CreateUser creates a user from a POST body.
func (s *Service) CreateUser(ctx context.Context, company, base string, body map[string]any) (map[string]any, error) {
	doc, err := parseUser(body)
	if err != nil {
		return nil, err
	}
	u, err := s.Identity.CreateUser(ctx, company, doc.attrs())
	if err != nil {
		return nil, fromIdentity("User", doc.UserName, err)
	}
	return userResource(u, base), nil
}

// ReplaceUser handles PUT: attributes missing from the body are cleared.
func (s *Service) ReplaceUser(ctx context.Context, company, base, id string, body map[string]any) (map[string]any, error) {
	doc, err := parseUser(body)
	if err != nil {
		return nil, err
	}
	u, err := s.Identity.UpdateUser(ctx, company, id, doc.attrs())
	if err != nil {
		return nil, fromIdentity("User", id, err)
	}
	return userResource(u, base), nil
}

// PatchUser applies a PatchOp message atomically.
func (s *Service) PatchUser(ctx context.Context, company, base, id string, body map[string]any) (map[string]any, error) {
	ops, err := parsePatch(body)
	if err != nil {
		return nil, err
	}
	current, err := s.Identity.GetUser(ctx, company, id)
	if err != nil {
		return nil, fromIdentity("User", id, err)
	}
	doc := docFromUser(current)
	if err := applyUserPatch(doc, ops); err != nil {
		return nil, err
	}
	u, err := s.Identity.UpdateUser(ctx, company, id, doc.attrs())
	if err != nil {
		return nil, fromIdentity("User", id, err)
	}
	return userResource(u, base), nil
}

// DeleteUser logically deletes a user.
func (s *Service) DeleteUser(ctx context.Context, company, id string) error {
	return fromIdentity("User", id, s.Identity.DeleteUser(ctx, company, id))
}

func (s *Service) memberNames(ctx context.Context, company string) (map[string]string, error) {
	users, err := s.Identity.ListUsers(ctx, company)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(users))
	for _, u := range users {
		names[u.ID] = u.Name
	}
	return names, nil
}

// ListGroups returns the groups that match the filter, ordered by displayName.
func (s *Service) ListGroups(ctx context.Context, company, base, rawFilter string, page Page) (map[string]any, error) {
	expr, err := s.parseOptional(rawFilter)
	if err != nil {
		return nil, err
	}
	groups, err := s.Identity.ListGroups(ctx, company)
	if err != nil {
		return nil, err
	}
	names, err := s.memberNames(ctx, company)
	if err != nil {
		return nil, err
	}
	var matched []map[string]any
	for _, g := range groups {
		res := groupResource(g, names, base)
		if expr == nil || evalOn(expr, resourceLookup(res)) {
			matched = append(matched, res)
		}
	}
	from, to, start, _ := s.window(page, len(matched))
	return listResponse(matched[from:to], len(matched), start), nil
}

// GetGroup returns one group.
func (s *Service) GetGroup(ctx context.Context, company, base, id string) (map[string]any, error) {
	g, err := s.Identity.GetGroup(ctx, company, id)
	if err != nil {
		return nil, fromIdentity("Group", id, err)
	}
	names, err := s.memberNames(ctx, company)
	if err != nil {
		return nil, err
	}
	return groupResource(g, names, base), nil
}

func (s *Service) groupResult(ctx context.Context, company, base string, g *identity.Group) (map[string]any, error) {
	names, err := s.memberNames(ctx, company)
	if err != nil {
		return nil, err
	}
	return groupResource(g, names, base), nil
}

// CreateGroup creates a group from a POST body.
func (s *Service) CreateGroup(ctx context.Context, company, base string, body map[string]any) (map[string]any, error) {
	doc, err := parseGroup(body)
	if err != nil {
		return nil, err
	}
	g, err := s.Identity.CreateGroup(ctx, company, identity.GroupAttrs{DisplayName: doc.DisplayName, ExternalID: doc.ExternalID, Members: doc.Members})
	if err != nil {
		return nil, fromIdentity("Group", doc.DisplayName, err)
	}
	return s.groupResult(ctx, company, base, g)
}

// ReplaceGroup handles PUT on a group.
func (s *Service) ReplaceGroup(ctx context.Context, company, base, id string, body map[string]any) (map[string]any, error) {
	doc, err := parseGroup(body)
	if err != nil {
		return nil, err
	}
	g, err := s.Identity.UpdateGroup(ctx, company, id, identity.GroupAttrs{DisplayName: doc.DisplayName, ExternalID: doc.ExternalID, Members: doc.Members})
	if err != nil {
		return nil, fromIdentity("Group", id, err)
	}
	return s.groupResult(ctx, company, base, g)
}

// PatchGroup applies a PatchOp message atomically.
func (s *Service) PatchGroup(ctx context.Context, company, base, id string, body map[string]any) (map[string]any, error) {
	ops, err := parsePatch(body)
	if err != nil {
		return nil, err
	}
	current, err := s.Identity.GetGroup(ctx, company, id)
	if err != nil {
		return nil, fromIdentity("Group", id, err)
	}
	doc := &groupDoc{DisplayName: current.DisplayName, ExternalID: current.ExternalID, Members: append([]string(nil), current.Members...)}
	if err := applyGroupPatch(doc, ops); err != nil {
		return nil, err
	}
	g, err := s.Identity.UpdateGroup(ctx, company, id, identity.GroupAttrs{DisplayName: doc.DisplayName, ExternalID: doc.ExternalID, Members: doc.Members})
	if err != nil {
		return nil, fromIdentity("Group", id, err)
	}
	return s.groupResult(ctx, company, base, g)
}

// DeleteGroup removes a group.
func (s *Service) DeleteGroup(ctx context.Context, company, id string) error {
	return fromIdentity("Group", id, s.Identity.DeleteGroup(ctx, company, id))
}
