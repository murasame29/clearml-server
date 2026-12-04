// Package webserver holds the Web UI server settings.
package webserver

import "github.com/clearml/clearml-server/internal/config"

// Settings is the effective webserver configuration.
type Settings struct {
	ListenAddress string
	StaticRoot    string
	WidgetsRoot   string
}

func LoadSettings(cfg config.Config) Settings {
	return Settings{
		ListenAddress: cfg.Webserver.ListenAddress,
		StaticRoot:    cfg.Webserver.StaticRoot,
		WidgetsRoot:   cfg.Webserver.WidgetsRoot,
	}
}
