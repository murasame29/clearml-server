package queue

import (
	"context"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
)

// MetricsInput is a validated queues.get_queue_metrics request.
type MetricsInput struct {
	QueueIDs   []string
	From, To   float64
	Interval   int
	Refresh    bool
	HiddenTags []string
}

// MetricsPoint is one histogram sample.
type MetricsPoint struct {
	Date           int64
	AvgWaitingTime float64
	QueueLength    int
}

// MetricsSeries holds the samples of one queue (or "total").
type MetricsSeries struct {
	Queue  string
	Points []MetricsPoint
}

func (s *Service) metricsBeforeFrom() float64 {
	if s.MetricsBeforeFrom > 0 {
		return float64(s.MetricsBeforeFrom)
	}
	return defaultMetricsBeforeFrom
}

func (s *Service) GetQueueMetrics(ctx context.Context, company string, in MetricsInput) ([]MetricsSeries, error) {
	ids, err := s.Queues.ListIDs(ctx, company, in.QueueIDs, in.HiddenTags)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []MetricsSeries{}, nil
	}
	perQueue := len(in.QueueIDs) > 0

	if in.Refresh {
		queues, err := s.Queues.ListByIDs(ctx, company, ids)
		if err != nil {
			return nil, err
		}
		if err := s.Metrics.Record(ctx, company, queues, s.now()); err != nil {
			return nil, err
		}
	}
	if in.From >= in.To {
		return nil, domain.ErrFieldsValue("from_date must be less than to_date")
	}

	buckets, err := s.Metrics.Query(ctx, domain.MetricsQuery{
		Company:  company,
		From:     in.From - s.metricsBeforeFrom(),
		To:       in.To,
		Interval: in.Interval,
		QueueIDs: ids,
	})
	if err != nil {
		return nil, err
	}
	if buckets == nil {
		return []MetricsSeries{}, nil
	}
	chartStart := (in.From - float64(in.Interval)) * 1000
	if perQueue {
		return histogramPerQueue(buckets, chartStart), nil
	}
	return averageHistogram(buckets, chartStart), nil
}

func histogramPerQueue(buckets []domain.DateBucket, chartStart float64) []MetricsSeries {
	var order []string
	byQueue := map[string][]MetricsPoint{}
	for _, b := range buckets {
		if chartStart != 0 && float64(b.Timestamp) < chartStart {
			continue
		}
		for _, m := range b.Queues {
			if _, ok := byQueue[m.Queue]; !ok {
				order = append(order, m.Queue)
			}
			byQueue[m.Queue] = append(byQueue[m.Queue], MetricsPoint{Date: b.Timestamp, AvgWaitingTime: m.AvgWaitingTime, QueueLength: m.QueueLength})
		}
	}
	out := make([]MetricsSeries, 0, len(order))
	for _, q := range order {
		out = append(out, MetricsSeries{Queue: q, Points: byQueue[q]})
	}
	return out
}

// averageHistogram weights waiting times by queue length, carrying forward queues missing from a bucket.
func averageHistogram(buckets []domain.DateBucket, chartStart float64) []MetricsSeries {
	points := []MetricsPoint{}
	last := map[string]domain.QueueMetric{}
	var lastOrder []string
	for _, b := range buckets {
		current := map[string]bool{}
		merged := make([]domain.QueueMetric, 0, len(b.Queues)+len(lastOrder))
		for _, m := range b.Queues {
			current[m.Queue] = true
			merged = append(merged, m)
		}
		for _, q := range lastOrder {
			if !current[q] {
				merged = append(merged, last[q])
			}
		}
		for _, m := range b.Queues {
			if _, ok := last[m.Queue]; !ok {
				lastOrder = append(lastOrder, m.Queue)
			}
			last[m.Queue] = m
		}
		if chartStart != 0 && float64(b.Timestamp) < chartStart {
			continue
		}
		total := 0
		for _, m := range merged {
			total += m.QueueLength
		}
		avg := 0.0
		if total > 0 {
			for _, m := range merged {
				avg += m.AvgWaitingTime * float64(m.QueueLength) / float64(total)
			}
		}
		points = append(points, MetricsPoint{Date: b.Timestamp, AvgWaitingTime: avg, QueueLength: total})
	}
	return []MetricsSeries{{Queue: "total", Points: points}}
}
