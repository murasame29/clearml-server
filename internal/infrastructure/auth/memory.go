package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

// Memory is an in-memory implementation of all stores, intended for tests.
type Memory struct {
	mu          sync.Mutex
	Users       map[string]*User
	Companies   map[string]*Company
	Backend     map[string]*BackendUser
	Revoked     map[string]time.Time
	ActiveUsers []string
}

func NewMemory() *Memory {
	return &Memory{
		Users: map[string]*User{}, Companies: map[string]*Company{},
		Backend: map[string]*BackendUser{}, Revoked: map[string]time.Time{},
	}
}

func match(u *User, id, company string) bool {
	return u.ID == id && (company == "" || u.Company == company)
}

func (m *Memory) Get(_ context.Context, id, company string) (*User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.Users[id]; ok && match(u, id, company) {
		c := *u
		c.Credentials = append([]Credential(nil), u.Credentials...)
		return &c, nil
	}
	return nil, model.ErrNotFound
}

func (m *Memory) FindByCredentials(_ context.Context, key, secret string) (*User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.Users {
		for _, c := range u.Credentials {
			if c.Key == key && c.Secret == secret {
				cp := *u
				return &cp, nil
			}
		}
	}
	return nil, model.ErrNotFound
}

func (m *Memory) Insert(_ context.Context, user *User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.Users {
		if u.ID == user.ID || (user.Email != "" && u.Email == user.Email) {
			return model.ErrDuplicate
		}
	}
	cp := *user
	m.Users[user.ID] = &cp
	return nil
}

func (m *Memory) Delete(_ context.Context, id, company string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.Users[id]; ok && match(u, id, company) {
		delete(m.Users, id)
		return 1, nil
	}
	return 0, nil
}

func (m *Memory) AddCredential(_ context.Context, id, company string, cred Credential) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.Users[id]; ok && match(u, id, company) {
		u.Credentials = append(u.Credentials, cred)
		return 1, nil
	}
	return 0, nil
}

func (m *Memory) SetCredentialLabel(_ context.Context, id, company, key, label string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.Users[id]; ok && match(u, id, company) {
		for i := range u.Credentials {
			if u.Credentials[i].Key == key {
				u.Credentials[i].Label = label
				return 1, nil
			}
		}
	}
	return 0, nil
}

func (m *Memory) PullCredential(_ context.Context, id, company, key string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.Users[id]; ok && match(u, id, company) {
		for i := range u.Credentials {
			if u.Credentials[i].Key == key {
				u.Credentials = append(u.Credentials[:i], u.Credentials[i+1:]...)
				return 1, nil
			}
		}
	}
	return 0, nil
}

func (m *Memory) TouchCredential(_ context.Context, id, key string, at time.Time, from string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.Users[id]; ok {
		for i := range u.Credentials {
			if u.Credentials[i].Key == key {
				t := at
				u.Credentials[i].LastUsed = &t
				u.Credentials[i].LastUsedFrom = from
			}
		}
	}
	return nil
}

func (m *Memory) SetRole(_ context.Context, id, company, role string) (int64, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.Users[id]
	if !ok || !match(u, id, company) {
		return 0, 0, nil
	}
	if u.Role == role {
		return 1, 0, nil
	}
	u.Role = role
	return 1, 1, nil
}

func (m *Memory) SetName(_ context.Context, id, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.Users[id]; ok {
		u.Name = name
	}
	return nil
}

type memCompanies struct{ m *Memory }

// CompanyStore returns the company view of the memory store.
func (m *Memory) CompanyStore() CompanyStore { return memCompanies{m} }

func (c memCompanies) Get(_ context.Context, id string) (*Company, error) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	if co, ok := c.m.Companies[id]; ok {
		cp := *co
		return &cp, nil
	}
	return nil, model.ErrNotFound
}

type memBackend struct{ m *Memory }

// BackendStore returns the backend user view of the memory store.
func (m *Memory) BackendStore() BackendUserStore { return memBackend{m} }

func (b memBackend) Insert(_ context.Context, u *BackendUser) error {
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	if _, ok := b.m.Backend[u.ID]; ok {
		return model.ErrDuplicate
	}
	cp := *u
	b.m.Backend[u.ID] = &cp
	return nil
}

func (b memBackend) Exists(_ context.Context, id string) (bool, error) {
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	_, ok := b.m.Backend[id]
	return ok, nil
}

func (b memBackend) Delete(_ context.Context, id string) (int64, error) {
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	if _, ok := b.m.Backend[id]; ok {
		delete(b.m.Backend, id)
		return 1, nil
	}
	return 0, nil
}

func (b memBackend) Get(_ context.Context, id, company string) (*BackendUser, error) {
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	if u, ok := b.m.Backend[id]; ok && (company == "" || u.Company == company) {
		cp := *u
		return &cp, nil
	}
	return nil, model.ErrNotFound
}

func (b memBackend) List(_ context.Context, q ListQuery) ([]map[string]any, error) {
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	var items []*BackendUser
	for _, u := range b.m.Backend {
		if q.Company != "" && u.Company != q.Company {
			continue
		}
		if len(q.IDs) > 0 && !contains(q.IDs, u.ID) {
			continue
		}
		if q.NameRegex != "" && !strings.Contains(strings.ToLower(u.Name), strings.ToLower(q.NameRegex)) {
			continue
		}
		items = append(items, u)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	if q.Page != nil && q.PageSize != nil {
		start := *q.Page * *q.PageSize
		if start > len(items) {
			start = len(items)
		}
		end := start + *q.PageSize
		if end > len(items) {
			end = len(items)
		}
		items = items[start:end]
	}
	out := make([]map[string]any, 0, len(items))
	for _, u := range items {
		out = append(out, BackendUserMap(u, false))
	}
	return out, nil
}

func (b memBackend) UpdateFields(_ context.Context, company, id string, fields map[string]any) (int64, error) {
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	u, ok := b.m.Backend[id]
	if !ok || u.Company != company {
		return 0, nil
	}
	for k, v := range fields {
		s, _ := v.(string)
		switch k {
		case "name":
			u.Name = s
		case "family_name":
			u.FamilyName = s
		case "given_name":
			u.GivenName = s
		default:
			return 0, fmt.Errorf("unsupported field %s", k)
		}
	}
	return 1, nil
}

func (b memBackend) SetPreferences(_ context.Context, company, id, prefs string) (int64, error) {
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	u, ok := b.m.Backend[id]
	if !ok || u.Company != company {
		return 0, nil
	}
	u.Preferences = prefs
	return 1, nil
}

func (b memBackend) ActiveUserIDs(_ context.Context, _ string, _, userIDs []string) ([]string, error) {
	var out []string
	for _, id := range b.m.ActiveUsers {
		if len(userIDs) == 0 || contains(userIDs, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

type memRevocations struct{ m *Memory }

// RevocationStore returns the token revocation view of the memory store.
func (m *Memory) RevocationStore() RevocationStore { return memRevocations{m} }

func (r memRevocations) IsRevoked(_ context.Context, id string) (bool, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	_, ok := r.m.Revoked[id]
	return ok, nil
}

func (r memRevocations) Revoke(_ context.Context, id string, expires, _ time.Time) error {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.Revoked[id] = expires
	return nil
}

// BackendUserMap renders a backend user as the API dict. Preferences are included on request.
func BackendUserMap(u *BackendUser, withPreferences bool) map[string]any {
	m := map[string]any{"id": u.ID, "company": u.Company, "name": u.Name}
	set := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	set("family_name", u.FamilyName)
	set("given_name", u.GivenName)
	set("avatar", u.Avatar)
	set("created_in_version", u.CreatedInVersion)
	if u.Created != nil {
		m["created"] = u.Created.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	if withPreferences {
		m["preferences"] = u.Preferences
	}
	return m
}

// ParsePreferences decodes the JSON string stored in the preferences field.
func ParsePreferences(raw string) map[string]any {
	out := map[string]any{}
	if raw == "" {
		return out
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}
