package queue

import (
	"net/url"
	"strings"

	"github.com/clearml/clearml-server/internal/application/queue/esmetrics"
	mongoqueue "github.com/clearml/clearml-server/internal/infrastructure/mongo/queue"
	redisqueue "github.com/clearml/clearml-server/internal/infrastructure/redis/queue"
	"github.com/clearml/clearml-server/internal/model"
)

const defaultDatabase = "backend"

func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// Register wires the adapters available in deps and registers every queues.* endpoint.
// Missing clients leave the matching repository nil; handlers then fail at call time.
func Register(registry model.Registry, deps model.Dependencies) error {
	svc := NewService(deps)
	for _, ep := range svc.Endpoints() {
		if err := registry.Register(ep); err != nil {
			return err
		}
	}
	return nil
}

// NewService builds a Service from the shared dependencies.
func NewService(deps model.Dependencies) *Service {
	svc := &Service{Now: deps.Now, Logger: deps.Logger}
	if deps.Mongo != nil {
		db := deps.Mongo.Database(databaseName(deps.Config.Mongo.BackendURI))
		svc.Queues = mongoqueue.NewQueueRepository(db)
		svc.Tasks = mongoqueue.NewTaskRepository(db)
	}
	if deps.WorkersRedis != nil {
		svc.Workers = redisqueue.NewWorkerRepository(deps.WorkersRedis)
	}
	if deps.Redis != nil {
		svc.Scroll = redisqueue.NewScrollStore(deps.Redis)
		if deps.WorkersElastic != nil {
			svc.Metrics = esmetrics.New(deps.WorkersElastic, redisqueue.NewMetricsCache(deps.Redis))
		}
	}
	return svc
}

func databaseName(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return defaultDatabase
	}
	if name := strings.Trim(u.Path, "/"); name != "" {
		return name
	}
	return defaultDatabase
}
