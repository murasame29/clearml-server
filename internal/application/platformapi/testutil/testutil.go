// Package testutil provides helpers for calling registered platform API endpoints in tests.
package testutil

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

var Identity = &model.Identity{UserID: "user-1", CompanyID: "company-1", Role: "user", UserName: "User", CompanyName: "Company"}

// NewRegistry registers endpoints through register and returns the registry.
func NewRegistry(t *testing.T, register func(model.Registry) error) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := register(reg); err != nil {
		t.Fatalf("register endpoints: %v", err)
	}
	return reg
}

// Call invokes the endpoint resolved for the requested version.
func Call(t *testing.T, reg model.Registry, name string, version model.Version, req *model.Request) *model.Response {
	t.Helper()
	endpoint, ok := reg.Resolve(name, version)
	if !ok {
		t.Fatalf("endpoint %s not found for version %s", name, version)
	}
	if req == nil {
		req = &model.Request{}
	}
	if req.Headers == nil {
		req.Headers = http.Header{}
	}
	if req.Data == nil {
		req.Data = map[string]any{}
	}
	if req.Identity == nil && endpoint.Authorize {
		req.Identity = Identity
	}
	req.EndpointName = name
	resp := endpoint.Handler(context.Background(), req)
	if resp == nil {
		t.Fatalf("endpoint %s returned nil response", name)
	}
	return resp
}

// Data converts the response data to a generic JSON value.
func Data(t *testing.T, resp *model.Response) map[string]any {
	t.Helper()
	raw, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatalf("marshal response data: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal response data %s: %v", raw, err)
	}
	return out
}

// Latest is a version high enough to resolve every endpoint version.
var Latest = model.Version{Major: 2, Minor: 99}
