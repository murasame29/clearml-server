// Package launcher turns enqueue requests into Kueue-admitted Kubernetes Jobs and reports Job failures back to tasks.
package launcher

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/application/launcher/domain"
)

// maxLaunchAttempts bounds retries of a request whose Job cannot be created, for example an unknown LocalQueue.
const maxLaunchAttempts = 5

// Config holds the launcher settings.
type Config struct {
	// Owner identifies this replica in request leases.
	Owner string
	// Lease is how long a claimed request stays reserved for this replica.
	Lease time.Duration
	// ClaimInterval is the pause between polls when no request is waiting.
	ClaimInterval time.Duration
	// SyncInterval is the period of the queue catalog and Job state synchronisation.
	SyncInterval time.Duration
	// MissingJobGrace is how long a launched request may lack its Job before the task is failed.
	MissingJobGrace time.Duration
	// StepTimeout bounds one Kubernetes or Mongo step.
	StepTimeout time.Duration
	// DefaultQueue is the LocalQueue marked as default, as "name" or "namespace/name".
	DefaultQueue string
	// Namespaces are the namespaces whose LocalQueues become ClearML queues.
	Namespaces []string
}

func (c Config) withDefaults() Config {
	if c.Lease <= 0 {
		c.Lease = 30 * time.Second
	}
	if c.ClaimInterval <= 0 {
		c.ClaimInterval = time.Second
	}
	if c.SyncInterval <= 0 {
		c.SyncInterval = 5 * time.Second
	}
	if c.MissingJobGrace <= 0 {
		c.MissingJobGrace = 30 * time.Second
	}
	if c.StepTimeout <= 0 {
		c.StepTimeout = 20 * time.Second
	}
	return c
}

// Deps are the collaborators of Launcher.
type Deps struct {
	Catalog  domain.Catalog
	Requests domain.Requests
	Kube     domain.Kube
	Tasks    domain.Tasks
	Config   Config
	Now      func() time.Time
	Logger   *slog.Logger
}

// Launcher reconciles launch requests with Kubernetes Jobs.
type Launcher struct {
	d   Deps
	cfg Config
	log *slog.Logger
}

// New builds a Launcher.
func New(d Deps) *Launcher {
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Launcher{d: d, cfg: d.Config.withDefaults(), log: log}
}

// Run works until ctx is cancelled and then lets the step in progress finish before it returns.
func (l *Launcher) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); l.loop(ctx, l.cfg.SyncInterval, l.sync) }()
	go func() { defer wg.Done(); l.claimLoop(ctx) }()
	wg.Wait()
	return nil
}

func (l *Launcher) loop(ctx context.Context, every time.Duration, step func(context.Context)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		step(l.stepContext(ctx))
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// stepContext detaches a step from cancellation so shutdown waits for it, bounded by the step timeout of each call.
func (l *Launcher) stepContext(ctx context.Context) context.Context {
	return context.WithoutCancel(ctx)
}

func (l *Launcher) claimLoop(ctx context.Context) {
	for ctx.Err() == nil {
		worked, err := l.claimOne(l.stepContext(ctx))
		if err != nil {
			l.log.Error("launch step failed", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(l.cfg.ClaimInterval):
		}
	}
}

func (l *Launcher) claimOne(ctx context.Context) (bool, error) {
	cctx, cancel := context.WithTimeout(ctx, l.cfg.StepTimeout)
	defer cancel()
	r, err := l.d.Requests.Claim(cctx, l.cfg.Owner, l.cfg.Lease)
	if err != nil {
		return false, fmt.Errorf("claim: %w", err)
	}
	if r == nil {
		return false, nil
	}
	hctx, hcancel := context.WithTimeout(ctx, l.cfg.StepTimeout)
	defer hcancel()
	return true, l.handle(hctx, *r)
}

func (l *Launcher) handle(ctx context.Context, r domain.Request) error {
	log := l.log.With("task", r.TaskID, "seq", r.Seq, "desired", r.Desired)
	if r.Desired == domain.DesiredCancel {
		if err := l.d.Kube.DeleteJobs(ctx, r.TaskID, 0); err != nil {
			return fmt.Errorf("delete jobs: %w", err)
		}
		log.Info("job removed")
		return l.d.Requests.MarkDone(ctx, r.TaskID, r.Seq)
	}
	// A re-enqueue supersedes the Job of the previous attempt.
	if err := l.d.Kube.DeleteJobs(ctx, r.TaskID, r.Seq); err != nil {
		return fmt.Errorf("delete superseded jobs: %w", err)
	}
	name := domain.JobName(r.TaskID, r.Seq)
	err := l.d.Kube.CreateJob(ctx, domain.JobSpec{
		Name: name, Namespace: r.Namespace, LocalQueue: r.LocalQueue,
		TaskID: r.TaskID, Company: r.Company, Seq: r.Seq,
	})
	if err != nil {
		if r.Attempts >= maxLaunchAttempts {
			log.Error("giving up on launch", "attempts", r.Attempts, "error", err)
			return l.giveUp(ctx, r, "Failed creating the Kueue Job: "+err.Error())
		}
		return fmt.Errorf("create job: %w", err)
	}
	log.Info("job created", "job", name, "namespace", r.Namespace, "local_queue", r.LocalQueue)
	return l.d.Requests.MarkLaunched(ctx, r, name)
}

func (l *Launcher) giveUp(ctx context.Context, r domain.Request, message string) error {
	if _, err := l.d.Tasks.FailActive(ctx, r.Company, r.TaskID, "launch failed", message); err != nil {
		return fmt.Errorf("fail task: %w", err)
	}
	return l.d.Requests.MarkDone(ctx, r.TaskID, r.Seq)
}

func (l *Launcher) sync(ctx context.Context) {
	if err := l.syncQueues(ctx); err != nil {
		l.log.Error("queue sync failed", "error", err)
	}
	if err := l.syncJobs(ctx); err != nil {
		l.log.Error("job sync failed", "error", err)
	}
}

func (l *Launcher) syncQueues(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, l.cfg.StepTimeout)
	defer cancel()
	found, err := l.d.Kube.ListLocalQueues(ctx)
	if err != nil {
		return fmt.Errorf("list local queues: %w", err)
	}
	queues := make([]domain.Queue, 0, len(found))
	for _, q := range found {
		q.ID = domain.QueueID(q.Namespace, q.LocalQueue)
		q.Name = l.queueName(q)
		q.Default = l.isDefault(q)
		queues = append(queues, q)
	}
	if err := l.d.Catalog.Replace(ctx, queues); err != nil {
		return fmt.Errorf("replace catalog: %w", err)
	}
	return nil
}

// queueName omits the namespace when only one namespace is served, which is what ClearML clients expect of a queue name.
func (l *Launcher) queueName(q domain.Queue) string {
	if len(l.cfg.Namespaces) == 1 {
		return q.LocalQueue
	}
	return domain.QueueName(q.Namespace, q.LocalQueue)
}

func (l *Launcher) isDefault(q domain.Queue) bool {
	return l.cfg.DefaultQueue != "" && (l.cfg.DefaultQueue == q.LocalQueue || l.cfg.DefaultQueue == domain.QueueName(q.Namespace, q.LocalQueue))
}

type jobKey struct {
	task string
	seq  int64
}

func (l *Launcher) syncJobs(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, l.cfg.StepTimeout)
	defer cancel()
	reqs, err := l.d.Requests.Launched(ctx)
	if err != nil {
		return fmt.Errorf("list launched requests: %w", err)
	}
	if len(reqs) == 0 {
		return nil
	}
	jobs, err := l.d.Kube.ListJobs(ctx)
	if err != nil {
		return fmt.Errorf("list jobs: %w", err)
	}
	byKey := make(map[jobKey]domain.Job, len(jobs))
	for _, j := range jobs {
		byKey[jobKey{j.TaskID, j.Seq}] = j
	}
	for _, r := range reqs {
		if err := l.syncRequest(ctx, r, byKey); err != nil {
			l.log.Error("job sync failed", "task", r.TaskID, "error", err)
		}
	}
	return nil
}

func (l *Launcher) syncRequest(ctx context.Context, r domain.Request, jobs map[jobKey]domain.Job) error {
	job, ok := jobs[jobKey{r.TaskID, r.Seq}]
	var reason, message string
	switch {
	case !ok:
		if l.d.Now().Sub(r.LaunchedAt) < l.cfg.MissingJobGrace {
			return nil
		}
		reason, message = "job missing", "The Kubernetes Job of the task was removed before the task finished"
	case job.Phase == domain.JobFailed:
		reason, message = "job failed", "Kubernetes Job failed: "+job.Reason+": "+job.Message
	case job.Phase == domain.JobSucceeded:
		reason, message = "job ended", "The Kubernetes Job ended without the task reporting a result"
	default:
		return nil
	}
	// The agent reports completion itself, so a task that already left the active states is left alone.
	if changed, err := l.d.Tasks.FailActive(ctx, r.Company, r.TaskID, reason, message); err != nil {
		return fmt.Errorf("fail task: %w", err)
	} else if changed {
		l.log.Warn("task failed by launcher", "task", r.TaskID, "reason", reason)
	}
	return l.d.Requests.MarkDone(ctx, r.TaskID, r.Seq)
}
