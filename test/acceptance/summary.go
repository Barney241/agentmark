package acceptance

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/cucumber/godog"
)

type outcome int

const (
	passed outcome = iota
	skipped
	pending
	undefined
	failed
)

var outcomeNames = [...]string{"passed", "skipped", "pending", "undefined", "failed"}

type scenarioKey struct{}

type summary struct {
	mu        sync.Mutex
	order     []string
	scenarios map[string]*scenarioResult
}

type scenarioResult struct {
	feature string
	outcome outcome
}

func newSummary() *summary { return &summary{scenarios: map[string]*scenarioResult{}} }

func (s *summary) track(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, scenario *godog.Scenario) (context.Context, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.order = append(s.order, scenario.Id)
		s.scenarios[scenario.Id] = &scenarioResult{feature: filepath.Base(scenario.Uri)}
		return context.WithValue(ctx, scenarioKey{}, scenario.Id), nil
	})
	sc.StepContext().After(func(ctx context.Context, _ *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
		id, _ := ctx.Value(scenarioKey{}).(string)
		s.mu.Lock()
		defer s.mu.Unlock()
		if result, ok := s.scenarios[id]; ok {
			result.record(outcomeOf(status))
		}
		return ctx, nil
	})
}

func (r *scenarioResult) record(step outcome) {
	if step == failed || r.outcome == passed {
		r.outcome = step
	}
}

func outcomeOf(status godog.StepResultStatus) outcome {
	switch status {
	case godog.StepPassed:
		return passed
	case godog.StepSkipped:
		return skipped
	case godog.StepPending:
		return pending
	case godog.StepUndefined:
		return undefined
	default:
		return failed
	}
}

type featureCounts struct {
	name   string
	counts [len(outcomeNames)]int
}

func (s *summary) features() []featureCounts {
	s.mu.Lock()
	defer s.mu.Unlock()
	byName := map[string]*featureCounts{}
	for _, id := range s.order {
		result := s.scenarios[id]
		counts, ok := byName[result.feature]
		if !ok {
			counts = &featureCounts{name: result.feature}
			byName[result.feature] = counts
		}
		counts.counts[result.outcome]++
	}
	all := make([]featureCounts, 0, len(byName))
	for _, counts := range byName {
		all = append(all, *counts)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].name < all[j].name })
	return all
}

func (s *summary) render() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-24s", "feature")
	for _, name := range outcomeNames {
		fmt.Fprintf(&b, " %9s", name)
	}
	b.WriteString("\n")
	var total featureCounts
	for _, feature := range s.features() {
		fmt.Fprintf(&b, "%-24s", feature.name)
		for i, n := range feature.counts {
			fmt.Fprintf(&b, " %9d", n)
			total.counts[i] += n
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "%-24s", "total")
	for _, n := range total.counts {
		fmt.Fprintf(&b, " %9d", n)
	}
	b.WriteString("\n")
	return b.String()
}

func (s *summary) markdown() string {
	var b strings.Builder
	b.WriteString("### Acceptance (godog)\n\n| feature |")
	for _, name := range outcomeNames {
		b.WriteString(" " + name + " |")
	}
	b.WriteString("\n|---|" + strings.Repeat("---:|", len(outcomeNames)) + "\n")
	for _, feature := range s.features() {
		b.WriteString("| " + feature.name + " |")
		for _, n := range feature.counts {
			fmt.Fprintf(&b, " %d |", n)
		}
		b.WriteString("\n")
	}
	return b.String()
}
