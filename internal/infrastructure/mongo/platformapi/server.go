package platformapi

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
)

// ServerRepository reads server level data from the backend and auth databases.
type ServerRepository struct {
	backend *mongo.Database
	auth    *mongo.Database
	now     clock.NowFunc
}

func NewServerRepository(backend, auth *mongo.Database, now clock.NowFunc) *ServerRepository {
	return &ServerRepository{backend: backend, auth: auth, now: now}
}

func (r *ServerRepository) ServerUUID(ctx context.Context) (string, error) {
	var doc struct {
		Value any `bson:"value"`
	}
	err := r.backend.Collection("settings").FindOne(ctx, bson.M{"_id": "server.uuid"}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find server uuid: %w", err)
	}
	if value, ok := doc.Value.(string); ok {
		return value, nil
	}
	return "", nil
}

func (r *ServerRepository) QueueCount(ctx context.Context, companyID string) (int64, error) {
	count, err := r.backend.Collection("queue").CountDocuments(ctx, bson.M{"company": companyID})
	if err != nil {
		return 0, fmt.Errorf("count queues: %w", err)
	}
	return count, nil
}

func (r *ServerRepository) UserCount(ctx context.Context, companyID string) (int64, error) {
	count, err := r.auth.Collection("user").CountDocuments(ctx, bson.M{"company": companyID})
	if err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return count, nil
}

func (r *ServerRepository) ExperimentStats(ctx context.Context, companyID string, workers []string) (map[string]port.ExperimentStats, []string, error) {
	match := bson.M{
		"company":     companyID,
		"started":     bson.M{"$exists": true, "$ne": nil},
		"last_update": bson.M{"$exists": true, "$ne": nil},
		"status":      bson.M{"$nin": bson.A{"created", "queued"}},
	}
	var groupID any
	if len(workers) > 0 {
		match["last_worker"] = bson.M{"$in": workers}
		groupID = "$last_worker"
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$project", Value: bson.M{"last_worker": 1, "last_update": 1, "started": 1, "last_iteration": 1}}},
		{{Key: "$group", Value: bson.M{
			"_id":   groupID,
			"count": bson.M{"$sum": 1},
			"avg_run_time_sec": bson.M{"$avg": bson.M{"$divide": bson.A{
				bson.M{"$subtract": bson.A{"$last_update", "$started"}}, 1000,
			}}},
			"avg_iterations": bson.M{"$avg": "$last_iteration"},
		}}},
		{{Key: "$project", Value: bson.M{
			"count":            1,
			"avg_run_time_sec": bson.M{"$trunc": "$avg_run_time_sec"},
			"avg_iterations":   bson.M{"$trunc": "$avg_iterations"},
		}}},
	}
	cursor, err := r.backend.Collection("task").Aggregate(ctx, pipeline)
	if err != nil {
		return nil, nil, fmt.Errorf("aggregate experiment stats: %w", err)
	}
	var rows []struct {
		ID            *string  `bson:"_id"`
		Count         int64    `bson:"count"`
		AvgRunTimeSec *float64 `bson:"avg_run_time_sec"`
		AvgIterations *float64 `bson:"avg_iterations"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, nil, fmt.Errorf("read experiment stats: %w", err)
	}
	stats := make(map[string]port.ExperimentStats, len(rows))
	order := make([]string, 0, len(rows))
	for _, row := range rows {
		key := ""
		if row.ID != nil {
			key = *row.ID
		}
		stats[key] = port.ExperimentStats{Count: row.Count, AvgRunTimeSec: row.AvgRunTimeSec, AvgIterations: row.AvgIterations}
		order = append(order, key)
	}
	return stats, order, nil
}
func (r *ServerRepository) StatsOption(ctx context.Context, companyID string) (port.StatsOption, error) {
	var doc struct {
		Defaults struct {
			StatsOption struct {
				Enabled        bool       `bson:"enabled"`
				EnabledTime    *time.Time `bson:"enabled_time"`
				EnabledVersion string     `bson:"enabled_version"`
				EnabledUser    string     `bson:"enabled_user"`
			} `bson:"stats_option"`
		} `bson:"defaults"`
	}
	err := r.backend.Collection("company").FindOne(ctx, bson.M{"_id": companyID}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return port.StatsOption{}, nil
	}
	if err != nil {
		return port.StatsOption{}, fmt.Errorf("find company stats option: %w", err)
	}
	return port.StatsOption{
		Enabled:        doc.Defaults.StatsOption.Enabled,
		EnabledTime:    doc.Defaults.StatsOption.EnabledTime,
		EnabledVersion: doc.Defaults.StatsOption.EnabledVersion,
		EnabledUser:    doc.Defaults.StatsOption.EnabledUser,
	}, nil
}

func (r *ServerRepository) SetStatsOption(ctx context.Context, companyID string, option port.StatsOption) (port.StatsOption, error) {
	// Python answers with the unrounded utcnow(); Mongo keeps milliseconds.
	enabledTime := r.now.NowMicro()
	values := bson.M{
		"defaults.stats_option.enabled":         option.Enabled,
		"defaults.stats_option.enabled_version": option.EnabledVersion,
		"defaults.stats_option.enabled_user":    option.EnabledUser,
		"defaults.stats_option.enabled_time":    enabledTime,
	}
	result, err := r.backend.Collection("company").UpdateOne(ctx, bson.M{"_id": companyID}, bson.M{"$set": values})
	if err != nil {
		return port.StatsOption{}, fmt.Errorf("set company stats option: %w", err)
	}
	if result.MatchedCount == 0 {
		return port.StatsOption{}, fmt.Errorf("company %s not found", companyID)
	}
	option.EnabledTime = &enabledTime
	return option, nil
}
