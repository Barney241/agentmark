package worker

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/store"
)

var Stages = []model.JobKind{model.JobRules, model.JobTests, model.JobMetrics, model.JobJudge, model.JobScore}

func isStage(kind model.JobKind) bool { return slices.Contains(Stages, kind) }

func setStage(app core.App, atID string, kind model.JobKind, status model.StageStatus) error {
	return store.SetStage(app, atID, string(kind), status)
}

func Enqueue(app core.App, kind model.JobKind, atID string) error {
	return EnqueueAt(app, kind, atID, types.NowDateTime())
}

func EnqueueAt(app core.App, kind model.JobKind, atID string, runAfter types.DateTime) error {
	filter := "kind = {:kind} && status = 'queued' && assignment_task = {:at}"
	existing, err := app.FindFirstRecordByFilter(JobsCollection, filter, dbx.Params{"kind": string(kind), "at": atID})
	if err == nil {
		if runAfter.Before(existing.GetDateTime("run_after")) {
			existing.Set("run_after", runAfter)
			return app.Save(existing)
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	collection, err := app.FindCollectionByNameOrId(JobsCollection)
	if err != nil {
		return err
	}
	job := core.NewRecord(collection)
	job.Set("kind", string(kind))
	job.Set("assignment_task", atID)
	job.Set("status", string(model.JobQueued))
	job.Set("attempts", 0)
	job.Set("run_after", runAfter)
	return app.Save(job)
}

func Stage(app core.App, atID string) (model.Stages, error) {
	result, err := app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID})
	if err != nil {
		return model.Stages{}, err
	}
	var stages model.Stages
	_ = result.UnmarshalJSONField("stage", &stages)
	return stages, nil
}

func stageStatus(stages model.Stages, kind model.JobKind) model.StageStatus {
	switch kind {
	case model.JobRules:
		return stages.Rules
	case model.JobTests:
		return stages.Tests
	case model.JobMetrics:
		return stages.Metrics
	case model.JobJudge:
		return stages.Judge
	case model.JobScore:
		return stages.Score
	}
	return ""
}

func Advance(app core.App, finished model.JobKind, atID string) error {
	if atID == "" {
		return nil
	}
	from := finished
	switch {
	case finished == model.JobInjectionConfirm:
		from = model.JobJudge
	case finished == model.JobJudge:
		if pending, err := hasOpenJob(app, model.JobInjectionConfirm, atID); err != nil || pending {
			return err
		}
	case !isStage(finished):
		return nil
	}
	stages, err := Stage(app, atID)
	if err != nil {
		return err
	}
	next := NextStage(stages, from)
	if next == "" {
		return nil
	}
	return Enqueue(app, next, atID)
}

func NextStage(stages model.Stages, after model.JobKind) model.JobKind {
	start := slices.Index(Stages, after) + 1
	for _, kind := range Stages[start:] {
		if _, ok := jobs.Lookup(kind); !ok {
			continue
		}
		if kind != model.JobScore && stageStatus(stages, kind) == model.StageDone {
			continue
		}
		return kind
	}
	return ""
}

func hasOpenJob(app core.App, kind model.JobKind, atID string) (bool, error) {
	_, err := app.FindFirstRecordByFilter(JobsCollection, "kind = {:kind} && assignment_task = {:at} && (status = 'queued' || status = 'running')",
		dbx.Params{"kind": string(kind), "at": atID})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func StartPipeline(app core.App, atID string) error {
	for _, kind := range Stages {
		if err := setStage(app, atID, kind, model.StagePending); err != nil {
			return err
		}
	}
	return Enqueue(app, model.JobRules, atID)
}

func Restart(app core.App, atID string, kinds ...model.JobKind) error {
	earliest := -1
	for _, kind := range append(kinds, model.JobScore) {
		index := slices.Index(Stages, kind)
		if index < 0 {
			return fmt.Errorf("%q is not a grading stage", kind)
		}
		if err := setStage(app, atID, kind, model.StagePending); err != nil {
			return err
		}
		if earliest < 0 || index < earliest {
			earliest = index
		}
	}
	for _, kind := range Stages[earliest:] {
		if _, ok := jobs.Lookup(kind); ok {
			return Enqueue(app, kind, atID)
		}
	}
	return nil
}

func failureSource(kind model.JobKind) model.FindingSource {
	switch kind {
	case model.JobJudge, model.JobInjectionConfirm, model.JobSetupSummary:
		return model.FindingJudge
	case model.JobMetrics:
		return model.FindingMetrics
	}
	return model.FindingRules
}

const FindingKindJobFailed = "job_failed"

func recordFailure(app core.App, atID string, kind model.JobKind, message string) error {
	collection, err := app.FindCollectionByNameOrId("findings")
	if err != nil {
		return err
	}
	finding := core.NewRecord(collection)
	finding.Set("assignment_task", atID)
	finding.Set("source", string(failureSource(kind)))
	finding.Set("kind", FindingKindJobFailed)
	finding.Set("severity", string(model.SeverityBad))
	finding.Set("message", fmt.Sprintf("%s stage failed after %d attempts: %s", kind, len(RetryBackoff)+1, message))
	finding.Set("public", false)
	return app.Save(finding)
}

type JobHook func(app core.App, kind model.JobKind, atID string)

var (
	hooksMu  sync.RWMutex
	jobHooks []JobHook
)

func AfterJob(hook JobHook) {
	hooksMu.Lock()
	defer hooksMu.Unlock()
	jobHooks = append(jobHooks, hook)
}

func runJobHooks(app core.App, kind model.JobKind, atID string) {
	hooksMu.RLock()
	hooks := append([]JobHook(nil), jobHooks...)
	hooksMu.RUnlock()
	for _, hook := range hooks {
		hook(app, kind, atID)
	}
}
