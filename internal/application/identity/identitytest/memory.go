// Package identitytest provides in-memory identity.Store and identity.GroupStore implementations for tests.
package identitytest

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/model"
)

// Store is an in-memory identity.Store and identity.GroupStore.
type Store struct {
	mu         sync.Mutex
	Now        func() time.Time
	identities map[string]identity.Identity
	groups     map[string]identity.Group
}

var (
	_ identity.Store      = (*Store)(nil)
	_ identity.GroupStore = (*GroupStore)(nil)
)

// New returns an empty store that reads time from now.
func New(now func() time.Time) *Store {
	return &Store{Now: now, identities: map[string]identity.Identity{}, groups: map[string]identity.Group{}}
}

// Groups returns the group view of the store.
func (s *Store) Groups() *GroupStore { return &GroupStore{s} }

func (s *Store) now() time.Time { return s.Now().UTC().Truncate(time.Millisecond) }

func clone(i identity.Identity) *identity.Identity {
	i.SAML = slices.Clone(i.SAML)
	for n := range i.SAML {
		i.SAML[n].Groups = slices.Clone(i.SAML[n].Groups)
	}
	return &i
}

func (s *Store) find(match func(identity.Identity) bool) (*identity.Identity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, i := range s.identities {
		if match(i) {
			return clone(i), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) Get(_ context.Context, id string) (*identity.Identity, error) {
	return s.find(func(i identity.Identity) bool { return i.ID == id })
}

func (s *Store) GetByUserName(_ context.Context, company, userName string) (*identity.Identity, error) {
	return s.find(func(i identity.Identity) bool {
		return i.Company == company && !i.Deleted && strings.EqualFold(i.UserName, userName)
	})
}

func (s *Store) GetByExternalID(_ context.Context, company, externalID string) (*identity.Identity, error) {
	return s.find(func(i identity.Identity) bool {
		return i.Company == company && !i.Deleted && i.ExternalID == externalID
	})
}

func (s *Store) GetBySAML(_ context.Context, provider, subject string) (*identity.Identity, error) {
	return s.find(func(i identity.Identity) bool {
		return slices.ContainsFunc(i.SAML, func(l identity.SAMLLink) bool { return l.Provider == provider && l.Subject == subject })
	})
}

func (s *Store) ListBySAML(_ context.Context, provider, subject string) ([]*identity.Identity, error) {
	return s.filter(func(i identity.Identity) bool {
		return !i.Deleted && slices.ContainsFunc(i.SAML, func(l identity.SAMLLink) bool { return l.Provider == provider && l.Subject == subject })
	}), nil
}

func (s *Store) ListByPerson(_ context.Context, personID string) ([]*identity.Identity, error) {
	return s.filter(func(i identity.Identity) bool { return !i.Deleted && i.Person() == personID }), nil
}

func (s *Store) filter(match func(identity.Identity) bool) []*identity.Identity {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*identity.Identity
	for _, i := range s.identities {
		if match(i) {
			out = append(out, clone(i))
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Company < out[b].Company })
	return out
}

func (s *Store) List(_ context.Context, company string) ([]*identity.Identity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*identity.Identity
	for _, i := range s.identities {
		if i.Company == company && !i.Deleted {
			out = append(out, clone(i))
		}
	}
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].UserName) < strings.ToLower(out[b].UserName) })
	return out, nil
}

// conflict reports whether the identity collides with another one on a unique key.
func (s *Store) conflict(i *identity.Identity) bool {
	for _, o := range s.identities {
		if o.ID == i.ID {
			continue
		}
		if !i.Deleted && !o.Deleted && o.Company == i.Company && strings.EqualFold(o.UserName, i.UserName) {
			return true
		}
		for _, l := range i.SAML {
			if o.Company == i.Company && slices.ContainsFunc(o.SAML, func(ol identity.SAMLLink) bool { return ol.Provider == l.Provider && ol.Subject == l.Subject }) {
				return true
			}
		}
	}
	return false
}

func (s *Store) Insert(_ context.Context, i *identity.Identity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.identities[i.ID]; ok || s.conflict(i) {
		return model.ErrDuplicate
	}
	now := s.now()
	i.Created, i.LastModified, i.Version = now, now, 1
	s.identities[i.ID] = *clone(*i)
	return nil
}

func (s *Store) Update(_ context.Context, i *identity.Identity, invalidate bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.identities[i.ID]; !ok {
		return model.ErrNotFound
	}
	now := s.now()
	if invalidate {
		i.NotBefore = identity.RevocationTime(now)
	}
	if i.Deleted && i.DeletedAt.IsZero() {
		i.DeletedAt = now
	}
	if s.conflict(i) {
		return model.ErrDuplicate
	}
	i.LastModified = now
	i.Version++
	s.identities[i.ID] = *clone(*i)
	return nil
}

// GroupStore is the group side of Store.
type GroupStore struct{ s *Store }

func cloneGroup(g identity.Group) *identity.Group {
	g.Members = slices.Clone(g.Members)
	return &g
}

func (g *GroupStore) Get(_ context.Context, id string) (*identity.Group, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	if v, ok := g.s.groups[id]; ok {
		return cloneGroup(v), nil
	}
	return nil, model.ErrNotFound
}

func (g *GroupStore) GetByName(_ context.Context, company, name string) (*identity.Group, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	for _, v := range g.s.groups {
		if v.Company == company && strings.EqualFold(v.DisplayName, name) {
			return cloneGroup(v), nil
		}
	}
	return nil, model.ErrNotFound
}

func (g *GroupStore) List(_ context.Context, company string) ([]*identity.Group, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	var out []*identity.Group
	for _, v := range g.s.groups {
		if v.Company == company {
			out = append(out, cloneGroup(v))
		}
	}
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].DisplayName) < strings.ToLower(out[b].DisplayName) })
	return out, nil
}

func (g *GroupStore) nameTaken(v *identity.Group) bool {
	for _, o := range g.s.groups {
		if o.ID != v.ID && o.Company == v.Company && strings.EqualFold(o.DisplayName, v.DisplayName) {
			return true
		}
	}
	return false
}

func (g *GroupStore) Insert(_ context.Context, v *identity.Group) error {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	if g.nameTaken(v) {
		return model.ErrDuplicate
	}
	now := g.s.now()
	v.Created, v.LastModified, v.Version = now, now, 1
	g.s.groups[v.ID] = *cloneGroup(*v)
	return nil
}

func (g *GroupStore) Update(_ context.Context, v *identity.Group) error {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	if _, ok := g.s.groups[v.ID]; !ok {
		return model.ErrNotFound
	}
	if g.nameTaken(v) {
		return model.ErrDuplicate
	}
	v.LastModified = g.s.now()
	v.Version++
	g.s.groups[v.ID] = *cloneGroup(*v)
	return nil
}

func (g *GroupStore) Delete(_ context.Context, id string) error {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	delete(g.s.groups, id)
	return nil
}

func (g *GroupStore) RemoveMember(_ context.Context, company, userID string) ([]string, error) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	var ids []string
	for id, v := range g.s.groups {
		if v.Company == company && slices.Contains(v.Members, userID) {
			v.Members = slices.DeleteFunc(slices.Clone(v.Members), func(m string) bool { return m == userID })
			g.s.groups[id] = v
			ids = append(ids, id)
		}
	}
	return ids, nil
}
