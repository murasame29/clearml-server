// Package eventmetric reads the task and model documents used by the event metric queries.
package eventmetric

import (
	"context"
	"errors"
	"fmt"

	eventapp "github.com/clearml/clearml-server/internal/application/eventmetric"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var errNoMongo = errors.New("mongo client is not configured")

// mongoEntities reads tasks and models from the backend database.
type mongoEntities struct{ db *mongo.Database }

// NewEntities returns the entity repository over the backend database (nil db fails at call time).
func NewEntities(db *mongo.Database) eventapp.EntityRepository { return mongoEntities{db: db} }

func (m mongoEntities) collection(modelEvents bool) (*mongo.Collection, error) {
	if m.db == nil {
		return nil, errNoMongo
	}
	name := "task"
	if modelEvents {
		name = "model"
	}
	return m.db.Collection(name), nil
}

type entityDoc struct {
	ID            string `bson:"_id"`
	Name          string `bson:"name"`
	Status        string `bson:"status"`
	Company       string `bson:"company"`
	CompanyOrigin string `bson:"company_origin"`
}

func entityFilter(companyID string, ids, denied []string) bson.M {
	filter := bson.M{"_id": bson.M{"$in": ids}, "company": bson.M{"$in": []string{companyID, ""}}}
	if len(denied) == 0 {
		return filter
	}
	return bson.M{"$and": []bson.M{{"_id": bson.M{"$in": ids}}, {"company": bson.M{"$in": []string{companyID, ""}}},
		{"project": bson.M{"$nin": denied}}}}
}

func (m mongoEntities) Find(ctx context.Context, companyID string, ids []string, modelEvents bool, denied []string) ([]eventapp.Entity, error) {
	coll, err := m.collection(modelEvents)
	if err != nil {
		return nil, err
	}
	filter := entityFilter(companyID, ids, denied)
	opts := options.Find().SetProjection(bson.M{"name": 1, "status": 1, "company": 1, "company_origin": 1})
	cursor, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("find entities: %w", err)
	}
	var docs []entityDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("decode entities: %w", err)
	}
	byID := make(map[string]eventapp.Entity, len(docs))
	for _, d := range docs {
		byID[d.ID] = eventapp.Entity{ID: d.ID, Name: d.Name, Status: d.Status, Company: d.Company, CompanyOrigin: d.CompanyOrigin}
	}
	out := make([]eventapp.Entity, 0, len(docs))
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

func (m mongoEntities) XAxisLabels(ctx context.Context, id string, modelEvents bool) (map[eventapp.MetricKey]string, error) {
	coll, err := m.collection(modelEvents)
	if err != nil {
		return nil, err
	}
	var doc lastMetricsDoc
	err = coll.FindOne(ctx, bson.M{"_id": id}, options.FindOne().SetProjection(bson.M{"last_metrics": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return map[eventapp.MetricKey]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read last metrics: %w", err)
	}
	out := map[eventapp.MetricKey]string{}
	for _, variants := range doc.LastMetrics {
		for _, v := range variants {
			if v.XAxisLabel != nil {
				out[eventapp.MetricKey{Metric: v.Metric, Variant: v.Variant}] = *v.XAxisLabel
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

func (m mongoEntities) MetricUpdateTimes(ctx context.Context, taskIDs []string, eventType eventapp.EventType) (map[string]map[string]int64, error) {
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
