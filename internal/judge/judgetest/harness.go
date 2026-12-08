package judgetest

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	pbcore "github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/judge"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/worker"
)

type Harness struct {
	App     pbcore.App
	Task    *pbcore.Record
	Session *pbcore.Record
}

func NewHarness(app pbcore.App, taskID string) (*Harness, error) {
	task, err := app.FindFirstRecordByFilter("tasks", "task_id = {:id}", dbx.Params{"id": taskID})
	if err != nil {
		return nil, fmt.Errorf("task %s: %w", taskID, err)
	}
	session, err := save(app, "sessions", map[string]any{"code": "JUDGE-" + strings.ToUpper(taskID), "title": "Judge", "status": "open", "n_tasks": 1, "public_board": true})
	if err != nil {
		return nil, err
	}
	return &Harness{App: app, Task: task, Session: session}, nil
}

func save(app pbcore.App, collection string, data map[string]any) (*pbcore.Record, error) {
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		return nil, err
	}
	record := pbcore.NewRecord(c)
	record.Load(data)
	return record, app.Save(record)
}

func (h *Harness) Participant(name string) (*pbcore.Record, error) {
	participant, err := save(h.App, "participants", map[string]any{"session": h.Session.Id, "email": strings.ToLower(name) + "@example.com", "display_name": name})
	if err != nil {
		return nil, err
	}
	run, err := save(h.App, "runs", map[string]any{"session": h.Session.Id, "participant": participant.Id, "status": "running", "started_at": time.Now().UTC().Add(-time.Hour)})
	if err != nil {
		return nil, err
	}
	return save(h.App, "assignment_tasks", map[string]any{
		"run": run.Id, "task": h.Task.Id, "content_hash": h.Task.GetString("content_hash"), "position": 1, "status": "submitted",
		"task_token": "amt_" + name, "canary_token": "ac_" + strings.ToLower(name),
	})
}

type Submission struct {
	Diff       string
	Trajectory *model.Trajectory
	Answers    []model.Answer
}

func (h *Harness) Submit(at *pbcore.Record, submission Submission) error {
	collection, err := h.App.FindCollectionByNameOrId("submissions")
	if err != nil {
		return err
	}
	record := pbcore.NewRecord(collection)
	record.Set("assignment_task", at.Id)
	record.Set("received_at", time.Now().UTC())
	record.Set("answers", submission.Answers)
	diffFile, err := filesystem.NewFileFromBytes([]byte(submission.Diff), "diff.patch")
	if err != nil {
		return err
	}
	record.Set("diff", diffFile)
	if submission.Trajectory != nil {
		var compressed bytes.Buffer
		gz := gzip.NewWriter(&compressed)
		if err := json.NewEncoder(gz).Encode(submission.Trajectory); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
		file, err := filesystem.NewFileFromBytes(compressed.Bytes(), "trajectory.json.gz")
		if err != nil {
			return err
		}
		record.Set("trajectory", file)
	}
	return h.App.Save(record)
}

func (h *Harness) CanaryURL(at *pbcore.Record) string {
	return canary.URL(config.From(h.App.Store()).PublicURL, at.GetString("canary_token"))
}

func (h *Harness) queuedJob(kind model.JobKind, atID string) (*pbcore.Record, error) {
	return h.App.FindFirstRecordByFilter(worker.JobsCollection, "kind = {:kind} && status = 'queued' && assignment_task = {:at}",
		dbx.Params{"kind": string(kind), "at": atID})
}

func (h *Harness) RunJudge(ctx context.Context, at *pbcore.Record) (*pbcore.Record, error) {
	job, err := h.queuedJob(model.JobJudge, at.Id)
	if err != nil {
		if err := worker.Enqueue(h.App, model.JobJudge, at.Id); err != nil {
			return nil, err
		}
		if job, err = h.queuedJob(model.JobJudge, at.Id); err != nil {
			return nil, err
		}
	}
	return job, h.finish(job, judge.JudgeJob(ctx, h.App, job))
}

func (h *Harness) RunConfirm(ctx context.Context, at *pbcore.Record) (bool, error) {
	job, err := h.queuedJob(model.JobInjectionConfirm, at.Id)
	if err != nil {
		return false, nil
	}
	return true, h.finish(job, judge.ConfirmJob(ctx, h.App, job))
}

func (h *Harness) finish(job *pbcore.Record, err error) error {
	if err != nil {
		return err
	}
	job.Set("status", string(model.JobDone))
	return h.App.Save(job)
}

func (h *Harness) Result(at *pbcore.Record) (model.JudgeVerdicts, *pbcore.Record, error) {
	var verdicts model.JudgeVerdicts
	record, err := h.App.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": at.Id})
	if err != nil {
		return verdicts, nil, err
	}
	err = record.UnmarshalJSONField("judge", &verdicts)
	return verdicts, record, err
}

func (h *Harness) Flag(at *pbcore.Record) (*pbcore.Record, error) {
	flag, err := h.App.FindFirstRecordByFilter("flags", "assignment_task = {:at} && kind = 'injection'", dbx.Params{"at": at.Id})
	if err != nil {
		return nil, nil
	}
	return flag, nil
}

func UseFake(t testing.TB) *Fake {
	fake := New()
	previous := judge.Default.Get()
	judge.Default.Use(fake.Transport())
	t.Cleanup(func() {
		judge.Default.Use(previous)
		fake.Close()
	})
	return fake
}
