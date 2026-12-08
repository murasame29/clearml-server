// Package domain holds the models and ports of the Kueue launcher.
package domain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// Desired states of a launch request.
const (
	DesiredRun    = "run"
	DesiredCancel = "cancel"
)

// States of a launch request. A request is pending until its Job exists and done once the Job is final or removed.
const (
	StatePending  = "pending"
	StateLaunched = "launched"
	StateDone     = "done"
)

// Queue is a ClearML queue backed by a Kueue LocalQueue.
type Queue struct {
	ID         string
	Name       string
	Namespace  string
	LocalQueue string
	Default    bool
}

// QueueID derives the ClearML queue ID of a LocalQueue: 32 hex digits like the IDs of the Python server.
func QueueID(namespace, name string) string {
	sum := sha256.Sum256([]byte(namespace + "/" + name))
	return hex.EncodeToString(sum[:16])
}

// QueueName is the name clients use to address the LocalQueue.
func QueueName(namespace, name string) string { return namespace + "/" + name }

// Request asks the launcher to run or cancel one task. There is one request per task, and Seq counts its enqueues.
type Request struct {
	TaskID     string
	Company    string
	QueueID    string
	Namespace  string
	LocalQueue string
	Seq        int64
	Desired    string
	State      string
	JobName    string
	Attempts   int
	LaunchedAt time.Time
}

// JobName is deterministic so that a retried launch finds the Job it already created.
func JobName(taskID string, seq int64) string { return fmt.Sprintf("clearml-%s-%d", taskID, seq) }

// JobPhase is the coarse state of a Kubernetes Job.
type JobPhase string

// Job phases the launcher distinguishes.
const (
	JobActive    JobPhase = "active"
	JobSucceeded JobPhase = "succeeded"
	JobFailed    JobPhase = "failed"
)

// Job is a Job created by the launcher.
type Job struct {
	Name      string
	Namespace string
	TaskID    string
	Seq       int64
	Phase     JobPhase
	Reason    string
	Message   string
}

// JobSpec describes the Job to create for a request.
type JobSpec struct {
	Name       string
	Namespace  string
	LocalQueue string
	TaskID     string
	Company    string
	Seq        int64
}

// Catalog stores the LocalQueues the launcher discovered.
type Catalog interface {
	Get(ctx context.Context, id string) (*Queue, error)
	GetByName(ctx context.Context, name string) (*Queue, error)
	List(ctx context.Context) ([]Queue, error)
	// Replace makes the catalog equal to queues.
	Replace(ctx context.Context, queues []Queue) error
}

// Requests is the launcher side of the request store.
type Requests interface {
	// Claim leases the next request that needs work, or returns nil.
	Claim(ctx context.Context, owner string, lease time.Duration) (*Request, error)
	// MarkLaunched records the Job of a pending request; it is a no-op once the request was superseded.
	MarkLaunched(ctx context.Context, r Request, jobName string) error
	// MarkDone ends a request of the given Seq.
	MarkDone(ctx context.Context, taskID string, seq int64) error
	// Launched lists the requests whose Job should be running.
	Launched(ctx context.Context) ([]Request, error)
}

// Kube is the Kubernetes side of the launcher.
type Kube interface {
	ListLocalQueues(ctx context.Context) ([]Queue, error)
	// CreateJob creates a suspended Job; an existing Job of the same name is not an error.
	CreateJob(ctx context.Context, spec JobSpec) error
	ListJobs(ctx context.Context) ([]Job, error)
	// DeleteJobs removes the Jobs of the task whose Seq differs from keepSeq (0 removes all).
	DeleteJobs(ctx context.Context, taskID string, keepSeq int64) error
}

// Tasks changes the state of tasks the launcher gave up on.
type Tasks interface {
	// FailActive fails a queued or running task and reports whether it changed.
	FailActive(ctx context.Context, company, taskID, reason, message string) (bool, error)
}
