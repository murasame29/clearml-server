package auth

import (
	"fmt"

	"github.com/caarlos0/env/v11"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
)

type Settings = contract.Settings

// LoadSettings reads Settings from the process environment.
func LoadSettings() (Settings, error) {
	var s Settings
	if err := env.Parse(&s); err != nil {
		return Settings{}, fmt.Errorf("parse auth settings: %w", err)
	}
	return s, nil
}
