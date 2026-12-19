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
	t.Setenv("CLEARML__secure__auth__token_secret", "0123456789abcdef0123456789abcdef")

	deps := Dependencies{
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
		case func(Dependencies) model.Registration:
			registration = p(deps)
		case func(model.Registry, Dependencies) model.Registration:
			registration = p(reg, deps)
		case func(model.Registry) model.Registration:
			registration = p(reg)
		default:
			t.Fatalf("unsupported registration provider %T", provider)
		}
		if registration.Register == nil {
			t.Fatalf("nil registration from %T", provider)
		}
		if err := registration.Register(reg); err != nil {
			t.Fatalf("register %T: %v", provider, err)
		}
	}
	if got := len(reg.List()); got < 100 {
		t.Fatalf("registered endpoints = %d, want at least 100", got)
	}
}

func TestDBInitLockName_MatchesPython(t *testing.T) {
	// Value produced by AppSequence._get_db_instance_key for these hosts in clearml/server:2.4.0.
	const want = "db_init_208be9f3173c709e24d801df704fe258"
	got := dbInitLockName("mongodb://s2-mongo-go2:27017/backend", "mongodb://s2-mongo-go2:27017/auth")
	if got != want {
		t.Fatalf("lock name = %s, want %s", got, want)
	}
}
