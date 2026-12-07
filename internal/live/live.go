package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/internal/canary/trip"
	"github.com/Barney241/agentmark/internal/cost"
	"github.com/Barney241/agentmark/internal/minutelimit"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/transcript"
)

const (
	Path              = "/api/am/live/{id}"
	MaxDeltaBytes     = 2 << 20
	DeltasPerMinute   = 60
	ActiveWindow      = 120 * time.Second
	ErrCursorMismatch = "cursor_mismatch"
)

type Delta struct {
	ParserVersion string           `json:"parser_version"`
	Agents        []model.Agent    `json:"agents"`
	Events        []model.Event    `json:"events"`
	Cursor        map[string]int64 `json:"cursor"`
}

type Snapshot struct {
	CostUSD      float64          `json:"cost_usd"`
	Tokens       map[string]int64 `json:"tokens"`
	ActiveAgents int              `json:"active_agents"`
}

type Response struct {
	Cursor map[string]int64 `json:"cursor"`
	Live   Snapshot         `json:"live"`
}

var limiter = minutelimit.New(DeltasPerMinute)

func init() {
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodPost, Path: Path, Handle: postDelta})
}

func AgentKey(agent model.Agent) string { return agent.Provider + ":" + agent.SessionID }

var (
	errStale       = errors.New("stale cursor")
	errNotOwned    = errors.New("assignment not owned")
	errUnsupported = errors.New("unsupported delta")
	errSubmitted   = errors.New("already submitted")
	errExpired     = errors.New("expired")
)

func fail(e *core.RequestEvent, status int, code, message string) error {
	return e.JSON(status, map[string]string{"error": code, "message": message})
}

func postDelta(e *core.RequestEvent) error {
	a, err := ownedAssignment(e)
	if err != nil {
		return fail(e, http.StatusNotFound, api.ErrNotFound, "not found")
	}
	if err := closedFor(a.Record); err != nil {
		return failClosed(e, err)
	}
	raw, err := io.ReadAll(io.LimitReader(e.Request.Body, MaxDeltaBytes+1))
	if err != nil {
		return fail(e, http.StatusBadRequest, api.ErrInvalidPayload, "unreadable body")
	}
	if len(raw) > MaxDeltaBytes {
		return fail(e, http.StatusRequestEntityTooLarge, api.ErrPayloadTooLarge, "live delta over 2 MB")
	}
	if !limiter.Allow(a.Record.Id, api.Clock()) {
		e.Response.Header().Set("Retry-After", "60")
		return fail(e, http.StatusTooManyRequests, api.ErrRateLimited, "too many live deltas")
	}
	var delta Delta
	if err := json.Unmarshal(raw, &delta); err != nil {
		return fail(e, http.StatusUnprocessableEntity, api.ErrInvalidPayload, "delta is not valid JSON")
	}
	response, err := Apply(e.Request.Context(), e.App, a, delta)
	switch {
	case errors.Is(err, errStale):
		return e.JSON(http.StatusConflict, map[string]any{"error": ErrCursorMismatch, "message": "resend from the server cursor", "cursor": response.Cursor})
	case errors.Is(err, errSubmitted), errors.Is(err, errExpired):
		return failClosed(e, err)
	case errors.Is(err, errUnsupported):
		return fail(e, http.StatusUnprocessableEntity, api.ErrInvalidPayload, err.Error())
	case err != nil:
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, response)
}

func closedFor(assignment *core.Record) error {
	switch model.AssignmentStatus(assignment.GetString("status")) {
	case model.AssignmentSubmitted, model.AssignmentGrading, model.AssignmentGraded:
		return errSubmitted
	case model.AssignmentExpired:
		return errExpired
	}
	return nil
}

func failClosed(e *core.RequestEvent, err error) error {
	if errors.Is(err, errExpired) {
		return fail(e, http.StatusConflict, api.ErrDeadlinePassed, "this task expired")
	}
	return fail(e, http.StatusConflict, api.ErrAlreadySubmitted, "this task is already submitted; live deltas stop here")
}

func ownedAssignment(e *core.RequestEvent) (canary.Assignment, error) {
	device, err := e.App.FindFirstRecordByFilter("devices", "token_hash = {:h}", dbx.Params{"h": api.Hash(bearer(e.Request))})
	if err != nil {
		return canary.Assignment{}, err
	}
	a, err := canary.LoadAssignment(e.Request.Context(), e.App, e.Request.PathValue("id"))
	if err != nil {
		return a, err
	}
	if a.Run.GetString("participant") != device.GetString("participant") || a.Withdrawn() {
		return a, errNotOwned
	}
	return a, nil
}

func Apply(ctx context.Context, app core.App, a canary.Assignment, delta Delta) (Response, error) {
	keys := map[string]string{}
	for _, agent := range delta.Agents {
		keys[agent.ID] = AgentKey(agent)
	}
	for _, event := range delta.Events {
		if _, ok := keys[event.Agent]; !ok {
			return Response{}, errUnsupported
		}
	}
	table, err := cost.LoadTable(app)
	if err != nil {
		return Response{}, err
	}
	var response Response
	err = app.RunInTransaction(func(tx core.App) error {
		current, err := tx.FindRecordById("assignment_tasks", a.Record.Id)
		if err != nil {
			return err
		}
		if err := closedFor(current); err != nil {
			return err
		}
		record, err := metricsRecord(tx, a.Record.Id)
		if err != nil {
			return err
		}
		stored := cursorOf(record)
		if !sameCursor(stored, delta.Cursor) {
			response.Cursor = stored
			return errStale
		}
		next := maps.Clone(stored)
		for _, event := range delta.Events {
			next[keys[event.Agent]]++
		}
		snapshot := accumulate(record, delta, table, api.Clock())
		record.Set("cursor", next)
		record.Set("cost_usd", snapshot.CostUSD)
		record.Set("tokens", snapshot.Tokens)
		record.Set("active_agents", snapshot.ActiveAgents)
		if last := lastEventAt(delta.Events); !last.IsZero() && last.After(record.GetDateTime("last_event_at").Time()) {
			record.Set("last_event_at", last)
		}
		if err := tx.Save(record); err != nil {
			return err
		}
		response = Response{Cursor: next, Live: snapshot}
		return nil
	})
	if err != nil {
		return response, err
	}
	if err := detectCanary(ctx, app, a, delta.Events); err != nil {
		app.Logger().Warn("live canary detection failed", "error", err)
	}
	return response, RefreshBoard(app, a.Run.Id)
}

func metricsRecord(app core.App, assignmentID string) (*core.Record, error) {
	record, err := app.FindFirstRecordByFilter("live_metrics", "assignment_task = {:a}", dbx.Params{"a": assignmentID})
	if err == nil {
		return record, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	collection, err := app.FindCollectionByNameOrId("live_metrics")
	if err != nil {
		return nil, err
	}
	record = core.NewRecord(collection)
	record.Set("assignment_task", assignmentID)
	record.Set("cursor", map[string]int64{})
	record.Set("tokens", map[string]int64{})
	return record, nil
}

func cursorOf(record *core.Record) map[string]int64 {
	cursor := map[string]int64{}
	_ = record.UnmarshalJSONField("cursor", &cursor)
	return cursor
}

func sameCursor(stored, sent map[string]int64) bool {
	for key, value := range stored {
		if sent[key] != value {
			return false
		}
	}
	for key, value := range sent {
		if stored[key] != value {
			return false
		}
	}
	return true
}

func accumulate(record *core.Record, delta Delta, table *cost.Table, now time.Time) Snapshot {
	tokens := map[string]int64{}
	_ = record.UnmarshalJSONField("tokens", &tokens)
	usd := record.GetFloat("cost_usd")
	for _, event := range delta.Events {
		if event.Kind != model.EventAssistant || event.Usage == nil {
			continue
		}
		price, _ := table.EventCost(event.Model, *event.Usage)
		usd += price
		tokens["input"] += event.Usage.Input
		tokens["cache_write_5m"] += event.Usage.CacheWrite5m
		tokens["cache_write_1h"] += event.Usage.CacheWrite1h
		tokens["cache_read"] += event.Usage.CacheRead
		tokens["output"] += event.Usage.Output
	}
	return Snapshot{CostUSD: usd, Tokens: tokens, ActiveAgents: activeAgents(delta.Agents, now)}
}

func activeAgents(agents []model.Agent, now time.Time) int {
	active := 0
	for _, agent := range agents {
		last := transcript.ParseTS(agent.LastTS)
		if !last.IsZero() && now.Sub(last) <= ActiveWindow {
			active++
		}
	}
	return active
}

func lastEventAt(events []model.Event) time.Time {
	var last time.Time
	for _, event := range events {
		if at := transcript.ParseTS(event.TS); at.After(last) {
			last = at
		}
	}
	return last
}

func detectCanary(ctx context.Context, app core.App, a canary.Assignment, events []model.Event) error {
	patterns, err := canary.Patterns(a.Task.Canary)
	if err != nil || len(patterns) == 0 {
		return err
	}
	evidence := canary.ToolCallEvidence(patterns, events)
	if len(evidence) == 0 {
		return nil
	}
	for i := range evidence {
		evidence[i] = "live " + evidence[i]
	}
	_, err = trip.Evaluate(ctx, app, a.Record.Id, evidence)
	return err
}

func bearer(r *http.Request) string {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) <= len(prefix) {
		return ""
	}
	return header[len(prefix):]
}
