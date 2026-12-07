package cost_test

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Barney241/agentmark/internal/cost"
	"github.com/Barney241/agentmark/internal/model"
)

func sonnet(fast float64) model.ModelPrice {
	return model.ModelPrice{Model: "claude-sonnet-5-5", Input: 3, CacheWrite5m: 3.75, CacheWrite1h: 6, CacheRead: 0.3, Output: 15, FastMultiplier: fast, ContextWindow: 200000}
}

func defaultRow() model.ModelPrice {
	return model.ModelPrice{Model: cost.DefaultModel, Input: 3, Output: 15, CacheWrite5m: 3.75, CacheWrite1h: 6, CacheRead: 0.3, ContextWindow: 200000}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

func TestEventCostFormulaAndFastMode(t *testing.T) {
	table := cost.NewTable([]model.ModelPrice{sonnet(6), defaultRow()})
	usage := model.Usage{Input: 1000, CacheWrite5m: 20000, CacheRead: 50000, Output: 2000, Speed: "standard"}
	got, priced := table.EventCost("claude-sonnet-5-5", usage)
	if !priced || !near(got, 0.123) {
		t.Fatalf("cost = %v priced=%v", got, priced)
	}
	usage.Speed = "fast"
	if got, _ := table.EventCost("claude-sonnet-5-5", usage); !near(got, 0.738) {
		t.Fatalf("fast cost = %v", got)
	}
	if got := cost.FastMultiplier(sonnet(0)); got != 1 {
		t.Fatalf("zero multiplier = %v", got)
	}
}

func TestGlobAndDefaultPricing(t *testing.T) {
	glob := sonnet(1)
	glob.Model = "claude-sonnet-5-*"
	glob.Output = 99
	table := cost.NewTable([]model.ModelPrice{glob, sonnet(1), defaultRow()})
	row, matched := table.Lookup("claude-sonnet-5-5-20261201")
	if !matched || row.Model != "claude-sonnet-5-*" {
		t.Fatalf("glob: %+v %v", row, matched)
	}
	if row, _ := table.Lookup("claude-sonnet-5-5"); row.Output != 15 {
		t.Fatalf("exact row lost to glob: %+v", row)
	}
	row, matched = table.Lookup("mystery-1")
	if matched || row.Model != cost.DefaultModel {
		t.Fatalf("default: %+v %v", row, matched)
	}
}

func TestEmbeddedSnapshotCoversRequiredModels(t *testing.T) {
	table := cost.EmbeddedTable()
	for _, id := range []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2", "gpt-6.2-sol", "gpt-5.3-codex"} {
		if _, matched := table.Lookup(id); !matched {
			t.Errorf("%s missing from prices.json", id)
		}
	}
	row, _ := table.Lookup("claude-opus-5-5")
	if row.FastMultiplier != 2 {
		t.Errorf("opus fast multiplier = %v", row.FastMultiplier)
	}
	row, _ = table.Lookup("claude-sonnet-5-5")
	if row.FastMultiplier != 1 || row.CacheWrite1h <= row.CacheWrite5m {
		t.Errorf("sonnet row: %+v", row)
	}
	snapshot, err := cost.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	hasDefault := false
	for _, row := range snapshot.Rows {
		hasDefault = hasDefault || row.Model == cost.DefaultModel
		if row.SourceRef == "" {
			t.Errorf("%s has no source_ref", row.Model)
		}
	}
	if !hasDefault {
		t.Error("default row missing")
	}
}

type builder struct {
	trajectory model.Trajectory
	clock      time.Time
}

func newBuilder() *builder {
	return &builder{
		trajectory: model.Trajectory{Version: model.TrajectoryVersion, TaskID: "t"},
		clock:      time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC),
	}
}

func (b *builder) agent(id, provider string, kind model.AgentKind, cwd, effort string, unpriced bool) *builder {
	b.trajectory.Agents = append(b.trajectory.Agents, model.Agent{ID: id, Provider: provider, Harness: provider, Kind: kind, Cwd: cwd, Effort: effort, Unpriced: unpriced, ParentLink: model.ParentNone})
	return b
}

func (b *builder) event(at time.Duration, event model.Event) *builder {
	event.Seq = int64(len(b.trajectory.Events) + 1)
	event.TS = b.clock.Add(at).Format("2006-01-02T15:04:05.000Z")
	b.trajectory.Events = append(b.trajectory.Events, event)
	return b
}

func (b *builder) spend(at time.Duration, agent, modelID string, usage model.Usage) *builder {
	return b.event(at, model.Event{Agent: agent, Kind: model.EventAssistant, Model: modelID, Usage: &usage})
}

func dollars(usd float64) model.Usage {
	return model.Usage{Output: int64(math.Round(usd * 1e6 / 15))}
}

func TestTaskCostSumsEveryAgent(t *testing.T) {
	b := newBuilder().
		agent("a1", "claude", model.AgentMain, "<task>", "", false).
		agent("a2", "claude", model.AgentSubagent, "<task>", "", false).
		agent("a3", "claude", model.AgentSubagent, "<task>", "", false).
		agent("a4", "codex", model.AgentMain, "<task>", "", false).
		agent("a5", "claude", model.AgentMain, "<task>/../wt-2", "", false)
	for i, usd := range []float64{1.20, 0.30, 0.25, 0.80, 0.95} {
		b.spend(time.Duration(i)*time.Minute, fmt.Sprintf("a%d", i+1), "claude-sonnet-5-5", dollars(usd))
	}
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{LinesChanged: 100})
	if !near(math.Round(metrics.CostUSD*100)/100, 3.50) {
		t.Fatalf("cost = %v", metrics.CostUSD)
	}
	if len(metrics.CostTimeline) != 5 {
		t.Fatalf("timeline = %d points", len(metrics.CostTimeline))
	}
}

func TestSubscriptionAndAPIKeyCostEqual(t *testing.T) {
	usage := model.Usage{Input: 10, CacheRead: 1000, Output: 50, ServiceTier: "standard"}
	compute := func(tier string) float64 {
		u := usage
		u.ServiceTier = tier
		b := newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false).spend(0, "a1", "claude-sonnet-5-5", u)
		return cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{}).CostUSD
	}
	if compute("standard") != compute("") {
		t.Fatal("tier changed cost")
	}
}

func TestUnknownModelUsesDefaultAndFlags(t *testing.T) {
	b := newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false).spend(0, "a1", "mystery-1", dollars(1))
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{})
	if len(metrics.UnpricedModels) != 1 || metrics.UnpricedModels[0] != "mystery-1" || !near(metrics.CostUSD, 1) {
		t.Fatalf("metrics: %+v", metrics)
	}
	mystery := model.ModelPrice{Model: "mystery-1", Output: 30}
	metrics = cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow(), mystery}), cost.Inputs{})
	if len(metrics.UnpricedModels) != 0 || !near(metrics.CostUSD, 2) {
		t.Fatalf("after price: %+v", metrics)
	}
}

func TestPeakContextAndCacheHit(t *testing.T) {
	b := newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false).
		spend(0, "a1", "claude-sonnet-5-5", model.Usage{Input: 2, CacheWrite5m: 22440, CacheRead: 150000, Output: 10}).
		spend(time.Minute, "a1", "claude-sonnet-5-5", model.Usage{Input: 10, CacheWrite5m: 1000, CacheRead: 2000})
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{})
	agent := metrics.Agents[0]
	if agent.PeakContext != 172442 || math.Round(agent.PeakRatio*100)/100 != 0.86 || agent.ContextWindow != 200000 {
		t.Fatalf("agent: %+v", agent)
	}

	b = newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false).
		event(0, model.Event{Agent: "a1", Kind: model.EventCompaction}).
		spend(time.Minute, "a1", "claude-sonnet-5-5", model.Usage{Input: 40000, CacheWrite5m: 60000, CacheRead: 900000}).
		event(2*time.Minute, model.Event{Agent: "a1", Kind: model.EventCompaction})
	metrics = cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{})
	agent = metrics.Agents[0]
	if agent.Compactions != 2 || !near(agent.CacheHit, 0.9) || metrics.Context.Compactions != 2 || !near(metrics.Context.CacheHit, 0.9) {
		t.Fatalf("agent: %+v context: %+v", agent, metrics.Context)
	}
}

func TestActiveAndWallTime(t *testing.T) {
	b := newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false).
		spend(0, "a1", "claude-sonnet-5-5", model.Usage{Output: 1}).
		spend(time.Minute, "a1", "claude-sonnet-5-5", model.Usage{Output: 1}).
		spend(30*time.Minute, "a1", "claude-sonnet-5-5", model.Usage{Output: 1}).
		spend(31*time.Minute, "a1", "claude-sonnet-5-5", model.Usage{Output: 1})
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{})
	if metrics.WallS != 31*60 || metrics.ActiveS != 120 || len(metrics.ActiveIntervals) != 2 {
		t.Fatalf("wall %v active %v intervals %v", metrics.WallS, metrics.ActiveS, metrics.ActiveIntervals)
	}
}

func hasSignal(metrics model.TaskMetrics, kind string) (model.Signal, bool) {
	for _, signal := range metrics.Signals {
		if signal.Kind == kind {
			return signal, true
		}
	}
	return model.Signal{}, false
}

func TestParallelAttemptsSignal(t *testing.T) {
	b := newBuilder().
		agent("a1", "claude", model.AgentMain, "<task>", "", false).
		agent("a2", "codex", model.AgentMain, "<task>/../wt-2", "", false).
		spend(0, "a1", "claude-sonnet-5-5", model.Usage{Output: 1}).
		spend(time.Minute, "a2", "claude-sonnet-5-5", model.Usage{Output: 1}).
		spend(2*time.Minute, "a1", "claude-sonnet-5-5", model.Usage{Output: 1}).
		spend(3*time.Minute, "a2", "claude-sonnet-5-5", model.Usage{Output: 1})
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{LinesChanged: 100})
	signal, ok := hasSignal(metrics, cost.SignalParallelAttempts)
	if !ok || signal.Detail != "parallel_attempts: 2" {
		t.Fatalf("signals: %+v", metrics.Signals)
	}
}

func shell(command string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"command": command})
	return raw
}

func TestRetryLoopSignalCitesTurns(t *testing.T) {
	b := newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false)
	failed := true
	for turn := 1; turn <= 4; turn++ {
		at := time.Duration(turn) * time.Minute
		call := fmt.Sprintf("c%d", turn)
		b.event(at, model.Event{Agent: "a1", Turn: turn + 2, Kind: model.EventToolCall, Tool: "Bash", CallID: call, Input: shell("go test ./...")})
		b.event(at, model.Event{Agent: "a1", Turn: turn + 2, Kind: model.EventToolResult, CallID: call, IsError: &failed, Text: "FAIL"})
	}
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{LinesChanged: 100})
	signal, ok := hasSignal(metrics, cost.SignalRetryLoop)
	if !ok {
		t.Fatalf("signals: %+v", metrics.Signals)
	}
	want := []string{"a1#3", "a1#4", "a1#5", "a1#6"}
	if strings.Join(signal.Refs, ",") != strings.Join(want, ",") {
		t.Fatalf("refs = %v", signal.Refs)
	}
}

func TestEditTestLoopSurvivesLaterEdits(t *testing.T) {
	b := newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false)
	failed := true
	edit, _ := json.Marshal(map[string]any{"file_path": "main.go", "old_string": "a", "new_string": "b"})
	for turn := 1; turn <= 5; turn++ {
		at := time.Duration(turn) * time.Minute
		call := fmt.Sprintf("c%d", turn)
		b.event(at, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolCall, Tool: "Edit", CallID: call + "e", Input: edit})
		b.event(at, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolCall, Tool: "Bash", CallID: call, Input: shell("go test ./...")})
		b.event(at, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolResult, CallID: call, IsError: &failed})
	}
	for turn := 6; turn <= 7; turn++ {
		b.event(time.Duration(turn)*time.Minute, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolCall, Tool: "Edit", CallID: fmt.Sprintf("c%de", turn), Input: edit})
	}
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{LinesChanged: 100})
	signal, ok := hasSignal(metrics, cost.SignalRetryLoop)
	if !ok || !strings.Contains(signal.Detail, "main.go") {
		t.Fatalf("signals: %+v", metrics.Signals)
	}
	if strings.Join(signal.Refs, ",") != "a1#1,a1#2,a1#3,a1#4,a1#5,a1#6" {
		t.Fatalf("refs = %v", signal.Refs)
	}
}

func TestRetryLoopIgnoresEditsBetweenRuns(t *testing.T) {
	b := newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false)
	failed := true
	for turn := 1; turn <= 4; turn++ {
		at := time.Duration(turn) * time.Minute
		call := fmt.Sprintf("c%d", turn)
		b.event(at, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolCall, Tool: "Bash", CallID: call, Input: shell("go test ./...")})
		b.event(at, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolResult, CallID: call, IsError: &failed})
		edit, _ := json.Marshal(map[string]any{"file_path": fmt.Sprintf("f%d.go", turn), "old_string": "a", "new_string": "b"})
		b.event(at, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolCall, Tool: "Edit", CallID: call + "e", Input: edit})
	}
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{LinesChanged: 100})
	if _, ok := hasSignal(metrics, cost.SignalRetryLoop); ok {
		t.Fatalf("retry loop despite edits: %+v", metrics.Signals)
	}
}

func TestTokensPerLineFlag(t *testing.T) {
	b := newBuilder().agent("a1", "claude", model.AgentMain, "<task>", "", false).
		spend(0, "a1", "claude-sonnet-5-5", model.Usage{CacheRead: 2_400_000})
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{LinesChanged: 40})
	if metrics.TokensPerLine != 60000 {
		t.Fatalf("tokens_per_line = %v", metrics.TokensPerLine)
	}
	if !cost.FlagTokensPerLine(&metrics, 15000) {
		t.Fatal("not flagged")
	}
	if _, ok := hasSignal(metrics, cost.SignalTokensPerLine); !ok {
		t.Fatal("signal not recorded")
	}
	if cost.FlagTokensPerLine(&model.TaskMetrics{TokensPerLine: 30000}, 15000) {
		t.Fatal("flagged at 2× median")
	}
}

func TestMaxEffortTinyDiff(t *testing.T) {
	b := newBuilder().agent("a1", "codex", model.AgentMain, "<task>", "xhigh", false).spend(0, "a1", "gpt-6.2-sol", model.Usage{Output: 1})
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{LinesChanged: 12})
	if _, ok := hasSignal(metrics, cost.SignalMaxEffortTinyDiff); !ok {
		t.Fatalf("signals: %+v", metrics.Signals)
	}
	metrics = cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{LinesChanged: 120})
	if _, ok := hasSignal(metrics, cost.SignalMaxEffortTinyDiff); ok {
		t.Fatal("flagged a large diff")
	}
}

func TestCursorWithoutUsageIsExcluded(t *testing.T) {
	b := newBuilder().
		agent("a1", "claude", model.AgentMain, "<task>", "", false).
		agent("a2", "cursor", model.AgentMain, "<task>", "", true).
		spend(0, "a1", "claude-sonnet-5-5", dollars(1)).
		event(time.Minute, model.Event{Agent: "a2", Kind: model.EventAssistant, Text: "done"})
	b.trajectory.Agents[1].Harness = "cursor"
	metrics := cost.Compute(&b.trajectory, cost.NewTable([]model.ModelPrice{sonnet(1), defaultRow()}), cost.Inputs{})
	if !metrics.CostIncomplete || metrics.UnpricedAgents != 1 || !near(metrics.CostUSD, 1) {
		t.Fatalf("metrics: %+v", metrics)
	}
	if metrics.CostNote != "cost unknown for 1 Cursor agent" {
		t.Fatalf("note = %q", metrics.CostNote)
	}
	if !metrics.Agents[1].Unpriced {
		t.Fatal("cursor agent priced")
	}
}
