package redisqueue

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// MetricsCache stores the latest metrics document of each queue.
type MetricsCache struct {
	client *redis.Client
}

func NewMetricsCache(client *redis.Client) *MetricsCache {
	return &MetricsCache{client: client}
}

// MetricsDoc is the document logged to Elasticsearch and cached in Redis.
type MetricsDoc struct {
	Timestamp      int64   `json:"timestamp"`
	Queue          string  `json:"queue"`
	AvgWaitingTime float64 `json:"average_waiting_time"`
	QueueLength    int     `json:"queue_length"`
}

// MetricsKey is the Redis key of a queue metrics document.
func MetricsKey(queue string) string { return "queue_metrics_" + queue }

// Set stores the document without expiry, as the reference server does.
func (c *MetricsCache) Set(ctx context.Context, doc MetricsDoc) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("set: marshal: %w", err)
	}
	if err := c.client.Set(ctx, MetricsKey(doc.Queue), data, 0).Err(); err != nil {
		return fmt.Errorf("set: redis set: %w", err)
	}
	return nil
}
