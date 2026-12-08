package port

import (
	"context"
	"time"
)

// StatsOption is the per-company statistics reporting choice.
type StatsOption struct {
	Enabled        bool
	EnabledTime    *time.Time
	EnabledVersion string
	EnabledUser    string
}

// ExperimentStats is the aggregate of started experiments.
type ExperimentStats struct {
	Count         int64
	AvgRunTimeSec *float64
	AvgIterations *float64
}

// ServerRepository reads the Mongo data needed by the server service.
type ServerRepository interface {
	ServerUUID(ctx context.Context) (string, error)
	UserCount(ctx context.Context, companyID string) (int64, error)
	// ExperimentStats reports found=false when no experiment has started.
	ExperimentStats(ctx context.Context, companyID string) (stats ExperimentStats, found bool, err error)
	StatsOption(ctx context.Context, companyID string) (StatsOption, error)
	// SetStatsOption stores the option, stamps EnabledTime and returns the stored option.
	SetStatsOption(ctx context.Context, companyID string, option StatsOption) (StatsOption, error)
}

// TokenRevoker revokes auth token sessions (Redis zset keyed by session id).
type TokenRevoker interface {
	Revoke(ctx context.Context, sessionID string, expiration int64, now int64) error
}
