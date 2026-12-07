// Package eventmetric implements the events.* read endpoints (metrics, plots, debug images, scalars).
package eventmetric

import (
	"context"
	"time"
)

// EventType is the Elasticsearch event type used in index names.
type EventType string

const (
	EventTypeScalar EventType = "training_stats_scalar"
	EventTypeVector EventType = "training_stats_vector"
	EventTypeImage  EventType = "training_debug_image"
	EventTypePlot   EventType = "plot"
	EventTypeLog    EventType = "log"
	EventTypeAll    EventType = "*"
)

// SingleScalarIteration is the iteration used for single value scalars.
const SingleScalarIteration int64 = -(1 << 31)

const (
	maxESAggBuckets     = 10000
	emptyScroll         = "FFFF"
	scrollKeepAlive     = "1h"
	defaultScrollIDKey  = "cTN5VEtWEC6QrHvUl0FTx9kNyO0CcCK1p57akxma"
	defaultStateExpire  = 3600 * time.Second
	defaultMaxWorkers   = 4
	defaultMaxMetrics   = 100
	defaultMaxVariants  = 100
	defaultDynamicPct   = 80
	defaultMultiPlots   = 1000
	defaultMaxRawScalar = 200000
	maxHistogramTasks   = 100
)

// SearchOptions tunes a single search call.
type SearchOptions struct {
	Scroll        string
	IgnoreMissing bool
}

// EventStore is the Elasticsearch access used by the endpoints. Responses are generic JSON maps
// (numbers should be decoded as json.Number or float64).
type EventStore interface {
	IndexExists(ctx context.Context, index string) (bool, error)
	Search(ctx context.Context, index string, body map[string]any, opts SearchOptions) (map[string]any, error)
	Scroll(ctx context.Context, scrollID, keepAlive string) (map[string]any, error)
	ClearScroll(ctx context.Context, scrollID string) error
	Count(ctx context.Context, index string, body map[string]any) (int64, error)
	// SearchHistogram runs a metrics > variants > histogramAgg search and returns its buckets typed.
	SearchHistogram(ctx context.Context, index string, body map[string]any, histogramAgg string) ([]MetricHistogram, error)
}

// HistogramBucket is one histogram or date_histogram bucket with its avg_val value.
// Fields hold what the generic decoding would hold (json.Number, string or nil).
type HistogramBucket struct {
	Key         any
	KeyAsString any
	Avg         any
}

// VariantHistogram is a variant bucket with its histogram buckets.
type VariantHistogram struct {
	Key     any
	Buckets []HistogramBucket
}

// MetricHistogram is a metric bucket with its variant buckets.
type MetricHistogram struct {
	Key      any
	Variants []VariantHistogram
}

// Entity is a task or model reduced to the fields needed for event queries.
type Entity struct {
	ID            string
	Name          string
	Status        string
	Company       string
	CompanyOrigin string
}

// IndexCompany returns the company that owns the event indices of the entity.
func (e Entity) IndexCompany() string {
	if e.Company != "" {
		return e.Company
	}
	return e.CompanyOrigin
}

// MetricKey identifies a metric variant pair.
type MetricKey struct {
	Metric  string
	Variant string
}

// EntityRepository reads tasks and models.
type EntityRepository interface {
	// Find returns the visible (own or public) entities with the given ids, in request order.
	// Entities in deniedProjects are treated as missing.
	Find(ctx context.Context, companyID string, ids []string, modelEvents bool, deniedProjects []string) ([]Entity, error)
	// XAxisLabels returns the x_axis_label of last metrics per metric variant.
	XAxisLabels(ctx context.Context, id string, modelEvents bool) (map[MetricKey]string, error)
	// MetricUpdateTimes returns, per task and metric, the last update time of events of the type.
	MetricUpdateTimes(ctx context.Context, taskIDs []string, eventType EventType) (map[string]map[string]int64, error)
}

// StateStore keeps iterator states shared between calls.
type StateStore interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
}

// Settings are the tunable parameters of the event queries.
type Settings struct {
	MaxWorkers          int
	StateExpiration     time.Duration
	DynamicMetricsCount bool
	DynamicCountPercent int
	MaxMetricsCount     int
	MaxVariantsCount    int
	AllowUninitVariants bool
	MaxRawScalarsSize   int
	MultiPlotsBatchSize int
	ScrollIDKey         string
}

// DefaultSettings mirrors the defaults of the Python services.events configuration.
func DefaultSettings() Settings {
	return Settings{
		MaxWorkers:          defaultMaxWorkers,
		StateExpiration:     defaultStateExpire,
		DynamicMetricsCount: true,
		DynamicCountPercent: defaultDynamicPct,
		MaxMetricsCount:     defaultMaxMetrics,
		MaxVariantsCount:    defaultMaxVariants,
		AllowUninitVariants: true,
		MaxRawScalarsSize:   defaultMaxRawScalar,
		MultiPlotsBatchSize: defaultMultiPlots,
		ScrollIDKey:         defaultScrollIDKey,
	}
}

func (s Settings) maxESBuckets() int {
	pct := min(s.DynamicCountPercent, 100)
	return int(float64(maxESAggBuckets) * float64(pct) / 100)
}
