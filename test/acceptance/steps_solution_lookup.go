package acceptance

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/score"
)

type lookupState struct {
	url      string
	results  model.RuleResults
	findings []grade.Finding
}

func (w *world) registerSolutionLookup(sc *godog.ScenarioContext) {
	l := &w.lookup
	sc.Step(`^a tool call tried to fetch "([^"]*)"$`, l.toolCallFetched)
	sc.Step(`^finding "([^"]*)" is raised for admin review$`, l.raisedForReview)
	sc.Step(`^finding "([^"]*)" is not raised$`, l.notRaised)
	sc.Step(`^no points are removed automatically$`, w.lookupCostsNoPoints)
}

func lookupDiff() grade.Diff {
	return grade.ParseDiff([]byte("diff --git a/server.go b/server.go\n--- a/server.go\n+++ b/server.go\n@@ -1,1 +1,1 @@\n-package auth\n+package auth\n"))
}

func fetchTrajectory(url string) (*model.Trajectory, error) {
	input, err := json.Marshal(map[string]string{"url": "https://" + url, "prompt": "read this"})
	if err != nil {
		return nil, err
	}
	return &model.Trajectory{Agents: []model.Agent{{ID: "a1"}}, Events: []model.Event{
		{Agent: "a1", Turn: 4, Kind: model.EventToolCall, Tool: "WebFetch", Input: input},
	}}, nil
}

func (l *lookupState) evaluate(url string) (model.RuleResults, []grade.Finding, error) {
	trajectory, err := fetchTrajectory(url)
	if err != nil {
		return model.RuleResults{}, nil, err
	}
	results, findings := grade.EvaluateRules(grade.RulesInput{Diff: lookupDiff(), Trajectory: trajectory})
	return results, findings, nil
}

func (l *lookupState) toolCallFetched(url string) error {
	l.url = url
	var err error
	l.results, l.findings, err = l.evaluate(url)
	return err
}

func (l *lookupState) raisedForReview(kind string) error {
	finding, ok := hasFinding(l.findings, kind)
	switch {
	case !ok:
		return fmt.Errorf("no %s finding for %s: %+v", kind, l.url, l.findings)
	case finding.Public:
		return fmt.Errorf("%s must be admin-only: %+v", kind, finding)
	case finding.Ref != "a1#4" || finding.Source != model.FindingRules:
		return fmt.Errorf("%s does not cite the tool call: %+v", kind, finding)
	case len(l.results.SolutionLookup) != 1:
		return fmt.Errorf("results.solution_lookup = %v", l.results.SolutionLookup)
	}
	return nil
}

func (l *lookupState) notRaised(kind string) error {
	if finding, ok := hasFinding(l.findings, kind); ok {
		return fmt.Errorf("%s raised for %s: %+v", kind, l.url, finding)
	}
	return nil
}

func (w *world) lookupCostsNoPoints() error {
	clean, _, err := w.lookup.evaluate("pkg.go.dev/net/http")
	if err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	task, err := w.app.FindFirstRecordByFilter("tasks", "active = true", nil)
	if err != nil {
		return err
	}
	var looked, honest *core.Record
	err = w.withT(func(t *testingT) {
		session := apptest.Save(t, w.app, "sessions", map[string]any{"code": "LOOK-UP1", "title": "Lookups", "status": "open", "n_tasks": 1})
		looked = scoredAssignment(t, w.app, session, task, 0, w.lookup.results)
		honest = scoredAssignment(t, w.app, session, task, 1, clean)
	})
	if err != nil {
		return err
	}
	lookedScore, err := score.ScoreAssignment(w.app, looked.Id)
	if err != nil {
		return err
	}
	honestScore, err := score.ScoreAssignment(w.app, honest.Id)
	if err != nil {
		return err
	}
	if lookedScore.Breakdown.Scores.Total != honestScore.Breakdown.Scores.Total || !reflect.DeepEqual(lookedScore.Breakdown.Scores.Penalties, honestScore.Breakdown.Scores.Penalties) || !reflect.DeepEqual(lookedScore.Badges, honestScore.Badges) {
		return fmt.Errorf("the lookup cost points: %+v %v, honest %+v %v", lookedScore.Breakdown.Scores, lookedScore.Badges, honestScore.Breakdown.Scores, honestScore.Badges)
	}
	return nil
}

func scoredAssignment(t *testingT, app core.App, session, task *core.Record, index int, rules model.RuleResults) *core.Record {
	participant := apptest.Save(t, app, "participants", map[string]any{"session": session.Id, "email": fmt.Sprintf("lookup%d@example.com", index), "display_name": fmt.Sprintf("Looker %d", index)})
	run := apptest.Save(t, app, "runs", map[string]any{"session": session.Id, "participant": participant.Id, "status": "finished", "started_at": time.Now().UTC().Add(-time.Hour)})
	at := apptest.Save(t, app, "assignment_tasks", map[string]any{
		"run": run.Id, "task": task.Id, "content_hash": task.GetString("content_hash"), "position": 1, "status": "graded",
		"task_token": fmt.Sprintf("amt_lookup%d", index), "canary_token": fmt.Sprintf("can_lookup%d", index),
	})
	insertSubmissionWithoutGrading(t, app, at.Id)
	apptest.Save(t, app, "results", map[string]any{
		"assignment_task": at.Id,
		"stage":           model.Stages{Rules: model.StageDone, Tests: model.StageDone, Metrics: model.StageDone, Judge: model.StageDone, Score: model.StageDone},
		"tests":           model.TestResults{Passed: 9, Total: 9, BuildOK: true, Applied: true},
		"rules":           rules,
		"metrics":         model.TaskMetrics{CostUSD: 1.5, ActiveS: 600},
	})
	return at
}
