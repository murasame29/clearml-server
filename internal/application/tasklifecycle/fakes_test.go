package tasklifecycle

import (
	"context"
	"errors"
	"maps"
	"sort"
	"sync"
	"time"
)

type fakeTasks struct {
	mu          sync.Mutex
	tasks       map[string]*Task
	updates     []Update
	published   map[string]int64
	inputUsers  []string
	touched     []string
	changeErr   error
	statusCalls []string
}

func newFakeTasks(tasks ...*Task) *fakeTasks {
	f := &fakeTasks{tasks: map[string]*Task{}}
	for _, t := range tasks {
		if t.Company == "" {
			t.Company = "acme"
		}
		f.tasks[t.ID] = t
	}
	return f
}

func (f *fakeTasks) clone(t *Task) *Task {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

func (f *fakeTasks) GetByID(_ context.Context, id string) (*Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clone(f.tasks[id]), nil
}

func (f *fakeTasks) GetForWriting(_ context.Context, company, id string) (*Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.tasks[id]
	if t == nil || (t.Company != company && t.Company != "public") {
		return nil, nil
	}
	c := f.clone(t)
	if c.Company == "public" {
		c.Company = ""
	}
	return c, nil
}

func (f *fakeTasks) apply(t *Task, u Update) {
	for k, v := range u.Set {
		switch k {
		case "status":
			t.Status = v.(string)
		case "execution.queue":
			t.Queue = v.(string)
		case "enqueue_status":
			if v == nil {
				t.EnqueueStatus = ""
			} else {
				t.EnqueueStatus = v.(string)
			}
		case "started":
			ts := v.(time.Time)
			t.Started = &ts
		}
	}
	for _, k := range u.Unset {
		switch k {
		case "enqueue_status":
			t.EnqueueStatus = ""
		case "execution.queue":
			t.Queue = ""
		case "started":
			t.Started = nil
		}
	}
	if tag, ok := u.Pull["system_tags"].(string); ok {
		var kept []string
		for _, s := range t.SystemTags {
			if s != tag {
				kept = append(kept, s)
			}
		}
		t.SystemTags = kept
	}
}

func (f *fakeTasks) ChangeStatus(_ context.Context, id, expected string, u Update) (int64, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changeErr != nil {
		return 0, time.Time{}, f.changeErr
	}
	t := f.tasks[id]
	if t == nil || t.Status != expected {
		return 0, testNow, nil
	}
	set := maps.Clone(u.Set)
	for _, k := range u.Now {
		set[k] = testNow
	}
	u.Set = set
	min := maps.Clone(u.Min)
	for _, k := range u.MinNow {
		min[k] = testNow
	}
	u.Min = min
	f.updates = append(f.updates, u)
	f.apply(t, u)
	return 1, testNow, nil
}

func (f *fakeTasks) Update(_ context.Context, id string, u Update) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.tasks[id]
	if t == nil {
		return 0, nil
	}
	f.apply(t, u)
	return 1, nil
}

func (f *fakeTasks) SetStatus(_ context.Context, id, status string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusCalls = append(f.statusCalls, status)
	if t := f.tasks[id]; t != nil {
		t.Status = status
	}
	return nil
}

func (f *fakeTasks) Touch(_ context.Context, _ string, ids []string, _ string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.touched = append(f.touched, ids...)
	return int64(len(ids)), nil
}

func (f *fakeTasks) ListPipelineSteps(_ context.Context, company, controller string) ([]Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Task
	for _, t := range f.tasks {
		if t.Parent == controller && t.Company == company {
			out = append(out, *t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f *fakeTasks) ExistsIncludingPublic(_ context.Context, company, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.tasks[id]
	return t != nil && (t.Company == company || t.Company == "public"), nil
}

func (f *fakeTasks) CountPublishedChildren(_ context.Context, parent string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.published[parent], nil
}

func (f *fakeTasks) TasksUsingInputModels(_ context.Context, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		for _, used := range f.inputUsers {
			if id == used {
				out = append(out, id)
			}
		}
	}
	return out, nil
}

type fakeQueues struct {
	mu       sync.Mutex
	queues   map[string]*Queue
	defaults []Queue
	addErr   error
	nextID   int
}

func newFakeQueues(queues ...*Queue) *fakeQueues {
	f := &fakeQueues{queues: map[string]*Queue{}}
	for _, q := range queues {
		f.queues[q.ID] = q
	}
	return f
}

func (f *fakeQueues) has(queueID, taskID string) bool {
	q := f.queues[queueID]
	if q == nil {
		return false
	}
	for _, e := range q.Entries {
		if e.Task == taskID {
			return true
		}
	}
	return false
}

func (f *fakeQueues) copyOf(q *Queue) *Queue {
	if q == nil {
		return nil
	}
	c := *q
	c.Entries = append([]QueueEntry(nil), q.Entries...)
	return &c
}

func (f *fakeQueues) GetByID(_ context.Context, _, id string) (*Queue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.copyOf(f.queues[id]), nil
}

func (f *fakeQueues) GetByName(_ context.Context, _, name string) (*Queue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, q := range f.queues {
		if q.Name == name {
			return f.copyOf(q), nil
		}
	}
	return nil, nil
}

func (f *fakeQueues) GetWithTask(_ context.Context, _, queueID, taskID string) (*Queue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.has(queueID, taskID) {
		return nil, nil
	}
	return f.copyOf(f.queues[queueID]), nil
}

func (f *fakeQueues) FindDefaults(context.Context, string) ([]Queue, error) {
	return f.defaults, nil
}

func (f *fakeQueues) Create(_ context.Context, _, name string) (*Queue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	q := &Queue{ID: "created-" + name, Name: name}
	f.queues[q.ID] = q
	return f.copyOf(q), nil
}

func (f *fakeQueues) PushEntry(_ context.Context, _, queueID, taskID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.addErr != nil {
		return 0, f.addErr
	}
	q := f.queues[queueID]
	if q == nil || f.has(queueID, taskID) {
		return 0, nil
	}
	q.Entries = append(q.Entries, QueueEntry{Task: taskID, Added: testNow})
	return 1, nil
}

func (f *fakeQueues) PullEntries(_ context.Context, _, queueID, taskID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.has(queueID, taskID) {
		return 0, nil
	}
	f.pull(queueID, taskID)
	return 1, nil
}

func (f *fakeQueues) pull(queueID, taskID string) {
	q := f.queues[queueID]
	var kept []QueueEntry
	for _, e := range q.Entries {
		if e.Task != taskID {
			kept = append(kept, e)
		}
	}
	q.Entries = kept
}

func (f *fakeQueues) PullFromAll(_ context.Context, _, taskID, exclude string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for id := range f.queues {
		if id != exclude && f.has(id, taskID) {
			f.pull(id, taskID)
			n++
		}
	}
	return n, nil
}

type fakeModels struct {
	byTask   map[string][]ModelRef
	byID     map[string]ModelRef
	deleted  []string
	unset    []string
	ready    []string
	existing map[string]bool
}

func newFakeModels() *fakeModels {
	return &fakeModels{byTask: map[string][]ModelRef{}, byID: map[string]ModelRef{}, existing: map[string]bool{}}
}

func (f *fakeModels) add(taskID string, m ModelRef) {
	f.byTask[taskID] = append(f.byTask[taskID], m)
	f.byID[m.ID] = m
	f.existing[m.ID] = true
}

func (f *fakeModels) ListByTask(_ context.Context, taskID string) ([]ModelRef, error) {
	return f.byTask[taskID], nil
}

func (f *fakeModels) ListByIDs(_ context.Context, ids []string) ([]ModelRef, error) {
	var out []ModelRef
	for _, id := range ids {
		if m, ok := f.byID[id]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeModels) ExistingIDs(_ context.Context, _ string, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if f.existing[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

func (f *fakeModels) GetOwned(_ context.Context, _, id string) (*ModelRef, error) {
	m, ok := f.byID[id]
	if !ok {
		return nil, nil
	}
	return &m, nil
}

func (f *fakeModels) MarkReady(_ context.Context, id, _ string) error {
	f.ready = append(f.ready, id)
	return nil
}

func (f *fakeModels) Delete(_ context.Context, ids []string) (int64, error) {
	f.deleted = append(f.deleted, ids...)
	return int64(len(ids)), nil
}

func (f *fakeModels) UnsetTask(_ context.Context, ids []string, _ string) error {
	f.unset = append(f.unset, ids...)
	return nil
}

type fakeProjects struct {
	projects map[string]ProjectRef
	touched  []string
}

func (f *fakeProjects) Get(_ context.Context, _, id string) (*ProjectRef, error) {
	p, ok := f.projects[id]
	if !ok {
		return nil, nil
	}
	return &p, nil
}

func (f *fakeProjects) Touch(_ context.Context, ids []string) error {
	f.touched = append(f.touched, ids...)
	return nil
}

type fakeEvents struct {
	urls    []string
	deleted [][]string
	models  [][]string
	err     error
}

func (f *fakeEvents) CollectURLs(context.Context, string, []string) ([]string, error) {
	return f.urls, f.err
}

func (f *fakeEvents) DeleteEvents(_ context.Context, _ string, ids []string, model, _ bool) error {
	if model {
		f.models = append(f.models, ids)
	} else {
		f.deleted = append(f.deleted, ids)
	}
	return f.err
}

type fakeWorkers struct {
	watched bool
	err     error
}

func (f fakeWorkers) QueueHasWorkers(context.Context, string, string) (bool, error) {
	return f.watched, f.err
}

type scheduled struct {
	task string
	urls []string
}

type fakeURLs struct{ calls []scheduled }

func (f *fakeURLs) Schedule(_ context.Context, _, _, task string, urls []string, _ bool) ([]string, error) {
	f.calls = append(f.calls, scheduled{task: task, urls: urls})
	return urls, nil
}

var errBoom = errors.New("boom")
