package install

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/scripts"
)

const (
	Path          = "/install.sh"
	ContentType   = "text/x-shellscript"
	LatestRelease = "latest"
	urlMarker     = "__AGENTMARK_URL__"
	releaseMarker = "__AGENTMARK_RELEASE__"
)

var (
	shellSafeURL = regexp.MustCompile(`^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~/-]*)?$`)
	releaseTag   = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)
	localBuild   = regexp.MustCompile(`(?i)snapshot|dirty`)
)

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: Path, Handle: serve})
}

func serve(e *pbcore.RequestEvent) error {
	script, err := Render(config.From(e.App.Store()))
	if err != nil {
		e.App.Logger().Error("install.sh unavailable", "error", err)
		return e.String(http.StatusInternalServerError, "install.sh is unavailable: "+err.Error()+"\n")
	}
	e.Response.Header().Set("Content-Type", ContentType)
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.String(http.StatusOK, script)
}

func Render(cfg config.Config) (string, error) {
	serverURL := strings.TrimRight(cfg.PublicURL, "/")
	if !shellSafeURL.MatchString(serverURL) {
		return "", fmt.Errorf("AGENTMARK_PUBLIC_URL %q must be an http(s) URL of letters, digits and . - _ ~ / : only", cfg.PublicURL)
	}
	return strings.NewReplacer(urlMarker, serverURL, releaseMarker, Release(cfg)).Replace(scripts.InstallTemplate), nil
}

func Release(cfg config.Config) string {
	if tag := strings.TrimSpace(cfg.ReleaseTag); releaseTag.MatchString(tag) {
		return withV(tag)
	}
	if version := strings.TrimSpace(cfg.Version); releaseTag.MatchString(version) && !localBuild.MatchString(version) {
		return withV(version)
	}
	return LatestRelease
}

func withV(tag string) string { return "v" + strings.TrimPrefix(tag, "v") }
