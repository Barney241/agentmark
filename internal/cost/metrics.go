package cost

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
)

type Inputs struct {
	LinesChanged int
}

type agentAccumulator struct {
	agent       model.Agent
	metrics     model.AgentMetrics
	stamps      []time.Time
	modelTokens map[string]int64
	contextBase int64
}

func Compute(trajectory *model.Trajectory, pricer Pricer, inputs Inputs) model.TaskMetrics {
	metrics := model.TaskMetrics{
		ActiveIntervals: []model.Interval{},
		Agents:          []model.AgentMetrics{},
		CostTimeline:    []model.CostPoint{},
		Signals:         []model.Signal{},
		Models:          []string{},
		LinesChanged:    inputs.LinesChanged,
	}
	accumulators := map[string]*agentAccumulator{}
	order := make([]string, 0, len(trajectory.Agents))
	for _, agent := range trajectory.Agents {
		accumulators[agent.ID] = &agentAccumulator{
			agent:       agent,
			modelTokens: map[string]int64{},
			metrics: model.AgentMetrics{
				ID: agent.ID, Provider: agent.Provider, Harness: agent.Harness, Kind: agent.Kind,
				Effort: agent.Effort, Unpriced: agent.Unpriced,
			},
		}
		order = append(order, agent.ID)
	}
	unpricedModels := map[string]bool{}
	var allStamps []time.Time
	for _, event := range trajectory.Events {
		acc := accumulators[event.Agent]
		if acc == nil {
			continue
		}
		ts := transcript.ParseTS(event.TS)
		if !ts.IsZero() {
			acc.stamps = append(acc.stamps, ts)
			allStamps = append(allStamps, ts)
		}
		switch {
		case event.Kind == model.EventCompaction:
			acc.metrics.Compactions++
		case event.Usage != nil:
			acc.addUsage(event, ts, pricer, &metrics, unpricedModels)
		}
	}
	for _, id := range order {
		acc := accumulators[id]
		acc.finish()
		metrics.Agents = append(metrics.Agents, acc.metrics)
		metrics.Tokens = addUsage(metrics.Tokens, acc.metrics.Tokens)
		metrics.Context.Compactions += acc.metrics.Compactions
		if acc.metrics.PeakContext > metrics.Context.PeakContext {
			metrics.Context.PeakContext = acc.metrics.PeakContext
		}
		if acc.metrics.PeakRatio > metrics.Context.PeakRatio {
			metrics.Context.PeakRatio = acc.metrics.PeakRatio
		}
		for modelID := range acc.modelTokens {
			if !slices.Contains(metrics.Models, modelID) {
				metrics.Models = append(metrics.Models, modelID)
			}
		}
		if acc.metrics.Unpriced {
			metrics.UnpricedAgents++
			continue
		}
		metrics.CostUSD += acc.metrics.CostUSD
	}
	sort.Strings(metrics.Models)
	metrics.CostIncomplete = metrics.UnpricedAgents > 0
	metrics.CostNote = unpricedNote(metrics.Agents)
	for modelID := range unpricedModels {
		metrics.UnpricedModels = append(metrics.UnpricedModels, modelID)
	}
	sort.Strings(metrics.UnpricedModels)
	metrics.Context.TotalTokens = totalTokens(metrics.Tokens)
	metrics.Context.CacheHit = cacheHit(metrics.Tokens)
	slices.SortFunc(allStamps, func(a, b time.Time) int { return a.Compare(b) })
	if len(allStamps) > 0 {
		metrics.WallS = allStamps[len(allStamps)-1].Sub(allStamps[0]).Seconds()
	}
	metrics.ActiveIntervals = unionIntervals(accumulators, order)
	metrics.ActiveS = intervalSeconds(metrics.ActiveIntervals)
	metrics.TokensPerLine = float64(metrics.Context.TotalTokens) / float64(max(1, inputs.LinesChanged))
	metrics.Signals = bruteForceSignals(trajectory, accumulators, order, inputs)
	return metrics
}

func (acc *agentAccumulator) addUsage(event model.Event, ts time.Time, pricer Pricer, metrics *model.TaskMetrics, unpriced map[string]bool) {
	usage := *event.Usage
	acc.metrics.Tokens = addUsage(acc.metrics.Tokens, usage)
	acc.modelTokens[event.Model] += totalTokens(usage)
	context := usage.Input + usage.CacheWrite5m + usage.CacheWrite1h + usage.CacheRead
	if context > acc.metrics.PeakContext {
		acc.metrics.PeakContext = context
		acc.metrics.ContextWindow = pricer.ContextWindow(event.Model)
	}
	if acc.agent.Unpriced {
		return
	}
	usd, priced := pricer.EventCost(event.Model, usage)
	if !priced {
		unpriced[event.Model] = true
	}
	acc.metrics.CostUSD += usd
	metrics.CostTimeline = append(metrics.CostTimeline, model.CostPoint{TS: ts, Agent: event.Agent, USD: usd})
}

func (acc *agentAccumulator) finish() {
	acc.metrics.TotalTokens = totalTokens(acc.metrics.Tokens)
	acc.metrics.CacheHit = cacheHit(acc.metrics.Tokens)
	if acc.metrics.ContextWindow > 0 {
		acc.metrics.PeakRatio = float64(acc.metrics.PeakContext) / float64(acc.metrics.ContextWindow)
	}
	var best int64 = -1
	for modelID, tokens := range acc.modelTokens {
		if tokens > best || (tokens == best && modelID < acc.metrics.Model) {
			best = tokens
			acc.metrics.Model = modelID
		}
	}
	slices.SortFunc(acc.stamps, func(a, b time.Time) int { return a.Compare(b) })
}

func addUsage(total, usage model.Usage) model.Usage {
	total.Input += usage.Input
	total.CacheWrite5m += usage.CacheWrite5m
	total.CacheWrite1h += usage.CacheWrite1h
	total.CacheRead += usage.CacheRead
	total.Output += usage.Output
	total.Reasoning += usage.Reasoning
	return total
}

func totalTokens(usage model.Usage) int64 {
	return usage.Input + usage.CacheWrite5m + usage.CacheWrite1h + usage.CacheRead + usage.Output
}

func cacheHit(usage model.Usage) float64 {
	prompt := usage.Input + usage.CacheWrite5m + usage.CacheWrite1h + usage.CacheRead
	if prompt == 0 {
		return 0
	}
	return float64(usage.CacheRead) / float64(prompt)
}

func unionIntervals(accumulators map[string]*agentAccumulator, order []string) []model.Interval {
	var all []model.Interval
	for _, id := range order {
		all = append(all, transcript.ActiveIntervals(accumulators[id].stamps)...)
	}
	slices.SortFunc(all, func(a, b model.Interval) int { return a.Start.Compare(b.Start) })
	merged := []model.Interval{}
	for _, interval := range all {
		if n := len(merged); n > 0 && !interval.Start.After(merged[n-1].End) {
			if interval.End.After(merged[n-1].End) {
				merged[n-1].End = interval.End
			}
			continue
		}
		merged = append(merged, interval)
	}
	return merged
}

func intervalSeconds(intervals []model.Interval) float64 {
	total := 0.0
	for _, interval := range intervals {
		total += interval.End.Sub(interval.Start).Seconds()
	}
	return total
}

var harnessNames = map[string]string{
	transcript.HarnessClaudeCode: "Claude Code",
	transcript.HarnessCodex:      "Codex",
	transcript.HarnessCursor:     "Cursor",
}

func unpricedNote(agents []model.AgentMetrics) string {
	counts := map[string]int{}
	for _, agent := range agents {
		if agent.Unpriced {
			name := harnessNames[agent.Harness]
			if name == "" {
				name = "unknown"
			}
			counts[name]++
		}
	}
	if len(counts) == 0 {
		return ""
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		noun := "agent"
		if counts[name] > 1 {
			noun = "agents"
		}
		parts = append(parts, fmt.Sprintf("%d %s %s", counts[name], name, noun))
	}
	return "cost unknown for " + strings.Join(parts, ", ")
}

func intervalsOf(stamps []time.Time) []model.Interval {
	return transcript.ActiveIntervals(stamps)
}
