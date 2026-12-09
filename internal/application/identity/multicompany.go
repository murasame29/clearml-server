package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	auth "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/model"
)

// Values of unmapped_groups: what to do when no group of the assertion maps to a company.
const (
	UnmappedDeny            = "deny"
	UnmappedProviderCompany = "provider_company"
)

// ErrNotMember is returned when the person has no active identity in the requested company.
var ErrNotMember = errors.New("not a member of the company")

// GroupCompanyGrant is the company and role a SAML group grants (docs/auth/rbac.md §1.5).
type GroupCompanyGrant struct {
	Company string `json:"company"`
	Role    string `json:"role"`
}

// GroupCompanies maps a lower-cased group name to the company grants it provides.
type GroupCompanies map[string][]GroupCompanyGrant

// UnmarshalJSON accepts both the legacy single grant and a list of grants per group.
func (m *GroupCompanies) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	out := make(GroupCompanies, len(raw))
	for group, value := range raw {
		var grants []GroupCompanyGrant
		if err := json.Unmarshal(value, &grants); err != nil {
			var grant GroupCompanyGrant
			if singleErr := json.Unmarshal(value, &grant); singleErr != nil {
				return fmt.Errorf("group %q: grant must be an object or a list: %w", group, err)
			}
			grants = []GroupCompanyGrant{grant}
		}
		out[group] = grants
	}
	*m = out
	return nil
}

type groupGrantInput interface {
	GroupCompanyGrant | []GroupCompanyGrant
}

// NewGroupCompanies validates and normalizes a group-to-companies table.
func NewGroupCompanies[T groupGrantInput](raw map[string]T) (GroupCompanies, error) {
	m := make(GroupCompanies, len(raw))
	for group, value := range raw {
		name := strings.ToLower(strings.TrimSpace(group))
		if name == "" {
			return nil, errors.New("empty group name in group_companies")
		}
		var grants []GroupCompanyGrant
		switch g := any(value).(type) {
		case GroupCompanyGrant:
			grants = []GroupCompanyGrant{g}
		case []GroupCompanyGrant:
			grants = slices.Clone(g)
		}
		if len(grants) == 0 {
			return nil, fmt.Errorf("group %q: at least one grant is required", group)
		}
		seen := map[string]bool{}
		for i := range grants {
			grant := &grants[i]
			grant.Company = strings.TrimSpace(grant.Company)
			if grant.Company == "" {
				return nil, fmt.Errorf("group %q: company is required", group)
			}
			if seen[grant.Company] {
				return nil, fmt.Errorf("group %q: company %q is granted twice", group, grant.Company)
			}
			seen[grant.Company] = true
			if grant.Role == "" {
				grant.Role = auth.RoleUser
			}
			if !validGrant(grant.Role) {
				return nil, fmt.Errorf("group %q: role %q cannot be granted by a group", group, grant.Role)
			}
		}
		m[name] = grants
	}
	return m, nil
}

// Resolve returns the strongest role per company over the groups the user belongs to.
func (m GroupCompanies) Resolve(groups []string) map[string]string {
	rank := map[string]int{}
	for _, group := range groups {
		for _, grant := range m[strings.ToLower(strings.TrimSpace(group))] {
			r := slices.Index(rolePriority, grant.Role)
			if cur, seen := rank[grant.Company]; !seen || r < cur {
				rank[grant.Company] = r
			}
		}
	}
	out := make(map[string]string, len(rank))
	for company, r := range rank {
		out[company] = rolePriority[r]
	}
	return out
}

// PersonCompany is one company the person can work in.
type PersonCompany struct {
	Company string
	UserID  string
	Role    string
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) loginSAMLMulti(ctx context.Context, in SAMLLogin) (*SAMLResult, error) {
	existing, err := s.Identities.ListBySAML(ctx, in.Provider, in.Subject)
	if err != nil {
		return nil, fmt.Errorf("look up saml subject: %w", err)
	}
	grants := in.GroupCompanies.Resolve(in.Groups)
	if len(grants) == 0 && in.UnmappedGroups == UnmappedProviderCompany {
		grants = map[string]string{in.Company: in.DefaultRole}
	}
	if err := s.dropMemberships(ctx, existing, grants); err != nil {
		return nil, err
	}
	if len(grants) == 0 {
		return nil, ErrNotProvisioned
	}
	person := ""
	byCompany := map[string]*Identity{}
	for _, ident := range existing {
		byCompany[ident.Company] = ident
		if person == "" {
			person = ident.Person()
		}
	}
	companies := make([]string, 0, len(grants))
	for c := range grants {
		companies = append(companies, c)
	}
	sort.Strings(companies)

	var usable []*Identity
	created := map[string]bool{}
	var disabled, unprovisioned bool
	for _, company := range companies {
		ident := byCompany[company]
		if ident == nil {
			made, wasCreated, err := s.provisionSAML(ctx, in, company, grants[company], person)
			if errors.Is(err, ErrNotProvisioned) {
				unprovisioned = true
				continue
			}
			if err != nil {
				return nil, err
			}
			ident = made
			created[company] = wasCreated
			if person == "" {
				person = ident.Person()
			}
		} else if !ident.Active {
			if ident.MembershipKind() != MembershipSAMLGroup {
				disabled = true
				continue
			}
			ident.Active = true
		}
		if err := s.refreshMember(ctx, ident, in, grants[company], created[company]); err != nil {
			return nil, err
		}
		usable = append(usable, ident)
	}
	if len(usable) == 0 {
		if disabled && !unprovisioned {
			return nil, ErrUserDisabled
		}
		return nil, ErrNotProvisioned
	}
	chosen := latestLogin(usable)
	chosen.LastLogin = s.now()
	if err := s.Identities.Update(ctx, chosen, false); err != nil {
		return nil, fmt.Errorf("store identity: %w", err)
	}
	return &SAMLResult{UserID: chosen.ID, Company: chosen.Company, Created: created[chosen.Company], Companies: len(usable)}, nil
}

// latestLogin picks the identity of the latest sign-in; without one, the company with the smallest ID.
func latestLogin(idents []*Identity) *Identity {
	best := idents[0]
	for _, i := range idents[1:] {
		if i.LastLogin.After(best.LastLogin) || (i.LastLogin.Equal(best.LastLogin) && i.Company < best.Company) {
			best = i
		}
	}
	return best
}

// dropMemberships deactivates the identities whose company no group grants any more. Memberships that SCIM
// provides stay: SCIM is the source of truth for them.
func (s *Service) dropMemberships(ctx context.Context, existing []*Identity, grants map[string]string) error {
	for _, ident := range existing {
		if _, granted := grants[ident.Company]; granted || !ident.Active || ident.MembershipKind() != MembershipSAMLGroup {
			continue
		}
		ident.Active = false
		if err := s.Identities.Update(ctx, ident, true); err != nil {
			return fmt.Errorf("deactivate identity: %w", err)
		}
		s.invalidate(ident.ID)
	}
	return nil
}

// provisionSAML links or creates the user of one company; ErrNotProvisioned means JIT is off and nothing matches.
func (s *Service) provisionSAML(ctx context.Context, in SAMLLogin, company, role, person string) (*Identity, bool, error) {
	in.Company = company
	opts := provisionOpts{role: role, person: person}
	ident, created, err := s.linkOrCreate(ctx, in, opts)
	if err != nil {
		return nil, false, err
	}
	return ident, created, nil
}

// refreshMember stores the groups and role of a member and its e-mail when the auth user cannot hold it.
func (s *Service) refreshMember(ctx context.Context, ident *Identity, in SAMLLogin, role string, created bool) error {
	link, ok := ident.Link(in.Provider)
	if !ok {
		return fmt.Errorf("identity %s has no link to provider %s", ident.ID, in.Provider)
	}
	link.Groups = in.Groups
	if ident.Secondary() && in.Email != "" {
		ident.Email = in.Email
	}
	if err := s.Identities.Update(ctx, ident, false); err != nil {
		return fmt.Errorf("store identity: %w", err)
	}
	if !created {
		if err := s.refreshName(ctx, ident, in); err != nil {
			return err
		}
	}
	au, err := s.Users.Get(ctx, ident.ID, ident.Company)
	if err != nil {
		return err
	}
	if auth.IsSystemRole(au.Role) || au.Role == role {
		return nil
	}
	if _, _, err := s.Users.SetRole(ctx, ident.ID, ident.Company, role); err != nil {
		return fmt.Errorf("set role: %w", err)
	}
	if err := s.Identities.Update(ctx, ident, true); err != nil {
		return fmt.Errorf("store identity: %w", err)
	}
	s.invalidate(ident.ID)
	return nil
}

// PersonCompanies returns the companies the person of the user can switch between. It is nil for a user
// without an identity.
func (s *Service) PersonCompanies(ctx context.Context, userID string) ([]PersonCompany, error) {
	ident, err := s.Identities.Get(ctx, userID)
	if errors.Is(err, model.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	members, err := s.activeMembers(ctx, ident)
	if err != nil {
		return nil, err
	}
	out := make([]PersonCompany, 0, len(members))
	for _, m := range members {
		pc := PersonCompany{Company: m.Company, UserID: m.ID}
		if au, err := s.Users.Get(ctx, m.ID, m.Company); err == nil {
			pc.Role = au.Role
		} else if !errors.Is(err, model.ErrNotFound) {
			return nil, err
		}
		out = append(out, pc)
	}
	return out, nil
}

func (s *Service) activeMembers(ctx context.Context, ident *Identity) ([]*Identity, error) {
	all, err := s.Identities.ListByPerson(ctx, ident.Person())
	if err != nil {
		return nil, fmt.Errorf("list identities of the person: %w", err)
	}
	var out []*Identity
	for _, m := range all {
		if m.Active && !m.Deleted {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Company < out[b].Company })
	return out, nil
}

// SwitchCompany returns the ID of the person's user in the company and records it as the latest sign-in.
func (s *Service) SwitchCompany(ctx context.Context, userID, company string) (string, error) {
	ident, err := s.Identities.Get(ctx, userID)
	if errors.Is(err, model.ErrNotFound) {
		return "", ErrNotMember
	}
	if err != nil {
		return "", err
	}
	members, err := s.activeMembers(ctx, ident)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(members, func(m *Identity) bool { return m.Company == company })
	if i < 0 {
		return "", ErrNotMember
	}
	target := members[i]
	target.LastLogin = s.now()
	if err := s.Identities.Update(ctx, target, false); err != nil {
		return "", fmt.Errorf("store identity: %w", err)
	}
	return target.ID, nil
}
