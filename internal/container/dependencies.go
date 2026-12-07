package container

import (
	"log/slog"
	"time"

	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/memcache"
	"github.com/clearml/clearml-server/internal/model"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Dependencies holds the shared clients that the composition root hands to the infrastructure adapters.
type Dependencies struct {
	Config    config.Config
	Logger    *slog.Logger
	Mongo     *mongo.Client
	AuthMongo *mongo.Client
	Backend   *mongo.Database
	Auth      *mongo.Database
	// Cache is the per-process cache of tags and parameter values.
	Cache         *memcache.Cache
	Elastic       *elasticsearch.Client
	Authenticator model.Authenticator
	// Identity is nil unless SSO or SCIM is enabled.
	Identity *IdentityStack
	// Access holds the RBAC policy; it is nil only in tests that build Dependencies by hand.
	Access *AccessStack
	Now    func() time.Time
}
