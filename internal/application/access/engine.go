package access

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

// DefaultMaxDenied is the Denied size above which a warning is logged (docs/auth/rbac.md §3.3).
const DefaultMaxDenied = 5000

const maxCacheEntries = 10000

// snapshot is the grant state of one company: which projects are restricted and who holds what.
type snapshot struct {
	expires time.Time
	// grants maps project -> lower-cased group -> level.
	grants map[string]map[string]Level
	// restricted maps every project under a grant (the grant projects included) to its ancestor IDs.
	restricted map[string][]string
}

// levelOf is the best level the groups hold on the project through itself or an ancestor.
func (s *snapshot) levelOf(groups map[string]struct{}, id string, path []string) Level {
	best := None
	for _, p := range append(slices.Clone(path), id) {
		for g, lvl := range s.grants[p] {
			if _, ok := groups[g]; ok && lvl > best {
				best = lvl
			}
		}
	}
	return best
}

type userEntry struct {
	expires  time.Time
	company  string
	groups   map[string]struct{}
	denied   []string
	listable []string
}

// Engine is the Policy backed by the grant store. Writers must call Invalidate so this process sees changes at once.
type Engine struct {
	Grants   GrantStore
	Projects ProjectSource
	Groups   GroupSource
	// TTL is how long a snapshot is reused (rbac.cache_sec). Zero disables the cache.
	TTL       time.Duration
	MaxDenied int
	Logger    *slog.Logger
	Now       func() time.Time

	mu     sync.Mutex
	snaps  map[string]*snapshot
	users  map[string]*userEntry
	warned map[string]bool
}

var _ Policy = (*Engine)(nil)

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// Enabled reports true.
func (e *Engine) Enabled() bool { return true }

// Invalidate drops the cached state of the company.
func (e *Engine) Invalidate(company string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.snaps, company)
	for k, u := range e.users {
		if u.company == company {
			delete(e.users, k)
		}
	}
}

// InvalidateUser drops the cached groups of the user so a membership change applies at once.
func (e *Engine) InvalidateUser(userID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k := range e.users {
		if strings.HasSuffix(k, "/"+userID) {
			delete(e.users, k)
		}
	}
}

// RenameGroup rewrites the grants of a renamed group and drops the company cache.
func (e *Engine) RenameGroup(ctx context.Context, company, from, to string) error {
	if _, err := e.Grants.RenameGroup(ctx, company, from, to); err != nil {
		return err
	}
	e.Invalidate(company)
	return nil
}

func (e *Engine) snapshot(ctx context.Context, company string) (*snapshot, error) {
	now := e.now()
	if e.TTL > 0 {
		e.mu.Lock()
		s, ok := e.snaps[company]
		e.mu.Unlock()
		if ok && now.Before(s.expires) {
			return s, nil
		}
	}
	s, err := e.load(ctx, company)
	if err != nil {
		return nil, err
	}
	s.expires = now.Add(e.TTL)
	if e.TTL > 0 {
		e.mu.Lock()
		if e.snaps == nil || len(e.snaps) >= maxCacheEntries {
			e.snaps = make(map[string]*snapshot)
		}
		e.snaps[company] = s
		e.mu.Unlock()
	}
	return s, nil
}

func (e *Engine) load(ctx context.Context, company string) (*snapshot, error) {
	grants, err := e.Grants.List(ctx, company)
	if err != nil {
		return nil, err
	}
	s := &snapshot{grants: map[string]map[string]Level{}, restricted: map[string][]string{}}
	roots := make([]string, 0, len(grants))
	for _, g := range grants {
		if s.grants[g.Project] == nil {
			s.grants[g.Project] = map[string]Level{}
			roots = append(roots, g.Project)
		}
		key := strings.ToLower(g.Group)
		s.grants[g.Project][key] = max(s.grants[g.Project][key], g.Level)
	}
	if len(roots) == 0 {
		return s, nil
	}
	nodes, err := e.Projects.Subtrees(ctx, company, roots)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		s.restricted[n.ID] = n.Path
	}
	return s, nil
}

func (e *Engine) user(ctx context.Context, s *snapshot, id *model.Identity) (*userEntry, error) {
	key := id.CompanyID + "/" + id.UserID
	now := e.now()
	if e.TTL > 0 {
		e.mu.Lock()
		u, ok := e.users[key]
		e.mu.Unlock()
		if ok && now.Before(u.expires) {
			return u, nil
		}
	}
	names, err := e.Groups.UserGroups(ctx, id.CompanyID, id.UserID)
	if err != nil {
		return nil, err
	}
	u := &userEntry{expires: now.Add(e.TTL), company: id.CompanyID, groups: make(map[string]struct{}, len(names))}
	for _, n := range names {
		u.groups[strings.ToLower(n)] = struct{}{}
	}
	e.classify(s, u)
	e.warnLarge(id.CompanyID, len(u.denied))
	if e.TTL > 0 {
		e.mu.Lock()
		if e.users == nil || len(e.users) >= maxCacheEntries {
			e.users = make(map[string]*userEntry)
		}
		e.users[key] = u
		e.mu.Unlock()
	}
	return u, nil
}

// classify fills denied and listable: a denied project stays listable when it is an ancestor of a readable one.
func (e *Engine) classify(s *snapshot, u *userEntry) {
	visibleAncestor := map[string]struct{}{}
	for id, path := range s.restricted {
		if lvl := s.levelOf(u.groups, id, path); lvl == None {
			u.denied = append(u.denied, id)
		} else {
			for _, a := range path {
				visibleAncestor[a] = struct{}{}
			}
		}
	}
	slices.Sort(u.denied)
	for _, id := range u.denied {
		if _, ok := visibleAncestor[id]; !ok {
			u.listable = append(u.listable, id)
		}
	}
}

func (e *Engine) warnLarge(company string, n int) {
	limit := e.MaxDenied
	if limit <= 0 {
		limit = DefaultMaxDenied
	}
	if n <= limit || e.Logger == nil {
		return
	}
	e.mu.Lock()
	first := !e.warned[company]
	if first {
		if e.warned == nil {
			e.warned = map[string]bool{}
		}
		e.warned[company] = true
	}
	e.mu.Unlock()
	if first {
		e.Logger.Warn("rbac denied project list exceeds the recommended size", "company", company, "denied", n, "limit", limit)
	}
}

// bypass reports whether the caller skips grants.
func bypass(id *model.Identity) bool { return id != nil && IsAdmin(id.Role) }

func capLevel(l Level, role string) Level {
	if role == roleGuest {
		return Min(l, View)
	}
	return l
}

func orEmpty(id *model.Identity) *model.Identity {
	if id == nil {
		return &model.Identity{}
	}
	return id
}

// Level returns the effective level; a project outside every grant subtree is Manage for everyone.
func (e *Engine) Level(ctx context.Context, id *model.Identity, projectID string) (Level, error) {
	if bypass(id) {
		return Manage, nil
	}
	id = orEmpty(id)
	s, err := e.snapshot(ctx, id.CompanyID)
	if err != nil {
		return None, err
	}
	path, ok := s.restricted[projectID]
	if !ok {
		return Manage, nil
	}
	u, err := e.user(ctx, s, id)
	if err != nil {
		return None, err
	}
	return capLevel(s.levelOf(u.groups, projectID, path), id.Role), nil
}

// Restricted reports whether any grant covers the project.
func (e *Engine) Restricted(ctx context.Context, company, projectID string) (bool, error) {
	s, err := e.snapshot(ctx, company)
	if err != nil {
		return false, err
	}
	_, ok := s.restricted[projectID]
	return ok, nil
}

// DeniedProjects returns the restricted projects the caller holds no level on.
func (e *Engine) DeniedProjects(ctx context.Context, id *model.Identity) ([]string, error) {
	return e.denied(ctx, id, false)
}

// ListableDenied is DeniedProjects without the ancestors of readable projects.
func (e *Engine) ListableDenied(ctx context.Context, id *model.Identity) ([]string, error) {
	return e.denied(ctx, id, true)
}

func (e *Engine) denied(ctx context.Context, id *model.Identity, listable bool) ([]string, error) {
	if bypass(id) {
		return nil, nil
	}
	id = orEmpty(id)
	s, err := e.snapshot(ctx, id.CompanyID)
	if err != nil {
		return nil, err
	}
	if len(s.restricted) == 0 {
		return nil, nil
	}
	u, err := e.user(ctx, s, id)
	if err != nil {
		return nil, err
	}
	if listable {
		return slices.Clone(u.listable), nil
	}
	return slices.Clone(u.denied), nil
}

// Manageable returns the restricted projects the caller manages. all is true when the caller manages every project.
func (e *Engine) Manageable(ctx context.Context, id *model.Identity) (projects []string, all bool, err error) {
	if bypass(id) {
		return nil, true, nil
	}
	id = orEmpty(id)
	s, err := e.snapshot(ctx, id.CompanyID)
	if err != nil {
		return nil, false, err
	}
	u, err := e.user(ctx, s, id)
	if err != nil {
		return nil, false, err
	}
	for pid, path := range s.restricted {
		if capLevel(s.levelOf(u.groups, pid, path), id.Role) == Manage {
			projects = append(projects, pid)
		}
	}
	slices.Sort(projects)
	return projects, false, nil
}
