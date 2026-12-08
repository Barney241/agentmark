package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/api/am/reports/{id}/progress", Handle: reportProgress})
}

type ProgressTask struct {
	Position  int    `json:"position"`
	TaskID    string `json:"task_id"`
	Title     string `json:"title"`
	Folder    string `json:"folder"`
	Submitted bool   `json:"submitted"`
}

type Progress struct {
	Active    bool           `json:"active"`
	ServerNow time.Time      `json:"server_now"`
	Deadline  *time.Time     `json:"deadline,omitempty"`
	SettingUp bool           `json:"setting_up,omitempty"`
	Tasks     []ProgressTask `json:"tasks,omitempty"`
}

func reportProgress(e *core.RequestEvent) error {
	report, err := e.App.FindRecordById("reports", e.Request.PathValue("id"))
	if err != nil || report.GetBool("deleted") {
		return fail(e, http.StatusNotFound, ErrNotFound, "no report at this address")
	}
	progress, err := ProgressOf(e.App, report.GetString("run"))
	if err != nil {
		return e.InternalServerError("", err)
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, progress)
}

func ProgressOf(app core.App, runID string) (Progress, error) {
	current := now()
	idle := Progress{ServerNow: current}
	run, err := app.FindRecordById("runs", runID)
	if err != nil || run.GetString("status") != string(model.RunRunning) {
		return idle, nil
	}
	deadline := run.GetDateTime("deadline").Time()
	session, err := app.FindRecordById("sessions", run.GetString("session"))
	if err != nil || sessionEnded(session) || !current.Before(deadline) {
		return idle, nil
	}
	tasks, err := progressTasks(app, run.Id)
	if err != nil {
		return idle, err
	}
	if allSubmitted(tasks) {
		return idle, nil
	}
	return Progress{
		Active:    true,
		ServerNow: current,
		Deadline:  &deadline,
		SettingUp: current.Before(run.GetDateTime("started_at").Time()),
		Tasks:     tasks,
	}, nil
}

func sessionEnded(session *core.Record) bool {
	switch model.SessionStatus(session.GetString("status")) {
	case model.SessionClosed, model.SessionArchived:
		return true
	}
	return false
}

func progressTasks(app core.App, runID string) ([]ProgressTask, error) {
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "position", 0, 0, dbx.Params{"r": runID})
	if err != nil {
		return nil, err
	}
	tasks := make([]ProgressTask, 0, len(assignments))
	for _, assignment := range assignments {
		task, err := app.FindRecordById("tasks", assignment.GetString("task"))
		if err != nil {
			return nil, err
		}
		position := assignment.GetInt("position")
		taskID := task.GetString("task_id")
		tasks = append(tasks, ProgressTask{
			Position:  position,
			TaskID:    taskID,
			Title:     task.GetString("title"),
			Folder:    strconv.Itoa(position) + "-" + taskID,
			Submitted: handedIn(assignment.GetString("status")),
		})
	}
	return tasks, nil
}

func handedIn(status string) bool {
	switch model.AssignmentStatus(status) {
	case model.AssignmentAssigned, model.AssignmentStarted:
		return false
	}
	return true
}

func allSubmitted(tasks []ProgressTask) bool {
	for _, task := range tasks {
		if !task.Submitted {
			return false
		}
	}
	return true
}
