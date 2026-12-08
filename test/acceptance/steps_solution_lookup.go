package acceptance

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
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
	sc.Step(`^no points are removed automatically$`, l.noAutomaticPenalty)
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

func (l *lookupState) noAutomaticPenalty() error {
	clean, _, err := l.evaluate("pkg.go.dev/net/http")
	if err != nil {
		return err
	}
	looked := l.results
	looked.SolutionLookup = clean.SolutionLookup
	if !reflect.DeepEqual(looked, clean) {
		return fmt.Errorf("the lookup changed scored rule results:\n got %+v\nwant %+v", looked, clean)
	}
	return nil
}
