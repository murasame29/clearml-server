package auth

import (
	"fmt"

	"github.com/caarlos0/env/v11"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/securepolicy"
)

// LoadSettings reads Settings from the process environment.
func LoadSettings() (contract.Settings, error) {
	var s contract.Settings
	if err := env.Parse(&s); err != nil {
		return contract.Settings{}, fmt.Errorf("parse auth settings: %w", err)
	}
	if err := securepolicy.CheckSecret("CLEARML__secure__auth__token_secret", s.TokenSecret); err != nil {
		return contract.Settings{}, err
	}
	return s, nil
}
