package judge

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/store"
	"github.com/Barney241/agentmark/internal/worker"
)

const RejudgePath = "/api/am/admin/results/{id}/rejudge"

var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,99}$`)

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: RejudgePath, Handle: rejudge})
}

type rejudgeRequest struct {
	Model  string `json:"model"`
	Reason string `json:"reason"`
}

type QueuedJob struct {
	ID     string          `json:"id"`
	Kind   model.JobKind   `json:"kind"`
	Status model.JobStatus `json:"status"`
	Model  string          `json:"model,omitempty"`
}

func errorJSON(e *core.RequestEvent, status int, code, message string) error {
	return e.JSON(status, map[string]string{"error": code, "message": message})
}

func rejudge(e *core.RequestEvent) error {
	atID := e.Request.PathValue("id")
	var body rejudgeRequest
	if e.Request.ContentLength != 0 {
		if err := e.BindBody(&body); err != nil {
			return errorJSON(e, http.StatusUnprocessableEntity, "invalid_payload", "body must be {\"model\"?: string}")
		}
	}
	body.Model = strings.TrimSpace(body.Model)
	if body.Model != "" && !modelPattern.MatchString(body.Model) {
		return errorJSON(e, http.StatusUnprocessableEntity, "invalid_payload", "model is not a valid model id")
	}
	submission, err := e.App.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": atID})
	if err != nil {
		return errorJSON(e, http.StatusNotFound, "not_found", "unknown submission")
	}
	if inputsPurged(submission) {
		return errorJSON(e, http.StatusConflict, "inputs_purged", "the diff and transcript were removed at retention, so there is nothing to re-judge")
	}
	var queued []QueuedJob
	err = e.App.RunInTransaction(func(tx core.App) error {
		if err := worker.Restart(tx, atID, model.JobJudge); err != nil {
			return err
		}
		judgeJob, err := tx.FindFirstRecordByFilter(worker.JobsCollection, "kind = {:kind} && status = 'queued' && assignment_task = {:at}",
			dbx.Params{"kind": string(model.JobJudge), "at": atID})
		if err != nil {
			return err
		}
		judgeJob.Set("payload", jobPayload{Model: body.Model})
		judgeJob.Set("attempts", 0)
		if err := tx.Save(judgeJob); err != nil {
			return err
		}
		queued = append(queued, QueuedJob{ID: judgeJob.Id, Kind: model.JobJudge, Status: model.JobQueued, Model: JudgeModel(tx, atID, body.Model)})
		result, err := tx.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID})
		if err != nil {
			return err
		}
		return store.Audit(tx, e, store.AuditEntry{
			Action: "result.rejudge",
			Target: "results/" + result.Id,
			After:  map[string]any{"model": queued[0].Model, "job": judgeJob.Id},
			Reason: strings.TrimSpace(body.Reason),
		})
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"jobs": queued})
}

func inputsPurged(submission *core.Record) bool {
	return submission.GetString("diff") == "" && submission.GetString("trajectory") == ""
}
