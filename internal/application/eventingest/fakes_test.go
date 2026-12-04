package eventingest

import (
	"context"
	"sort"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

type fakeStore struct {
	indices   map[string]bool
	docs      []IndexAction
	searches  []map[string]any
	searchFn  func(index string, body map[string]any, scroll string) *SearchResult
	scrollFn  func(id string) *SearchResult
	cleared   []string
	deletes   []map[string]any
	deleteIdx []string
	deleted   int64
	failBulk  int
}

func (f *fakeStore) IndexExists(_ context.Context, index string) (bool, error) {
	return f.indices[index], nil
}

func (f *fakeStore) BulkIndex(_ context.Context, a []IndexAction) (int, int, error) {
	failed := min(f.failBulk, len(a))
	f.docs = append(f.docs, a[failed:]...)
	return len(a) - failed, failed, nil
}

func (f *fakeStore) Search(_ context.Context, index string, body map[string]any, scroll string) (*SearchResult, error) {
	f.searches = append(f.searches, body)
	if f.searchFn == nil {
		return &SearchResult{}, nil
	}
	return f.searchFn(index, body, scroll), nil
}

func (f *fakeStore) Scroll(_ context.Context, id, _ string) (*SearchResult, error) {
	return f.scrollFn(id), nil
}

func (f *fakeStore) ClearScroll(_ context.Context, id string) error {
	f.cleared = append(f.cleared, id)
	return nil
}

func (f *fakeStore) DeleteByQuery(_ context.Context, index string, body map[string]any, _ bool) (int64, error) {
	f.deleteIdx = append(f.deleteIdx, index)
	f.deletes = append(f.deletes, body)
	return f.deleted, nil
}

type fakeRepo struct {
	entities map[string]*Entity // key kind:id
	public   map[string]bool
	stats    []StatisticsUpdate
	touched  []string
}

func key(kind EntityKind, id string) string {
	if kind == KindModel {
		return "model:" + id
	}
	return "task:" + id
}

func (r *fakeRepo) AssertExists(_ context.Context, kind EntityKind, _, id string, _ bool) (*Entity, error) {
	if e, ok := r.entities[key(kind, id)]; ok {
		return e, nil
	}
	return nil, model.ErrNotFound
}

func (r *fakeRepo) WritableTask(_ context.Context, _, id string, _ *model.Identity) (*Entity, error) {
	e, ok := r.entities[key(KindTask, id)]
	if !ok {
		return nil, model.ErrNotFound
	}
	if r.public[id] {
		return nil, ErrNoWritePermission
	}
	return e, nil
}

func (r *fakeRepo) WritableIDs(_ context.Context, kind EntityKind, _ string, _ *model.Identity, ids map[string]bool) (map[string]struct{}, error) {
	out := map[string]struct{}{}
	for id, allowLocked := range ids {
		e, ok := r.entities[key(kind, id)]
		if !ok {
			continue
		}
		locked := e.Ready
		if kind == KindTask {
			_, locked = lockedStatuses[e.Status]
		}
		if locked && !allowLocked {
			continue
		}
		out[id] = struct{}{}
	}
	return out, nil
}

func (r *fakeRepo) UpdateStatistics(_ context.Context, _ EntityKind, _, _ string, u StatisticsUpdate) (bool, error) {
	r.stats = append(r.stats, u)
	return true, nil
}

func (r *fakeRepo) SetLastUpdate(_ context.Context, _, _ string, ids []string, _ time.Time) error {
	r.touched = append(r.touched, ids...)
	sort.Strings(r.touched)
	return nil
}

func newTestService() (*Service, *fakeStore, *fakeRepo) {
	store := &fakeStore{indices: map[string]bool{}}
	repo := &fakeRepo{
		entities: map[string]*Entity{
			"task:t1":       {ID: "t1", Company: "Acme", Status: "created"},
			"task:pub":      {ID: "pub", Company: "Acme", Status: "published"},
			"task:shared":   {ID: "shared", Company: "", CompanyOrigin: "Origin", Status: "created"},
			"model:m1":      {ID: "m1", Company: "Acme"},
			"model:m_ready": {ID: "m_ready", Company: "Acme", Ready: true},
		},
		public: map[string]bool{"shared": true},
	}
	svc := &Service{
		Store: store, Repo: repo,
		Now: func() time.Time { return time.Date(2024, 5, 6, 7, 8, 9, 123_000_000, time.UTC) },
	}
	return svc, store, repo
}
