package debug

import (
	"context"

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
			for key, value := range req.Data {
				data[key] = value
			}
			return model.OK(data)
		},
	})
}
