package admin

import (
	"errors"
	"net/http"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	InterruptPath     = "/api/am/admin/sessions/{id}/interrupt"
	ErrNoInterruptMD  = "no_interrupt"
	ErrUnknownTask    = "unknown_task"
	maxInterruptBatch = 500
)

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: InterruptPath, Handle: sendInterrupt})
}

type interruptRequest struct {
	TaskID        string `json:"task_id"`
	ParticipantID string `json:"participant_id"`
}

type SkippedInterrupt struct {
	AssignmentTaskID string `json:"assignment_task_id"`
	ParticipantID    string `json:"participant_id"`
	Reason           string `json:"reason"`
}

type InterruptResult struct {
	Delivered []string           `json:"delivered"`
	Skipped   []SkippedInterrupt `json:"skipped"`
}

func sendInterrupt(e *core.RequestEvent) error {
	session, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	var req interruptRequest
	if err := decodeJSON(e, &req); err != nil || req.TaskID == "" {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "task_id required")
	}
	task, err := e.App.FindFirstRecordByData("tasks", "task_id", req.TaskID)
	if err != nil {
		return fail(e, http.StatusNotFound, ErrUnknownTask, "unknown task "+req.TaskID)
	}
	if !task.GetBool("has_interrupt") {
		return fail(e, http.StatusUnprocessableEntity, ErrNoInterruptMD, api.ErrNoInterrupt.Error())
	}
	assignments, err := interruptTargets(e.App, session.Id, task.Id, req.ParticipantID)
	if err != nil {
		return e.InternalServerError("", err)
	}
	result := InterruptResult{Delivered: []string{}, Skipped: []SkippedInterrupt{}}
	for _, target := range assignments {
		outcome, err := api.DeliverInterrupt(e.App, target.assignmentID)
		if errors.Is(err, api.ErrNoInterrupt) {
			return fail(e, http.StatusUnprocessableEntity, ErrNoInterruptMD, err.Error())
		}
		if err != nil {
			return e.InternalServerError("", err)
		}
		if outcome != "" {
			result.Skipped = append(result.Skipped, SkippedInterrupt{AssignmentTaskID: target.assignmentID, ParticipantID: target.participantID, Reason: outcome})
			continue
		}
		result.Delivered = append(result.Delivered, target.assignmentID)
	}
	after := map[string]any{"task_id": req.TaskID, "participant_id": req.ParticipantID, "delivered": len(result.Delivered), "skipped": len(result.Skipped)}
	if err := audit(e, "session.interrupt", "sessions/"+session.Id, nil, after, ""); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, result)
}

type interruptTarget struct {
	assignmentID  string
	participantID string
}

func interruptTargets(app core.App, sessionID, taskID, participantID string) ([]interruptTarget, error) {
	filter := "session = {:s} && status != {:reset}"
	params := dbx.Params{"s": sessionID, "reset": string(model.RunReset)}
	if participantID != "" {
		filter += " && participant = {:p}"
		params["p"] = participantID
	}
	runs, err := app.FindRecordsByFilter("runs", filter, "created", maxInterruptBatch, 0, params)
	if err != nil {
		return nil, err
	}
	var targets []interruptTarget
	for _, run := range runs {
		assignment, err := app.FindFirstRecordByFilter("assignment_tasks", "run = {:r} && task = {:t}", dbx.Params{"r": run.Id, "t": taskID})
		if err != nil {
			continue
		}
		targets = append(targets, interruptTarget{assignmentID: assignment.Id, participantID: run.GetString("participant")})
	}
	return targets, nil
}
