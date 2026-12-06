package redisqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/redis/go-redis/v9"
)

// WorkerRepository reads registered workers from the workers Redis DB.
type WorkerRepository struct {
	client *redis.Client
}

func NewWorkerRepository(client *redis.Client) *WorkerRepository {
	return &WorkerRepository{client: client}
}

type workerEntry struct {
	Key    string   `json:"key"`
	ID     string   `json:"id"`
	IP     string   `json:"ip"`
	Queues []string `json:"queues"`
	Task   *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"task"`
}

// WorkerKeyPattern is the scan pattern for all workers of a company.
func WorkerKeyPattern(company string) string {
	return fmt.Sprintf("worker_%s_*_*", company)
}

func parseWorker(data []byte) (domain.Worker, error) {
	var e workerEntry
	if err := json.Unmarshal(data, &e); err != nil {
		return domain.Worker{}, fmt.Errorf("parse worker: unmarshal: %w", err)
	}
	w := domain.Worker{ID: e.ID, IP: e.IP, Key: e.Key, Queues: e.Queues}
	if e.Task != nil {
		w.Task = &domain.IDName{ID: e.Task.ID, Name: e.Task.Name}
	}
	return w, nil
}

func (r *WorkerRepository) List(ctx context.Context, company string) ([]domain.Worker, error) {
	var workers []domain.Worker
	iter := r.client.Scan(ctx, 0, WorkerKeyPattern(company), 0).Iterator()
	for iter.Next(ctx) {
		data, err := r.client.Get(ctx, iter.Val()).Bytes()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("list: bytes: %w", err)
		}
		w, err := parseWorker(data)
		if err != nil {
			return nil, fmt.Errorf("parse worker %s: %w", iter.Val(), err)
		}
		if w.Key == "" {
			w.Key = iter.Val()
		}
		workers = append(workers, w)
	}
	if err := iter.Err(); err != nil {
		return workers, fmt.Errorf("list workers: scan: %w", err)
	}
	return workers, nil
}
