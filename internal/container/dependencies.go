package container

import (
	"log/slog"
	"time"

	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/model"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Dependencies holds the shared clients that the composition root hands to the infrastructure adapters.
type Dependencies struct {
	Config         config.Config
	Logger         *slog.Logger
	Mongo          *mongo.Client
	AuthMongo      *mongo.Client
	Backend        *mongo.Database
	Auth           *mongo.Database
	Redis          *redis.Client
	WorkersRedis   *redis.Client
	Elastic        *elasticsearch.Client
	WorkersElastic *elasticsearch.Client
	Authenticator  model.Authenticator
	Now            func() time.Time
}
