// Package webserver holds the Web UI server settings.
package webserver

// Settings is the effective webserver configuration.
type Settings struct {
	ListenAddress string
	StaticRoot    string
	WidgetsRoot   string
}
