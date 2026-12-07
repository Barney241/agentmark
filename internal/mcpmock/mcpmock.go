package mcpmock

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	Path            = "/mcp"
	maxRequestBytes = 1 << 20
)

func init() {
	routes.Register(routes.Route{Audience: routes.MCP, Method: http.MethodPost, Path: Path, Handle: handlePost})
	routes.Register(routes.Route{Audience: routes.MCP, Method: http.MethodGet, Path: Path, Handle: methodNotAllowed})
	routes.Register(routes.Route{Audience: routes.MCP, Method: http.MethodDelete, Path: Path, Handle: methodNotAllowed})
	boot.Register(boot.Hook{Name: "mcpmock.guard", Order: 30, Run: func(core.App) error {
		routes.DefaultGuard(routes.MCP, guard)
		return nil
	}})
}

func methodNotAllowed(e *core.RequestEvent) error {
	e.Response.Header().Set("Allow", http.MethodPost)
	return e.JSON(http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed", "message": "this server answers JSON over POST only"})
}
