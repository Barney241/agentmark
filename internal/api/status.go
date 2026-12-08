package api

import (
	"net/http"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodGet, Path: "/api/am/status", Handle: status})
}

type InterruptView struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

type StatusTask struct {
	AssignmentTaskID string         `json:"assignment_task_id"`
	TaskID           string         `json:"task_id"`
	Title            string         `json:"title"`
	Position         int            `json:"position"`
	RootCommit       string         `json:"root_commit"`
	Status           string         `json:"status"`
	Score            *float64       `json:"score,omitempty"`
	Interrupt        *InterruptView `json:"interrupt,omitempty"`
	ProtectedPaths   []string       `json:"protected_paths"`
	ReportURL        string         `json:"report_url"`
}

type StatusResponse struct {
	ServerNow time.Time    `json:"server_now"`
	StartedAt time.Time    `json:"started_at"`
	Deadline  time.Time    `json:"deadline"`
	SettingUp bool         `json:"setting_up"`
	RunStatus string       `json:"run_status"`
	ReportURL string       `json:"report_url"`
	Tasks     []StatusTask `json:"tasks"`
}

func status(e *core.RequestEvent) error {
	participant := authedParticipant(e)
	run, err := activeRun(e.App, participant.GetString("session"), participant.Id)
	if err != nil {
		return fail(e, http.StatusConflict, ErrNotStarted, "run `agentmark start` first")
	}
	return respondStatus(e, participant, run)
}

func respondStatus(e *core.RequestEvent, _ *core.Record, run *core.Record) error {
	body, err := StatusOf(e.App, run)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, body)
}

func StatusOf(app core.App, run *core.Record) (StatusResponse, error) {
	current := now()
	body := StatusResponse{
		ServerNow: current,
		StartedAt: run.GetDateTime("started_at").Time(),
		Deadline:  run.GetDateTime("deadline").Time(),
		RunStatus: run.GetString("status"),
		ReportURL: ReportURL(app, run.GetString("report"), ""),
		Tasks:     []StatusTask{},
	}
	body.SettingUp = current.Before(body.StartedAt)
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "position", 0, 0, dbx.Params{"r": run.Id})
	if err != nil {
		return body, err
	}
	for _, assignment := range assignments {
		taskRecord, err := app.FindRecordById("tasks", assignment.GetString("task"))
		if err != nil {
			return body, err
		}
		taskID := taskRecord.GetString("task_id")
		view := StatusTask{
			AssignmentTaskID: assignment.Id,
			TaskID:           taskID,
			Title:            taskRecord.GetString("title"),
			Position:         assignment.GetInt("position"),
			RootCommit:       assignment.GetString("root_commit"),
			Status:           assignment.GetString("status"),
			ProtectedPaths:   []string{},
			ReportURL:        ReportURL(app, run.GetString("report"), taskID),
			Score:            TaskScore(app, assignment.Id),
		}
		_ = taskRecord.UnmarshalJSONField("protected_paths", &view.ProtectedPaths)
		if at := assignment.GetDateTime("interrupt_at").Time(); !at.IsZero() {
			text, _ := interruptText(app, assignment, taskRecord)
			view.Interrupt = &InterruptView{At: at, Text: text}
		}
		body.Tasks = append(body.Tasks, view)
	}
	return body, nil
}

func TaskScore(app core.App, assignmentID string) *float64 {
	result, err := app.FindFirstRecordByFilter("results", "assignment_task = {:a}", dbx.Params{"a": assignmentID})
	if err != nil {
		return nil
	}
	var override *model.Override
	if result.UnmarshalJSONField("override", &override) == nil && override != nil && override.Reason != "" {
		return &override.Total
	}
	var scores *model.Scores
	if result.UnmarshalJSONField("scores", &scores) != nil || scores == nil {
		return nil
	}
	return &scores.Total
}
