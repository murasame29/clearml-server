package fileserver

import (
	"context"
	"log/slog"
	"testing"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
	"github.com/clearml/clearml-server/internal/config"
)

func TestBuildStartsWithUnreachableRedis(t *testing.T) {
	s := app.Settings{Root: t.TempDir(), Auth: app.AuthSettings{Enabled: true}}

	handler, closeFn, err := Build(context.Background(), s, config.Redis{Host: "127.0.0.1", Port: 1}, slog.Default())

	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	defer closeFn()
	if handler == nil {
		t.Fatal("nil handler")
	}
}
