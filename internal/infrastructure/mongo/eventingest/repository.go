package eventingest

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/eventingest"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/model"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Repository struct {
	backend *mongo.Database
	now     clock.NowFunc
}

func NewRepository(backend *mongo.Database, now clock.NowFunc) *Repository {
	return &Repository{backend: backend, now: now}
}

func (r *Repository) collection(kind eventingest.EntityKind) *mongo.Collection {
	if kind == eventingest.KindModel {
		return r.backend.Collection("model")
	}
	return r.backend.Collection("task")
}

func (r *Repository) AssertExists(ctx context.Context, kind eventingest.EntityKind, companyID, id string, allowPublic bool) (*eventingest.Entity, error) {
	filter := bson.D{{Key: "_id", Value: id}}
	if allowPublic {
		filter = append(filter, bson.E{Key: "company", Value: bson.D{{Key: "$in", Value: bson.A{companyID, ""}}}})
	} else {
		filter = append(filter, bson.E{Key: "company", Value: companyID})
	}
	var doc struct {
		ID            string `bson:"_id"`
		Company       string `bson:"company"`
		CompanyOrigin string `bson:"company_origin"`
		Status        string `bson:"status"`
		Ready         bool   `bson:"ready"`
	}
	projection := options.FindOne().SetProjection(bson.D{
		{Key: "company", Value: 1},
		{Key: "company_origin", Value: 1},
		{Key: "status", Value: 1},
		{Key: "ready", Value: 1},
	})
	if err := r.collection(kind).FindOne(ctx, filter, projection).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("find entity: %w", err)
	}
	doc.ID = id
	return &eventingest.Entity{
		ID:            id,
		Company:       doc.Company,
		CompanyOrigin: doc.CompanyOrigin,
		Status:        doc.Status,
		Ready:         doc.Ready,
	}, nil
}

func (r *Repository) WritableTask(ctx context.Context, companyID, id string, _ *model.Identity) (*eventingest.Entity, error) {
	filter := bson.D{
		{Key: "_id", Value: id},
		{Key: "company", Value: bson.D{{Key: "$in", Value: bson.A{companyID, ""}}}},
	}
	var doc struct {
		Company string `bson:"company"`
		Status  string `bson:"status"`
	}
	if err := r.collection(eventingest.KindTask).FindOne(ctx, filter).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("find writable task: %w", err)
	}
	if doc.Company == "" {
		return nil, eventingest.ErrNoWritePermission
	}
	return &eventingest.Entity{ID: id, Company: doc.Company, Status: doc.Status}, nil
}

func (r *Repository) WritableIDs(ctx context.Context, kind eventingest.EntityKind, companyID string, _ *model.Identity, ids map[string]bool) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	if len(ids) == 0 {
		return result, nil
	}
	groups := map[bool][]string{}
	for id, allowLocked := range ids {
		groups[allowLocked] = append(groups[allowLocked], id)
	}
	for allowLocked, group := range groups {
		filter := bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: group}}}}
		if kind == eventingest.KindModel {
			filter = append(filter, bson.E{Key: "company", Value: companyID})
			if !allowLocked {
				filter = append(filter, bson.E{Key: "ready", Value: bson.D{{Key: "$ne", Value: true}}})
			}
		} else {
			filter = append(filter, bson.E{Key: "company", Value: companyID})
			if !allowLocked {
				filter = append(filter, bson.E{Key: "status", Value: bson.D{{Key: "$nin", Value: bson.A{"publishing", "published"}}}})
			}
		}
		cursor, err := r.collection(kind).Find(ctx, filter, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
		if err != nil {
			return nil, fmt.Errorf("find writable entities: %w", err)
		}
		var docs []struct {
			ID string `bson:"_id"`
		}
		if err := cursor.All(ctx, &docs); err != nil {
			return nil, fmt.Errorf("decode writable entities: %w", err)
		}
		for _, doc := range docs {
			result[doc.ID] = struct{}{}
		}
	}
	return result, nil
}

func (r *Repository) UpdateStatistics(ctx context.Context, kind eventingest.EntityKind, companyID, userID string, update eventingest.StatisticsUpdate) (bool, error) {
	if kind == eventingest.KindModel {
		return r.updateModelStatistics(ctx, companyID, userID, update)
	}
	return r.updateTaskStatistics(ctx, companyID, userID, update)
}

func (r *Repository) updateTaskStatistics(ctx context.Context, companyID, userID string, update eventingest.StatisticsUpdate) (bool, error) {
	now := r.now.Now()
	set := bson.D{
		{Key: "last_update", Value: now},
		{Key: "last_change", Value: now},
		{Key: "last_changed_by", Value: userID},
		{Key: "active_duration", Value: activeDurationExpr(now)},
	}
	if update.IterMax != nil {
		set = append(set, bson.E{Key: "last_iteration", Value: maxExpr("$last_iteration", *update.IterMax)})
	}
	if len(update.LastEvents) > 0 {
		set = append(set, bson.E{Key: "metric_stats", Value: bson.D{{Key: "$literal", Value: metricStats(update.LastEvents)}}})
	}
	set = append(set, metricSet(update.LastScalarEvents)...)
	if metrics := uniqueMetrics(update.LastScalarEvents); len(metrics) > 0 {
		set = append(set, bson.E{Key: "unique_metrics", Value: bson.D{{Key: "$setUnion", Value: bson.A{
			bson.D{{Key: "$ifNull", Value: bson.A{"$unique_metrics", bson.A{}}}},
			metrics,
		}}}})
	}
	filter := bson.D{{Key: "_id", Value: update.EntityID}, {Key: "company", Value: companyID}}
	result, err := r.collection(eventingest.KindTask).UpdateOne(ctx, filter, mongo.Pipeline{bson.D{{Key: "$set", Value: set}}})
	if err != nil {
		return false, fmt.Errorf("update task statistics: %w", err)
	}
	return result.MatchedCount > 0, nil
}

func (r *Repository) updateModelStatistics(ctx context.Context, companyID, userID string, update eventingest.StatisticsUpdate) (bool, error) {
	now := r.now.Now()
	set := bson.D{
		{Key: "last_update", Value: now},
		{Key: "last_change", Value: now},
		{Key: "last_changed_by", Value: userID},
	}
	if update.IterMax != nil {
		set = append(set, bson.E{Key: "last_iteration", Value: maxExpr("$last_iteration", *update.IterMax)})
	}
	set = append(set, metricSet(update.LastScalarEvents)...)
	if metrics := uniqueMetrics(update.LastScalarEvents); len(metrics) > 0 {
		set = append(set, bson.E{Key: "unique_metrics", Value: bson.D{{Key: "$setUnion", Value: bson.A{
			bson.D{{Key: "$ifNull", Value: bson.A{"$unique_metrics", bson.A{}}}},
			metrics,
		}}}})
	}
	filter := bson.D{{Key: "_id", Value: update.EntityID}, {Key: "company", Value: companyID}}
	result, err := r.collection(eventingest.KindModel).UpdateOne(ctx, filter, mongo.Pipeline{bson.D{{Key: "$set", Value: set}}})
	if err != nil {
		return false, fmt.Errorf("update model statistics: %w", err)
	}
	return result.MatchedCount > 0, nil
}

func (r *Repository) SetLastUpdate(ctx context.Context, companyID, userID string, taskIDs []string) error {
	if len(taskIDs) == 0 {
		return nil
	}
	at := r.now.Now()
	filter := bson.D{
		{Key: "_id", Value: bson.D{{Key: "$in", Value: taskIDs}}},
		{Key: "company", Value: companyID},
	}
	set := bson.D{
		{Key: "last_update", Value: at},
		{Key: "last_change", Value: at},
		{Key: "last_changed_by", Value: userID},
		{Key: "active_duration", Value: activeDurationExpr(at)},
	}
	if _, err := r.collection(eventingest.KindTask).UpdateMany(ctx, filter, mongo.Pipeline{bson.D{{Key: "$set", Value: set}}}); err != nil {
		return fmt.Errorf("set task last update: %w", err)
	}
	return nil
}

func activeDurationExpr(now time.Time) bson.D {
	running := bson.D{{Key: "$and", Value: bson.A{
		bson.D{{Key: "$eq", Value: bson.A{"$status", "in_progress"}}},
		bson.D{{Key: "$ne", Value: bson.A{"$started", nil}}},
	}}}
	seconds := bson.D{{Key: "$divide", Value: bson.A{
		bson.D{{Key: "$subtract", Value: bson.A{now, "$started"}}},
		1000,
	}}}
	active := bson.D{{Key: "$trunc", Value: bson.A{seconds, 0}}}
	return bson.D{{Key: "$cond", Value: bson.A{running, active, "$active_duration"}}}
}

func maxExpr(field string, value int64) bson.D {
	return bson.D{{Key: "$cond", Value: bson.A{
		bson.D{{Key: "$gt", Value: bson.A{bson.D{{Key: "$ifNull", Value: bson.A{field, 0}}}, value}}},
		field,
		value,
	}}}
}

func metricSet(scalars map[string]map[string]map[string]any) bson.D {
	var set bson.D
	for metricHash, variants := range scalars {
		for variantHash, data := range variants {
			path := "last_metrics." + metricHash + "." + variantHash
			for _, key := range []string{"metric", "variant", "value", "x_axis_label"} {
				if value, ok := data[key]; ok {
					set = append(set, bson.E{Key: path + "." + key, Value: value})
				}
			}
			for _, item := range []struct {
				key     string
				iterKey string
				prefix  string
				op      string
			}{
				{key: "min_value", iterKey: "min_value_iter", prefix: "min", op: "$gt"},
				{key: "max_value", iterKey: "max_value_iter", prefix: "max", op: "$lt"},
				{key: "first_value", iterKey: "first_value_iter", prefix: "first"},
			} {
				value, ok := data[item.key]
				if !ok {
					continue
				}
				iter := data[item.iterKey]
				valueField := path + "." + item.prefix + "_value"
				iterField := path + "." + item.prefix + "_value_iteration"
				condition := metricCondition(valueField, item.op, value)
				set = append(set,
					bson.E{Key: valueField, Value: bson.D{{Key: "$cond", Value: bson.A{condition, value, "$" + valueField}}}},
					bson.E{Key: iterField, Value: bson.D{{Key: "$cond", Value: bson.A{condition, iter, "$" + iterField}}}},
				)
			}
			count, hasCount := data["count"]
			total, hasTotal := data["total"]
			if hasCount && hasTotal {
				meanField := path + ".mean_value"
				countField := path + ".count"
				set = append(set,
					bson.E{Key: meanField, Value: meanExpr(meanField, countField, total, count)},
					bson.E{Key: countField, Value: bson.D{{Key: "$add", Value: bson.A{
						bson.D{{Key: "$ifNull", Value: bson.A{"$" + countField, 0}}},
						count,
					}}}},
				)
			}
		}
	}
	return set
}

func metricCondition(valueField, op string, value any) bson.D {
	exists := bson.D{{Key: "$lte", Value: bson.A{"$" + valueField, nil}}}
	if op == "" {
		return exists
	}
	return bson.D{{Key: "$or", Value: bson.A{
		exists,
		bson.D{{Key: op, Value: bson.A{"$" + valueField, value}}},
	}}}
}

func meanExpr(meanField, countField string, total, count any) bson.D {
	oldMean := bson.D{{Key: "$ifNull", Value: bson.A{"$" + meanField, 0}}}
	oldCount := bson.D{{Key: "$ifNull", Value: bson.A{"$" + countField, 0}}}
	return bson.D{{Key: "$round", Value: bson.A{
		bson.D{{Key: "$divide", Value: bson.A{
			bson.D{{Key: "$add", Value: bson.A{
				bson.D{{Key: "$multiply", Value: bson.A{oldMean, oldCount}}},
				total,
			}}},
			bson.D{{Key: "$add", Value: bson.A{oldCount, count}}},
		}}},
		2,
	}}}
}

func metricStats(events map[string]map[string]map[string]any) bson.M {
	result := bson.M{}
	for metric, byType := range events {
		stats := bson.M{}
		for eventType, event := range byType {
			stats[eventType] = bson.M{"last_update": event["timestamp"]}
		}
		result[hashField(metric)] = bson.M{
			"metric":              metric,
			"event_stats_by_type": stats,
		}
	}
	return result
}

func uniqueMetrics(scalars map[string]map[string]map[string]any) []string {
	seen := map[string]struct{}{}
	var result []string
	for _, variants := range scalars {
		for _, data := range variants {
			metric, _ := data["metric"].(string)
			variant, _ := data["variant"].(string)
			if metric == "" && variant == "" {
				continue
			}
			name := metric + "/" + variant
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			result = append(result, name)
		}
	}
	return result
}

func hashField(value string) string {
	sum := md5.Sum([]byte(strings.TrimSpace(value)))
	return hex.EncodeToString(sum[:])
}
