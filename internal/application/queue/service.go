package queue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/model"
)

const (
	defaultMetricsBeforeFrom = 3600
	maxPageSize              = 500
	defaultTaskStatus        = "created"
	statusStopped            = "stopped"
)

var defaultHiddenTags = []string{"k8s-glue"}

// Service implements the queues.* business logic on top of repository interfaces.
type Service struct {
	Queues  domain.QueueRepository
	Tasks   domain.TaskRepository
	Workers domain.WorkerRepository
	Metrics domain.MetricsRepository
	Scroll  domain.ScrollStore

	HiddenTags        []string
	MetricsBeforeFrom int
	Now               func() time.Time
	NewID             func() string
	Logger            *slog.Logger
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) newID() string {
	if s.NewID != nil {
		return s.NewID()
	}
	return randomID()
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b)
}

func notFoundAs(err error, replacement error) error {
	if errors.Is(err, model.ErrNotFound) {
		return replacement
	}
	return err
}

func (s *Service) getQueue(ctx context.Context, company, id string, opts domain.GetOptions) (*domain.Queue, error) {
	q, err := s.Queues.Get(ctx, company, id, opts)
	if err != nil {
		return nil, notFoundAs(err, domain.ErrInvalidQueueID(domain.KV{Key: "id", Value: id}, domain.KV{Key: "company", Value: company}))
	}
	return q, nil
}

func (s *Service) queueWithTask(ctx context.Context, company, id, taskID string) (*domain.Queue, error) {
	q, err := s.Queues.GetWithTask(ctx, company, id, taskID)
	if err != nil {
		return nil, notFoundAs(err, domain.ErrInvalidQueueOrTaskNotQueued(
			domain.KV{Key: "task", Value: taskID}, domain.KV{Key: "id", Value: id}, domain.KV{Key: "company", Value: company}))
	}
	return q, nil
}

// recordMetrics logs queue stats; failures only warn so completed queue changes are not reported as failed.
func (s *Service) recordMetrics(ctx context.Context, company string, queues ...domain.Queue) {
	if s.Metrics == nil {
		return
	}
	if err := s.Metrics.Record(ctx, company, queues, s.now()); err != nil {
		s.logger().WarnContext(ctx, "failed logging queue metrics", "company", company, "error", err)
	}
}

// reloadAndRecord logs the current state of a queue after a change.
func (s *Service) reloadAndRecord(ctx context.Context, company, id string) {
	q, err := s.Queues.Get(ctx, company, id, domain.GetOptions{})
	if err != nil {
		s.logger().WarnContext(ctx, "failed reloading queue for metrics", "queue", id, "error", err)
		return
	}
	s.recordMetrics(ctx, company, *q)
}

func (s *Service) GetByID(ctx context.Context, company, id string, maxEntries int) (*domain.Queue, error) {
	return s.getQueue(ctx, company, id, domain.GetOptions{MaxTaskEntries: maxEntries})
}

func (s *Service) GetDefault(ctx context.Context, company string) (domain.QueueRef, error) {
	refs, err := s.Queues.FindDefault(ctx, company)
	if err != nil {
		return domain.QueueRef{}, err
	}
	switch len(refs) {
	case 0:
		return domain.QueueRef{}, domain.ErrNoDefaultQueue()
	case 1:
		return refs[0], nil
	}
	ids := make([]string, len(refs))
	for i, r := range refs {
		ids[i] = r.ID
	}
	return domain.QueueRef{}, domain.ErrMultipleDefaultQueues(domain.KV{Key: "queues", Value: ids})
}

type CreateInput struct {
	Name        string
	DisplayName string
	Tags        []string
	SystemTags  []string
	Metadata    map[string]domain.MetadataItem
}

func validateTags(tags, systemTags []string) error {
	for _, values := range [][]string{tags, systemTags} {
		var unsupported []string
		for _, t := range values {
			if strings.HasPrefix(t, "__$") {
				unsupported = append(unsupported, t)
			}
		}
		if len(unsupported) > 0 {
			return domain.ErrFieldsValue("unsupported tag prefix", domain.KV{Key: "values", Value: unsupported})
		}
	}
	return nil
}

func (s *Service) Create(ctx context.Context, company string, in CreateInput) (string, error) {
	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) < 3 {
		return "", domain.ErrDataValidation(domain.KV{Key: "name", Value: "String value is too short"})
	}
	metadata, err := escapeMetadataItems(in.Metadata)
	if err != nil {
		return "", err
	}
	now := s.now()
	q := domain.Queue{
		ID:          s.newID(),
		Name:        name,
		DisplayName: in.DisplayName,
		Company:     company,
		Created:     now,
		LastUpdate:  now,
		Tags:        stringsOrEmpty(in.Tags),
		SystemTags:  stringsOrEmpty(in.SystemTags),
		Entries:     []domain.Entry{},
		Metadata:    metadata,
	}
	if err := s.Queues.Insert(ctx, q); err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return "", domain.ErrExpectedUnique(domain.KV{Key: "name", Value: name}, domain.KV{Key: "company", Value: company})
		}
		return "", err
	}
	return q.ID, nil
}

// Update applies the user-settable fields and returns the matched count and applied fields.
func (s *Service) Update(ctx context.Context, company, id string, fields map[string]any) (int, map[string]any, error) {
	if _, err := s.getQueue(ctx, company, id, domain.GetOptions{IDOnly: true}); err != nil {
		return 0, nil, err
	}
	allowed := map[string]any{}
	for _, key := range []string{"name", "display_name", "tags", "system_tags", "metadata"} {
		if v, ok := fields[key]; ok {
			allowed[key] = v
		}
	}
	if len(allowed) == 0 {
		return 0, map[string]any{}, nil
	}
	n, err := s.Queues.Update(ctx, company, id, allowed)
	if err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return 0, nil, domain.ErrExpectedUnique(domain.KV{Key: "company", Value: company})
		}
		return 0, nil, err
	}
	return n, allowed, nil
}

// resetTasks returns tasks that referenced the queue to their enqueue status.
func (s *Service) resetTasks(ctx context.Context, company, user string, taskIDs []string, queueID, reason string) []string {
	reset := []string{}
	seen := map[string]bool{}
	for _, id := range taskIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		task, err := s.Tasks.GetInQueue(ctx, company, id, queueID)
		if err != nil {
			if !errors.Is(err, model.ErrNotFound) {
				s.logger().ErrorContext(ctx, "failed loading task on removal from queue", "task", id, "queue", queueID, "error", err)
			}
			continue
		}
		newStatus := task.EnqueueStatus
		if newStatus == "" {
			newStatus = defaultTaskStatus
		}
		reset = append(reset, task.ID)
		if err := s.Tasks.ResetFromQueue(ctx, *task, newStatus, reason, user, s.now()); err != nil {
			s.logger().ErrorContext(ctx, "failed updating task status on removal from queue", "task", id, "queue", queueID, "error", err)
		}
	}
	return reset
}

func entryTasks(entries []domain.Entry) []string {
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.Task
	}
	return ids
}

func (s *Service) Delete(ctx context.Context, company, user, id string, force bool) error {
	q, err := s.getQueue(ctx, company, id, domain.GetOptions{})
	if err != nil {
		return err
	}
	if len(q.Entries) > 0 {
		if !force {
			return domain.ErrQueueNotEmpty("use force=true to delete", domain.KV{Key: "id", Value: id})
		}
		s.resetTasks(ctx, company, user, entryTasks(q.Entries), id, fmt.Sprintf("Queue %s was deleted", id))
	}
	return s.Queues.Delete(ctx, company, id)
}

func (s *Service) AddTask(ctx context.Context, company, queueID, taskID string) error {
	q, err := s.getQueue(ctx, company, queueID, domain.GetOptions{})
	if err != nil {
		return err
	}
	for _, e := range q.Entries {
		if e.Task == taskID {
			return domain.ErrTaskAlreadyQueued(domain.KV{Key: "task", Value: taskID})
		}
	}
	pushed, err := s.Queues.PushEntry(ctx, company, queueID, domain.Entry{Task: taskID, Added: s.now()})
	if err != nil {
		return err
	}
	s.reloadAndRecord(ctx, company, queueID)
	if !pushed {
		return domain.ErrInvalidQueueOrTaskNotQueued(
			domain.KV{Key: "task", Value: taskID}, domain.KV{Key: "id", Value: queueID}, domain.KV{Key: "company", Value: company})
	}
	return nil
}

// SetExecutionQueue points the task execution at the queue.
func (s *Service) SetExecutionQueue(ctx context.Context, taskID, queueID string) error {
	return s.Tasks.SetExecutionQueue(ctx, taskID, queueID)
}

// RemoveTask removes the task from the queue and returns the number of removed entries.
func (s *Service) RemoveTask(ctx context.Context, company, user, queueID, taskID string, updateStatus bool) (int, error) {
	q, err := s.queueWithTask(ctx, company, queueID, taskID)
	if err != nil {
		return 0, err
	}
	removing := 0
	for _, e := range q.Entries {
		if e.Task == taskID {
			removing++
		}
	}
	pulled, err := s.Queues.PullTask(ctx, company, queueID, taskID, s.now())
	if err != nil {
		return 0, err
	}
	if pulled && updateStatus {
		s.resetTasks(ctx, company, user, []string{taskID}, queueID, fmt.Sprintf("Task was removed from the queue %s", queueID))
	}
	s.reloadAndRecord(ctx, company, queueID)
	if !pulled {
		return 0, nil
	}
	return removing, nil
}

// MoveTaskToQueue moves the task between queues; it returns false when the task was not in the source queue.
func (s *Service) MoveTaskToQueue(ctx context.Context, company, user, queueID, targetID, taskID string, updateExecution bool) (bool, error) {
	removed, err := s.RemoveTask(ctx, company, user, queueID, taskID, false)
	if err != nil {
		return false, err
	}
	if removed == 0 {
		return false, nil
	}
	if err := s.AddTask(ctx, company, targetID, taskID); err != nil {
		// return the task to the source queue on failure
		if backErr := s.AddTask(ctx, company, queueID, taskID); backErr != nil {
			s.logger().ErrorContext(ctx, "failed returning task to source queue", "task", taskID, "queue", queueID, "error", backErr)
		}
		return false, err
	}
	if updateExecution {
		if err := s.SetExecutionQueue(ctx, taskID, targetID); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (s *Service) ClearQueue(ctx context.Context, company, user, queueID string) ([]string, error) {
	q, err := s.Queues.Get(ctx, company, queueID, domain.GetOptions{})
	if err != nil {
		return nil, notFoundAs(err, domain.ErrInvalidQueueID(domain.KV{Key: "queue", Value: queueID}))
	}
	if len(q.Entries) == 0 {
		return []string{}, nil
	}
	tasks := s.resetTasks(ctx, company, user, entryTasks(q.Entries), queueID, fmt.Sprintf("Queue %s was cleared", queueID))
	if err := s.Queues.ClearEntries(ctx, company, queueID); err != nil {
		return nil, err
	}
	s.reloadAndRecord(ctx, company, queueID)
	return tasks, nil
}

// NextTask is the result of popping the head of a queue.
type NextTask struct {
	Entry domain.Entry
	Task  *domain.TaskRef
}

// GetNextTask pops the first entry (optionally only if it is taskID). It returns nil when there is none.
func (s *Service) GetNextTask(ctx context.Context, company, queueID, taskID string, withTask bool) (*NextTask, error) {
	invalid := domain.ErrInvalidQueueID(domain.KV{Key: "id", Value: queueID}, domain.KV{Key: "company", Value: company})
	popped, err := s.Queues.PopFirst(ctx, company, queueID, taskID, s.now())
	if err != nil {
		return nil, notFoundAs(err, invalid)
	}
	if popped == nil {
		if taskID == "" {
			return nil, invalid
		}
		if _, err := s.Queues.Get(ctx, company, queueID, domain.GetOptions{IDOnly: true}); err != nil {
			return nil, notFoundAs(err, invalid)
		}
		return nil, nil
	}
	s.recordMetrics(ctx, company, *popped)
	if len(popped.Entries) == 0 {
		return nil, nil
	}
	if err := s.Queues.TouchLastUpdate(ctx, company, queueID, s.now()); err != nil {
		s.logger().ErrorContext(ctx, "error while updating queue last_update", "queue", queueID, "error", err)
	}
	next := &NextTask{Entry: popped.Entries[0]}
	task, err := s.Tasks.Get(ctx, next.Entry.Task)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	if task != nil {
		// an agent may abort a task right after it was queued; restore the queued state
		if task.Status == statusStopped {
			if err := s.Tasks.MarkQueued(ctx, task.ID); err != nil {
				return nil, err
			}
		}
		next.Task = task
	}
	return next, nil
}

// Reposition moves the task inside the queue and returns its new position.
func (s *Service) Reposition(ctx context.Context, company, queueID, taskID string, move domain.Move) (int, error) {
	position := func() (*domain.Queue, int, error) {
		q, err := s.queueWithTask(ctx, company, queueID, taskID)
		if err != nil {
			return nil, 0, err
		}
		for i, e := range q.Entries {
			if e.Task == taskID {
				return q, i, nil
			}
		}
		return q, 0, domain.ErrInvalidQueueOrTaskNotQueued(domain.KV{Key: "task", Value: taskID})
	}
	q, pos, err := position()
	if err != nil {
		return 0, err
	}
	newPos := pos + move.Count
	switch move.Kind {
	case domain.MoveFirst:
		newPos = 0
	case domain.MoveLast:
		newPos = len(q.Entries) - 1
	}
	if newPos == pos {
		return newPos, nil
	}
	updated, err := s.Queues.Reposition(ctx, company, queueID, taskID, move)
	if err != nil {
		return 0, err
	}
	if !updated {
		return 0, domain.ErrFailedAddingDuringReposition(domain.KV{Key: "task", Value: taskID})
	}
	_, pos, err = position()
	return pos, err
}

func (s *Service) CountEntries(ctx context.Context, company, queueID string) (int, error) {
	n, err := s.Queues.CountEntries(ctx, company, queueID)
	if err != nil {
		return 0, notFoundAs(err, domain.ErrInvalidQueueID(domain.KV{Key: "queue_id", Value: queueID}))
	}
	return n, nil
}

func (s *Service) AddOrUpdateMetadata(ctx context.Context, company, queueID string, items []domain.MetadataItem, replace bool) (int, error) {
	if _, err := s.getQueue(ctx, company, queueID, domain.GetOptions{IDOnly: true}); err != nil {
		return 0, err
	}
	escaped := make(map[string]domain.MetadataItem, len(items))
	for _, item := range items {
		key, err := escapeKey(item.Key)
		if err != nil {
			return 0, err
		}
		escaped[key] = item
	}
	return s.Queues.SetMetadata(ctx, queueID, escaped, replace)
}

func (s *Service) DeleteMetadata(ctx context.Context, company, queueID string, keys []string) (int, error) {
	if _, err := s.getQueue(ctx, company, queueID, domain.GetOptions{IDOnly: true}); err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	var escaped []string
	for _, k := range keys {
		key, err := escapeKey(k)
		if err != nil {
			return 0, err
		}
		if !seen[key] {
			seen[key] = true
			escaped = append(escaped, key)
		}
	}
	return s.Queues.DeleteMetadata(ctx, queueID, escaped)
}
