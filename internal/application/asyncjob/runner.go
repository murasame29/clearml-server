package asyncjob

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// Runner polls for eligible URLs and deletes them until the context is canceled.
type Runner struct {
	Repo         Repository
	Logger       *slog.Logger
	Storages     map[string]func(company string) (Storage, error)
	MaxRetries   int
	RetryTimeout time.Duration
	IdleSleep    time.Duration
	Now          func() time.Time
}

func (r *Runner) storageTypes() []string {
	types := make([]string, 0, len(r.Storages))
	for t := range r.Storages {
		types = append(types, t)
	}
	return types
}

// RunOnce handles one company/storage batch. It returns false when nothing was eligible.
func (r *Runner) RunOnce(ctx context.Context) (bool, error) {
	now := time.Now().UTC()
	if r.Now != nil {
		now = r.Now()
	}
	q := Query{Now: now, MaxRetries: r.MaxRetries, RetryTimeout: r.RetryTimeout, StorageTypes: r.storageTypes()}
	next, err := r.Repo.Next(ctx, q)
	if err != nil {
		return false, err
	}
	if next == nil {
		return false, nil
	}

	r.Logger.Info("deleting objects", "storage_type", next.StorageType, "company", next.Company, "user", next.User)
	q.Company, q.StorageType = next.Company, next.StorageType
	d := &Deleter{Repo: r.Repo, Logger: r.Logger, MaxRetries: r.MaxRetries}
	storage, err := r.Storages[next.StorageType](next.Company)
	if err != nil {
		return true, fmt.Errorf("build %s storage for company %s: %w", next.StorageType, next.Company, err)
	}
	return true, d.DeleteURLs(ctx, q, storage)
}

// Run loops until ctx is canceled. Errors are logged and retried after the idle sleep.
func (r *Runner) Run(ctx context.Context) error {
	idle := r.IdleSleep
	if idle <= 0 {
		idle = 10 * time.Second
	}
	for ctx.Err() == nil {
		worked, err := r.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			r.Logger.Error("async delete iteration failed", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(idle):
		}
	}
	return nil
}
