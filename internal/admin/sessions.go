package admin

import (
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"crypto/rand"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	SessionsPath        = "/api/am/admin/sessions"
	SessionPath         = "/api/am/admin/sessions/{id}"
	DefaultNTasks       = 3
	DefaultTimeBoxMin   = 75
	ErrInvalidSession   = "invalid_session"
	ErrLockedAfterStart = "locked_after_start"
	ErrBadTransition    = "bad_transition"
	codeAttempts        = 5
)

var sessionFields = []string{
	"code", "title", "status", "n_tasks", "time_box_min", "seed", "tier_mix", "task_pool", "tag_filter",
	"track_choice", "tracks", "interrupts", "opens_at", "closes_at", "judge_model", "public_board", "retention_days",
}

var lockedFields = map[string]bool{
	"n_tasks": true, "seed": true, "tier_mix": true, "task_pool": true, "tag_filter": true, "track_choice": true, "tracks": true,
}

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: SessionsPath, Handle: listSessions})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: SessionsPath, Handle: createSession})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: SessionPath, Handle: getSession})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPatch, Path: SessionPath, Handle: patchSession})
	for _, action := range []string{"open", "stop", "close"} {
		routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: SessionPath + "/" + action, Handle: transition(action)})
	}
}

type SessionView struct {
	ID            string                     `json:"id"`
	Code          string                     `json:"code"`
	Title         string                     `json:"title"`
	Status        string                     `json:"status"`
	NTasks        int                        `json:"n_tasks"`
	TimeBoxMin    int                        `json:"time_box_min"`
	Seed          string                     `json:"seed"`
	TierMix       map[string]int             `json:"tier_mix"`
	TaskPool      []string                   `json:"task_pool"`
	TagFilter     map[string][]string        `json:"tag_filter"`
	TrackChoice   bool                       `json:"track_choice"`
	Tracks        []model.Track              `json:"tracks"`
	Interrupts    []model.ScheduledInterrupt `json:"interrupts"`
	OpensAt       *time.Time                 `json:"opens_at"`
	ClosesAt      *time.Time                 `json:"closes_at"`
	JudgeModel    string                     `json:"judge_model"`
	PublicBoard   bool                       `json:"public_board"`
	RetentionDays int                        `json:"retention_days"`
	PurgeAt       *time.Time                 `json:"purge_at"`
	Runs          int                        `json:"runs"`
	Participants  int                        `json:"participants"`
}

func optionalTime(record *core.Record, field string) *time.Time {
	value := record.GetDateTime(field)
	if value.IsZero() {
		return nil
	}
	t := value.Time()
	return &t
}

func viewSession(app core.App, record *core.Record) SessionView {
	view := SessionView{
		ID: record.Id, Code: record.GetString("code"), Title: record.GetString("title"), Status: record.GetString("status"),
		NTasks: record.GetInt("n_tasks"), TimeBoxMin: record.GetInt("time_box_min"), Seed: record.GetString("seed"),
		TierMix: map[string]int{}, TaskPool: record.GetStringSlice("task_pool"), TagFilter: map[string][]string{},
		TrackChoice: record.GetBool("track_choice"), Tracks: []model.Track{}, Interrupts: []model.ScheduledInterrupt{},
		OpensAt: optionalTime(record, "opens_at"), ClosesAt: optionalTime(record, "closes_at"),
		JudgeModel: record.GetString("judge_model"), PublicBoard: record.GetBool("public_board"),
		RetentionDays: record.GetInt("retention_days"),
	}
	_ = record.UnmarshalJSONField("tier_mix", &view.TierMix)
	_ = record.UnmarshalJSONField("tag_filter", &view.TagFilter)
	_ = record.UnmarshalJSONField("tracks", &view.Tracks)
	_ = record.UnmarshalJSONField("interrupts", &view.Interrupts)
	if view.ClosesAt != nil {
		purge := view.ClosesAt.Add(time.Duration(view.RetentionDays) * 24 * time.Hour)
		view.PurgeAt = &purge
	}
	view.Runs = countRuns(app, record.Id)
	if total, err := app.CountRecords("participants", dbx.HashExp{"session": record.Id}); err == nil {
		view.Participants = int(total)
	}
	return view
}

func countRuns(app core.App, sessionID string) int {
	total, err := app.CountRecords("runs", dbx.HashExp{"session": sessionID})
	if err != nil {
		return 0
	}
	return int(total)
}

func listSessions(e *core.RequestEvent) error {
	records, err := e.App.FindRecordsByFilter("sessions", "", "-created", 0, 0)
	if err != nil {
		return e.InternalServerError("", err)
	}
	views := make([]SessionView, 0, len(records))
	for _, record := range records {
		views = append(views, viewSession(e.App, record))
	}
	return e.JSON(http.StatusOK, map[string]any{"sessions": views})
}

func getSession(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	return e.JSON(http.StatusOK, viewSession(e.App, record))
}

type sessionInput struct {
	Code          *string                     `json:"code"`
	Title         *string                     `json:"title"`
	NTasks        *int                        `json:"n_tasks"`
	TimeBoxMin    *int                        `json:"time_box_min"`
	Seed          *string                     `json:"seed"`
	TierMix       *map[string]int             `json:"tier_mix"`
	TaskPool      *[]string                   `json:"task_pool"`
	TagFilter     *map[string][]string        `json:"tag_filter"`
	TrackChoice   *bool                       `json:"track_choice"`
	Tracks        *[]model.Track              `json:"tracks"`
	Interrupts    *[]model.ScheduledInterrupt `json:"interrupts"`
	OpensAt       *time.Time                  `json:"opens_at"`
	ClosesAt      *time.Time                  `json:"closes_at"`
	JudgeModel    *string                     `json:"judge_model"`
	PublicBoard   *bool                       `json:"public_board"`
	RetentionDays *int                        `json:"retention_days"`
}

func (in sessionInput) changes() map[string]any {
	changes := map[string]any{}
	set := func(name string, present bool, value any) {
		if present {
			changes[name] = value
		}
	}
	set("title", in.Title != nil, deref(in.Title))
	set("n_tasks", in.NTasks != nil, deref(in.NTasks))
	set("time_box_min", in.TimeBoxMin != nil, deref(in.TimeBoxMin))
	set("seed", in.Seed != nil, deref(in.Seed))
	set("tier_mix", in.TierMix != nil, deref(in.TierMix))
	set("task_pool", in.TaskPool != nil, deref(in.TaskPool))
	set("tag_filter", in.TagFilter != nil, deref(in.TagFilter))
	set("track_choice", in.TrackChoice != nil, deref(in.TrackChoice))
	set("tracks", in.Tracks != nil, deref(in.Tracks))
	set("interrupts", in.Interrupts != nil, deref(in.Interrupts))
	set("opens_at", in.OpensAt != nil, deref(in.OpensAt))
	set("closes_at", in.ClosesAt != nil, deref(in.ClosesAt))
	set("judge_model", in.JudgeModel != nil, deref(in.JudgeModel))
	set("public_board", in.PublicBoard != nil, deref(in.PublicBoard))
	set("retention_days", in.RetentionDays != nil, deref(in.RetentionDays))
	return changes
}

func deref[T any](value *T) T {
	var zero T
	if value == nil {
		return zero
	}
	return *value
}

func createSession(e *core.RequestEvent) error {
	var in sessionInput
	if err := decodeJSON(e, &in); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "invalid JSON body")
	}
	collection, err := e.App.FindCollectionByNameOrId("sessions")
	if err != nil {
		return e.InternalServerError("", err)
	}
	record := core.NewRecord(collection)
	record.Set("status", string(model.SessionDraft))
	record.Set("n_tasks", DefaultNTasks)
	record.Set("time_box_min", DefaultTimeBoxMin)
	record.Set("seed", randomSeed())
	record.Set("retention_days", DefaultRetention(e.App))
	for name, value := range in.changes() {
		record.Set(name, value)
	}
	if problem := validateSession(e.App, record); problem != "" {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidSession, problem)
	}
	code := strings.ToUpper(strings.TrimSpace(deref(in.Code)))
	for attempt := 0; ; attempt++ {
		if code == "" || attempt > 0 {
			code = api.NewJoinCode()
		}
		record.Set("code", code)
		err = e.App.Save(record)
		if err == nil || attempt >= codeAttempts || deref(in.Code) != "" {
			break
		}
	}
	if err != nil {
		return fail(e, http.StatusConflict, ErrInvalidSession, "join code is taken or invalid: "+err.Error())
	}
	if err := audit(e, "session.create", "sessions/"+record.Id, nil, snapshot(record, sessionFields...), ""); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusCreated, viewSession(e.App, record))
}

func randomSeed() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func validateSession(app core.App, record *core.Record) string {
	n := record.GetInt("n_tasks")
	if n < 1 || n > 5 {
		return "n_tasks must be between 1 and 5"
	}
	if record.GetInt("time_box_min") < 1 {
		return "time_box_min must be positive"
	}
	if record.GetInt("retention_days") < 1 {
		return "retention_days must be positive"
	}
	var interrupts []model.ScheduledInterrupt
	_ = record.UnmarshalJSONField("interrupts", &interrupts)
	for _, interrupt := range interrupts {
		task, err := app.FindFirstRecordByFilter("tasks", "task_id = {:id}", dbx.Params{"id": interrupt.TaskID})
		if err != nil {
			return "interrupt task " + interrupt.TaskID + " is not in the registry"
		}
		if !task.GetBool("has_interrupt") {
			return api.ErrNoInterrupt.Error() + ": " + interrupt.TaskID
		}
	}
	selection := api.SelectionOf(record)
	if !record.GetBool("track_choice") {
		return selectionProblem(app, selection, nil)
	}
	keys := api.TrackKeys(record)
	if len(keys) == 0 {
		return "track_choice needs at least one track"
	}
	for _, key := range keys {
		track, _ := api.TrackOf(record, key)
		if problem := selectionProblem(app, selection, &track); problem != "" {
			return "track " + key + ": " + problem
		}
	}
	return ""
}

func selectionProblem(app core.App, selection api.Selection, track *model.Track) string {
	_, err := api.SelectTasks(app, selection, track)
	if selectionErr, ok := errors.AsType[*api.SelectionError](err); ok {
		return selectionErr.Reason
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func patchSession(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	var in sessionInput
	if err := decodeJSON(e, &in); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "invalid JSON body")
	}
	changes := in.changes()
	if countRuns(e.App, record.Id) > 0 {
		for name := range changes {
			if lockedFields[name] {
				return fail(e, http.StatusConflict, ErrLockedAfterStart, name+" is locked once a run exists")
			}
		}
	}
	before := snapshot(record, sessionFields...)
	for name, value := range changes {
		record.Set(name, value)
	}
	if problem := validateSession(e.App, record); problem != "" {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidSession, problem)
	}
	if err := e.App.Save(record); err != nil {
		return e.InternalServerError("", err)
	}
	_, boxChanged := changes["time_box_min"]
	_, closeChanged := changes["closes_at"]
	if boxChanged || closeChanged {
		if err := api.RecomputeDeadlines(e.App, record); err != nil {
			return e.InternalServerError("", err)
		}
	}
	if err := audit(e, "session.update", "sessions/"+record.Id, before, snapshot(record, sessionFields...), ""); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, viewSession(e.App, record))
}

var transitions = map[string]struct {
	to   model.SessionStatus
	from []model.SessionStatus
}{
	"open":  {to: model.SessionOpen, from: []model.SessionStatus{model.SessionDraft, model.SessionStopped}},
	"stop":  {to: model.SessionStopped, from: []model.SessionStatus{model.SessionOpen}},
	"close": {to: model.SessionClosed, from: []model.SessionStatus{model.SessionDraft, model.SessionOpen, model.SessionStopped}},
}

func transition(action string) routes.Handler {
	rule := transitions[action]
	return func(e *core.RequestEvent) error {
		record, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
		if err != nil {
			return notFound(e)
		}
		current := model.SessionStatus(record.GetString("status"))
		allowed := false
		for _, from := range rule.from {
			allowed = allowed || from == current
		}
		if !allowed {
			return fail(e, http.StatusConflict, ErrBadTransition, "cannot "+action+" a "+string(current)+" session")
		}
		before := snapshot(record, "status", "closes_at")
		record.Set("status", string(rule.to))
		if rule.to == model.SessionClosed {
			closedAt := time.Now().UTC()
			if closes := record.GetDateTime("closes_at").Time(); closes.IsZero() || closes.After(closedAt) {
				record.Set("closes_at", closedAt)
			}
		}
		if err := e.App.Save(record); err != nil {
			return e.InternalServerError("", err)
		}
		if rule.to == model.SessionClosed {
			if err := closeRuns(e.App, record); err != nil {
				return e.InternalServerError("", err)
			}
		}
		if err := audit(e, "session."+action, "sessions/"+record.Id, before, snapshot(record, "status", "closes_at"), ""); err != nil {
			return e.InternalServerError("", err)
		}
		return e.JSON(http.StatusOK, viewSession(e.App, record))
	}
}

func closeRuns(app core.App, session *core.Record) error {
	runs, err := app.FindRecordsByFilter("runs", "session = {:s} && status = 'running'", "", 0, 0, dbx.Params{"s": session.Id})
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := api.ExpireRunAssignments(app, run); err != nil {
			return err
		}
		fresh, err := app.FindRecordById("runs", run.Id)
		if err != nil {
			return err
		}
		if fresh.GetString("status") == string(model.RunRunning) {
			fresh.Set("status", string(model.RunFinished))
			if err := app.Save(fresh); err != nil {
				return err
			}
		}
	}
	return nil
}
