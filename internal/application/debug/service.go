package debug

import (
	"context"
	"maps"

	"github.com/clearml/clearml-server/internal/model"
)

func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

func Register(registry model.Registry, _ model.Dependencies) error {
	return registry.Register(model.Endpoint{
		Name:       "debug.ping",
		MinVersion: model.Version{Major: 1},
		Authorize:  false,
		Handler: func(_ context.Context, req *model.Request) *model.Response {
			data := map[string]any{"msg": "ClearML server"}
			maps.Copy(data, req.Data)
			return model.OK(data)
		},
	})
}
