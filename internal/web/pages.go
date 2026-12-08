package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/guide"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/web"
)

const (
	BoardMetaPath   = "/api/am/board/{code}"
	ReportOwnerMeta = "report-owner"
	staticPath      = "/static/{path...}"
	assetPath       = "/assets/{version}/{path...}"
	staticPrefix    = "/static/"
	assetPrefix     = "/assets/"
	staleAssetCache = "public, max-age=300"
	assetCache      = "public, max-age=31536000, immutable"
)

func init() {
	routes.Use(routes.Middleware{Name: "web.security_headers", Priority: headersPriority, Handle: securityHeaders})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: BoardMetaPath, Handle: boardMetaRoute})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: staticPath, Handle: serveStatic})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: assetPath, Handle: serveAsset})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/{$}", Handle: landingPage})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/tasks", Handle: tasksPage})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/join", Handle: joinPage})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/join/{code}", Handle: joinPage})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/s/{code}", Handle: boardPage})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/s/{code}/projector", Handle: projectorPage})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/r/{slug}", Handle: reportPage})
	registerAdminPages()
}

var staticHandler = apis.Static(web.Static(), false)

func serveStatic(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", staleAssetCache)
	return staticHandler(e)
}

func serveAsset(e *core.RequestEvent) error {
	cache := assetCache
	if e.Request.PathValue("version") != web.AssetVersion() {
		cache = staleAssetCache
	}
	e.Response.Header().Set("Cache-Control", cache)
	return staticHandler(e)
}

func Asset(path string) string {
	rest, ok := strings.CutPrefix(path, staticPrefix)
	if !ok {
		return path
	}
	return assetPrefix + web.AssetVersion() + "/" + rest
}

func publicURL(app core.App) string {
	return strings.TrimRight(config.From(app.Store()).PublicURL, "/")
}

func landingPage(e *core.RequestEvent) error {
	return render(e, Page{
		Template:    "landing",
		Title:       "agentmark · how well do you work with your AI coding setup?",
		Description: "agentmark scores how professional engineers ship real tasks with their AI coding setup.",
		Section:     "home",
		Meta:        map[string]string{"public-url": publicURL(e.App)},
		Scripts:     []string{"/static/js/pages/landing.js"},
	})
}

func joinPage(e *core.RequestEvent) error {
	code := joinCodeFrom(e.Request.PathValue("code"))
	return render(e, Page{
		Template:    "join",
		Title:       "Join a session · agentmark",
		Description: "Enter your join code and name to get the one command that installs agentmark and joins you to the session.",
		Section:     "join",
		Meta: map[string]string{
			"code":       code,
			"public-url": publicURL(e.App),
		},
		Scripts: []string{"/static/js/pages/join.js"},
		Guide:   guide.Steps(code),
	})
}

const maxJoinCodeLength = 16

func joinCodeFrom(raw string) string {
	code := strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			return r
		default:
			return -1
		}
	}, strings.ToUpper(raw))
	if len(code) > maxJoinCodeLength {
		return code[:maxJoinCodeLength]
	}
	return code
}

func tasksPage(e *core.RequestEvent) error {
	return render(e, Page{
		Template:    "tasks",
		Title:       "Task registry · agentmark",
		Description: "Public agentmark tasks with calibrated tier, time and one-shot pass rate.",
		Section:     "tasks",
		Scripts:     []string{"/static/js/pages/tasks.js"},
	})
}

func boardPage(e *core.RequestEvent) error {
	return sessionPage(e, "board", "/static/js/pages/board.js", "")
}

func projectorPage(e *core.RequestEvent) error {
	return sessionPage(e, "projector", "/static/js/pages/projector.js", "projector")
}

func sessionPage(e *core.RequestEvent, template, script, bodyClass string) error {
	session, err := findSessionByCode(e.App, e.Request.PathValue("code"))
	if err != nil {
		return e.InternalServerError("", err)
	}
	if session == nil {
		return notFound(e, "No session with that code", "Check the join code on the projector or ask your organizer for the link.")
	}
	viewer := currentViewer(e)
	meta := map[string]string{"code": session.GetString("code"), "public-url": publicURL(e.App)}
	if viewer.watches(session.GetString("code")) {
		meta["viewer-name"] = viewer.Name
	}
	return render(e, Page{
		Template:  template,
		Title:     session.GetString("title") + " · leaderboard · agentmark",
		Section:   "board",
		BodyClass: bodyClass,
		Meta:      meta,
		Scripts:   []string{script},
		Viewer:    viewer,
	})
}

type reportSummary struct {
	Participant string  `json:"participant"`
	Total       float64 `json:"total"`
	Rank        int     `json:"rank"`
	Of          int     `json:"of"`
	Session     struct {
		Title string `json:"title"`
	} `json:"session"`
}

func sessionCodeOfRun(app core.App, runID string) string {
	run, err := app.FindRecordById("runs", runID)
	if err != nil {
		return ""
	}
	session, err := app.FindRecordById("sessions", run.GetString("session"))
	if err != nil {
		return ""
	}
	return session.GetString("code")
}

func reportPage(e *core.RequestEvent) error {
	slug := e.Request.PathValue("slug")
	report, err := e.App.FindRecordById("reports", slug)
	if err != nil || report == nil {
		return notFound(e, "Page not found", "There is nothing at this address.")
	}
	if report.GetBool("deleted") {
		return render(e, Page{
			Template: "notfound",
			Title:    "Report deleted · agentmark",
			Status:   http.StatusGone,
			Heading:  "This report was deleted",
			Message:  "Its owner removed their data from agentmark.",
			Scripts:  []string{"/static/js/pages/plain.js"},
		})
	}
	var summary reportSummary
	_ = report.UnmarshalJSONField("doc", &summary)
	url := publicURL(e.App) + "/r/" + report.Id
	viewer := currentViewer(e)
	meta := map[string]string{"slug": report.Id}
	if viewer.owns(e.App, report) {
		meta[ReportOwnerMeta] = "true"
	}
	return render(e, Page{
		Template:    "report",
		Title:       summary.Participant + " · " + summary.Session.Title + " · agentmark",
		Description: reportDescription(summary),
		Section:     "report",
		Meta:        meta,
		Viewer:      viewer,
		Scripts:     []string{"/static/js/pages/report.js"},
		NextSteps:   guide.InProgress(sessionCodeOfRun(e.App, report.GetString("run"))),
		OG: &OpenGraph{
			Title:       fmt.Sprintf("%s scored %s · %s", summary.Participant, formatScore(summary.Total), summary.Session.Title),
			Description: reportDescription(summary),
			URL:         url,
		},
	})
}

func reportDescription(summary reportSummary) string {
	if summary.Rank > 0 && summary.Of > 0 {
		return fmt.Sprintf("Rank %d of %d in %s. Scored on correctness, quality, process, efficiency and context use.", summary.Rank, summary.Of, summary.Session.Title)
	}
	return "agentmark report: correctness, quality, process, efficiency and context use."
}

func formatScore(total float64) string {
	return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.1f", total), "0"), ".")
}
