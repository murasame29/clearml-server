package tasklifecycle

import (
	"context"
	"time"

	queuedb "github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/infrastructure/elastic/queuemetrics"
	mongoqueue "github.com/clearml/clearml-server/internal/infrastructure/mongo/queue"
	redisqueue "github.com/clearml/clearml-server/internal/infrastructure/redis/queue"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// QueueMetrics records queue statistics after lifecycle changes.
type QueueMetrics struct {
	queues  *mongoqueue.QueueRepository
	metrics *esmetrics.Repository
	now     func() time.Time
}

func NewQueueMetrics(db *mongo.Database, es *elasticsearch.Client, cache *redisqueue.MetricsCache, now func() time.Time) *QueueMetrics {
	if now == nil {
		now = time.Now
	}
	return &QueueMetrics{
		queues:  mongoqueue.NewQueueRepository(db, clock.NowFunc(now)),
		metrics: esmetrics.New(es, cache),
		now:     now,
	}
}

func (m *QueueMetrics) LogQueueMetrics(ctx context.Context, company, queueID string) error {
	if m == nil || m.queues == nil || m.metrics == nil {
		return nil
	}
	queue, err := m.queues.Get(ctx, company, queueID, queuedb.GetOptions{})
	if err != nil || queue == nil {
		return err
	}
	return m.metrics.Record(ctx, company, []queuedb.Queue{*queue}, m.now())
}
