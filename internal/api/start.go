package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/toolchain"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodPost, Path: "/api/am/start", Handle: start})
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodPost, Path: "/api/am/start/ready", Handle: ready})
}

type startRequest struct {
	Track string `json:"track"`
}

type MCPInfo struct {
	URL   string   `json:"url"`
	Token string   `json:"token"`
	Tools []string `json:"tools"`
}

type StartTask struct {
	AssignmentTaskID string   `json:"assignment_task_id"`
	TaskID           string   `json:"task_id"`
	Title            string   `json:"title"`
	Tier             string   `json:"tier"`
	Minutes          int      `json:"minutes"`
	Area             string   `json:"area"`
	Stack            []string `json:"stack"`
	Position         int      `json:"position"`
	RootCommit       string   `json:"root_commit"`
	BundleURL        string   `json:"bundle_url"`
	TaskMD           string   `json:"task_md"`
	MCP              MCPInfo  `json:"mcp"`
	Status           string   `json:"status"`
	ProtectedPaths   []string `json:"protected_paths"`
	Setup            string   `json:"setup,omitempty"`
	SetupMinutes     int      `json:"setup_minutes,omitempty"`
}

type RunView struct {
	ID           string    `json:"id"`
	StartedAt    time.Time `json:"started_at"`
	Deadline     time.Time `json:"deadline"`
	ReportURL    string    `json:"report_url"`
	SetupMinutes int       `json:"setup_minutes"`
	Status       string    `json:"status"`
}

type StartResponse struct {
	Run          RunView                 `json:"run"`
	ServerNow    time.Time               `json:"server_now"`
	Session      SessionView             `json:"session"`
	Tasks        []StartTask             `json:"tasks"`
	Requirements []toolchain.Requirement `json:"requirements"`
}

func start(e *core.RequestEvent) error {
	var req startRequest
	if err := decodeJSON(e, &req); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "invalid JSON body")
	}
	participant := authedParticipant(e)
	session, err := e.App.FindRecordById("sessions", participant.GetString("session"))
	if err != nil {
		return e.InternalServerError("", err)
	}
	run, err := activeRun(e.App, session.Id, participant.Id)
	if err == nil {
		return respondStart(e, session, run)
	}
	if problem := startBlocked(session); problem != "" {
		return fail(e, http.StatusConflict, ErrNotOpen, problem)
	}
	trackKey := participant.GetString("track")
	var track *model.Track
	if session.GetBool("track_choice") {
		if trackKey == "" {
			trackKey = strings.TrimSpace(req.Track)
		}
		found, ok := TrackOf(session, trackKey)
		if !ok {
			return fail(e, http.StatusConflict, ErrTrackRequired, "Pick a track: "+strings.Join(TrackKeys(session), ", "))
		}
		track = &found
	}
	tasks, err := SelectTasks(e.App, SelectionOf(session), track)
	var selectionErr *SelectionError
	if errors.As(err, &selectionErr) {
		return fail(e, http.StatusConflict, ErrNotOpen, "session task pool cannot be satisfied: "+selectionErr.Reason)
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	run, err = createRun(e.App, session, participant, trackKey, tasks)
	if err != nil {
		if existing, findErr := activeRun(e.App, session.Id, participant.Id); findErr == nil {
			return respondStart(e, session, existing)
		}
		return e.InternalServerError("", err)
	}
	displayName := participant.GetString("display_name")
	if err := Feed(e.App, session.Id, model.FeedStarted, displayName, "", displayName+" started"); err != nil {
		e.App.Logger().Warn("feed event failed", "error", err)
	}
	return respondStart(e, session, run)
}

func startBlocked(session *core.Record) string {
	if model.SessionStatus(session.GetString("status")) != model.SessionOpen {
		return "the session is not open"
	}
	if opens := session.GetDateTime("opens_at").Time(); !opens.IsZero() && now().Before(opens) {
		return "the session opens at " + opens.UTC().Format(time.RFC3339)
	}
	if closes := session.GetDateTime("closes_at").Time(); !closes.IsZero() && !now().Before(closes) {
		return "the session is closed"
	}
	return ""
}

func setupAllowance(tasks []*core.Record) time.Duration {
	longest := 0
	for _, task := range tasks {
		if task.GetString("setup") != "" && task.GetInt("setup_minutes") > longest {
			longest = task.GetInt("setup_minutes")
		}
	}
	return time.Duration(longest) * time.Minute
}

func Deadline(session *core.Record, startedAt time.Time) time.Time {
	deadline := startedAt.Add(time.Duration(session.GetInt("time_box_min")) * time.Minute)
	if closes := session.GetDateTime("closes_at").Time(); !closes.IsZero() && closes.Before(deadline) {
		return closes
	}
	return deadline
}

func createRun(app core.App, session, participant *core.Record, trackKey string, tasks []*core.Record) (*core.Record, error) {
	startedAt := now().Add(setupAllowance(tasks)).Truncate(time.Second)
	var run *core.Record
	err := app.RunInTransaction(func(tx core.App) error {
		if trackKey != "" && participant.GetString("track") == "" {
			fresh, err := tx.FindRecordById("participants", participant.Id)
			if err != nil {
				return err
			}
			fresh.Set("track", trackKey)
			if err := tx.Save(fresh); err != nil {
				return err
			}
		}
		runs, err := tx.FindCollectionByNameOrId("runs")
		if err != nil {
			return err
		}
		run = core.NewRecord(runs)
		run.Set("session", session.Id)
		run.Set("participant", participant.Id)
		run.Set("track", trackKey)
		run.Set("started_at", startedAt)
		run.Set("deadline", Deadline(session, startedAt))
		run.Set("status", string(model.RunRunning))
		if err := tx.Save(run); err != nil {
			return err
		}
		reports, err := tx.FindCollectionByNameOrId("reports")
		if err != nil {
			return err
		}
		report := core.NewRecord(reports)
		report.Set("run", run.Id)
		report.Set("status", string(model.ReportLive))
		report.Set("doc", map[string]any{})
		if err := tx.Save(report); err != nil {
			return err
		}
		run.Set("report", report.Id)
		if err := tx.Save(run); err != nil {
			return err
		}
		return createAssignments(tx, session, run, tasks)
	})
	if err != nil {
		return nil, err
	}
	return run, nil
}

func createAssignments(tx core.App, session, run *core.Record, tasks []*core.Record) error {
	collection, err := tx.FindCollectionByNameOrId("assignment_tasks")
	if err != nil {
		return err
	}
	var interrupts []model.ScheduledInterrupt
	_ = session.UnmarshalJSONField("interrupts", &interrupts)
	startedAt := run.GetDateTime("started_at").Time()
	for i, task := range tasks {
		assignment := core.NewRecord(collection)
		assignment.Set("run", run.Id)
		assignment.Set("task", task.Id)
		assignment.Set("content_hash", task.GetString("content_hash"))
		assignment.Set("position", i+1)
		assignment.Set("task_token", newTaskToken())
		assignment.Set("canary_token", newCanaryToken())
		assignment.Set("status", string(model.AssignmentAssigned))
		if err := tx.Save(assignment); err != nil {
			return err
		}
		mcpToken, err := MCPToken(tx, assignment.Id)
		if err != nil {
			return err
		}
		assignment.Set("mcp_token_hash", Hash(mcpToken))
		if err := tx.Save(assignment); err != nil {
			return err
		}
		if err := QueueJob(tx, model.JobExpire, assignment.Id, run.GetDateTime("deadline").Time().Add(UploadGrace), nil); err != nil {
			return err
		}
		for _, interrupt := range interrupts {
			if interrupt.TaskID != task.GetString("task_id") {
				continue
			}
			after := time.Duration(interrupt.AfterMin) * time.Minute
			if err := QueueJob(tx, model.JobInterrupt, assignment.Id, startedAt.Add(after), map[string]any{"after_min": interrupt.AfterMin}); err != nil {
				return err
			}
		}
	}
	return nil
}

func respondStart(e *core.RequestEvent, session, run *core.Record) error {
	body, err := StartView(e, session, run)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, body)
}

func StartView(e *core.RequestEvent, session, run *core.Record) (StartResponse, error) {
	app := e.App
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "position", 0, 0, dbx.Params{"r": run.Id})
	if err != nil {
		return StartResponse{}, err
	}
	body := StartResponse{
		Run:       runView(app, run),
		ServerNow: now(),
		Session:   sessionView(session),
		Tasks:     make([]StartTask, 0, len(assignments)),
	}
	longest := 0
	for _, assignment := range assignments {
		taskRecord, err := app.FindRecordById("tasks", assignment.GetString("task"))
		if err != nil {
			return StartResponse{}, err
		}
		if err := ensureBundle(e.Request.Context(), app, session, run, assignment, taskRecord); err != nil {
			return StartResponse{}, err
		}
		view, err := startTask(app, assignment, taskRecord)
		if err != nil {
			return StartResponse{}, err
		}
		if view.Setup != "" && view.SetupMinutes > longest {
			longest = view.SetupMinutes
		}
		body.Tasks = append(body.Tasks, view)
	}
	body.Run.SetupMinutes = longest
	body.Requirements, err = RunRequirements(app, run)
	return body, err
}

func runView(app core.App, run *core.Record) RunView {
	return RunView{
		ID:        run.Id,
		StartedAt: run.GetDateTime("started_at").Time(),
		Deadline:  run.GetDateTime("deadline").Time(),
		ReportURL: ReportURL(app, run.GetString("report"), ""),
		Status:    run.GetString("status"),
	}
}

func startTask(app core.App, assignment, taskRecord *core.Record) (StartTask, error) {
	doc, err := taskDocFor(app, assignment, taskRecord)
	if err != nil {
		return StartTask{}, err
	}
	taskMD := doc.render()
	if at := assignment.GetDateTime("interrupt_at").Time(); !at.IsZero() {
		if text, err := interruptText(app, assignment, taskRecord); err == nil {
			taskMD = withInterrupt(taskMD, at, text)
		}
	}
	view := StartTask{
		AssignmentTaskID: assignment.Id,
		TaskID:           taskRecord.GetString("task_id"),
		Title:            taskRecord.GetString("title"),
		Tier:             taskRecord.GetString("tier"),
		Minutes:          taskRecord.GetInt("minutes"),
		Area:             taskRecord.GetString("area"),
		Stack:            []string{},
		Position:         assignment.GetInt("position"),
		RootCommit:       assignment.GetString("root_commit"),
		BundleURL:        publicURL(app) + "/api/am/assignments/" + assignment.Id + "/bundle",
		TaskMD:           taskMD,
		MCP:              MCPInfo{URL: doc.MCPURL, Token: doc.MCPToken, Tools: doc.Tools},
		Status:           assignment.GetString("status"),
		ProtectedPaths:   doc.ProtectedPaths,
		Setup:            taskRecord.GetString("setup"),
		SetupMinutes:     taskRecord.GetInt("setup_minutes"),
	}
	if view.ProtectedPaths == nil {
		view.ProtectedPaths = []string{}
	}
	_ = taskRecord.UnmarshalJSONField("stack", &view.Stack)
	return view, nil
}

func ready(e *core.RequestEvent) error {
	participant := authedParticipant(e)
	run, err := activeRun(e.App, participant.GetString("session"), participant.Id)
	if err != nil {
		return fail(e, http.StatusConflict, ErrNotStarted, "run `agentmark start` first")
	}
	if err := MarkReady(e.App, run); err != nil {
		return e.InternalServerError("", err)
	}
	return respondStatus(e, participant, run)
}

func MarkReady(app core.App, run *core.Record) error {
	current := now().Truncate(time.Second)
	if !current.Before(run.GetDateTime("started_at").Time()) || run.GetString("status") != string(model.RunRunning) {
		return nil
	}
	session, err := app.FindRecordById("sessions", run.GetString("session"))
	if err != nil {
		return err
	}
	run.Set("started_at", current)
	run.Set("deadline", Deadline(session, current))
	if err := app.Save(run); err != nil {
		return err
	}
	return rescheduleRunJobs(app, run)
}
