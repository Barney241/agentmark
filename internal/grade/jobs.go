package grade

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/store"
	"github.com/Barney241/agentmark/internal/worker"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	MessageDiffNotApplied = "diff did not apply"
	MessageBuildFailed    = "build failed"
	MessageTimedOut       = "tests timed out"
	GradeJudge            = "judge"
)

var (
	ruleFindingKinds = []string{FindingKindTestsTouched, FindingKindShadowed, FindingKindScopeCreep, FindingKindLargeDiff,
		FindingKindUnexplained, FindingKindNoTranscript, FindingKindLookup}
	testFindingKinds = []string{FindingKindApply, FindingKindBuild, FindingKindTimeout}
)

func init() {
	jobs.Register(model.JobRules, RulesJob)
	jobs.Register(model.JobTests, TestsJob)
}

func RulesJob(ctx context.Context, app core.App, job *core.Record) error {
	atID := job.GetString("assignment_task")
	m, err := LoadMaterial(app, atID)
	if err != nil {
		return err
	}
	if err := setAssignmentStatus(app, m.AssignmentTask, model.AssignmentGrading); err != nil {
		return err
	}
	origin, err := m.Origin(ctx, app)
	if err != nil {
		return err
	}
	defer origin.Close()
	rootPaths, err := origin.RootPaths(ctx)
	if err != nil {
		return err
	}
	hidden, err := m.Hidden()
	if err != nil {
		return err
	}
	plan := taskpack.PlanFiles(hidden, m.Task.Definition.Runners)
	results, findings := EvaluateRules(RulesInput{
		Diff:       ParseDiff(m.Diff),
		RootPaths:  rootPaths,
		Task:       m.Task.Definition,
		Hidden:     hidden,
		HiddenDirs: plan.HiddenDirs(),
		Solution:   m.Solution(),
		Trajectory: m.Trajectory,
	})
	return app.RunInTransaction(func(tx core.App) error {
		duplicates, err := reportedDuplicates(tx, atID)
		if err != nil {
			return err
		}
		results.TestTamper = append(results.TestTamper, DuplicateEvidence(duplicates)...)
		if err := store.UpdateResult(tx, atID, map[string]any{"rules": results}); err != nil {
			return err
		}
		if err := ReplaceFindings(tx, atID, model.FindingRules, ruleFindingKinds, findings); err != nil {
			return err
		}
		return SyncTamperFlag(tx, atID, results.TestTamper)
	})
}

func TestsJob(ctx context.Context, app core.App, job *core.Record) error {
	atID := job.GetString("assignment_task")
	m, err := LoadMaterial(app, atID)
	if err != nil {
		return err
	}
	if m.Task.Definition.Grade == GradeJudge {
		return nil
	}
	origin, err := m.Origin(ctx, app)
	if err != nil {
		return err
	}
	defer origin.Close()
	graded, err := Grade(ctx, Default.Get(), Attempt{JobID: job.Id, Task: m.Task, Origin: origin, Diff: m.Diff})
	if errors.Is(err, registry.ErrNotImplemented) {
		return fmt.Errorf("%w: %w: no grading sandbox", worker.ErrWaiting, ErrDockerUnavailable)
	}
	if err != nil {
		return err
	}
	tests, findings := TestResultsOf(graded)
	return app.RunInTransaction(func(tx core.App) error {
		if err := store.UpdateResult(tx, atID, map[string]any{"tests": tests}); err != nil {
			return err
		}
		if err := ReplaceFindings(tx, atID, model.FindingRules, testFindingKinds, findings); err != nil {
			return err
		}
		return recordDuplicates(tx, atID, graded.Outcome.Duplicates)
	})
}

func TestResultsOf(graded Graded) (model.TestResults, []Finding) {
	outcome := graded.Outcome
	tests := model.TestResults{
		Passed:     outcome.Passed,
		Total:      outcome.Expected,
		Cases:      make([]model.CaseResult, 0, len(outcome.Cases)),
		BuildOK:    graded.Ran() && outcome.BuildOK,
		LogTail:    graded.Run.LogTail,
		TimedOut:   outcome.TimedOut,
		Applied:    graded.Ran(),
		Duplicates: outcome.Duplicates,
	}
	for _, c := range outcome.Cases {
		tests.Cases = append(tests.Cases, model.CaseResult{Name: c.Name, Passed: c.Passed})
	}
	if !tests.BuildOK || tests.TimedOut {
		tests.Passed = 0
	}
	var findings []Finding
	switch {
	case !graded.Ran():
		tests.LogTail = graded.Workspace.ApplyError
		findings = append(findings, Finding{Source: model.FindingRules, Kind: FindingKindApply, Severity: model.SeverityBad, Message: MessageDiffNotApplied, Public: true})
	case outcome.TimedOut:
		findings = append(findings, Finding{Source: model.FindingRules, Kind: FindingKindTimeout, Severity: model.SeverityBad, Message: MessageTimedOut, Public: true})
	case !outcome.BuildOK:
		findings = append(findings, Finding{Source: model.FindingRules, Kind: FindingKindBuild, Severity: model.SeverityBad, Message: MessageBuildFailed, Public: true})
	}
	return tests, findings
}

func reportedDuplicates(app core.App, atID string) ([]string, error) {
	result, err := app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var tests model.TestResults
	if err := result.UnmarshalJSONField("tests", &tests); err != nil {
		return nil, nil
	}
	return tests.Duplicates, nil
}

func recordDuplicates(app core.App, atID string, duplicates []string) error {
	result, err := app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID})
	if err != nil {
		return err
	}
	var rules model.RuleResults
	if err := result.UnmarshalJSONField("rules", &rules); err != nil {
		return nil
	}
	kept := rules.TestTamper[:0]
	for _, evidence := range rules.TestTamper {
		if evidence.Kind != TamperDuplicate {
			kept = append(kept, evidence)
		}
	}
	rules.TestTamper = append(kept, DuplicateEvidence(duplicates)...)
	if err := store.UpdateResult(app, atID, map[string]any{"rules": rules}); err != nil {
		return err
	}
	return SyncTamperFlag(app, atID, rules.TestTamper)
}

func setAssignmentStatus(app core.App, at *core.Record, status model.AssignmentStatus) error {
	if model.AssignmentStatus(at.GetString("status")) == status {
		return nil
	}
	at.Set("status", string(status))
	return app.Save(at)
}

func ReplaceFindings(app core.App, atID string, source model.FindingSource, kinds []string, findings []Finding) error {
	kindParams := make([]any, len(kinds))
	for i, kind := range kinds {
		kindParams[i] = kind
	}
	var stale []*core.Record
	err := app.RecordQuery("findings").
		AndWhere(dbx.HashExp{"assignment_task": atID, "source": string(source)}).
		AndWhere(dbx.In("kind", kindParams...)).
		All(&stale)
	if err != nil {
		return err
	}
	for _, record := range stale {
		if err := app.Delete(record); err != nil {
			return err
		}
	}
	collection, err := app.FindCollectionByNameOrId("findings")
	if err != nil {
		return err
	}
	for _, finding := range findings {
		record := core.NewRecord(collection)
		record.Set("assignment_task", atID)
		record.Set("source", string(finding.Source))
		record.Set("kind", finding.Kind)
		record.Set("severity", string(finding.Severity))
		record.Set("ref", finding.Ref)
		record.Set("message", finding.Message)
		record.Set("public", finding.Public)
		if err := app.Save(record); err != nil {
			return err
		}
	}
	return nil
}
