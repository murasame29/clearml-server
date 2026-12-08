package launcher

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/launcher/domain"
)

type fakeRequests struct {
	next     *domain.Request
	launched []domain.Request
	marked   []string
	done     []int64
}

func (f *fakeRequests) Claim(context.Context, string, time.Duration) (*domain.Request, error) {
	r := f.next
	f.next = nil
	return r, nil
}

func (f *fakeRequests) MarkLaunched(_ context.Context, r domain.Request, job string) error {
	f.marked = append(f.marked, job)
	return nil
}

func (f *fakeRequests) MarkDone(_ context.Context, _ string, seq int64) error {
	f.done = append(f.done, seq)
	return nil
}

func (f *fakeRequests) Launched(context.Context) ([]domain.Request, error) { return f.launched, nil }

type fakeKube struct {
	created    []domain.JobSpec
	createErr  error
	jobs       []domain.Job
	deleted    []int64
	localQueue []domain.Queue
}

func (f *fakeKube) ListLocalQueues(context.Context) ([]domain.Queue, error) { return f.localQueue, nil }

func (f *fakeKube) CreateJob(_ context.Context, s domain.JobSpec) error {
	f.created = append(f.created, s)
	return f.createErr
}

func (f *fakeKube) ListJobs(context.Context) ([]domain.Job, error) { return f.jobs, nil }

func (f *fakeKube) DeleteJobs(_ context.Context, _ string, keep int64) error {
	f.deleted = append(f.deleted, keep)
	return nil
}

type fakeTasks struct {
	failed  []string
	changed bool
}

func (f *fakeTasks) FailActive(_ context.Context, _, taskID, reason, _ string) (bool, error) {
	f.failed = append(f.failed, taskID+":"+reason)
	return f.changed, nil
}

type fakeCatalog struct{ queues []domain.Queue }

func (f *fakeCatalog) Get(context.Context, string) (*domain.Queue, error)       { return nil, nil }
func (f *fakeCatalog) GetByName(context.Context, string) (*domain.Queue, error) { return nil, nil }
func (f *fakeCatalog) List(context.Context) ([]domain.Queue, error)             { return f.queues, nil }
func (f *fakeCatalog) Replace(_ context.Context, q []domain.Queue) error        { f.queues = q; return nil }

type harness struct {
	l   *Launcher
	req *fakeRequests
	k   *fakeKube
	t   *fakeTasks
	cat *fakeCatalog
	now time.Time
}

func newHarness(cfg Config) *harness {
	h := &harness{req: &fakeRequests{}, k: &fakeKube{}, t: &fakeTasks{changed: true}, cat: &fakeCatalog{}, now: time.Unix(1000, 0)}
	h.l = New(Deps{Catalog: h.cat, Requests: h.req, Kube: h.k, Tasks: h.t, Config: cfg, Now: func() time.Time { return h.now }})
	return h
}

func TestRunRequestCreatesJobWithDeterministicName(t *testing.T) {
	h := newHarness(Config{})
	h.req.next = &domain.Request{TaskID: "t1", Company: "c", Namespace: "ns", LocalQueue: "lq", Seq: 3, Desired: domain.DesiredRun, Attempts: 1}
	worked, err := h.l.claimOne(t.Context())
	if err != nil || !worked {
		t.Fatalf("worked=%v err=%v", worked, err)
	}
	want := domain.JobSpec{Name: "clearml-t1-3", Namespace: "ns", LocalQueue: "lq", TaskID: "t1", Company: "c", Seq: 3}
	if len(h.k.created) != 1 || h.k.created[0] != want {
		t.Fatalf("created = %+v", h.k.created)
	}
	if len(h.k.deleted) != 1 || h.k.deleted[0] != 3 {
		t.Fatalf("superseded jobs must be deleted keeping seq 3: %v", h.k.deleted)
	}
	if len(h.req.marked) != 1 || h.req.marked[0] != "clearml-t1-3" {
		t.Fatalf("marked = %v", h.req.marked)
	}
}

func TestCancelRequestDeletesAllJobsAndEndsRequest(t *testing.T) {
	h := newHarness(Config{})
	h.req.next = &domain.Request{TaskID: "t1", Seq: 2, Desired: domain.DesiredCancel}
	if _, err := h.l.claimOne(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(h.k.created) != 0 || len(h.k.deleted) != 1 || h.k.deleted[0] != 0 || len(h.req.done) != 1 || h.req.done[0] != 2 {
		t.Fatalf("created=%v deleted=%v done=%v", h.k.created, h.k.deleted, h.req.done)
	}
}

func TestLaunchFailureIsRetriedThenFailsTheTask(t *testing.T) {
	h := newHarness(Config{})
	h.k.createErr = errors.New("localqueue not found")
	h.req.next = &domain.Request{TaskID: "t1", Seq: 1, Desired: domain.DesiredRun, Attempts: 1}
	if _, err := h.l.claimOne(t.Context()); err == nil {
		t.Fatal("a transient failure must surface so the lease expires and the request is retried")
	}
	if len(h.t.failed) != 0 || len(h.req.done) != 0 {
		t.Fatalf("task failed too early: %v %v", h.t.failed, h.req.done)
	}
	h.req.next = &domain.Request{TaskID: "t1", Seq: 1, Desired: domain.DesiredRun, Attempts: maxLaunchAttempts}
	if _, err := h.l.claimOne(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(h.t.failed) != 1 || h.t.failed[0] != "t1:launch failed" || len(h.req.done) != 1 {
		t.Fatalf("failed=%v done=%v", h.t.failed, h.req.done)
	}
}

func TestSyncJobs(t *testing.T) {
	launched := domain.Request{TaskID: "t1", Company: "c", Seq: 1, Desired: domain.DesiredRun, State: domain.StateLaunched, LaunchedAt: time.Unix(1000, 0)}
	tests := []struct {
		name     string
		job      *domain.Job
		advance  time.Duration
		wantFail string
		wantDone bool
	}{
		{name: "running job is left alone", job: &domain.Job{TaskID: "t1", Seq: 1, Phase: domain.JobActive}},
		{name: "failed job fails the task", job: &domain.Job{TaskID: "t1", Seq: 1, Phase: domain.JobFailed, Reason: "BackoffLimitExceeded"}, wantFail: "t1:job failed", wantDone: true},
		{name: "job that ended silently fails the task", job: &domain.Job{TaskID: "t1", Seq: 1, Phase: domain.JobSucceeded}, wantFail: "t1:job ended", wantDone: true},
		{name: "missing job within the grace period", advance: time.Second},
		{name: "missing job after the grace period", advance: time.Minute, wantFail: "t1:job missing", wantDone: true},
		{name: "job of another attempt does not count", job: &domain.Job{TaskID: "t1", Seq: 0, Phase: domain.JobFailed}, advance: time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(Config{MissingJobGrace: 30 * time.Second})
			h.now = h.now.Add(tc.advance)
			h.req.launched = []domain.Request{launched}
			if tc.job != nil {
				h.k.jobs = []domain.Job{*tc.job}
			}
			if err := h.l.syncJobs(t.Context()); err != nil {
				t.Fatal(err)
			}
			if tc.wantFail == "" && len(h.t.failed) != 0 || tc.wantFail != "" && (len(h.t.failed) != 1 || h.t.failed[0] != tc.wantFail) {
				t.Fatalf("failed = %v, want %q", h.t.failed, tc.wantFail)
			}
			if got := len(h.req.done) == 1; got != tc.wantDone {
				t.Fatalf("done = %v, want %v", h.req.done, tc.wantDone)
			}
		})
	}
}

func TestSyncQueuesNamesAndDefault(t *testing.T) {
	local := []domain.Queue{{Namespace: "ns", LocalQueue: "a"}, {Namespace: "ns", LocalQueue: "b"}}
	h := newHarness(Config{Namespaces: []string{"ns"}, DefaultQueue: "b"})
	h.k.localQueue = local
	if err := h.l.syncQueues(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(h.cat.queues) != 2 || h.cat.queues[0].Name != "a" || h.cat.queues[0].Default || !h.cat.queues[1].Default {
		t.Fatalf("queues = %+v", h.cat.queues)
	}
	if h.cat.queues[0].ID != domain.QueueID("ns", "a") || len(h.cat.queues[0].ID) != 32 {
		t.Fatalf("id = %q", h.cat.queues[0].ID)
	}

	h = newHarness(Config{Namespaces: []string{"ns", "other"}, DefaultQueue: "ns/a"})
	h.k.localQueue = local
	if err := h.l.syncQueues(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.cat.queues[0].Name != "ns/a" || !h.cat.queues[0].Default || h.cat.queues[1].Default {
		t.Fatalf("queues = %+v", h.cat.queues)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	h := newHarness(Config{SyncInterval: time.Hour, ClaimInterval: time.Millisecond})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- h.l.Run(ctx) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}
