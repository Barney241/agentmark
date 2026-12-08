package core

import (
	"net/http"

	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/install"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const releaseDownloadBase = "https://github.com/Barney241/agentmark/releases/download"

type VersionResponse struct {
	Server       string `json:"server"`
	MinCLI       string `json:"min_cli"`
	ReleaseTag   string `json:"release_tag"`
	DownloadBase string `json:"download_base"`
}

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/api/am/version", Handle: version})
}

func version(e *pbcore.RequestEvent) error {
	cfg := config.From(e.App.Store())
	return e.JSON(http.StatusOK, VersionResponse{
		Server:       cfg.Version,
		MinCLI:       MinCLI,
		ReleaseTag:   install.Release(cfg),
		DownloadBase: releaseDownloadBase,
	})
}
