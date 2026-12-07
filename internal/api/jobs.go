package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/taskpack"
)

const SkippedAlreadySubmitted = "skipped: already submitted"

var ErrNoInterrupt = errors.New("task has no interrupt.md")

func init() {
	jobs.Register(model.JobExpire, expireJob)
	jobs.Register(model.JobInterrupt, interruptJob)
}

func QueueJob(app core.App, kind model.JobKind, assignmentID string, runAfter time.Time, payload map[string]any) error {
	collection, err := app.FindCollectionByNameOrId("jobs")
	if err != nil {
		return err
	}
	job := core.NewRecord(collection)
	job.Set("kind", string(kind))
	if assignmentID != "" {
		job.Set("assignment_task", assignmentID)
	}
	job.Set("status", string(model.JobQueued))
	job.Set("run_after", runAfter)
	if payload != nil {
		job.Set("payload", payload)
	}
	return app.Save(job)
}

func rescheduleRunJobs(app core.App, run *core.Record) error {
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "", 0, 0, dbx.Params{"r": run.Id})
	if err != nil {
		return err
	}
	startedAt := run.GetDateTime("started_at").Time()
	expireAt := run.GetDateTime("deadline").Time().Add(UploadGrace)
	for _, assignment := range assignments {
		queued, err := app.FindRecordsByFilter("jobs", "assignment_task = {:a} && status = 'queued' && (kind = 'expire' || kind = 'interrupt')",
			"", 0, 0, dbx.Params{"a": assignment.Id})
		if err != nil {
			return err
		}
		for _, job := range queued {
			switch model.JobKind(job.GetString("kind")) {
			case model.JobExpire:
				job.Set("run_after", expireAt)
			case model.JobInterrupt:
				var payload struct {
					AfterMin *int `json:"after_min"`
				}
				if job.UnmarshalJSONField("payload", &payload) != nil || payload.AfterMin == nil {
					continue
				}
				job.Set("run_after", startedAt.Add(time.Duration(*payload.AfterMin)*time.Minute))
			}
			if err := app.Save(job); err != nil {
				return err
			}
		}
	}
	return nil
}

func RecomputeDeadlines(app core.App, session *core.Record) error {
	runs, err := app.FindRecordsByFilter("runs", "session = {:s} && status = 'running'", "", 0, 0, dbx.Params{"s": session.Id})
	if err != nil {
		return err
	}
	for _, run := range runs {
		run.Set("deadline", Deadline(session, run.GetDateTime("started_at").Time()))
		if err := app.Save(run); err != nil {
			return err
		}
		if err := rescheduleRunJobs(app, run); err != nil {
			return err
		}
	}
	return nil
}

type assignmentContext struct {
	assignment  *core.Record
	run         *core.Record
	session     *core.Record
	participant *core.Record
	task        *core.Record
}

func loadAssignmentContext(app core.App, assignmentID string) (assignmentContext, error) {
	var c assignmentContext
	var err error
	if c.assignment, err = app.FindRecordById("assignment_tasks", assignmentID); err != nil {
		return c, err
	}
	if c.run, err = app.FindRecordById("runs", c.assignment.GetString("run")); err != nil {
		return c, err
	}
	if c.session, err = app.FindRecordById("sessions", c.run.GetString("session")); err != nil {
		return c, err
	}
	if c.participant, err = app.FindRecordById("participants", c.run.GetString("participant")); err != nil {
		return c, err
	}
	c.task, err = app.FindRecordById("tasks", c.assignment.GetString("task"))
	return c, err
}

func (c assignmentContext) withdrawn() bool {
	return c.run.GetString("status") == string(model.RunReset) || c.participant.GetBool("deleted")
}

func isSubmitted(status string) bool {
	switch model.AssignmentStatus(status) {
	case model.AssignmentSubmitted, model.AssignmentGrading, model.AssignmentGraded:
		return true
	}
	return false
}

func expireJob(_ context.Context, app core.App, job *core.Record) error {
	c, err := loadAssignmentContext(app, job.GetString("assignment_task"))
	if err != nil {
		return err
	}
	if c.withdrawn() {
		return nil
	}
	due := c.run.GetDateTime("deadline").Time().Add(UploadGrace)
	if now().Before(due) {
		return QueueJob(app, model.JobExpire, c.assignment.Id, due, nil)
	}
	_, err = expireAssignment(app, c)
	return err
}

func expireAssignment(app core.App, c assignmentContext) (bool, error) {
	status := c.assignment.GetString("status")
	if isSubmitted(status) || status == string(model.AssignmentExpired) {
		return false, nil
	}
	c.assignment.Set("status", string(model.AssignmentExpired))
	if err := app.Save(c.assignment); err != nil {
		return false, err
	}
	name := c.participant.GetString("display_name")
	taskID := c.task.GetString("task_id")
	if err := Feed(app, c.session.Id, model.FeedExpired, name, taskID, name+" ran out of time on "+taskID); err != nil {
		return false, err
	}
	if err := QueueJob(app, model.JobScore, c.assignment.Id, now(), nil); err != nil {
		return false, err
	}
	return true, finishRunIfDone(app, c.run)
}

func CloseRun(app core.App, run *core.Record, closedAt time.Time) error {
	if run.GetDateTime("deadline").Time().After(closedAt) {
		run.Set("deadline", closedAt)
		if err := app.Save(run); err != nil {
			return err
		}
	}
	expireAt := run.GetDateTime("deadline").Time().Add(UploadGrace)
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "", 0, 0, dbx.Params{"r": run.Id})
	if err != nil {
		return err
	}
	for _, assignment := range assignments {
		status := assignment.GetString("status")
		if isSubmitted(status) || status == string(model.AssignmentExpired) {
			continue
		}
		queued, err := app.FindRecordsByFilter("jobs", "assignment_task = {:a} && status = 'queued' && kind = 'expire'", "", 0, 0, dbx.Params{"a": assignment.Id})
		if err != nil {
			return err
		}
		if len(queued) == 0 {
			if err := QueueJob(app, model.JobExpire, assignment.Id, expireAt, nil); err != nil {
				return err
			}
		}
		for _, job := range queued {
			job.Set("run_after", expireAt)
			if err := app.Save(job); err != nil {
				return err
			}
		}
	}
	return nil
}

func finishRunIfDone(app core.App, run *core.Record) error {
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "", 0, 0, dbx.Params{"r": run.Id})
	if err != nil {
		return err
	}
	expired := false
	for _, assignment := range assignments {
		status := assignment.GetString("status")
		switch {
		case status == string(model.AssignmentExpired):
			expired = true
		case !isSubmitted(status):
			return nil
		}
	}
	fresh, err := app.FindRecordById("runs", run.Id)
	if err != nil || fresh.GetString("status") != string(model.RunRunning) {
		return err
	}
	if expired {
		fresh.Set("status", string(model.RunExpired))
	} else {
		fresh.Set("status", string(model.RunFinished))
	}
	return app.Save(fresh)
}

func interruptJob(_ context.Context, app core.App, job *core.Record) error {
	c, err := loadAssignmentContext(app, job.GetString("assignment_task"))
	if err != nil {
		return err
	}
	if c.withdrawn() {
		return nil
	}
	var payload struct {
		AfterMin *int `json:"after_min"`
	}
	if job.UnmarshalJSONField("payload", &payload) == nil && payload.AfterMin != nil {
		due := c.run.GetDateTime("started_at").Time().Add(time.Duration(*payload.AfterMin) * time.Minute)
		if now().Before(due) {
			return QueueJob(app, model.JobInterrupt, c.assignment.Id, due, map[string]any{"after_min": *payload.AfterMin})
		}
	}
	outcome, err := deliverInterrupt(app, c)
	if err != nil {
		return err
	}
	if outcome != "" {
		job.Set("error", outcome)
		return app.Save(job)
	}
	return nil
}

func DeliverInterrupt(app core.App, assignmentID string) (string, error) {
	c, err := loadAssignmentContext(app, assignmentID)
	if err != nil {
		return "", err
	}
	return deliverInterrupt(app, c)
}

func deliverInterrupt(app core.App, c assignmentContext) (string, error) {
	if !c.task.GetBool("has_interrupt") {
		return "", ErrNoInterrupt
	}
	if isSubmitted(c.assignment.GetString("status")) {
		return SkippedAlreadySubmitted, nil
	}
	if !c.assignment.GetDateTime("interrupt_at").IsZero() {
		return "skipped: already delivered", nil
	}
	c.assignment.Set("interrupt_at", now())
	if err := app.Save(c.assignment); err != nil {
		return "", err
	}
	name := c.participant.GetString("display_name")
	taskID := c.task.GetString("task_id")
	return "", Feed(app, c.session.Id, model.FeedInterrupt, name, taskID, name+" got an update on "+taskID)
}

func interruptText(app core.App, assignment, taskRecord *core.Record) (string, error) {
	dir := snapshotDir(app, taskRecord, assignment.GetString("content_hash"))
	raw, err := os.ReadFile(filepath.Join(dir, taskpack.InterruptFile))
	if err != nil {
		return "", fmt.Errorf("read interrupt: %w", err)
	}
	return strings.TrimSpace(string(raw)), nil
}
