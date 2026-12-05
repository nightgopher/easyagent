package mode

import (
	"log/slog"

	"github.com/nightgopher/easyagent/internal/app"
	"github.com/nightgopher/easyagent/internal/server"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/slashcmd"
)

// ServeMode handles the HTTP server mode.
// It uses App to support multi-session routing.
type ServeMode struct {
	app       *app.App
	slashCmds *slashcmd.Registry
}

// NewServeMode creates a new serve mode.
func NewServeMode(application *app.App, slashCmds *slashcmd.Registry) *ServeMode {
	return &ServeMode{
		app:       application,
		slashCmds: slashCmds,
	}
}

// Run starts the HTTP server. alsoListen holds additional best-effort
// listen addresses; the server keeps serving listenAddr when they are unavailable.
func (m *ServeMode) Run(listenAddr string, alsoListen ...string) error {
	srv := server.New(m.app, m.slashCmds)
	srv.SetVersion(Version)
	// Enable API key auth if configured
	if m.app.Config().APIKey != "" {
		srv.SetAPIKey(m.app.Config().APIKey)
		slog.Info("auth: API key enabled")
	} else if config.Env("EA_ALLOW_NO_AUTH") == "1" {
		slog.Warn("auth: open access mode (EA_ALLOW_NO_AUTH=1) — all requests allowed; never expose this port")
	} else {
		slog.Info("auth: default posture — loopback requests allowed, remote requests require EA_API_KEY")
	}
	return srv.ListenAndServe(listenAddr, alsoListen...)
}

// Version is set by main via SetVersion.
var Version = "dev"

// SetVersion sets the build version.
func SetVersion(v string) {
	Version = v
}
