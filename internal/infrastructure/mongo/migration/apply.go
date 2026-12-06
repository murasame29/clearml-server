package migration

import (
	"context"
	"log/slog"
)

// Apply runs pending migrations and then ensures indexes and the initial data (port of init_mongo_data).
func Apply(ctx context.Context, backend, auth Database, steps StepOptions, init InitOptions) error {
	logger := init.Logger
	if logger == nil {
		logger = slog.Default()
	}
	steps.Logger = logger
	r := &Runner{
		State:      &MongoState{Auth: auth, Backend: backend},
		Auth:       auth,
		Backend:    backend,
		Migrations: Migrations(steps),
		Logger:     logger,
	}
	if err := r.Run(ctx); err != nil {
		return err
	}
	if err := EnsureIndexes(ctx, backend, auth); err != nil {
		return err
	}
	return EnsureData(ctx, backend, auth, init)
}
