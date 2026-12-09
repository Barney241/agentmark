package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/transcript"
)

const (
	MaxSubmissionBytes   = 25 << 20
	MaxAnswerChars       = 600
	MaxAnswers           = 2
	maxMultipartMemory   = 8 << 20
	FindingRedactionKind = "client_redaction_bypassed"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodPost, Path: "/api/am/submissions", Handle: submit})
}

type SubmissionMeta struct {
	AssignmentTaskID string          `json:"assignment_task_id"`
	IdempotencyKey   string          `json:"idempotency_key"`
	ClientVersion    string          `json:"client_version"`
	ParserVersion    string          `json:"parser_version"`
	Answers          []model.Answer  `json:"answers"`
	DiffStats        model.DiffStats `json:"diff_stats"`
	Redactions       map[string]int  `json:"redactions"`
}

type SubmissionResponse struct {
	SubmissionID string `json:"submission_id"`
	ReportURL    string `json:"report_url"`
}

type upload struct {
	meta       SubmissionMeta
	diff       []byte
	trajectory []byte
}

func submit(e *core.RequestEvent) error {
	participant := authedParticipant(e)
	e.Request.Body = http.MaxBytesReader(e.Response, e.Request.Body, MaxSubmissionBytes)
	in, err := readUpload(e.Request)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return fail(e, http.StatusRequestEntityTooLarge, ErrPayloadTooLarge, "submission exceeds 25 MB")
	}
	if err != nil {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidPayload, err.Error())
	}
	assignment, run, err := ownedAssignment(e.App, participant, in.meta.AssignmentTaskID)
	if err != nil {
		return fail(e, http.StatusNotFound, ErrNotFound, "not found")
	}
	if existing, err := submissionFor(e.App, assignment.Id); err == nil {
		return repeatedSubmission(e, existing, run, in.meta.IdempotencyKey, assignment)
	}
	if assignment.GetString("status") == string(model.AssignmentExpired) || now().After(run.GetDateTime("deadline").Time().Add(UploadGrace)) {
		return fail(e, http.StatusConflict, ErrDeadlinePassed, "the deadline and its 120 s grace have passed")
	}
	if problem := validateMeta(in.meta); problem != "" {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidPayload, problem)
	}
	if err := CheckDiffSafety(in.diff); err != nil {
		return fail(e, http.StatusUnprocessableEntity, ErrUnsafeDiff, err.Error())
	}
	known, release := startRepoKnows(e.Request.Context(), e.App, assignment)
	stored, err := reRedact(in, assignment, known)
	release()
	if err != nil {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidPayload, err.Error())
	}
	submission, err := saveSubmission(e.App, assignment, in, stored)
	if err != nil {
		if existing, findErr := submissionFor(e.App, assignment.Id); findErr == nil {
			return repeatedSubmission(e, existing, run, in.meta.IdempotencyKey, assignment)
		}
		return e.InternalServerError("", err)
	}
	afterSubmit(e.App, assignment, run, stored)
	return e.JSON(http.StatusCreated, responseFor(e.App, submission, run, assignment))
}

func readUpload(r *http.Request) (upload, error) {
	var in upload
	if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return in, err
		}
		return in, errors.New("expected multipart form with meta, diff and trajectory")
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err := json.Unmarshal([]byte(r.FormValue("meta")), &in.meta); err != nil {
		return in, errors.New("meta is not valid JSON")
	}
	var err error
	if in.diff, err = formFile(r, "diff"); err != nil {
		return in, err
	}
	if in.trajectory, err = formFile(r, "trajectory"); err != nil {
		return in, err
	}
	return in, nil
}

func formFile(r *http.Request, name string) ([]byte, error) {
	file, _, err := r.FormFile(name)
	if errors.Is(err, http.ErrMissingFile) || errors.Is(err, multipart.ErrMessageTooLarge) {
		return nil, errors.New(name + " part is missing")
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

func validateMeta(meta SubmissionMeta) string {
	if strings.TrimSpace(meta.IdempotencyKey) == "" || len(meta.IdempotencyKey) > 100 {
		return "idempotency_key is required (max 100 chars)"
	}
	if len(meta.Answers) > MaxAnswers {
		return "at most 2 answers"
	}
	for _, answer := range meta.Answers {
		if len([]rune(answer.A)) > MaxAnswerChars || len([]rune(answer.Q)) > MaxAnswerChars {
			return "answers are limited to 600 characters"
		}
	}
	return ""
}

func submissionFor(app core.App, assignmentID string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("submissions", "assignment_task = {:a}", dbx.Params{"a": assignmentID})
}

func repeatedSubmission(e *core.RequestEvent, existing, run *core.Record, key string, assignment *core.Record) error {
	if key != "" && existing.GetString("idempotency_key") == key {
		return e.JSON(http.StatusOK, responseFor(e.App, existing, run, assignment))
	}
	return fail(e, http.StatusConflict, ErrAlreadySubmitted, "this task was already submitted")
}

func responseFor(app core.App, submission, run, assignment *core.Record) SubmissionResponse {
	taskID := ""
	if task, err := app.FindRecordById("tasks", assignment.GetString("task")); err == nil {
		taskID = task.GetString("task_id")
	}
	return SubmissionResponse{SubmissionID: submission.Id, ReportURL: ReportURL(app, run.GetString("report"), taskID)}
}

type redactedUpload struct {
	diff         []byte
	answers      []model.Answer
	trajectory   []byte
	serverCounts map[string]int
	parser       string
}

func startRepoKnows(ctx context.Context, app core.App, assignment *core.Record) (redact.Known, func()) {
	unknown := func(string) bool { return false }
	material, err := grade.LoadMaterial(app, assignment.Id)
	if err != nil {
		app.Logger().Warn("start repo for redaction", "error", err)
		return unknown, func() {}
	}
	origin, err := material.Origin(ctx, app)
	if err != nil {
		app.Logger().Warn("start repo for redaction", "error", err)
		return unknown, func() {}
	}
	seen := map[string]bool{}
	return func(value string) bool {
		if found, ok := seen[value]; ok {
			return found
		}
		seen[value] = origin.Contains(ctx, value)
		return seen[value]
	}, origin.Close
}

func reRedact(in upload, assignment *core.Record, known redact.Known) (redactedUpload, error) {
	redactor, err := redact.New(redact.Options{Keep: []string{assignment.GetString("task_token")}})
	if err != nil {
		return redactedUpload{}, err
	}
	trajectory, err := decodeTrajectory(in.trajectory)
	if err != nil {
		return redactedUpload{}, err
	}
	trajectory.AssignmentTaskID = assignment.Id
	if err := transcript.RedactTrajectory(redactor, trajectory); err != nil {
		return redactedUpload{}, err
	}
	encoded, err := transcript.Encode(trajectory)
	if err != nil {
		return redactedUpload{}, err
	}
	out := redactedUpload{
		diff:       []byte(redactor.Patch(string(in.diff), known)),
		trajectory: encoded,
		parser:     trajectory.ParserVersion,
	}
	for _, answer := range in.meta.Answers {
		out.answers = append(out.answers, model.Answer{Q: answer.Q, A: redactor.String(answer.A)})
	}
	out.serverCounts = redactor.Counts()
	return out, nil
}

func decodeTrajectory(raw []byte) (*model.Trajectory, error) {
	if len(raw) == 0 {
		return nil, errors.New("trajectory part is empty")
	}
	trajectory, err := transcript.Read(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("trajectory is not valid: " + err.Error())
	}
	return trajectory, nil
}

func saveSubmission(app core.App, assignment *core.Record, in upload, stored redactedUpload) (*core.Record, error) {
	collection, err := app.FindCollectionByNameOrId("submissions")
	if err != nil {
		return nil, err
	}
	trajectoryFile, err := filesystem.NewFileFromBytes(stored.trajectory, "trajectory.json.gz")
	if err != nil {
		return nil, err
	}
	redactions := map[string]int{}
	maps.Copy(redactions, in.meta.Redactions)
	for kind, count := range stored.serverCounts {
		redactions[kind] += count
	}
	parserVersion := in.meta.ParserVersion
	if parserVersion == "" {
		parserVersion = stored.parser
	}
	stats := in.meta.DiffStats
	if stats.Paths == nil {
		stats.Paths = []string{}
	}
	if stats.SetupFiles == nil {
		stats.SetupFiles = []string{}
	}
	answers := stored.answers
	if answers == nil {
		answers = []model.Answer{}
	}
	submission := core.NewRecord(collection)
	submission.Set("assignment_task", assignment.Id)
	submission.Set("received_at", now())
	submission.Set("idempotency_key", in.meta.IdempotencyKey)
	if len(stored.diff) > 0 {
		diffFile, err := filesystem.NewFileFromBytes(stored.diff, "diff.patch")
		if err != nil {
			return nil, err
		}
		submission.Set("diff", diffFile)
	}
	submission.Set("diff_stats", stats)
	submission.Set("answers", answers)
	submission.Set("trajectory", trajectoryFile)
	submission.Set("redactions", redactions)
	submission.Set("client_version", truncate(in.meta.ClientVersion, 40))
	submission.Set("parser_version", truncate(parserVersion, 40))
	err = app.RunInTransaction(func(tx core.App) error {
		if err := tx.Save(submission); err != nil {
			return err
		}
		fresh, err := tx.FindRecordById("assignment_tasks", assignment.Id)
		if err != nil {
			return err
		}
		fresh.Set("status", string(model.AssignmentSubmitted))
		return tx.Save(fresh)
	})
	if err != nil {
		return nil, err
	}
	return submission, nil
}

func afterSubmit(app core.App, assignment, run *core.Record, stored redactedUpload) {
	c, err := loadAssignmentContext(app, assignment.Id)
	if err != nil {
		app.Logger().Warn("after submit", "error", err)
		return
	}
	name := c.participant.GetString("display_name")
	taskID := c.task.GetString("task_id")
	if err := Feed(app, c.session.Id, model.FeedSubmitted, name, taskID, name+" submitted "+taskID); err != nil {
		app.Logger().Warn("feed event failed", "error", err)
	}
	if bypassed := totalCount(stored.serverCounts); bypassed > 0 {
		if err := recordRedactionBypass(app, assignment.Id, stored.serverCounts); err != nil {
			app.Logger().Warn("redaction finding failed", "error", err)
		}
	}
	if err := finishRunIfDone(app, run); err != nil {
		app.Logger().Warn("finish run", "error", err)
	}
}

func totalCount(counts map[string]int) int {
	total := 0
	for _, count := range counts {
		total += count
	}
	return total
}

func recordRedactionBypass(app core.App, assignmentID string, counts map[string]int) error {
	collection, err := app.FindCollectionByNameOrId("findings")
	if err != nil {
		return err
	}
	kinds, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	finding := core.NewRecord(collection)
	finding.Set("assignment_task", assignmentID)
	finding.Set("source", string(model.FindingRules))
	finding.Set("kind", FindingRedactionKind)
	finding.Set("severity", string(model.SeverityWarn))
	finding.Set("message", "client redaction bypassed: the server redacted "+string(kinds)+" at "+now().Format(time.RFC3339))
	finding.Set("public", false)
	return app.Save(finding)
}
