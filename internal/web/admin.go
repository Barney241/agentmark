package web

import (
	"net/http"
	"strings"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	AdminCookie    = "am_admin"
	adminLoginPath = "/admin/login"
)

type adminPage struct {
	path     string
	template string
	title    string
	section  string
}

var adminPages = []adminPage{
	{path: "/admin", template: "admin/sessions", title: "Sessions", section: "sessions"},
	{path: "/admin/s/{id}", template: "admin/session", title: "Session", section: "sessions"},
	{path: "/admin/s/{id}/roster", template: "admin/roster", title: "Roster", section: "sessions"},
	{path: "/admin/s/{id}/monitor", template: "admin/monitor", title: "Live monitor", section: "sessions"},
	{path: "/admin/s/{id}/submissions", template: "admin/submissions", title: "Submissions", section: "sessions"},
	{path: "/admin/sub/{id}", template: "admin/submission", title: "Submission", section: "sessions"},
	{path: "/admin/flags", template: "admin/flags", title: "Flags", section: "flags"},
	{path: "/admin/tasks", template: "admin/tasks", title: "Task registry", section: "tasks"},
	{path: "/admin/pricing", template: "admin/pricing", title: "Pricing & judge", section: "pricing"},
	{path: "/admin/data", template: "admin/data", title: "Data & retention", section: "data"},
	{path: "/admin/audit", template: "admin/audit", title: "Audit log", section: "audit"},
}

func registerAdminPages() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: adminLoginPath, Handle: adminLoginPage})
	for _, page := range adminPages {
		routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: page.path, Handle: page.serve})
	}
}

func adminDisabled(e *core.RequestEvent) error {
	if strings.Contains(e.Request.Header.Get("Accept"), "text/html") {
		return render(e, Page{
			Template: "notfound",
			Title:    "Admin disabled · agentmark",
			Status:   http.StatusNotFound,
			Heading:  "The admin view is disabled",
			Message:  "admin_disabled: set AGENTMARK_ADMIN_SECRET or AGENTMARK_ADMIN_SECRET_FILE to enable it.",
			Scripts:  []string{"/static/js/pages/plain.js"},
		})
	}
	return e.JSON(http.StatusNotFound, map[string]string{"error": "admin_disabled", "message": "admin view is disabled on this server"})
}

func adminLoginPage(e *core.RequestEvent) error {
	if !config.From(e.App.Store()).AdminEnabled() {
		return adminDisabled(e)
	}
	return render(e, Page{
		Template:  "admin/login",
		Title:     "Sign in · agentmark admin",
		BodyClass: "admin auth",
		Scripts:   []string{"/static/js/admin/pages/login.js"},
	})
}

func (p adminPage) serve(e *core.RequestEvent) error {
	if !config.From(e.App.Store()).AdminEnabled() {
		return adminDisabled(e)
	}
	if cookie, err := e.Request.Cookie(AdminCookie); err != nil || cookie.Value == "" {
		return e.Redirect(http.StatusSeeOther, adminLoginPath)
	}
	name := strings.TrimPrefix(p.template, "admin/")
	return render(e, Page{
		Template:  p.template,
		Title:     p.title + " · agentmark admin",
		Section:   p.section,
		Heading:   p.title,
		BodyClass: "admin",
		Meta:      map[string]string{"id": e.Request.PathValue("id"), "page": name},
		Scripts:   []string{"/static/js/admin/pages/" + name + ".js"},
	})
}
