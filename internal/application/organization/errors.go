// Package organization implements the organization.* API endpoints.
package organization

import (
	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

// ErrorResponse converts an error into a ClearML error response.
func ErrorResponse(err error) *model.Response {
	if apiErr, ok := apierr.As(err); ok {
		return apiErr.Response()
	}
	return model.Error(500, 0, "general server error ("+err.Error()+")", nil)
}
