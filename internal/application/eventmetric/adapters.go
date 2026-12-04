package eventmetric

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	infraes "github.com/clearml/clearml-server/internal/infrastructure/elastic/eventmetric"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const mongoBackendDB = "backend"

var (
	errNoMongo = errors.New("mongo client is not configured")
	errNoRedis = errors.New("redis client is not configured")
)

// elasticAdapter converts the infrastructure store to the EventStore interface.
type elasticAdapter struct{ store *infraes.Store }

func newElasticAdapter(client *elasticsearch.Client) EventStore {
	return elasticAdapter{store: infraes.NewStore(client)}
}

func (a elasticAdapter) IndexExists(ctx context.Context, index string) (bool, error) {
	return a.store.IndexExists(ctx, index)
}

func (a elasticAdapter) Search(ctx context.Context, index string, body map[string]any, opts SearchOptions) (map[string]any, error) {
	return a.store.Search(ctx, index, body, infraes.SearchOptions{Scroll: opts.Scroll, IgnoreMissing: opts.IgnoreMissing})
}

func (a elasticAdapter) Scroll(ctx context.Context, scrollID, keepAlive string) (map[string]any, error) {
	return a.store.Scroll(ctx, scrollID, keepAlive)
}

func (a elasticAdapter) ClearScroll(ctx context.Context, scrollID string) error {
	return a.store.ClearScroll(ctx, scrollID)
}

func (a elasticAdapter) Count(ctx context.Context, index string, body map[string]any) (int64, error) {
	return a.store.Count(ctx, index, body)
}

// mongoEntities reads tasks and models from the backend database.
type mongoEntities struct{ client *mongo.Client }

func newMongoEntities(client *mongo.Client) EntityRepository { return mongoEntities{client: client} }

func (m mongoEntities) collection(modelEvents bool) (*mongo.Collection, error) {
	if m.client == nil {
		return nil, errNoMongo
	}
	name := "task"
	if modelEvents {
		name = "model"
	}
	return m.client.Database(mongoBackendDB).Collection(name), nil
}

type entityDoc struct {
	ID            string `bson:"_id"`
	Name          string `bson:"name"`
	Status        string `bson:"status"`
	Company       string `bson:"company"`
	CompanyOrigin string `bson:"company_origin"`
}

func (m mongoEntities) Find(ctx context.Context, companyID string, ids []string, modelEvents bool) ([]Entity, error) {
	coll, err := m.collection(modelEvents)
	if err != nil {
		return nil, err
	}
	filter := bson.M{"_id": bson.M{"$in": ids}, "company": bson.M{"$in": []string{companyID, ""}}}
	opts := options.Find().SetProjection(bson.M{"name": 1, "status": 1, "company": 1, "company_origin": 1})
	cursor, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("find entities: %w", err)
	}
	var docs []entityDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("decode entities: %w", err)
	}
	byID := make(map[string]Entity, len(docs))
	for _, d := range docs {
		byID[d.ID] = Entity{ID: d.ID, Name: d.Name, Status: d.Status, Company: d.Company, CompanyOrigin: d.CompanyOrigin}
	}
	out := make([]Entity, 0, len(docs))
	for _, id := range ids {
		if e, ok := byID[id]; ok {
			out = append(out, e)
			delete(byID, id)
		}
	}
	return out, nil
}

type lastMetricsDoc struct {
	LastMetrics map[string]map[string]struct {
		Metric     string  `bson:"metric"`
		Variant    string  `bson:"variant"`
		XAxisLabel *string `bson:"x_axis_label"`
	} `bson:"last_metrics"`
}

func (m mongoEntities) XAxisLabels(ctx context.Context, id string, modelEvents bool) (map[MetricKey]string, error) {
	coll, err := m.collection(modelEvents)
	if err != nil {
		return nil, err
	}
	var doc lastMetricsDoc
	err = coll.FindOne(ctx, bson.M{"_id": id}, options.FindOne().SetProjection(bson.M{"last_metrics": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return map[MetricKey]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read last metrics: %w", err)
	}
	out := map[MetricKey]string{}
	for _, variants := range doc.LastMetrics {
		for _, v := range variants {
			if v.XAxisLabel != nil {
				out[MetricKey{Metric: v.Metric, Variant: v.Variant}] = *v.XAxisLabel
			}
		}
	}
	return out, nil
}

type metricStatsDoc struct {
	ID          string `bson:"_id"`
	MetricStats map[string]struct {
		Metric           string `bson:"metric"`
		EventStatsByType map[string]struct {
			LastUpdate int64 `bson:"last_update"`
		} `bson:"event_stats_by_type"`
	} `bson:"metric_stats"`
}

func (m mongoEntities) MetricUpdateTimes(ctx context.Context, taskIDs []string, eventType EventType) (map[string]map[string]int64, error) {
	coll, err := m.collection(false)
	if err != nil {
		return nil, err
	}
	cursor, err := coll.Find(ctx, bson.M{"_id": bson.M{"$in": taskIDs}}, options.Find().SetProjection(bson.M{"metric_stats": 1}))
	if err != nil {
		return nil, fmt.Errorf("read metric stats: %w", err)
	}
	var docs []metricStatsDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("decode metric stats: %w", err)
	}
	out := map[string]map[string]int64{}
	for _, d := range docs {
		times := map[string]int64{}
		for _, stats := range d.MetricStats {
			if st, ok := stats.EventStatsByType[string(eventType)]; ok {
				times[stats.Metric] = st.LastUpdate
			}
		}
		out[d.ID] = times
	}
	return out, nil
}

// redisStates keeps iterator states in Redis.
type redisStates struct{ client *redis.Client }

func newRedisStates(client *redis.Client) StateStore { return redisStates{client: client} }

func (r redisStates) Get(ctx context.Context, key string) (string, bool, error) {
	if r.client == nil {
		return "", false, errNoRedis
	}
	value, err := r.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get state: %w", err)
	}
	return value, true, nil
}

func (r redisStates) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if r.client == nil {
		return errNoRedis
	}
	if err := r.client.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("set state: %w", err)
	}
	return nil
}

func newUUIDHex() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:])
}
