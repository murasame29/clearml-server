package tasklifecycle

import (
	"context"

	launcherdomain "github.com/clearml/clearml-server/internal/application/launcher/domain"
	"github.com/clearml/clearml-server/internal/application/tasklifecycle/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/launchstore"
)

// QueueRepository implements domain.QueueRepository on the LocalQueue catalog.
type QueueRepository struct {
	store *launchstore.Store
}

func toQueue(q *launcherdomain.Queue) *domain.Queue {
	if q == nil {
		return nil
	}
	return &domain.Queue{ID: q.ID, Name: q.Name}
}

func (r *QueueRepository) GetByID(ctx context.Context, id string) (*domain.Queue, error) {
	q, err := r.store.Get(ctx, id)
	return toQueue(q), err
}

func (r *QueueRepository) GetByName(ctx context.Context, name string) (*domain.Queue, error) {
	q, err := r.store.GetByName(ctx, name)
	return toQueue(q), err
}

func (r *QueueRepository) FindDefaults(ctx context.Context) ([]domain.Queue, error) {
	all, err := r.store.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []domain.Queue
	for _, q := range all {
		if q.Default {
			out = append(out, domain.Queue{ID: q.ID, Name: q.Name})
		}
	}
	return out, nil
}
