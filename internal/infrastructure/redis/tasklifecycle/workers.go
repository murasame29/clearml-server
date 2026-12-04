package tasklifecycle

import (
	"context"

	redisqueue "github.com/clearml/clearml-server/internal/infrastructure/redis/queue"
	"github.com/redis/go-redis/v9"
)

// WorkerService checks queue watchers in the workers Redis DB.
type WorkerService struct {
	workers *redisqueue.WorkerRepository
}

func NewWorkerService(client *redis.Client) *WorkerService {
	if client == nil {
		return &WorkerService{}
	}
	return &WorkerService{workers: redisqueue.NewWorkerRepository(client)}
}

func (s *WorkerService) QueueHasWorkers(ctx context.Context, company, queueID string) (bool, error) {
	if s == nil || s.workers == nil {
		return false, nil
	}
	workers, err := s.workers.List(ctx, company)
	if err != nil {
		return false, err
	}
	for _, worker := range workers {
		for _, id := range worker.Queues {
			if id == queueID {
				return true, nil
			}
		}
	}
	return false, nil
}
