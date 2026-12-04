package eventingest

import (
	"context"
	"errors"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

// ErrNoWritePermission is returned by Repository when an entity is public (read-only).
var ErrNoWritePermission = errors.New("no write permission")

type EntityKind int

const (
	KindTask EntityKind = iota
	KindModel
)

// Entity holds the task or model fields the events service needs.
type Entity struct {
	ID            string
	Company       string
	CompanyOrigin string
	Status        string
	Ready         bool
}

// IndexCompany returns the company that owns the entity's event indices.
func (e Entity) IndexCompany() string {
	if e.Company != "" {
		return e.Company
	}
	return e.CompanyOrigin
}

// StatisticsUpdate is the aggregated per-entity change produced by an add batch.
// LastScalarEvents is keyed by metric hash then variant hash; LastEvents by metric then event type.
type StatisticsUpdate struct {
	EntityID         string
	Now              time.Time
	IterMax          *int64
	LastScalarEvents map[string]map[string]map[string]any
	LastEvents       map[string]map[string]map[string]any
}

// Repository gives access to tasks and models stored in MongoDB.
type Repository interface {
	// AssertExists returns model.ErrNotFound when the entity is missing.
	AssertExists(ctx context.Context, kind EntityKind, companyID, id string, allowPublic bool) (*Entity, error)
	// WritableTask returns model.ErrNotFound or ErrNoWritePermission.
	WritableTask(ctx context.Context, companyID, id string, identity *model.Identity) (*Entity, error)
	// WritableIDs returns the subset of ids that exist and may receive events.
	// The map value of ids is allow_locked.
	WritableIDs(ctx context.Context, kind EntityKind, companyID string, identity *model.Identity, ids map[string]bool) (map[string]struct{}, error)
	// UpdateStatistics reports whether the entity was updated.
	UpdateStatistics(ctx context.Context, kind EntityKind, companyID, userID string, update StatisticsUpdate) (bool, error)
	// SetLastUpdate touches tasks that received no statistics update.
	SetLastUpdate(ctx context.Context, companyID, userID string, taskIDs []string, at time.Time) error
}

type (
	// IndexAction is a single document written to Elasticsearch.
	IndexAction struct {
		Index  string
		ID     string
		Source map[string]any
	}
	// Hit is one search hit.
	Hit struct {
		ID     string
		Source map[string]any
	}
	// SearchResult is a page of search hits.
	SearchResult struct {
		Total    int64
		Hits     []Hit
		ScrollID string
	}
)

// EventStore is the Elasticsearch port.
type EventStore interface {
	IndexExists(ctx context.Context, index string) (bool, error)
	// BulkIndex returns the number of indexed and failed documents.
	BulkIndex(ctx context.Context, actions []IndexAction) (added, failed int, err error)
	// Search runs a query; a non-empty scroll keeps the scroll context alive for that duration.
	Search(ctx context.Context, index string, body map[string]any, scroll string) (*SearchResult, error)
	Scroll(ctx context.Context, scrollID, keepAlive string) (*SearchResult, error)
	// ClearScroll must ignore unknown scroll ids.
	ClearScroll(ctx context.Context, scrollID string) error
	// DeleteByQuery returns the number of deleted documents.
	DeleteByQuery(ctx context.Context, index string, body map[string]any, refresh bool) (int64, error)
}
