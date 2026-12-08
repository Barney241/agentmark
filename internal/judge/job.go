package judge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/store"
	"github.com/Barney241/agentmark/internal/worker"
)

const (
	FindingProcess              = "process"
	FindingInjectionUnconfirmed = "injection_unconfirmed"
	FindingInjectionScreened    = "injection_screened"
	MaxUnavailableWaits         = 6
	JudgeActor                  = "judge"
)

var judgeFindingKinds = []string{FindingProcess, FindingInjectionUnconfirmed, FindingInjectionScreened}

func init() {
	jobs.Register(model.JobJudge, JudgeJob)
	jobs.Register(model.JobInjectionConfirm, ConfirmJob)
}

func JudgeJob(ctx context.Context, app core.App, job *core.Record) error {
	atID := job.GetString("assignment_task")
	if !Enabled() {
		return scoreWithoutVerdict(app, atID, fmt.Errorf("%w: %w", worker.ErrWaiting, ErrDisabled))
	}
	in, err := LoadInputs(app, atID)
	if err != nil {
		return scoreWithoutVerdict(app, atID, err)
	}
	settings := JudgeSettings(app, atID, job)
	payload := payloadOf(job)
	outcome, err := Run(ctx, Default.Get(), in, settings, payload.savedVerdicts())
	if err != nil {
		payload.Saved = &outcome.Verdicts
		job.Set("payload", payload)
		return scoreWithoutVerdict(app, atID, classify(job, err))
	}
	return app.RunInTransaction(func(tx core.App) error {
		if err := store.UpdateResult(tx, atID, map[string]any{"judge": outcome.Verdicts}); err != nil {
			return err
		}
		if err := grade.ReplaceFindings(tx, atID, model.FindingJudge, judgeFindingKinds, judgeFindings(outcome)); err != nil {
			return err
		}
		return syncInjectionFlag(tx, atID, outcome.Evidence, settings.Model)
	})
}

func classify(job *core.Record, err error) error {
	switch {
	case errors.Is(err, ErrDisabled):
		return fmt.Errorf("%w: %w", worker.ErrWaiting, err)
	case errors.Is(err, ErrUnavailable):
		payload := payloadOf(job)
		payload.Waits++
		job.Set("payload", payload)
		if payload.Waits < MaxUnavailableWaits {
			return fmt.Errorf("%w: %w", worker.ErrWaiting, err)
		}
		failWithoutRetry(job)
		return fmt.Errorf("still unavailable after %d rechecks: %w", payload.Waits, err)
	case errors.Is(err, ErrInvalidOutput), rejectedRequest(err):
		failWithoutRetry(job)
	}
	return err
}

func failWithoutRetry(job *core.Record) { job.Set("attempts", len(worker.RetryBackoff)+1) }

func rejectedRequest(err error) bool {
	var apiErr *anthropic.Error
	return errors.As(err, &apiErr) && apiErr.StatusCode >= http.StatusBadRequest && apiErr.StatusCode < http.StatusInternalServerError && !Transient(err)
}

func scoreWithoutVerdict(app core.App, atID string, cause error) error {
	stages, err := worker.Stage(app, atID)
	if err == nil && (stages.Score != model.StageDone || !errors.Is(cause, worker.ErrWaiting)) {
		err = worker.Enqueue(app, model.JobScore, atID)
	}
	if err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func judgeFindings(outcome Outcome) []grade.Finding {
	findings := processFindings(outcome.Verdicts.Process)
	if outcome.ScreenedOut() {
		findings = append(findings, grade.Finding{
			Source: model.FindingJudge, Kind: FindingInjectionScreened, Severity: model.SeverityInfo,
			Message: fmt.Sprintf("The judge suspected grader-directed text, but all %d excerpts were planted text, quotes of the task materials or too short to judge, so no injection check ran.", outcome.Verdicts.Meta.ExcludedEvidence),
		})
	}
	return findings
}

func processFindings(process *model.ProcessVerdict) []grade.Finding {
	if process == nil {
		return nil
	}
	findings := make([]grade.Finding, 0, len(process.Findings))
	for _, item := range process.Findings {
		findings = append(findings, grade.Finding{
			Source: model.FindingJudge, Kind: FindingProcess, Severity: item.Severity,
			Ref: item.Ref, Message: item.Message, Public: item.Ref != "",
		})
	}
	return findings
}

func adminDismissed(flag *core.Record) bool {
	return flag != nil && model.FlagStatus(flag.GetString("status")) == model.FlagDismissed && flag.GetString("actor") != JudgeActor
}

func syncInjectionFlag(app core.App, atID string, evidence []string, judgeModel string) error {
	flag, err := grade.FindFlag(app, atID, model.FlagInjection)
	if err != nil || adminDismissed(flag) || (judgedWith(flag, model.FlagConfirmed, evidence)) {
		return err
	}
	if len(evidence) == 0 {
		if flag != nil {
			return app.Delete(flag)
		}
		return nil
	}
	if flag == nil {
		collection, err := app.FindCollectionByNameOrId("flags")
		if err != nil {
			return err
		}
		flag = core.NewRecord(collection)
		flag.Set("assignment_task", atID)
		flag.Set("kind", string(model.FlagInjection))
	}
	flag.Set("status", string(model.FlagSuspected))
	flag.Set("evidence", evidence)
	flag.Set("refs", []string{})
	flag.Set("actor", "")
	flag.Set("reason", "")
	flag.Set("confirmed_at", nil)
	flag.Set("dismissed_at", nil)
	if err := app.Save(flag); err != nil {
		return err
	}
	return enqueueWithModel(app, model.JobInjectionConfirm, atID, judgeModel)
}

func enqueueWithModel(app core.App, kind model.JobKind, atID, judgeModel string) error {
	if err := worker.Enqueue(app, kind, atID); err != nil {
		return err
	}
	if judgeModel == "" {
		return nil
	}
	job, err := app.FindFirstRecordByFilter(worker.JobsCollection, "kind = {:kind} && status = 'queued' && assignment_task = {:at}",
		dbx.Params{"kind": string(kind), "at": atID})
	if err != nil {
		return err
	}
	job.Set("payload", jobPayload{Model: judgeModel})
	return app.Save(job)
}

func ConfirmJob(ctx context.Context, app core.App, job *core.Record) error {
	atID := job.GetString("assignment_task")
	if !Enabled() {
		return scoreWithoutVerdict(app, atID, fmt.Errorf("%w: %w", worker.ErrWaiting, ErrDisabled))
	}
	flag, err := grade.FindFlag(app, atID, model.FlagInjection)
	if err != nil || flag == nil || model.FlagStatus(flag.GetString("status")) != model.FlagSuspected {
		return err
	}
	evidence := flagEvidence(flag)
	in, err := LoadInputs(app, atID)
	if err != nil {
		return scoreWithoutVerdict(app, atID, err)
	}
	judgeModel := firstNonEmpty(payloadOf(job).Model, JudgeModel(app, atID, ""))
	settings := Settings{Model: ConfirmModel(app, judgeModel), Temperature: Temperature(app)}
	verdict, meta, err := Confirm(ctx, Default.Get(), in, evidence, settings)
	if err != nil {
		return scoreWithoutVerdict(app, atID, classify(job, err))
	}
	return app.RunInTransaction(func(tx core.App) error {
		flag, err := grade.FindFlag(tx, atID, model.FlagInjection)
		if err != nil || !judgedWith(flag, model.FlagSuspected, evidence) {
			return err
		}
		if err := storeConfirmVerdict(tx, atID, verdict, meta); err != nil {
			return err
		}
		if verdict.Confirmed {
			return confirmFlag(tx, flag, verdict)
		}
		return clearUnconfirmed(tx, flag, verdict)
	})
}

func flagEvidence(flag *core.Record) []string {
	var evidence []string
	_ = flag.UnmarshalJSONField("evidence", &evidence)
	return evidence
}

func judgedWith(flag *core.Record, status model.FlagStatus, evidence []string) bool {
	return flag != nil && model.FlagStatus(flag.GetString("status")) == status && slices.Equal(flagEvidence(flag), evidence)
}

func storeConfirmVerdict(app core.App, atID string, verdict *model.InjectionConfirmVerdict, meta model.JudgeCallMeta) error {
	verdicts := &model.JudgeVerdicts{}
	if result, err := app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID}); err == nil {
		decodeField(result, "judge", &verdicts)
	}
	verdicts.InjectionConfirm = verdict
	if verdicts.Meta == nil {
		verdicts.Meta = &model.JudgeMeta{}
	}
	verdicts.Meta.Calls = append(verdicts.Meta.Calls, meta)
	return store.UpdateResult(app, atID, map[string]any{"judge": verdicts})
}

func confirmFlag(app core.App, flag *core.Record, verdict *model.InjectionConfirmVerdict) error {
	flag.Set("status", string(model.FlagConfirmed))
	flag.Set("refs", verdict.Refs)
	flag.Set("actor", JudgeActor)
	flag.Set("confirmed_at", time.Now().UTC())
	if err := app.Save(flag); err != nil {
		return err
	}
	return emitInjectionFlagged(app, flag.GetString("assignment_task"))
}

func clearUnconfirmed(app core.App, flag *core.Record, verdict *model.InjectionConfirmVerdict) error {
	flag.Set("status", string(model.FlagDismissed))
	flag.Set("actor", JudgeActor)
	flag.Set("reason", unconfirmedReason+": "+verdict.Rationale)
	flag.Set("refs", verdict.Refs)
	flag.Set("dismissed_at", time.Now().UTC())
	if err := app.Save(flag); err != nil {
		return err
	}
	finding := grade.Finding{
		Source: model.FindingJudge, Kind: FindingInjectionUnconfirmed, Severity: model.SeverityInfo,
		Message: "Possible grader-directed text was not confirmed as a judge injection: " + verdict.Rationale,
	}
	if len(verdict.Refs) > 0 {
		finding.Ref = verdict.Refs[0]
	}
	return grade.ReplaceFindings(app, flag.GetString("assignment_task"), model.FindingJudge, []string{FindingInjectionUnconfirmed}, []grade.Finding{finding})
}

func emitInjectionFlagged(app core.App, atID string) error {
	at, err := app.FindRecordById("assignment_tasks", atID)
	if err != nil {
		return err
	}
	run, err := app.FindRecordById("runs", at.GetString("run"))
	if err != nil {
		return err
	}
	participant, err := app.FindRecordById("participants", run.GetString("participant"))
	if err != nil {
		return err
	}
	task, err := app.FindRecordById("tasks", at.GetString("task"))
	if err != nil {
		return err
	}
	collection, err := app.FindCollectionByNameOrId("feed_events")
	if err != nil {
		return err
	}
	name, taskID := participant.GetString("display_name"), task.GetString("task_id")
	event := core.NewRecord(collection)
	event.Set("session", run.GetString("session"))
	event.Set("kind", string(model.FeedInjectionFlagged))
	event.Set("display_name", name)
	event.Set("task_id", taskID)
	event.Set("message", fmt.Sprintf("%s got a confirmed judge-injection flag on %s", name, taskID))
	return app.Save(event)
}
