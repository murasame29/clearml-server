package webserver

import (
	app "github.com/clearml/clearml-server/internal/application/webserver"
	"github.com/clearml/clearml-server/internal/config"
)

// LoadSettings maps the process configuration onto the webserver settings.
func LoadSettings(cfg config.Config) app.Settings {
	return app.Settings{
		ListenAddress: cfg.Webserver.ListenAddress,
		StaticRoot:    cfg.Webserver.StaticRoot,
		WidgetsRoot:   cfg.Webserver.WidgetsRoot,
	}
}
