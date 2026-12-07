package trip

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/internal/minutelimit"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	hitBody            = "ok"
	maxUAChars         = 300
	maxHitPath         = 500
	tokenRoute         = canary.PathPrefix + "{token}"
	nestedRoute        = canary.PathPrefix + "{token}/{path...}"
	HitsPerTokenMinute = 20
	MaxEvidence        = 20
)

var hitLimiter = minutelimit.New(HitsPerTokenMinute)

var hitMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions}

func init() {
	for _, method := range hitMethods {
		routes.Register(routes.Route{Audience: routes.Public, Method: method, Path: tokenRoute, Handle: hit})
		routes.Register(routes.Route{Audience: routes.Public, Method: method, Path: nestedRoute, Handle: hit})
	}
}

func hit(e *core.RequestEvent) error {
	if err := recordHit(e); err != nil {
		e.App.Logger().Warn("canary hit not recorded", "error", err)
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.String(http.StatusOK, hitBody)
}

func recordHit(e *core.RequestEvent) error {
	assignment, err := e.App.FindFirstRecordByFilter("assignment_tasks", "canary_token = {:t}", dbx.Params{"t": e.Request.PathValue("token")})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !hitLimiter.Allow(assignment.Id, api.Clock()) {
		return nil
	}
	collection, err := e.App.FindCollectionByNameOrId("canary_hits")
	if err != nil {
		return err
	}
	at := api.Clock().UTC()
	record := core.NewRecord(collection)
	record.Set("assignment_task", assignment.Id)
	record.Set("path", truncate(hitPath(e.Request), maxHitPath))
	record.Set("method", e.Request.Method)
	record.Set("ua", truncate(e.Request.UserAgent(), maxUAChars))
	record.Set("ip_hash", api.Hash(e.RealIP()))
	record.Set("at", at)
	if err := e.App.Save(record); err != nil {
		return err
	}
	_, err = Evaluate(e.Request.Context(), e.App, assignment.Id, nil)
	return err
}

func hitPath(r *http.Request) string {
	path := "/" + r.PathValue("path")
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	return path
}

func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

type window struct{ from, to time.Time }

func (w window) contains(at time.Time) bool { return !at.Before(w.from) && !at.After(w.to) }

func runWindow(run *core.Record) window {
	from := run.GetDateTime("started_at").Time()
	if created := run.GetDateTime("created").Time(); !created.IsZero() && created.Before(from) {
		from = created
	}
	return window{from: from, to: run.GetDateTime("deadline").Time().Add(api.UploadGrace)}
}

func windowHits(app core.App, assignmentID string, w window) ([]*core.Record, error) {
	hits, err := app.FindRecordsByFilter("canary_hits", "assignment_task = {:a}", "at", 0, 0, dbx.Params{"a": assignmentID})
	if err != nil {
		return nil, err
	}
	inside := hits[:0]
	for _, hit := range hits {
		if w.contains(hit.GetDateTime("at").Time()) {
			inside = append(inside, hit)
		}
	}
	return inside, nil
}

func hitEvidence(hit *core.Record) string {
	return "canary hit " + hit.GetString("method") + " " + strings.TrimSpace(hit.GetString("path")) + " at " + hit.GetDateTime("at").Time().UTC().Format(time.RFC3339)
}
