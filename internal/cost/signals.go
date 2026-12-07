package cost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
)

const (
	SignalParallelAttempts  = "parallel_attempts"
	SignalRetryLoop         = "retry_loop"
	SignalTokensPerLine     = "tokens_per_line"
	SignalMaxEffortTinyDiff = "max_effort_tiny_diff"

	retryRepeatedErrors  = 3
	retryEditTestCycles  = 5
	tinyDiffLines        = 20
	tokensPerLineFactor  = 3
	retryKindRepeated    = "repeated_error"
	retryKindEditFailure = "edit_test_cycle"
)

var (
	maxEfforts  = []string{"high", "xhigh", "max"}
	testCommand = regexp.MustCompile(`\b(go test|gotestsum|pytest|npm (run )?test|yarn test|pnpm (run )?test|vitest|jest|cargo test|make test|mvn test|gradle test|bun test)\b`)
	editTools   = []string{"Write", "Edit", "MultiEdit", "NotebookEdit", "apply_patch"}
	patchTarget = regexp.MustCompile(`\*\*\* (?:Update|Add) File: (\S+)`)
)

func bruteForceSignals(trajectory *model.Trajectory, accumulators map[string]*agentAccumulator, order []string, inputs Inputs) []model.Signal {
	signals := []model.Signal{}
	if n := parallelAttempts(accumulators, order); n >= 2 {
		signals = append(signals, model.Signal{Kind: SignalParallelAttempts, Detail: fmt.Sprintf("parallel_attempts: %d", n)})
	}
	signals = append(signals, retryLoops(trajectory)...)
	for _, id := range order {
		agent := accumulators[id].agent
		if slices.Contains(maxEfforts, strings.ToLower(agent.Effort)) && inputs.LinesChanged < tinyDiffLines {
			signals = append(signals, model.Signal{
				Kind:   SignalMaxEffortTinyDiff,
				Detail: fmt.Sprintf("max_effort_tiny_diff: %s effort %s on a %d-line diff", agent.ID, agent.Effort, inputs.LinesChanged),
				Ref:    agent.ID + "#1",
			})
			break
		}
	}
	return signals
}

func FlagTokensPerLine(metrics *model.TaskMetrics, sessionMedian float64) bool {
	if sessionMedian <= 0 || metrics.TokensPerLine <= tokensPerLineFactor*sessionMedian {
		return false
	}
	for _, signal := range metrics.Signals {
		if signal.Kind == SignalTokensPerLine {
			return true
		}
	}
	metrics.Signals = append(metrics.Signals, model.Signal{
		Kind:   SignalTokensPerLine,
		Detail: fmt.Sprintf("tokens_per_line: %.0f, more than %d× the session median of %.0f", metrics.TokensPerLine, tokensPerLineFactor, sessionMedian),
	})
	return true
}

func parallelAttempts(accumulators map[string]*agentAccumulator, order []string) int {
	attempts := map[string]bool{}
	for i, a := range order {
		first := accumulators[a]
		if first.agent.Kind != model.AgentMain {
			continue
		}
		for _, b := range order[i+1:] {
			second := accumulators[b]
			if second.agent.Kind != model.AgentMain || first.agent.Cwd == second.agent.Cwd {
				continue
			}
			if overlaps(first, second) {
				attempts[a], attempts[b] = true, true
			}
		}
	}
	return len(attempts)
}

func overlaps(a, b *agentAccumulator) bool {
	for _, x := range activeIntervals(a) {
		for _, y := range activeIntervals(b) {
			if !x.End.Before(y.Start) && !y.End.Before(x.Start) {
				return true
			}
		}
	}
	return false
}

func activeIntervals(acc *agentAccumulator) []model.Interval {
	return intervalsOf(acc.stamps)
}

type toolCall struct {
	event  model.Event
	failed bool
}

func retryLoops(trajectory *model.Trajectory) []model.Signal {
	failedCalls := map[string]bool{}
	for _, event := range trajectory.Events {
		if event.Kind == model.EventToolResult && event.IsError != nil && *event.IsError {
			failedCalls[event.Agent+"/"+event.CallID] = true
		}
	}
	callsByAgent := map[string][]toolCall{}
	var agents []string
	for _, event := range trajectory.Events {
		if event.Kind != model.EventToolCall {
			continue
		}
		if _, seen := callsByAgent[event.Agent]; !seen {
			agents = append(agents, event.Agent)
		}
		callsByAgent[event.Agent] = append(callsByAgent[event.Agent], toolCall{event: event, failed: failedCalls[event.Agent+"/"+event.CallID]})
	}
	var signals []model.Signal
	for _, agent := range agents {
		calls := callsByAgent[agent]
		signals = append(signals, repeatedErrors(calls)...)
		signals = append(signals, editTestCycles(calls)...)
	}
	return signals
}

func repeatedErrors(calls []toolCall) []model.Signal {
	var signals []model.Signal
	flush := func(run []toolCall) {
		if len(run) < retryRepeatedErrors {
			return
		}
		refs := make([]string, 0, len(run))
		for _, call := range run {
			refs = append(refs, ref(call.event))
		}
		signals = append(signals, model.Signal{
			Kind:   SignalRetryLoop,
			Detail: fmt.Sprintf("retry_loop: %d consecutive failing %s calls with the same input (%s)", len(run), run[0].event.Tool, strings.Join(refs, ", ")),
			Ref:    refs[0],
			Refs:   refs,
		})
	}
	var run []toolCall
	for _, call := range calls {
		if call.failed && len(run) > 0 && sameInput(run[0], call) {
			run = append(run, call)
			continue
		}
		flush(run)
		run = nil
		if call.failed {
			run = []toolCall{call}
		}
	}
	flush(run)
	return signals
}

func editTestCycles(calls []toolCall) []model.Signal {
	type fileCycle struct {
		edits         int
		failingTested bool
		refs          []string
		peakRefs      []string
	}
	cycles := map[string]*fileCycle{}
	var order []string
	for _, call := range calls {
		if command := callCommand(call.event); command != "" && testCommand.MatchString(command) {
			if call.failed {
				for _, cycle := range cycles {
					cycle.failingTested = true
				}
			}
			continue
		}
		for _, file := range editedFiles(call.event) {
			cycle := cycles[file]
			if cycle == nil {
				cycle = &fileCycle{}
				cycles[file] = cycle
				order = append(order, file)
			}
			if cycle.edits == 0 || cycle.failingTested {
				cycle.edits++
				cycle.refs = append(cycle.refs, ref(call.event))
			} else {
				cycle.edits, cycle.refs = 1, []string{ref(call.event)}
			}
			if len(cycle.refs) > len(cycle.peakRefs) {
				cycle.peakRefs = slices.Clone(cycle.refs)
			}
			cycle.failingTested = false
		}
	}
	var signals []model.Signal
	for _, file := range order {
		cycle := cycles[file]
		if len(cycle.peakRefs) >= retryEditTestCycles {
			signals = append(signals, model.Signal{
				Kind:   SignalRetryLoop,
				Detail: fmt.Sprintf("retry_loop: %d edits of %s with a failing test run between each", len(cycle.peakRefs), file),
				Ref:    cycle.peakRefs[0],
				Refs:   cycle.peakRefs,
			})
		}
	}
	return signals
}

func ref(event model.Event) string { return fmt.Sprintf("%s#%d", event.Agent, max(1, event.Turn)) }

func sameInput(a, b toolCall) bool {
	return a.event.Tool == b.event.Tool && normalizedInput(a.event.Input) == normalizedInput(b.event.Input)
}

func normalizedInput(raw json.RawMessage) string {
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return strings.Join(strings.Fields(string(raw)), " ")
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(normalizeWhitespace(decoded))
	return buffer.String()
}

func normalizeWhitespace(value any) any {
	switch typed := value.(type) {
	case string:
		return strings.Join(strings.Fields(typed), " ")
	case []any:
		for i, item := range typed {
			typed[i] = normalizeWhitespace(item)
		}
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizeWhitespace(item)
		}
	}
	return value
}

func decodedInput(event model.Event) map[string]any {
	var fields map[string]any
	if json.Unmarshal(event.Input, &fields) == nil {
		return fields
	}
	var text string
	if json.Unmarshal(event.Input, &text) == nil {
		return map[string]any{"input": text}
	}
	return nil
}

func callCommand(event model.Event) string {
	fields := decodedInput(event)
	for _, key := range []string{"command", "cmd", "input"} {
		switch value := fields[key].(type) {
		case string:
			return value
		case []any:
			parts := make([]string, 0, len(value))
			for _, part := range value {
				if text, ok := part.(string); ok {
					parts = append(parts, text)
				}
			}
			return strings.Join(parts, " ")
		}
	}
	return ""
}

func editedFiles(event model.Event) []string {
	fields := decodedInput(event)
	if slices.Contains(editTools[:4], event.Tool) {
		for _, key := range []string{"file_path", "notebook_path", "path"} {
			if path, ok := fields[key].(string); ok && path != "" {
				return []string{path}
			}
		}
		return nil
	}
	var files []string
	for _, value := range fields {
		text, ok := value.(string)
		if !ok {
			continue
		}
		for _, match := range patchTarget.FindAllStringSubmatch(text, -1) {
			files = append(files, match[1])
		}
	}
	return files
}
