package mongoqueue

import (
	"context"
	"fmt"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func entryFilter(op, taskID string) bson.D {
	return bson.D{{Key: "$filter", Value: bson.D{
		{Key: "input", Value: "$entries"},
		{Key: "as", Value: "entry"},
		{Key: "cond", Value: bson.D{{Key: op, Value: bson.A{"$$entry.task", taskID}}}},
	}}}
}

func concat(parts ...any) bson.D {
	return bson.D{{Key: "$concatArrays", Value: bson.A(parts)}}
}

func setEntries(value any) bson.D {
	return bson.D{{Key: "$set", Value: bson.D{{Key: "entries", Value: value}}}}
}

// repositionPipeline builds the aggregation update that moves the task entry.
func repositionPipeline(taskID string, move domain.Move) bson.A {
	without := entryFilter("$ne", taskID)
	entry := entryFilter("$eq", taskID)
	switch move.Kind {
	case domain.MoveFirst:
		return bson.A{setEntries(concat(entry, without))}
	case domain.MoveLast:
		return bson.A{setEntries(concat(without, entry))}
	}
	return bson.A{
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "new_pos", Value: bson.D{{Key: "$add", Value: bson.A{
				bson.D{{Key: "$indexOfArray", Value: bson.A{"$entries.task", taskID}}}, move.Count}}}},
			{Key: "without_entry", Value: without},
			{Key: "task_entry", Value: entry},
		}}},
		setEntries(bson.D{{Key: "$switch", Value: bson.D{
			{Key: "branches", Value: bson.A{
				bson.D{
					{Key: "case", Value: bson.D{{Key: "$lte", Value: bson.A{"$new_pos", 0}}}},
					{Key: "then", Value: concat("$task_entry", "$without_entry")},
				},
				bson.D{
					{Key: "case", Value: bson.D{{Key: "$gte", Value: bson.A{"$new_pos", bson.D{{Key: "$size", Value: "$without_entry"}}}}}},
					{Key: "then", Value: concat("$without_entry", "$task_entry")},
				},
			}},
			{Key: "default", Value: concat(
				bson.D{{Key: "$slice", Value: bson.A{"$without_entry", "$new_pos"}}},
				"$task_entry",
				bson.D{{Key: "$slice", Value: bson.A{"$without_entry", "$new_pos", bson.D{{Key: "$size", Value: "$without_entry"}}}}},
			)},
		}}}),
		bson.D{{Key: "$unset", Value: bson.A{"new_pos", "without_entry", "task_entry"}}},
	}
}

func (r *QueueRepository) Reposition(ctx context.Context, company, id, taskID string, move domain.Move) (bool, error) {
	filter := append(idFilter(company, id), bson.E{Key: "entries.task", Value: taskID})
	res, err := r.queues.UpdateOne(ctx, filter, repositionPipeline(taskID, move))
	if err != nil {
		return false, fmt.Errorf("reposition: update one: %w", err)
	}
	return res.MatchedCount > 0, nil
}
