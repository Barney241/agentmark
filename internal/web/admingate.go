package web

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/routes"
)

type guardProbe struct {
	header http.Header
	status int
}

func (p *guardProbe) Header() http.Header { return p.header }

func (p *guardProbe) Write(body []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return len(body), nil
}

func (p *guardProbe) WriteHeader(status int) {
	if p.status == 0 {
		p.status = status
	}
}

func (p *guardProbe) Written() bool { return p.status != 0 }

func (p *guardProbe) Status() int { return p.status }

func adminGuardStatus(e *core.RequestEvent) int {
	response := e.Response
	defer func() { e.Response = response }()
	probe := &guardProbe{header: http.Header{}}
	e.Response = probe
	admitted := false
	admit := func(*core.RequestEvent) error {
		admitted = true
		return nil
	}
	err := routes.Guarded(routes.Route{Audience: routes.Admin, Method: e.Request.Method, Path: e.Request.URL.Path, Handle: admit})(e)
	switch {
	case err == nil && admitted:
		return http.StatusOK
	case probe.status != 0:
		return probe.status
	}
	return http.StatusUnauthorized
}
