package container

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/model"
)

func TestRegistrations_DoNotConflict(t *testing.T) {
	t.Parallel()

	deps := model.Dependencies{
		Config: config.Config{
			APIServer: config.APIServer{
				MaxVersion:        "2.35",
				SessionCookieName: "clearml_token_basic",
			},
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:    time.Now,
	}
	reg := registry.New()
	for _, provider := range registrationProviders() {
		var registration model.Registration
		switch p := provider.(type) {
		case func() model.Registration:
			registration = p()
		case func(model.Dependencies) model.Registration:
			registration = p(deps)
		case func(model.Registry) model.Registration:
			registration = p(reg)
		default:
			t.Fatalf("unsupported registration provider %T", provider)
		}
		if registration.Register == nil {
			t.Fatalf("nil registration from %T", provider)
		}
		if err := registration.Register(reg, deps); err != nil {
			t.Fatalf("register %T: %v", provider, err)
		}
	}
	if got := len(reg.List()); got < 100 {
		t.Fatalf("registered endpoints = %d, want at least 100", got)
	}
}
