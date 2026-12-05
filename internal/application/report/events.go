package report

import (
	"context"

	"github.com/clearml/clearml-server/internal/application/eventmetric"
)

// ServiceEventsProvider adapts the event metric service to reports.
type ServiceEventsProvider struct {
	Service *eventmetric.Service
}

func (p ServiceEventsProvider) TaskEvents(ctx context.Context, company string, taskIDs []string, request map[string]any) (map[string]any, error) {
	if p.Service == nil {
		return nil, nil
	}
	return p.Service.ReportTaskEvents(ctx, company, taskIDs, request)
}
