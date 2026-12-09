package identity

import (
	"context"
	"errors"
	"fmt"
	"slices"

	auth "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/model"
)

func (s *Service) scimMultiCompany() bool { return len(s.Settings.GroupCompanies) > 0 }

func (s *Service) syncSCIMMembers(ctx context.Context, company string, ids []string) error {
	for _, id := range uniqueStrings(ids) {
		if err := s.syncSCIMPerson(ctx, company, id); err != nil {
			return err
		}
	}
	return nil
}

func uniqueStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !slices.Contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}

func (s *Service) syncSCIMPerson(ctx context.Context, groupCompany, userID string) error {
	primary, err := s.Identities.Get(ctx, userID)
	if errors.Is(err, model.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	members, err := s.Identities.ListByPerson(ctx, primary.Person())
	if err != nil {
		return err
	}
	byCompany := make(map[string]*Identity, len(members))
	for _, member := range members {
		byCompany[member.Company] = member
	}
	groups, err := s.Groups.List(ctx, groupCompany)
	if err != nil {
		return fmt.Errorf("load scim groups: %w", err)
	}
	var names []string
	for _, group := range groups {
		if slices.Contains(group.Members, userID) {
			names = append(names, group.DisplayName)
		}
	}
	grants := map[string]string{}
	if primary.SCIMActive {
		grants = s.Settings.GroupCompanies.Resolve(names)
	}
	user, err := s.GetUser(ctx, primary.Company, primary.ID)
	if err != nil {
		return err
	}
	for company, role := range grants {
		member := byCompany[company]
		if member == nil {
			member, err = s.createSCIMMember(ctx, primary, user, company, role)
			if err != nil {
				return err
			}
			byCompany[company] = member
		}
		member.SCIMActive = primary.SCIMActive
		member.Active = true
		if len(member.SAML) > 0 {
			member.Source, member.Membership = SourceSCIM+"+"+SourceSAML, MembershipBoth
		} else {
			member.Source, member.Membership = SourceSCIM, MembershipSCIM
		}
		if err := s.Identities.Update(ctx, member, false); err != nil {
			return fmt.Errorf("activate scim company membership: %w", err)
		}
		if err := s.setCompanyRole(ctx, member, role); err != nil {
			return err
		}
		s.invalidate(member.ID)
	}
	for company, member := range byCompany {
		if _, granted := grants[company]; granted {
			continue
		}
		member.SCIMActive = primary.SCIMActive
		if primary.SCIMActive && s.samlStillGrants(member) {
			member.Active, member.Source, member.Membership = true, SourceSAML, MembershipSAMLGroup
		} else {
			member.Active = false
			if len(member.SAML) == 0 {
				member.Source, member.Membership = SourceSCIM, MembershipSCIM
			}
		}
		if err := s.Identities.Update(ctx, member, !member.Active); err != nil {
			return fmt.Errorf("deactivate scim company membership: %w", err)
		}
		s.invalidate(member.ID)
	}
	return nil
}

func (s *Service) samlStillGrants(member *Identity) bool {
	for _, link := range member.SAML {
		if _, ok := s.Settings.GroupCompanies.Resolve(link.Groups)[member.Company]; ok {
			return true
		}
	}
	return false
}

func (s *Service) createSCIMMember(ctx context.Context, primary *Identity, user *User, company, role string) (*Identity, error) {
	id, err := s.Creator.CreateUser(ctx, user.Name, company, role, "", user.FamilyName, user.GivenName, "")
	if err != nil {
		return nil, fmt.Errorf("create company user: %w", err)
	}
	member := &Identity{
		ID: id, Company: company, PersonID: primary.Person(), Email: user.Email, Active: true, SCIMActive: primary.SCIMActive,
		UserName: primary.UserName, ExternalID: primary.ExternalID, Source: SourceSCIM, Membership: MembershipSCIM,
	}
	if err := s.Identities.Insert(ctx, member); err != nil {
		s.rollbackUser(ctx, id, company)
		return nil, fmt.Errorf("store company identity: %w", err)
	}
	return member, nil
}

func (s *Service) setCompanyRole(ctx context.Context, member *Identity, role string) error {
	user, err := s.Users.Get(ctx, member.ID, member.Company)
	if err != nil {
		return err
	}
	if auth.IsSystemRole(user.Role) || user.Role == role {
		return nil
	}
	if _, _, err := s.Users.SetRole(ctx, member.ID, member.Company, role); err != nil {
		return fmt.Errorf("set company role: %w", err)
	}
	return nil
}
