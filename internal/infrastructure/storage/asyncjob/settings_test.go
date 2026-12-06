package asyncjob

import (
	"context"
	"errors"
	"testing"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

type failingStorageRepo struct{ port.StorageRepository }

var errRepoDown = errors.New("mongo down")

func (failingStorageRepo) Get(context.Context, string) (*port.StorageSettings, error) {
	return nil, errRepoDown
}

func TestLoadCompanySettingsPropagatesRepoError(t *testing.T) {
	_, err := LoadCompanySettings(context.Background(), failingStorageRepo{}, "c1")
	if !errors.Is(err, errRepoDown) {
		t.Fatalf("err = %v, want wrapped repo error", err)
	}
}
