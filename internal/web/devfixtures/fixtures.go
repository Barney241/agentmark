//go:build dev

package devfixtures

import (
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	EnvVar          = "AGENTMARK_WEB_FIXTURES"
	cookieName      = "am_admin"
	fixtureActor    = "Organizer"
	middlewareName  = "web.dev_fixtures"
	guardHookName   = "web.dev_fixtures_guard"
	fixturePriority = -9000
)

type fixture struct {
	method  string
	pattern string
	handle  func(e *core.RequestEvent) error
}

func table() []fixture {
	return []fixture{
		{http.MethodPost, "/api/am/admin/login", login},
		{http.MethodPost, "/api/am/admin/logout", logout},
		{http.MethodGet, "/api/am/admin/me", me},
		{http.MethodGet, "/api/am/admin/sessions", listSessions},
		{http.MethodPost, "/api/am/admin/sessions", createSession},
		{http.MethodGet, "/api/am/admin/sessions/{id}", getSession},
		{http.MethodPatch, "/api/am/admin/sessions/{id}", patchSession},
		{http.MethodPost, "/api/am/admin/sessions/{id}/open", sessionStatus("open")},
		{http.MethodPost, "/api/am/admin/sessions/{id}/stop", sessionStatus("stopped")},
		{http.MethodPost, "/api/am/admin/sessions/{id}/close", sessionStatus("closed")},
		{http.MethodGet, "/api/am/admin/sessions/{id}/monitor", monitor},
		{http.MethodGet, "/api/am/admin/sessions/{id}/roster", roster},
		{http.MethodPost, "/api/am/admin/sessions/{id}/roster", importRoster},
		{http.MethodPost, "/api/am/admin/sessions/{id}/interrupt", interrupt},
		{http.MethodPost, "/api/am/admin/participants/{id}/reset", participantAction},
		{http.MethodPost, "/api/am/admin/participants/{id}/approve-device", participantAction},
		{http.MethodDelete, "/api/am/admin/participants/{id}", deleteParticipant},
		{http.MethodPost, "/api/am/admin/devices/{id}/revoke", revokeDevice},
		{http.MethodGet, "/api/am/admin/tasks", listTasks},
		{http.MethodPatch, "/api/am/admin/tasks/{id}", patchTask},
		{http.MethodGet, "/api/am/admin/submissions", listSubmissions},
		{http.MethodGet, "/api/am/admin/submissions/{id}", submissionDetail},
		{http.MethodPost, "/api/am/admin/results/{id}/regrade", regrade},
		{http.MethodPost, "/api/am/admin/results/{id}/rejudge", rejudge},
		{http.MethodPut, "/api/am/admin/results/{id}/override", putOverride},
		{http.MethodDelete, "/api/am/admin/results/{id}/override", deleteOverride},
		{http.MethodGet, "/api/am/admin/settings", getSettings},
		{http.MethodPatch, "/api/am/admin/settings", patchSettings},
		{http.MethodGet, "/api/am/admin/audit", audit},
	}
}

func Enable() {
	routes.Use(routes.Middleware{Name: middlewareName, Priority: fixturePriority, Handle: serveFixture})
	boot.Register(boot.Hook{Name: guardHookName, Order: 1 << 20, Run: func(core.App) error {
		routes.Guard(routes.Admin, requireFixtureCookie)
		return nil
	}})
}

func Disable() {
	routes.Unuse(middlewareName)
	boot.Unregister(guardHookName)
}

func requireFixtureCookie(e *core.RequestEvent) error {
	if cookie, err := e.Request.Cookie(cookieName); err != nil || cookie.Value == "" {
		return e.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized", "message": "sign in again"})
	}
	e.Set(routes.ActorKey, fixtureActor)
	return nil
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
		if f.pattern != "/api/am/admin/login" {
			if err := requireFixtureCookie(e); err != nil || e.Written() {
				return err
			}
		}
		return f.handle(e)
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

func login(e *core.RequestEvent) error {
	var body struct {
		Secret string `json:"secret"`
		Name   string `json:"name"`
	}
	if err := e.BindBody(&body); err != nil || body.Secret == "" {
		return e.JSON(http.StatusUnauthorized, map[string]string{"error": "bad_secret", "message": "That secret is not right."})
	}
	if body.Secret == "wrong" {
		return e.JSON(http.StatusUnauthorized, map[string]string{"error": "bad_secret", "message": "That secret is not right."})
	}
	e.SetCookie(&http.Cookie{Name: cookieName, Value: "fixture", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	return e.NoContent(http.StatusNoContent)
}

func logout(e *core.RequestEvent) error {
	e.SetCookie(&http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
	return e.NoContent(http.StatusNoContent)
}

func me(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{"actor": fixtureActor, "expires": time.Now().Add(11 * time.Hour).UTC().Format(time.RFC3339)})
}
