package access

import (
	"container/list"
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

// EntityResolver maps task or model IDs of a company to their project IDs. Unknown IDs are left out of the result.
// For the project_name and parent_name kinds the keys are project paths and the values the nearest existing project.
type EntityResolver interface {
	Projects(ctx context.Context, company, kind string, ids []string) (map[string]string, error)
	// ProjectName returns the path of a project, or "" when it does not exist.
	ProjectName(ctx context.Context, company, id string) (string, error)
}

func isNameKind(kind string) bool {
	return kind == model.AccessProjectName || kind == model.AccessParentName
}

// Reshaper is told about changes of the project tree so the cached grants are rebuilt.
type Reshaper interface {
	Invalidate(company string)
}

const defaultCacheSize = 10000

// Guard runs the entry checks of docs/auth/rbac.md §3.2 layer 1 in front of the endpoint handlers.
type Guard struct {
	Policy   Policy
	Resolver EntityResolver
	Reshaper Reshaper
	// TTL is how long an entity to project mapping is reused (rbac.cache_sec). Zero disables the cache.
	TTL time.Duration
	Now func() time.Time

	mu    sync.Mutex
	lru   *list.List
	index map[string]*list.Element
}

var _ model.AccessGuard = (*Guard)(nil)

type cacheItem struct {
	key     string
	project string
	expires time.Time
}

func (g *Guard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func cacheKey(company, kind, id string) string { return company + "/" + kind + "/" + id }

func (g *Guard) cached(key string) (string, bool) {
	if g.TTL <= 0 {
		return "", false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	el, ok := g.index[key]
	if !ok {
		return "", false
	}
	item := el.Value.(*cacheItem)
	if !g.now().Before(item.expires) {
		g.lru.Remove(el)
		delete(g.index, key)
		return "", false
	}
	g.lru.MoveToFront(el)
	return item.project, true
}

func (g *Guard) remember(key, project string) {
	if g.TTL <= 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.index == nil {
		g.index = map[string]*list.Element{}
		g.lru = list.New()
	}
	if el, ok := g.index[key]; ok {
		item := el.Value.(*cacheItem)
		item.project, item.expires = project, g.now().Add(g.TTL)
		g.lru.MoveToFront(el)
		return
	}
	g.index[key] = g.lru.PushFront(&cacheItem{key: key, project: project, expires: g.now().Add(g.TTL)})
	for g.lru.Len() > defaultCacheSize {
		oldest := g.lru.Back()
		g.lru.Remove(oldest)
		delete(g.index, oldest.Value.(*cacheItem).key)
	}
}

func (g *Guard) forget(company string, targets []target) {
	if g.TTL <= 0 || len(targets) == 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, t := range targets {
		key := cacheKey(company, t.kind, t.id)
		if el, ok := g.index[key]; ok {
			g.lru.Remove(el)
			delete(g.index, key)
		}
	}
}

// target is one entity ID a rule refers to.
type target struct{ kind, id string }

// verdict is why a target was refused.
type verdict struct {
	target
	forbidden bool
}

func (v verdict) err(company string) *apierr.Error {
	if v.forbidden {
		return apierr.NoWritePermission.New("")
	}
	switch v.kind {
	case model.AccessModel:
		return apierr.InvalidModelID.New("", "id", v.id, "company", company)
	case model.AccessProject:
		return apierr.InvalidProjectID.New("", "id", v.id)
	case model.AccessProjectName, model.AccessParentName:
		return apierr.InvalidProjectID.New("", "name", v.id)
	}
	return apierr.InvalidTaskID.New("", "id", v.id, "company", company)
}

// Enter checks the request and returns an early response, or a hook for the handler's response.
func (g *Guard) Enter(ctx context.Context, ep model.Endpoint, req *model.Request) (*model.Response, func(*model.Response) *model.Response) {
	id := req.Identity
	if id == nil {
		return nil, nil
	}
	if ep.Scope == model.AccessScopeAdmin && !IsAdmin(id.Role) {
		msg := fmt.Sprintf("Forbidden (not allowed for role): role=%s, allowed=(admin, system, root)", id.Role)
		return model.Error(403, 20, msg, nil), nil
	}
	if len(ep.Access) == 0 {
		return nil, g.finisher(ep, id, nil, nil)
	}
	if req.Data == nil {
		req.Data = map[string]any{}
	}
	bypass := IsAdmin(id.Role)
	var failures []map[string]any
	var written []target
	for _, rl := range ep.Access {
		need, ok := ParseLevel(rl.Level)
		if !ok {
			return apierr.Respond(fmt.Errorf("access rule of %s has level %q", ep.Name, rl.Level)), nil
		}
		targets := collect(rl, req)
		if rl.Kind == model.AccessParentName {
			var err error
			if targets, err = g.dropUnmovedParent(ctx, id.CompanyID, req, targets); err != nil {
				return apierr.Respond(err), nil
			}
		}
		if len(targets) == 0 {
			continue
		}
		if isMutatingRule(rl) {
			written = append(written, targets...)
		}
		if bypass {
			continue
		}
		denied, err := g.evaluate(ctx, id, targets, need)
		if err != nil {
			return apierr.Respond(err), nil
		}
		if len(denied) == 0 {
			continue
		}
		switch rl.Mode {
		case model.AccessModeMany:
			failures = append(failures, failuresOf(id.CompanyID, denied)...)
			if remaining := dropDenied(req, rl, denied); remaining == 0 {
				return model.OK(map[string]any{"succeeded": []any{}, "failed": toAny(failures)}), nil
			}
		case model.AccessModeFilter:
			if remaining := dropDenied(req, rl, denied); remaining == 0 {
				return denied[0].err(id.CompanyID).Response(), nil
			}
		default:
			return denied[0].err(id.CompanyID).Response(), nil
		}
	}
	return nil, g.finisher(ep, id, failures, written)
}

// finisher merges the denied items into the failed list and refreshes the caches after a change.
func (g *Guard) finisher(ep model.Endpoint, id *model.Identity, failures []map[string]any, written []target) func(*model.Response) *model.Response {
	if len(failures) == 0 && len(written) == 0 && !ep.Reshapes {
		return nil
	}
	return func(resp *model.Response) *model.Response {
		if resp == nil || resp.Code != 200 {
			return resp
		}
		g.forget(id.CompanyID, written)
		if ep.Reshapes && g.Reshaper != nil {
			g.Reshaper.Invalidate(id.CompanyID)
		}
		if len(failures) > 0 {
			if body, ok := resp.Data.(map[string]any); ok {
				body["failed"] = append(toAny(failures), existing(body["failed"])...)
			}
		}
		return resp
	}
}

func existing(v any) []any {
	switch list := v.(type) {
	case []any:
		return list
	case []map[string]any:
		return toAny(list)
	}
	return nil
}

func toAny(items []map[string]any) []any {
	out := make([]any, 0, len(items))
	for _, it := range items {
		out = append(out, it)
	}
	return out
}

func failuresOf(company string, denied []verdict) []map[string]any {
	out := make([]map[string]any, 0, len(denied))
	for _, v := range denied {
		e := v.err(company)
		out = append(out, map[string]any{
			"id":    v.id,
			"error": map[string]any{"codes": []int{e.Code, e.Subcode}, "msg": e.Msg, "data": map[string]any{}},
		})
	}
	return out
}

// evaluate returns the targets whose project the caller holds less than need on. Unknown entities pass: the handler
// reports them (or serves public data) itself.
func (g *Guard) evaluate(ctx context.Context, id *model.Identity, targets []target, need Level) ([]verdict, error) {
	projects, err := g.projectsOf(ctx, id.CompanyID, targets)
	if err != nil {
		return nil, err
	}
	var denied []verdict
	levels := map[string]Level{}
	for _, t := range targets {
		project, known := projects[t]
		if !known || project == "" {
			continue
		}
		lvl, ok := levels[project]
		if !ok {
			if lvl, err = g.Policy.Level(ctx, id, project); err != nil {
				return nil, err
			}
			levels[project] = lvl
		}
		if lvl < need {
			denied = append(denied, verdict{target: t, forbidden: lvl > None})
		}
	}
	return denied, nil
}

func (g *Guard) projectsOf(ctx context.Context, company string, targets []target) (map[target]string, error) {
	out := make(map[target]string, len(targets))
	missing := map[string][]string{}
	for _, t := range targets {
		if t.kind == model.AccessProject {
			out[t] = t.id
			continue
		}
		if isNameKind(t.kind) {
			missing[t.kind] = append(missing[t.kind], t.id)
			continue
		}
		if p, ok := g.cached(cacheKey(company, t.kind, t.id)); ok {
			out[t] = p
			continue
		}
		missing[t.kind] = append(missing[t.kind], t.id)
	}
	for kind, ids := range missing {
		if g.Resolver == nil {
			continue
		}
		found, err := g.Resolver.Projects(ctx, company, kind, ids)
		if err != nil {
			return nil, err
		}
		for entity, project := range found {
			out[target{kind: kind, id: entity}] = project
			if !isNameKind(kind) {
				g.remember(cacheKey(company, kind, entity), project)
			}
		}
	}
	return out, nil
}

// dropUnmovedParent skips the parent check of projects.update when the name keeps the current parent.
func (g *Guard) dropUnmovedParent(ctx context.Context, company string, req *model.Request, targets []target) ([]target, error) {
	project, _ := req.Data["project"].(string)
	if project == "" || len(targets) == 0 || g.Resolver == nil {
		return targets, nil
	}
	current, err := g.Resolver.ProjectName(ctx, company, project)
	if err != nil || current == "" {
		return targets, err
	}
	kept := targets[:0]
	for _, t := range targets {
		if parentPath(t.id) != parentPath(current) {
			kept = append(kept, t)
		}
	}
	return kept, nil
}

// parentPath is the path without its last segment ("a/b/c" -> "a/b").
func parentPath(name string) string {
	name = strings.Trim(strings.TrimSpace(name), "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return strings.TrimSpace(name[:i])
	}
	return ""
}

// collect lists the entity IDs the rule refers to in the request.
func collect(rl model.Access, req *model.Request) []target {
	var items []map[string]any
	if rl.Mode == model.AccessModeBatch {
		items = req.BatchedData
		if len(items) == 0 {
			items = []map[string]any{req.Data}
		}
	} else {
		items = []map[string]any{req.Data}
	}
	var out []target
	seen := map[target]bool{}
	for _, item := range items {
		kind := rl.Kind
		if kind == model.AccessTaskOrModel {
			kind = model.AccessTask
			if modelFlag(item) {
				kind = model.AccessModel
			}
		}
		for _, v := range values(item, strings.Split(rl.Field, ".")) {
			s, ok := v.(string)
			if !ok || s == "" {
				continue
			}
			t := target{kind: kind, id: s}
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func modelFlag(item map[string]any) bool {
	for _, k := range []string{"model_events", "model_metrics", "model_event"} {
		if b, ok := item[k].(bool); ok && b {
			return true
		}
	}
	return false
}

// values walks a path ("a.b", "a[].b") through nested maps and lists and returns every leaf value.
func values(node any, path []string) []any {
	if len(path) == 0 {
		if list, ok := node.([]any); ok {
			return list
		}
		return []any{node}
	}
	part := path[0]
	walkList := strings.HasSuffix(part, "[]")
	part = strings.TrimSuffix(part, "[]")
	m, ok := node.(map[string]any)
	if !ok {
		return nil
	}
	child, ok := m[part]
	if !ok || child == nil {
		return nil
	}
	if !walkList {
		return values(child, path[1:])
	}
	list, ok := child.([]any)
	if !ok {
		return nil
	}
	var out []any
	for _, el := range list {
		out = append(out, values(el, path[1:])...)
	}
	return out
}

// dropDenied removes the denied IDs from the top-level list of the rule's field and returns how many IDs remain.
func dropDenied(req *model.Request, rl model.Access, denied []verdict) int {
	drop := make(map[string]bool, len(denied))
	for _, v := range denied {
		drop[v.id] = true
	}
	raw, ok := req.Data[rl.Field].([]any)
	if !ok {
		return 0
	}
	kept := make([]any, 0, len(raw))
	for _, v := range raw {
		if s, isStr := v.(string); isStr && drop[s] {
			continue
		}
		kept = append(kept, v)
	}
	req.Data[rl.Field] = kept
	return len(kept)
}
