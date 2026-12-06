package port

import (
	"context"
	"fmt"
)

type IDName struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// WorkerKey returns the Redis key of a worker entry.
func WorkerKey(company, user, worker string) string {
	return fmt.Sprintf("worker_%s_%s_%s", company, user, worker)
}

// Worker is the entry stored in Redis (JSON compatible with the Python WorkerEntry).
type Worker struct {
	Key              string   `json:"key,omitempty"`
	ID               string   `json:"id"`
	User             *IDName  `json:"user,omitempty"`
	Company          *IDName  `json:"company,omitempty"`
	IP               string   `json:"ip,omitempty"`
	Task             *IDName  `json:"task,omitempty"`
	Project          *IDName  `json:"project,omitempty"`
	Queue            string   `json:"queue,omitempty"`
	Queues           []string `json:"queues"`
	RegisterTime     Time     `json:"register_time"`
	RegisterTimeout  int      `json:"register_timeout"`
	LastActivityTime Time     `json:"last_activity_time"`
	LastReportTime   *Time    `json:"last_report_time,omitempty"`
	Tags             []string `json:"tags"`
	SystemTags       []string `json:"system_tags"`
}

// WorkerStore persists worker entries (Redis).
type WorkerStore interface {
	Get(ctx context.Context, key string) (*Worker, error)
	// Save stamps the timestamps selected by stamp on worker and stores it.
	Save(ctx context.Context, worker *Worker, companyID string, stamp Stamp) error
	Delete(ctx context.Context, key string) (bool, error)
	Keys(ctx context.Context, filter WorkerFilter) ([]string, error)
	GetMany(ctx context.Context, keys []string) ([]*Worker, error)
}

// WorkerFilter selects worker keys of a company.
type WorkerFilter struct {
	CompanyID  string
	User       string
	Tags       []string
	SystemTags []string
	Pattern    string
}

type QueueInfo struct {
	ID          string
	Name        string
	DisplayName string
	NumTasks    int
	NextTaskID  string
}

type TaskBrief struct {
	ID             string
	Name           string
	ActiveDuration int
	LastIteration  int
	Project        string
}

type WorkerResources struct {
	CPUUsage *float64
	GPUUsage *float64
}

// WorkerDirectory reads and updates the Mongo documents referenced by workers.
type WorkerDirectory interface {
	User(ctx context.Context, companyID, userID string) (*IDName, error)
	Company(ctx context.Context, companyID string) (*IDName, error)
	ExistingQueueIDs(ctx context.Context, companyID string, ids []string) ([]string, error)
	SetQueueResources(ctx context.Context, companyID string, ids []string, resources WorkerResources) error
	// TouchTask records the worker report on the task and returns the updated task, or nil if absent.
	TouchTask(ctx context.Context, companyID, taskID, workerID, userID string) (*TaskBrief, error)
	ProjectName(ctx context.Context, projectID string) (*IDName, error)
	Queues(ctx context.Context, ids []string) (map[string]QueueInfo, error)
	Tasks(ctx context.Context, ids []string) (map[string]TaskBrief, error)
}

// MachineStats mirrors the worker machine statistics report.
type MachineStats struct {
	CPUUsage       []float64 `json:"cpu_usage,omitempty"`
	CPUTemperature []float64 `json:"cpu_temperature,omitempty"`
	GPUUsage       []float64 `json:"gpu_usage,omitempty"`
	GPUTemperature []float64 `json:"gpu_temperature,omitempty"`
	GPUMemoryFree  []float64 `json:"gpu_memory_free,omitempty"`
	GPUMemoryUsed  []float64 `json:"gpu_memory_used,omitempty"`
	MemoryUsed     *float64  `json:"memory_used,omitempty"`
	MemoryFree     *float64  `json:"memory_free,omitempty"`
	NetworkTX      *float64  `json:"network_tx,omitempty"`
	NetworkRX      *float64  `json:"network_rx,omitempty"`
	DiskFreeHome   *float64  `json:"disk_free_home,omitempty"`
	DiskFreeTemp   *float64  `json:"disk_free_temp,omitempty"`
	DiskRead       *float64  `json:"disk_read,omitempty"`
	DiskWrite      *float64  `json:"disk_write,omitempty"`
}

type StatItem struct {
	Key         string `json:"key"`
	Aggregation string `json:"aggregation"`
}

type StatsRequest struct {
	WorkerIDs       []string
	FromDate        float64
	ToDate          float64
	Interval        int
	SplitByResource bool
}

type ResourceSeries struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
}

// WorkerItemStats is the series of one worker for one requested stat item.
type WorkerItemStats struct {
	Worker         string
	Metric         string
	Aggregation    string
	Dates          []int64
	Values         []float64
	ResourceSeries []ResourceSeries
}

type ActivityPoint struct {
	Date  int64
	Count int
}

// WorkerStatsStore reads and writes worker statistics (Elasticsearch).
type WorkerStatsStore interface {
	MetricKeys(ctx context.Context, companyID string, workerIDs []string) ([]MetricCategory, error)
	ItemStats(ctx context.Context, companyID string, req StatsRequest, item StatItem) ([]WorkerItemStats, error)
	ActivityReport(ctx context.Context, companyID string, from, to float64, interval int, activeOnly bool) ([]ActivityPoint, error)
	LogStats(ctx context.Context, companyID, workerID string, timestamp int64, task string, stats MachineStats) (int, error)
}

type MetricCategory struct {
	Name       string   `json:"name"`
	MetricKeys []string `json:"metric_keys"`
}
