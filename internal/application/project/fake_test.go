package project

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

// fakeRepo is an in-memory domain.Repository.
type fakeRepo struct {
	docs map[domain.Kind][]domain.Doc

	taskStats    map[string]domain.StatusStats
	childStats   map[string]domain.ChildStats
	ownCounts    map[string]int64
	detached     []domain.DetachModelsParams
	lastUpdate   time.Time
	hasLast      bool
	values       []any
	valuesTotal  int64
	distinctRuns int
}

func newFake() *fakeRepo {
	return &fakeRepo{docs: map[domain.Kind][]domain.Doc{}}
}

func clone(d domain.Doc) domain.Doc {
	out := make(domain.Doc, len(d))
	for k, v := range d {
		if items, ok := domain.AsSlice(v); ok {
			v = append([]any(nil), items...)
		}
		out[k] = v
	}
	return out
}

func (f *fakeRepo) matching(kind domain.Kind, cond domain.Cond) ([]domain.Doc, error) {
	var out []domain.Doc
	for _, d := range f.docs[kind] {
		ok, err := domain.Match(d, cond)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeRepo) Find(_ context.Context, kind domain.Kind, q domain.FindQuery) ([]domain.Doc, error) {
	docs, err := f.matching(kind, q.Cond)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(docs, func(i, j int) bool {
		for _, s := range q.Sort {
			a, b := fmt.Sprint(docs[i][s.Field]), fmt.Sprint(docs[j][s.Field])
			if a == b {
				continue
			}
			return (a < b) != s.Desc
		}
		return false
	})
	if q.Skip > 0 {
		if int(q.Skip) >= len(docs) {
			docs = nil
		} else {
			docs = docs[q.Skip:]
		}
	}
	if q.Limit > 0 && int(q.Limit) < len(docs) {
		docs = docs[:q.Limit]
	}
	out := make([]domain.Doc, len(docs))
	for i, d := range docs {
		out[i] = clone(d)
	}
	return out, nil
}

func (f *fakeRepo) Count(_ context.Context, kind domain.Kind, cond domain.Cond) (int64, error) {
	docs, err := f.matching(kind, cond)
	return int64(len(docs)), err
}

func (f *fakeRepo) Distinct(_ context.Context, kind domain.Kind, cond domain.Cond, field string) ([]any, error) {
	docs, err := f.matching(kind, cond)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []any
	add := func(v any) {
		if v == nil || seen[fmt.Sprint(v)] {
			return
		}
		seen[fmt.Sprint(v)] = true
		out = append(out, v)
	}
	for _, d := range docs {
		if items, ok := domain.AsSlice(d[field]); ok {
			for _, i := range items {
				add(i)
			}
			continue
		}
		add(d[field])
	}
	return out, nil
}

func (f *fakeRepo) Insert(_ context.Context, kind domain.Kind, doc domain.Doc) error {
	if kind == domain.KindProject {
		for _, d := range f.docs[kind] {
			if d["company"] == doc["company"] && d["name"] == doc["name"] {
				return domain.ErrDuplicate
			}
		}
	}
	stamped := clone(doc)
	stamped["created"], stamped["last_update"] = repoNow, repoNow
	f.docs[kind] = append(f.docs[kind], stamped)
	return nil
}

func (f *fakeRepo) Update(_ context.Context, kind domain.Kind, cond domain.Cond, upd domain.Update) (int64, error) {
	docs, err := f.matching(kind, cond)
	if err != nil {
		return 0, err
	}
	for _, d := range docs {
		for k, v := range upd.Set {
			if v == nil {
				delete(d, k)
			} else {
				d[k] = v
			}
		}
		for _, k := range upd.Now {
			d[k] = repoNow
		}
		for _, k := range upd.Unset {
			delete(d, k)
		}
	}
	return int64(len(docs)), nil
}

func (f *fakeRepo) Delete(_ context.Context, kind domain.Kind, cond domain.Cond) (int64, error) {
	var keep []domain.Doc
	var n int64
	for _, d := range f.docs[kind] {
		ok, err := domain.Match(d, cond)
		if err != nil {
			return 0, err
		}
		if ok {
			n++
		} else {
			keep = append(keep, d)
		}
	}
	f.docs[kind] = keep
	return n, nil
}

func (f *fakeRepo) TaskStatsByProject(context.Context, map[string]any, time.Time) (map[string]domain.StatusStats, error) {
	return f.taskStats, nil
}

func (f *fakeRepo) DatasetRuntimeByProject(context.Context, map[string]any) (map[string]domain.DatasetRuntime, error) {
	return map[string]domain.DatasetRuntime{"p1": {FileCount: 3, TotalSize: 10}}, nil
}

func (f *fakeRepo) CountByField(context.Context, domain.Kind, map[string]any, string) (map[string]int64, error) {
	return f.ownCounts, nil
}

func (f *fakeRepo) ChildProjectStats(context.Context, map[string]any, string) (map[string]domain.ChildStats, error) {
	return f.childStats, nil
}

func (f *fakeRepo) HyperparamKeys(context.Context, domain.Scope, int64, int64) (int64, []domain.KeyPair, error) {
	return 2, []domain.KeyPair{{Section: "Args", Name: "lr%2Ex"}, {Section: "Args", Name: "bs"}}, nil
}

func (f *fakeRepo) ModelMetadataKeys(context.Context, domain.Scope, int64, int64) (int64, []string, error) {
	return 1, []string{"%_k"}, nil
}

func (f *fakeRepo) MetricVariants(context.Context, domain.Kind, domain.Scope, []string) ([]map[string]any, error) {
	return []map[string]any{{"metric": "loss", "variant": "total"}}, nil
}

func (f *fakeRepo) LastUpdate(context.Context, domain.Kind, domain.Scope, string) (time.Time, bool, error) {
	return f.lastUpdate, f.hasLast, nil
}

func (f *fakeRepo) DistinctValues(context.Context, domain.Kind, domain.Scope, string, string, int64, int64) (int64, []any, error) {
	f.distinctRuns++
	return f.valuesTotal, f.values, nil
}

func (f *fakeRepo) DetachDeletedModels(_ context.Context, p domain.DetachModelsParams) error {
	f.detached = append(f.detached, p)
	return nil
}

type fakeCleaner struct{ deleted [][]string }

func (c *fakeCleaner) DeleteEvents(_ context.Context, _ string, ids []string, _ bool) error {
	c.deleted = append(c.deleted, ids)
	return nil
}

type env struct {
	t    *testing.T
	repo *fakeRepo
	svc  *Service
	kv   *memKV
	seq  int
}

var repoNow = time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, repo: newFake(), kv: newMemKV()}
	base := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	e.svc = NewService(e.repo, WithKV(e.kv), WithStateStore(e.kv), WithCleaner(&fakeCleaner{}),
		WithClock(func() time.Time { return base }),
		WithIDGenerator(func() string { e.seq++; return fmt.Sprintf("id%d", e.seq) }))
	return e
}

// call runs an endpoint handler and returns the response.
func (e *env) call(name string, version model.Version, data map[string]any) *model.Response {
	e.t.Helper()
	reg := &captureRegistry{}
	if err := e.svc.Register(reg); err != nil {
		e.t.Fatal(err)
	}
	ep, ok := reg.byName[name]
	if !ok {
		e.t.Fatalf("endpoint %s not registered", name)
	}
	return ep.Handler(context.Background(), &model.Request{
		EndpointName: name, Data: data, RequestedVersion: version,
		Identity: &model.Identity{UserID: "u1", CompanyID: "c1"},
	})
}

var latest = model.Version{Major: 2, Minor: 30}

func (e *env) ok(name string, data map[string]any) map[string]any {
	e.t.Helper()
	resp := e.call(name, latest, data)
	if resp.Code != 200 {
		e.t.Fatalf("%s: %d %s", name, resp.Code, resp.Message)
	}
	m, _ := resp.Data.(map[string]any)
	return m
}

func (e *env) fail(name string, data map[string]any, code, subcode int) *model.Response {
	e.t.Helper()
	resp := e.call(name, latest, data)
	if resp.Code != code || resp.Subcode != subcode {
		e.t.Fatalf("%s: got %d/%d %q, want %d/%d", name, resp.Code, resp.Subcode, resp.Message, code, subcode)
	}
	return resp
}

type captureRegistry struct{ byName map[string]model.Endpoint }

func (c *captureRegistry) Register(ep model.Endpoint) error {
	if c.byName == nil {
		c.byName = map[string]model.Endpoint{}
	}
	c.byName[ep.Name] = ep
	return nil
}
func (c *captureRegistry) Resolve(string, model.Version) (model.Endpoint, bool) {
	return model.Endpoint{}, false
}
func (c *captureRegistry) List() []model.Endpoint { return nil }

func (e *env) create(name string) string {
	e.t.Helper()
	return e.ok("projects.create", map[string]any{"name": name})["id"].(string)
}

func (e *env) project(id string) domain.Doc {
	for _, d := range e.repo.docs[domain.KindProject] {
		if d["id"] == id {
			return d
		}
	}
	return nil
}

func (e *env) byName(name string) domain.Doc {
	for _, d := range e.repo.docs[domain.KindProject] {
		if d["name"] == name {
			return d
		}
	}
	return nil
}

func (e *env) addEntity(kind domain.Kind, doc domain.Doc) {
	e.repo.docs[kind] = append(e.repo.docs[kind], doc)
}

var _ = strings.Join

// projectsOf returns the "projects" list of a response regardless of its slice type.
func projectsOf(m map[string]any) []domain.Doc {
	var out []domain.Doc
	items, _ := domain.AsSlice(m["projects"])
	for _, item := range items {
		out = append(out, item.(map[string]any))
	}
	return out
}

// memKV is an in-memory KV (glob patterns support a trailing '*' only).
type memKV struct {
	mu    sync.Mutex
	vals  map[string]string
	lists map[string][]string
}

func newMemKV() *memKV { return &memKV{vals: map[string]string{}, lists: map[string][]string{}} }

func (m *memKV) Get(_ context.Context, key string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.vals[key]
	return v, ok, nil
}

func (m *memKV) SetEx(_ context.Context, key, value string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vals[key] = value
	return nil
}

func (m *memKV) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return m.SetEx(ctx, key, value, ttl)
}

func (m *memKV) ListGet(_ context.Context, key string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.lists[key]...), nil
}

func (m *memKV) ListSet(_ context.Context, key string, values []string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lists[key] = append([]string(nil), values...)
	return nil
}

func (m *memKV) DeleteByPattern(_ context.Context, pattern string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := pattern
	if n := len(pattern); n > 0 && pattern[n-1] == '*' {
		prefix = pattern[:n-1]
	}
	for k := range m.lists {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(m.lists, k)
		}
	}
	for k := range m.vals {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(m.vals, k)
		}
	}
	return nil
}
