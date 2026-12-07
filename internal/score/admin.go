package score

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/store"
	"github.com/Barney241/agentmark/internal/worker"
)

const (
	submissionsPath     = "/api/am/admin/submissions"
	submissionPath      = "/api/am/admin/submissions/{id}"
	regradePath         = "/api/am/admin/results/{id}/regrade"
	overridePath        = "/api/am/admin/results/{id}/override"
	minOverrideReason   = 10
	submissionListLimit = 1000
	maxDiffResponse     = 2 << 20
)

var DefaultRegradeStages = []model.JobKind{model.JobRules, model.JobTests, model.JobMetrics}

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: submissionsPath, Handle: listSubmissions})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: submissionPath, Handle: showSubmission})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: regradePath, Handle: regrade})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPut, Path: overridePath, Handle: putOverride})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodDelete, Path: overridePath, Handle: deleteOverride})
}

type FlagSummary struct {
	Kind   model.FlagKind   `json:"kind"`
	Status model.FlagStatus `json:"status"`
}

type SubmissionRow struct {
	AssignmentTaskID string        `json:"assignment_task_id"`
	SessionID        string        `json:"session_id"`
	DisplayName      string        `json:"display_name"`
	TaskID           string        `json:"task_id"`
	Status           string        `json:"status"`
	ReceivedAt       string        `json:"received_at"`
	Stage            model.Stages  `json:"stage"`
	Scores           *model.Scores `json:"scores"`
	Total            float64       `json:"total"`
	Adjusted         bool          `json:"adjusted"`
	Provisional      bool          `json:"provisional"`
	Badges           []string      `json:"badges"`
	Flags            []FlagSummary `json:"flags"`
}

func errorJSON(e *core.RequestEvent, status int, code, message string) error {
	return e.JSON(status, map[string]string{"error": code, "message": message})
}

func listSubmissions(e *core.RequestEvent) error {
	query := e.Request.URL.Query()
	clauses := []string{"assignment_task.run.status != 'reset'"}
	params := dbx.Params{}
	if session := query.Get("session"); session != "" {
		clauses = append(clauses, "assignment_task.run.session = {:session}")
		params["session"] = session
	}
	if task := query.Get("task"); task != "" {
		clauses = append(clauses, "assignment_task.task.task_id = {:task}")
		params["task"] = task
	}
	if status := query.Get("status"); status != "" {
		clauses = append(clauses, "assignment_task.status = {:status}")
		params["status"] = status
	}
	submissions, err := e.App.FindRecordsByFilter("submissions", strings.Join(clauses, " && "), "-received_at", submissionListLimit, 0, params)
	if err != nil {
		return e.InternalServerError("", err)
	}
	rows := make([]SubmissionRow, 0, len(submissions))
	for _, submission := range submissions {
		row, err := submissionRow(e.App, submission)
		if err != nil {
			return e.InternalServerError("", err)
		}
		rows = append(rows, row)
	}
	return e.JSON(http.StatusOK, map[string]any{"submissions": rows})
}

func submissionRow(app core.App, submission *core.Record) (SubmissionRow, error) {
	a, err := loadAssignment(app, submission.GetString("assignment_task"))
	if err != nil {
		return SubmissionRow{}, err
	}
	return assignmentRow(app, submission, a)
}

func assignmentRow(app core.App, submission *core.Record, a *assignment) (SubmissionRow, error) {
	participant, err := app.FindRecordById("participants", a.run.GetString("participant"))
	if err != nil {
		return SubmissionRow{}, err
	}
	view := viewResult(a.result)
	row := SubmissionRow{
		AssignmentTaskID: a.at.Id,
		SessionID:        a.session.Id,
		DisplayName:      participant.GetString("display_name"),
		TaskID:           a.task.GetString("task_id"),
		Status:           a.at.GetString("status"),
		ReceivedAt:       submission.GetDateTime("received_at").String(),
		Stage:            view.Stage,
		Scores:           view.Scores,
		Total:            EffectiveTotal(view.Scores, view.Override),
		Adjusted:         view.Override != nil,
		Badges:           view.Badges,
		Flags:            []FlagSummary{},
	}
	if a.result != nil {
		row.Provisional = a.result.GetBool("provisional")
	}
	if row.Badges == nil {
		row.Badges = []string{}
	}
	flags, err := app.FindRecordsByFilter("flags", "assignment_task = {:at}", "created", 0, 0, dbx.Params{"at": a.at.Id})
	if err != nil {
		return row, err
	}
	for _, flag := range flags {
		row.Flags = append(row.Flags, FlagSummary{Kind: model.FlagKind(flag.GetString("kind")), Status: model.FlagStatus(flag.GetString("status"))})
	}
	return row, nil
}

type TrajectorySummary struct {
	Agents []model.Agent `json:"agents"`
	Events int           `json:"events"`
	Turns  int           `json:"turns"`
}

type FindingView struct {
	Source   model.FindingSource `json:"source"`
	Kind     string              `json:"kind"`
	Severity model.Severity      `json:"severity"`
	Ref      string              `json:"ref"`
	Message  string              `json:"message"`
	Public   bool                `json:"public"`
}

type AuditView struct {
	Actor   string         `json:"actor"`
	Action  string         `json:"action"`
	Before  map[string]any `json:"before"`
	After   map[string]any `json:"after"`
	Reason  string         `json:"reason"`
	Created string         `json:"created"`
}

type SubmissionDetail struct {
	SubmissionRow
	Diff       string               `json:"diff"`
	DiffStats  model.DiffStats      `json:"diff_stats"`
	Answers    []model.Answer       `json:"answers"`
	Trajectory *TrajectorySummary   `json:"trajectory"`
	Tests      *model.TestResults   `json:"tests"`
	Rules      *model.RuleResults   `json:"rules"`
	Metrics    *model.TaskMetrics   `json:"metrics"`
	Canary     *model.CanaryResult  `json:"canary"`
	Judge      *model.JudgeVerdicts `json:"judge"`
	Override   *model.Override      `json:"override"`
	Sandbox    model.SandboxLimits  `json:"sandbox"`
	Findings   []FindingView        `json:"findings"`
	Audit      []AuditView          `json:"audit"`
}

func showSubmission(e *core.RequestEvent) error {
	atID := e.Request.PathValue("id")
	submission, err := e.App.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": atID})
	if errors.Is(err, sql.ErrNoRows) {
		return errorJSON(e, http.StatusNotFound, "not_found", "unknown submission")
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	a, err := loadAssignment(e.App, atID)
	if err != nil {
		return e.InternalServerError("", err)
	}
	row, err := assignmentRow(e.App, submission, a)
	if err != nil {
		return e.InternalServerError("", err)
	}
	diff, trajectory, err := grade.LoadSubmissionContent(e.App, submission)
	if err != nil {
		return e.InternalServerError("", err)
	}
	detail := SubmissionDetail{SubmissionRow: row, Answers: []model.Answer{}, Findings: []FindingView{}, Audit: []AuditView{}}
	if len(diff) > maxDiffResponse {
		diff = diff[:maxDiffResponse]
	}
	detail.Diff = string(diff)
	detail.Sandbox = grade.TaskRecordLimits(a.task)
	_ = submission.UnmarshalJSONField("diff_stats", &detail.DiffStats)
	_ = submission.UnmarshalJSONField("answers", &detail.Answers)
	if t := trajectory; t != nil {
		summary := &TrajectorySummary{Agents: t.Agents, Events: len(t.Events)}
		for _, event := range t.Events {
			summary.Turns = max(summary.Turns, event.Turn)
		}
		detail.Trajectory = summary
	}
	result := a.result
	view := viewResult(result)
	detail.Tests, detail.Rules, detail.Metrics, detail.Canary, detail.Judge, detail.Override = view.Tests, view.Rules, view.Metrics, view.Canary, view.Judge, view.Override
	findings, err := e.App.FindRecordsByFilter("findings", "assignment_task = {:at}", "created", 0, 0, dbx.Params{"at": atID})
	if err != nil {
		return e.InternalServerError("", err)
	}
	for _, f := range findings {
		detail.Findings = append(detail.Findings, FindingView{
			Source: model.FindingSource(f.GetString("source")), Kind: f.GetString("kind"), Severity: model.Severity(f.GetString("severity")),
			Ref: f.GetString("ref"), Message: f.GetString("message"), Public: f.GetBool("public"),
		})
	}
	if result != nil {
		entries, err := e.App.FindRecordsByFilter("audit_log", "target = {:target}", "-created", 100, 0, dbx.Params{"target": "results/" + result.Id})
		if err != nil {
			return e.InternalServerError("", err)
		}
		for _, entry := range entries {
			item := AuditView{Actor: entry.GetString("actor"), Action: entry.GetString("action"), Reason: entry.GetString("reason"), Created: entry.GetDateTime("created").String()}
			_ = entry.UnmarshalJSONField("before", &item.Before)
			_ = entry.UnmarshalJSONField("after", &item.After)
			detail.Audit = append(detail.Audit, item)
		}
	}
	return e.JSON(http.StatusOK, detail)
}

type regradeRequest struct {
	Stages []model.JobKind `json:"stages"`
	Reason string          `json:"reason"`
}

func regrade(e *core.RequestEvent) error {
	atID := e.Request.PathValue("id")
	var body regradeRequest
	if e.Request.ContentLength > 0 {
		if err := e.BindBody(&body); err != nil {
			return errorJSON(e, http.StatusUnprocessableEntity, "invalid_payload", "stages must be a list of grading stages")
		}
	}
	stages := body.Stages
	if len(stages) == 0 {
		stages = DefaultRegradeStages
	}
	for _, stage := range stages {
		if !isRegradeStage(stage) {
			return errorJSON(e, http.StatusUnprocessableEntity, "invalid_payload", "unknown stage "+string(stage))
		}
	}
	if _, err := e.App.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": atID}); err != nil {
		return errorJSON(e, http.StatusNotFound, "not_found", "unknown submission")
	}
	var queued []string
	err := e.App.RunInTransaction(func(tx core.App) error {
		if err := worker.Restart(tx, atID, stages...); err != nil {
			return err
		}
		jobs, err := tx.FindRecordsByFilter(worker.JobsCollection, "assignment_task = {:at} && status = 'queued'", "run_after", 0, 0, dbx.Params{"at": atID})
		if err != nil {
			return err
		}
		for _, job := range jobs {
			queued = append(queued, job.Id)
		}
		result, err := tx.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID})
		if err != nil {
			return err
		}
		names := make([]string, len(stages))
		for i, stage := range stages {
			names[i] = string(stage)
		}
		return store.Audit(tx, e, store.AuditEntry{Action: "result.regrade", Target: "results/" + result.Id, After: map[string]any{"stages": names}, Reason: body.Reason})
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"jobs": queued})
}

func isRegradeStage(kind model.JobKind) bool {
	switch kind {
	case model.JobRules, model.JobTests, model.JobMetrics, model.JobJudge, model.JobScore:
		return true
	}
	return false
}

type overrideRequest struct {
	Total  *float64 `json:"total"`
	Reason string   `json:"reason"`
}

func putOverride(e *core.RequestEvent) error {
	var body overrideRequest
	if err := e.BindBody(&body); err != nil || body.Total == nil || *body.Total < 0 || *body.Total > MaxTotal || len(strings.TrimSpace(body.Reason)) < minOverrideReason {
		return errorJSON(e, http.StatusUnprocessableEntity, "invalid_payload", "total must be 0–100 and reason at least 10 characters")
	}
	actor, _ := e.Get(routes.ActorKey).(string)
	override := model.Override{Total: *body.Total, Reason: strings.TrimSpace(body.Reason), Actor: actor, At: time.Now().UTC()}
	return changeOverride(e, &override, "result.override")
}

func deleteOverride(e *core.RequestEvent) error {
	var body overrideRequest
	if e.Request.ContentLength > 0 {
		_ = e.BindBody(&body)
	}
	return changeOverride(e, nil, "result.override.clear", strings.TrimSpace(body.Reason))
}

func changeOverride(e *core.RequestEvent, override *model.Override, action string, reason ...string) error {
	atID := e.Request.PathValue("id")
	result, err := e.App.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID})
	if err != nil {
		return errorJSON(e, http.StatusNotFound, "not_found", "unknown result")
	}
	before := viewResult(result)
	beforeTotal := EffectiveTotal(before.Scores, before.Override)
	auditReason := strings.Join(reason, "")
	var value any
	if override != nil {
		value = override
		auditReason = override.Reason
	}
	err = e.App.RunInTransaction(func(tx core.App) error {
		if err := store.UpdateResult(tx, atID, map[string]any{"override": value}); err != nil {
			return err
		}
		if _, err := ScoreAssignment(tx, atID); err != nil {
			return err
		}
		updated, err := tx.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID})
		if err != nil {
			return err
		}
		after := viewResult(updated)
		if err := ProjectAssignment(tx, atID); err != nil {
			return err
		}
		return store.Audit(tx, e, store.AuditEntry{
			Action: action,
			Target: "results/" + result.Id,
			Before: map[string]any{"total": beforeTotal, "adjusted": before.Override != nil},
			After:  map[string]any{"total": EffectiveTotal(after.Scores, after.Override), "adjusted": after.Override != nil},
			Reason: auditReason,
		})
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	updated, err := e.App.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID})
	if err != nil {
		return e.InternalServerError("", err)
	}
	row, err := resultResponse(updated)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, row)
}

type ResultResponse struct {
	AssignmentTaskID string          `json:"assignment_task_id"`
	Stage            model.Stages    `json:"stage"`
	Scores           *model.Scores   `json:"scores"`
	Override         *model.Override `json:"override"`
	Total            float64         `json:"total"`
	Adjusted         bool            `json:"adjusted"`
	Badges           []string        `json:"badges"`
	Provisional      bool            `json:"provisional"`
}

func resultResponse(result *core.Record) (ResultResponse, error) {
	view := viewResult(result)
	return ResultResponse{
		AssignmentTaskID: result.GetString("assignment_task"),
		Stage:            view.Stage,
		Scores:           view.Scores,
		Override:         view.Override,
		Total:            EffectiveTotal(view.Scores, view.Override),
		Adjusted:         view.Override != nil,
		Badges:           view.Badges,
		Provisional:      result.GetBool("provisional"),
	}, nil
}
