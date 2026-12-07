//go:build dev

package devfixtures

import (
	"net/http"
	"strings"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	EnvVar          = "AGENTMARK_WEB_FIXTURES"
	middlewareName  = "web.dev_fixtures"
	fixturePriority = -9000
)

type fixture struct {
	method  string
	pattern string
	handle  func(e *core.RequestEvent) error
}

func table() []fixture {
	return []fixture{
		{http.MethodGet, "/api/am/admin/tasks", listTasks},
		{http.MethodPatch, "/api/am/admin/tasks/{id}", patchTask},
		{http.MethodGet, "/api/am/admin/submissions", listSubmissions},
		{http.MethodGet, "/api/am/admin/submissions/{id}", submissionDetail},
		{http.MethodPost, "/api/am/admin/results/{id}/regrade", regrade},
		{http.MethodPost, "/api/am/admin/results/{id}/rejudge", rejudge},
		{http.MethodPut, "/api/am/admin/results/{id}/override", putOverride},
		{http.MethodDelete, "/api/am/admin/results/{id}/override", deleteOverride},
	}
}

func Enable() {
	routes.Use(routes.Middleware{Name: middlewareName, Priority: fixturePriority, Handle: serveFixture})
}

func Disable() {
	routes.Unuse(middlewareName)
}

func serveFixture(e *core.RequestEvent) error {
	path := e.Request.URL.Path
	if !strings.HasPrefix(path, "/api/am/admin/") {
		return e.Next()
	}
	for _, f := range table() {
		if f.method != e.Request.Method || !matches(f.pattern, path) {
			continue
		}
		if _, real := routes.Lookup(f.method, f.pattern); real {
			return e.Next()
		}
		bindPathValues(e.Request, f.pattern, path)
		return routes.Guarded(routes.Route{Audience: routes.Admin, Method: f.method, Path: f.pattern, Handle: f.handle})(e)
	}
	return e.Next()
}

func matches(pattern, path string) bool {
	want := strings.Split(strings.Trim(pattern, "/"), "/")
	got := strings.Split(strings.Trim(path, "/"), "/")
	if len(want) != len(got) {
		return false
	}
	for i, segment := range want {
		if strings.HasPrefix(segment, "{") {
			if got[i] == "" {
				return false
			}
			continue
		}
		if segment != got[i] {
			return false
		}
	}
	return true
}

func bindPathValues(r *http.Request, pattern, path string) {
	want := strings.Split(strings.Trim(pattern, "/"), "/")
	got := strings.Split(strings.Trim(path, "/"), "/")
	for i, segment := range want {
		if strings.HasPrefix(segment, "{") {
			r.SetPathValue(strings.Trim(segment, "{}"), got[i])
		}
	}
}
