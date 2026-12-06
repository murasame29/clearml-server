package domain

import (
	"context"
	"errors"
	"time"
)

// ErrStatusChanged means a conditional task status update matched nothing.
var ErrStatusChanged = errors.New("task status changed concurrently")

// Entry is a task waiting in a queue.
type Entry struct {
	Task  string
	Added time.Time
}

// MetadataItem is a user metadata entry stored under its escaped key.
type MetadataItem struct {
	Key   string
	Type  string
	Value string
}

type Queue struct {
	ID          string
	Name        string
	DisplayName string
	Company     string
	Created     time.Time
	LastUpdate  time.Time
	Tags        []string
	SystemTags  []string
	Entries     []Entry
	Metadata    map[string]MetadataItem
}

// QueueRef is the id/name projection used by the default queue lookup.
type QueueRef struct {
	ID   string
	Name string
}

// GetOptions narrows what Get loads.
type GetOptions struct {
	// MaxTaskEntries limits loaded entries (0 means all).
	MaxTaskEntries int
	// IDOnly loads only the queue id.
	IDOnly bool
}

type MoveKind int

const (
	MoveRelative MoveKind = iota
	MoveFirst
	MoveLast
)

// Move describes a reposition request.
type Move struct {
	Kind  MoveKind
	Count int
}

// ListQuery asks the repository for queue documents in the API dict shape.
type ListQuery struct {
	Company string
	// Params is the raw get_all request (filters, paging, ordering, projection).
	Params map[string]any
	// HiddenTags excludes queues carrying any of these system tags.
	HiddenTags     []string
	MaxTaskEntries int
	// Join expands entries.task references and uses Projection instead of the request projection.
	Join       bool
	Projection []string
}

type TaskRef struct {
	ID            string
	Company       string
	User          string
	Status        string
	EnqueueStatus string
	Project       string
}

type Worker struct {
	ID     string
	IP     string
	Key    string
	Task   *IDName
	Queues []string
}

type IDName struct {
	ID   string
	Name string
}

// QueueRepository persists queues. Lookups return model.ErrNotFound when missing.
type QueueRepository interface {
	// Insert stores the queue; the repository stamps created and last_update.
	Insert(ctx context.Context, q Queue) error
	Get(ctx context.Context, company, id string, opts GetOptions) (*Queue, error)
	GetWithTask(ctx context.Context, company, id, taskID string) (*Queue, error)
	ListByIDs(ctx context.Context, company string, ids []string) ([]Queue, error)
	FindDefault(ctx context.Context, company string) ([]QueueRef, error)
	List(ctx context.Context, q ListQuery) ([]map[string]any, error)
	// ListIDs returns the company queue ids, filtered by ids and hidden tags when given.
	ListIDs(ctx context.Context, company string, ids, hiddenTags []string) ([]string, error)
	EntryCounts(ctx context.Context, ids []string) (map[string]int, error)
	// CountEntries counts entries of a queue owned by the company or public.
	CountEntries(ctx context.Context, company, id string) (int, error)
	// Update applies a $set of already validated fields and returns the matched count.
	Update(ctx context.Context, company, id string, fields map[string]any) (int, error)
	Delete(ctx context.Context, company, id string) error
	// PushEntry appends the task unless it is already queued. The repository stamps entry added and queue last_update.
	PushEntry(ctx context.Context, company, id, taskID string) (bool, error)
	PullTask(ctx context.Context, company, id, taskID string) (bool, error)
	// PopFirst atomically pops the first entry and returns the queue as it was before.
	// When taskID is set the pop happens only if it is the first entry. Returns nil when nothing matched.
	PopFirst(ctx context.Context, company, id, taskID string) (*Queue, error)
	ClearEntries(ctx context.Context, company, id string) error
	TouchLastUpdate(ctx context.Context, company, id string) error
	Reposition(ctx context.Context, company, id, taskID string, move Move) (bool, error)
	SetMetadata(ctx context.Context, id string, items map[string]MetadataItem, replace bool) (int, error)
	DeleteMetadata(ctx context.Context, id string, escapedKeys []string) (int, error)
}

// TaskRepository covers the task fields touched by queue operations.
type TaskRepository interface {
	// GetInQueue returns the task whose execution.queue is queueID.
	GetInQueue(ctx context.Context, company, taskID, queueID string) (*TaskRef, error)
	Get(ctx context.Context, taskID string) (*TaskRef, error)
	SetExecutionQueue(ctx context.Context, taskID, queueID string) error
	// ResetFromQueue forces the task status and unsets execution.queue and enqueue_status.
	// It returns ErrStatusChanged when the task status changed concurrently.
	ResetFromQueue(ctx context.Context, task TaskRef, newStatus, reason, userID string) error
	// MarkQueued sets the status to queued.
	MarkQueued(ctx context.Context, taskID string) error
}

type WorkerRepository interface {
	List(ctx context.Context, company string) ([]Worker, error)
}

// ScrollStore keeps scroll positions between get_all_ex calls.
type ScrollStore interface {
	Get(ctx context.Context, id string) (position int, found bool, err error)
	Set(ctx context.Context, id string, position int) error
}

// QueueMetric is one queue sample inside a date bucket.
type QueueMetric struct {
	Queue          string
	QueueLength    int
	AvgWaitingTime float64
}

// DateBucket is one histogram bucket with the per-queue samples.
type DateBucket struct {
	Timestamp int64
	Queues    []QueueMetric
}

type MetricsQuery struct {
	Company  string
	From     float64
	To       float64
	Interval int
	QueueIDs []string
}

type MetricsRepository interface {
	// Record stores the current length and waiting time of the queues.
	Record(ctx context.Context, company string, queues []Queue, now time.Time) error
	// Query returns the per-date buckets for the range; nil means the search returned no aggregations.
	Query(ctx context.Context, q MetricsQuery) ([]DateBucket, error)
}
