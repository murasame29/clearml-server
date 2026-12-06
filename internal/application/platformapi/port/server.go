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

// ExperimentStats is the aggregate of started experiments (group key "" means all workers).
type ExperimentStats struct {
	Count         int64
	AvgRunTimeSec *float64
	AvgIterations *float64
}

// ServerRepository reads the Mongo data needed by the server service.
type ServerRepository interface {
	ServerUUID(ctx context.Context) (string, error)
	QueueCount(ctx context.Context, companyID string) (int64, error)
	UserCount(ctx context.Context, companyID string) (int64, error)
	// ExperimentStats groups by last worker when workers is non-empty, otherwise returns a single "" group.
	ExperimentStats(ctx context.Context, companyID string, workers []string) (map[string]ExperimentStats, []string, error)
	StatsOption(ctx context.Context, companyID string) (StatsOption, error)
	// SetStatsOption stores the option, stamps EnabledTime and returns the stored option.
	SetStatsOption(ctx context.Context, companyID string, option StatsOption) (StatsOption, error)
}

// AgentStats is the per-agent statistics block (ordered as returned by the store).
type AgentStats struct {
	ID   string
	Data map[string]any
}

// AgentStatsStore reads worker statistics used by server.get_stats.
type AgentStatsStore interface {
	ResourceStats(ctx context.Context, companyID string, intervalSec float64) ([]AgentStats, error)
	ActiveWorkers(ctx context.Context, companyID string, from, to int64) ([]AgentStats, error)
}

// TokenRevoker revokes auth token sessions (Redis zset keyed by session id).
type TokenRevoker interface {
	Revoke(ctx context.Context, sessionID string, expiration int64, now int64) error
}
