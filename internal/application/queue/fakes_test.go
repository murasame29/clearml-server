package queue

import (
	"context"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/model"
)

type fakeQueues struct {
	mu        sync.Mutex
	queues    map[string]*domain.Queue
	listDocs  []map[string]any
	lastList  domain.ListQuery
	counts    map[string]int
	repoCalls []string
}

func newFakeQueues(qs ...domain.Queue) *fakeQueues {
	f := &fakeQueues{queues: map[string]*domain.Queue{}}
	for i := range qs {
		q := qs[i]
		f.queues[q.ID] = &q
	}
	return f
}

func (f *fakeQueues) find(company, id string) *domain.Queue {
	q := f.queues[id]
	if q == nil || q.Company != company {
		return nil
	}
	return q
}

func cloneQueue(q *domain.Queue) *domain.Queue {
	c := *q
	c.Entries = append([]domain.Entry(nil), q.Entries...)
	return &c
}

func (f *fakeQueues) Insert(_ context.Context, q domain.Queue) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.queues {
		if e.Company == q.Company && e.Name == q.Name {
			return model.ErrDuplicate
		}
	}
	q.Created, q.LastUpdate = fixedNow, fixedNow
	f.queues[q.ID] = &q
	return nil
}

func (f *fakeQueues) Get(_ context.Context, company, id string, opts domain.GetOptions) (*domain.Queue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.find(company, id)
	if q == nil {
		return nil, model.ErrNotFound
	}
	c := cloneQueue(q)
	if opts.MaxTaskEntries > 0 && len(c.Entries) > opts.MaxTaskEntries {
		c.Entries = c.Entries[:opts.MaxTaskEntries]
	}
	return c, nil
}

func (f *fakeQueues) GetWithTask(_ context.Context, company, id, taskID string) (*domain.Queue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.find(company, id)
	if q == nil {
		return nil, model.ErrNotFound
	}
	for _, e := range q.Entries {
		if e.Task == taskID {
			return cloneQueue(q), nil
		}
	}
	return nil, model.ErrNotFound
}

func (f *fakeQueues) ListByIDs(_ context.Context, company string, ids []string) ([]domain.Queue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.Queue
	for _, id := range ids {
		if q := f.find(company, id); q != nil {
			out = append(out, *cloneQueue(q))
		}
	}
	return out, nil
}

func hasAny(tags, wanted []string) bool {
	for _, t := range tags {
		if slices.Contains(wanted, t) {
			return true
		}
	}
	return false
}

func (f *fakeQueues) FindDefault(_ context.Context, company string) ([]domain.QueueRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var refs []domain.QueueRef
	for _, q := range f.queues {
		if q.Company == company && hasAny(q.SystemTags, []string{"default"}) {
			refs = append(refs, domain.QueueRef{ID: q.ID, Name: q.Name})
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].ID < refs[j].ID })
	return refs, nil
}

func (f *fakeQueues) List(_ context.Context, q domain.ListQuery) ([]map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastList = q
	return f.listDocs, nil
}

func (f *fakeQueues) ListIDs(_ context.Context, company string, ids, hidden []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for id, q := range f.queues {
		if q.Company != company || hasAny(q.SystemTags, hidden) {
			continue
		}
		if len(ids) > 0 && !hasAny([]string{id}, ids) {
			continue
		}
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

func (f *fakeQueues) EntryCounts(_ context.Context, _ []string) (map[string]int, error) {
	return f.counts, nil
}

func (f *fakeQueues) CountEntries(_ context.Context, company, id string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.queues[id]
	if q == nil || (q.Company != company && q.Company != "") {
		return 0, model.ErrNotFound
	}
	return len(q.Entries), nil
}

func (f *fakeQueues) Update(_ context.Context, company, id string, fields map[string]any) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.find(company, id)
	if q == nil {
		return 0, nil
	}
	if v, ok := fields["name"].(string); ok {
		q.Name = v
	}
	if v, ok := fields["tags"].([]string); ok {
		q.Tags = v
	}
	return 1, nil
}

func (f *fakeQueues) Delete(_ context.Context, company, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.find(company, id) != nil {
		delete(f.queues, id)
	}
	return nil
}

func (f *fakeQueues) PushEntry(_ context.Context, company, id, taskID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.find(company, id)
	if q == nil {
		return false, nil
	}
	for _, x := range q.Entries {
		if x.Task == taskID {
			return false, nil
		}
	}
	q.Entries = append(q.Entries, domain.Entry{Task: taskID, Added: fixedNow})
	q.LastUpdate = fixedNow
	return true, nil
}

func (f *fakeQueues) PullTask(_ context.Context, company, id, taskID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.find(company, id)
	if q == nil {
		return false, nil
	}
	var kept []domain.Entry
	for _, e := range q.Entries {
		if e.Task != taskID {
			kept = append(kept, e)
		}
	}
	found := len(kept) != len(q.Entries)
	q.Entries, q.LastUpdate = kept, fixedNow
	return found, nil
}

func (f *fakeQueues) PopFirst(_ context.Context, company, id, taskID string) (*domain.Queue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.find(company, id)
	if q == nil {
		return nil, nil
	}
	if taskID != "" && (len(q.Entries) == 0 || q.Entries[0].Task != taskID) {
		return nil, nil
	}
	before := cloneQueue(q)
	if len(q.Entries) > 0 {
		q.Entries = q.Entries[1:]
	}
	return before, nil
}

func (f *fakeQueues) ClearEntries(_ context.Context, company, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if q := f.find(company, id); q != nil {
		q.Entries = nil
	}
	return nil
}

func (f *fakeQueues) TouchLastUpdate(_ context.Context, company, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if q := f.find(company, id); q != nil {
		q.LastUpdate = fixedNow
	}
	return nil
}

func (f *fakeQueues) Reposition(_ context.Context, company, id, taskID string, move domain.Move) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.find(company, id)
	if q == nil {
		return false, nil
	}
	pos := -1
	for i, e := range q.Entries {
		if e.Task == taskID {
			pos = i
		}
	}
	if pos < 0 {
		return false, nil
	}
	entry := q.Entries[pos]
	rest := append(append([]domain.Entry(nil), q.Entries[:pos]...), q.Entries[pos+1:]...)
	target := pos + move.Count
	switch move.Kind {
	case domain.MoveFirst:
		target = 0
	case domain.MoveLast:
		target = len(rest)
	}
	if target < 0 {
		target = 0
	}
	if target > len(rest) {
		target = len(rest)
	}
	out := append(append([]domain.Entry(nil), rest[:target]...), entry)
	q.Entries = append(out, rest[target:]...)
	return true, nil
}

func (f *fakeQueues) SetMetadata(_ context.Context, id string, items map[string]domain.MetadataItem, replace bool) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.queues[id]
	if q == nil {
		return 0, nil
	}
	if replace || q.Metadata == nil {
		q.Metadata = map[string]domain.MetadataItem{}
	}
	maps.Copy(q.Metadata, items)
	return 1, nil
}

func (f *fakeQueues) DeleteMetadata(_ context.Context, id string, keys []string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.queues[id]
	if q == nil {
		return 0, nil
	}
	for _, k := range keys {
		delete(q.Metadata, k)
	}
	return 1, nil
}

type fakeTasks struct {
	tasks     map[string]*domain.TaskRef
	execQueue map[string]string
	resets    []string
	queued    []string
}

func newFakeTasks(ts ...domain.TaskRef) *fakeTasks {
	f := &fakeTasks{tasks: map[string]*domain.TaskRef{}, execQueue: map[string]string{}}
	for i := range ts {
		t := ts[i]
		f.tasks[t.ID] = &t
	}
	return f
}

func (f *fakeTasks) GetInQueue(_ context.Context, company, taskID, queueID string) (*domain.TaskRef, error) {
	t := f.tasks[taskID]
	if t == nil || t.Company != company || f.execQueue[taskID] != queueID {
		return nil, model.ErrNotFound
	}
	c := *t
	return &c, nil
}

func (f *fakeTasks) Get(_ context.Context, taskID string) (*domain.TaskRef, error) {
	t := f.tasks[taskID]
	if t == nil {
		return nil, model.ErrNotFound
	}
	c := *t
	return &c, nil
}

func (f *fakeTasks) SetExecutionQueue(_ context.Context, taskID, queueID string) error {
	f.execQueue[taskID] = queueID
	return nil
}

func (f *fakeTasks) ResetFromQueue(_ context.Context, task domain.TaskRef, newStatus, _, _ string) error {
	f.tasks[task.ID].Status = newStatus
	delete(f.execQueue, task.ID)
	f.resets = append(f.resets, task.ID)
	return nil
}

func (f *fakeTasks) MarkQueued(_ context.Context, taskID string) error {
	f.tasks[taskID].Status = "queued"
	f.queued = append(f.queued, taskID)
	return nil
}

type fakeWorkers struct{ workers []domain.Worker }

func (f fakeWorkers) List(context.Context, string) ([]domain.Worker, error) { return f.workers, nil }

type fakeScroll struct{ positions map[string]int }

func (f *fakeScroll) Get(_ context.Context, id string) (int, bool, error) {
	p, ok := f.positions[id]
	return p, ok, nil
}

func (f *fakeScroll) Set(_ context.Context, id string, pos int) error {
	f.positions[id] = pos
	return nil
}

type fakeMetrics struct {
	recorded [][]domain.Queue
	buckets  []domain.DateBucket
	query    domain.MetricsQuery
}

func (f *fakeMetrics) Record(_ context.Context, _ string, qs []domain.Queue, _ time.Time) error {
	f.recorded = append(f.recorded, qs)
	return nil
}

func (f *fakeMetrics) Query(_ context.Context, q domain.MetricsQuery) ([]domain.DateBucket, error) {
	f.query = q
	return f.buckets, nil
}
