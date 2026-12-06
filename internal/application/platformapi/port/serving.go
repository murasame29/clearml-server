package port

import (
	"context"
	"fmt"
)

// ContainerKey returns the Redis key of a serving container entry.
func ContainerKey(company, containerID string) string {
	return fmt.Sprintf("serving_container_%s_%s", company, containerID)
}

type ReferenceItem struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// ServingContainer is the entry stored in Redis (JSON compatible with the Python ServingContainerEntry).
type ServingContainer struct {
	ContainerID        string          `json:"container_id"`
	EndpointName       string          `json:"endpoint_name"`
	EndpointURL        *string         `json:"endpoint_url,omitempty"`
	ModelName          string          `json:"model_name"`
	ModelSource        *string         `json:"model_source,omitempty"`
	ModelVersion       *string         `json:"model_version,omitempty"`
	PreprocessArtifact *string         `json:"preprocess_artifact,omitempty"`
	InputType          *string         `json:"input_type,omitempty"`
	InputSize          *FlexString     `json:"input_size,omitempty"`
	Tags               []string        `json:"tags"`
	SystemTags         []string        `json:"system_tags"`
	Reference          []ReferenceItem `json:"reference"`
	UptimeSec          *int            `json:"uptime_sec,omitempty"`
	RequestsNum        *int            `json:"requests_num,omitempty"`
	RequestsMin        *float64        `json:"requests_min,omitempty"`
	LatencyMs          *int            `json:"latency_ms,omitempty"`
	MachineStats       *MachineStats   `json:"machine_stats,omitempty"`
	Key                string          `json:"key"`
	CompanyID          string          `json:"company_id"`
	IP                 string          `json:"ip,omitempty"`
	RegisterTime       Time            `json:"register_time"`
	RegisterTimeout    int             `json:"register_timeout"`
	LastActivityTime   Time            `json:"last_activity_time"`
}

// ServingStore persists serving container entries (Redis).
type ServingStore interface {
	Get(ctx context.Context, key string) (*ServingContainer, error)
	// Save stamps the timestamps selected by stamp on entry and stores it.
	Save(ctx context.Context, entry *ServingContainer, stamp Stamp) error
	Delete(ctx context.Context, key string) (bool, error)
	// RemoveFromURL drops a container key from the endpoint url index.
	RemoveFromURL(ctx context.Context, companyID string, endpointURL *string, key string) error
	All(ctx context.Context, companyID string) ([]*ServingContainer, error)
	// ForURL returns live entries of an endpoint url (nil url means containers still loading).
	ForURL(ctx context.Context, companyID string, endpointURL *string) ([]*ServingContainer, error)
}

type MetricsHistoryRequest struct {
	FromDate       float64
	ToDate         float64
	Interval       int
	EndpointURL    string
	MetricType     string
	InstanceCharts bool
}

type ServingStatsStore interface {
	LogStats(ctx context.Context, entry *ServingContainer) error
	EndpointMetrics(ctx context.Context, companyID string, req MetricsHistoryRequest) (map[string]any, error)
}
