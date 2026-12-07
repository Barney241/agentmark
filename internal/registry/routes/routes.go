package routes

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/Barney241/agentmark/internal/registry"
)

type Audience string

const (
	Public      Audience = "public"
	Participant Audience = "participant"
	Admin       Audience = "admin"
	MCP         Audience = "mcp"
)

type Handler func(*core.RequestEvent) error

type Route struct {
	Audience Audience
	Method   string
	Path     string
	Handle   Handler
}

func (r Route) key() string { return r.Method + " " + r.Path }

type Middleware struct {
	Name     string
	Priority int
	Handle   func(*core.RequestEvent) error
}

var (
	middlewares = registry.New[Middleware]("route middleware")
	table       = registry.New[Route]("route")
	guards      = registry.New[Handler]("route guard")
	limiters    = registry.New[Handler]("route limiter")
)

const (
	ActorKey        = "agentmark.actor"
	AdminSessionKey = "agentmark.admin_session"
)

func Register(route Route) { table.Register(route.key(), route) }

func Use(middleware Middleware) { middlewares.Register(middleware.Name, middleware) }

func Unuse(name string) { middlewares.Unregister(name) }

func Guard(audience Audience, guard Handler) { guards.Replace(string(audience), guard) }

func DefaultGuard(audience Audience, guard Handler) {
	if _, set := guards.Get(string(audience)); !set {
		guards.Replace(string(audience), guard)
	}
}

func All() []Route {
	keys := table.Keys()
	all := make([]Route, 0, len(keys))
	for _, key := range keys {
		route, _ := table.Get(key)
		all = append(all, route)
	}
	return all
}

func Lookup(method, path string) (Route, bool) { return table.Get(method + " " + path) }

func Unregister(method, path string) { table.Unregister(method + " " + path) }

func ClearGuard(audience Audience) { guards.Unregister(string(audience)) }

func Limit(audience Audience, limiter Handler) { limiters.Replace(string(audience), limiter) }

func ClearLimit(audience Audience) { limiters.Unregister(string(audience)) }

func Mount(r *router.Router[*core.RequestEvent]) {
	for _, name := range middlewares.Keys() {
		middleware, _ := middlewares.Get(name)
		r.Bind(&hook.Handler[*core.RequestEvent]{Id: middleware.Name, Priority: middleware.Priority, Func: middleware.Handle})
	}
	for _, route := range All() {
		r.Route(route.Method, route.Path, Guarded(route))
	}
}

func Guarded(route Route) func(*core.RequestEvent) error {
	if route.Audience == Public {
		return route.Handle
	}
	return func(e *core.RequestEvent) error {
		if limiter, limited := limiters.Get(string(route.Audience)); limited {
			if err := limiter(e); err != nil || e.Written() {
				return err
			}
		}
		guard, ok := guards.Get(string(route.Audience))
		if !ok {
			return e.JSON(http.StatusNotImplemented, map[string]string{
				"error":   "not_implemented",
				"message": string(route.Audience) + " authentication is not implemented yet",
			})
		}
		if err := guard(e); err != nil {
			return err
		}
		if e.Written() {
			return nil
		}
		return route.Handle(e)
	}
}
