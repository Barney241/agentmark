package judge

import (
	"fmt"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
)

const (
	MaxDigestTokens   = 120_000
	charsPerToken     = 3
	toolInputLimit    = 1024
	errorResultLimit  = 2048
	otherResultLimit  = 300
	subagentTextLimit = 1024
	longTextKeep      = 2048
)

func EstimateTokens(text string) int { return (len(text) + charsPerToken - 1) / charsPerToken }

type digestLimits struct {
	toolInput   int
	errorResult int
	otherResult int
	subagent    int
	longText    int
}

var digestSteps = []digestLimits{
	{toolInput: toolInputLimit, errorResult: errorResultLimit, otherResult: otherResultLimit, subagent: subagentTextLimit},
	{toolInput: 300, errorResult: 600, otherResult: 80, subagent: 300},
	{toolInput: 120, errorResult: 200, otherResult: 0, subagent: 120},
	{toolInput: 120, errorResult: 200, otherResult: 0, subagent: 120, longText: longTextKeep},
}

func Digest(trajectory *model.Trajectory) string {
	if trajectory == nil || len(trajectory.Events) == 0 {
		return "(no transcript matched this task)"
	}
	budget := MaxDigestTokens * charsPerToken
	var digest string
	for _, limits := range digestSteps {
		digest = renderDigest(trajectory, limits)
		if len(digest) <= budget {
			return digest
		}
	}
	return cutMiddle(digest, budget)
}

func cutMiddle(text string, budget int) string {
	marker := "\n[… digest cut to fit the token budget …]\n"
	keep := (budget - len(marker)) / 2
	head := keep
	for head > 0 && !utf8Start(text[head]) {
		head--
	}
	tail := len(text) - keep
	for tail < len(text) && !utf8Start(text[tail]) {
		tail++
	}
	return text[:head] + marker + text[tail:]
}

const continuationPrefix = "\n    | "

var lineBreaks = strings.NewReplacer("\r\n", continuationPrefix, "\n", continuationPrefix, "\r", continuationPrefix, "\u2028", continuationPrefix, "\u2029", continuationPrefix)

func inline(text string) string { return lineBreaks.Replace(text) }

func renderDigest(trajectory *model.Trajectory, limits digestLimits) string {
	agents := map[string]model.Agent{}
	children := map[string][]model.Event{}
	for _, agent := range trajectory.Agents {
		agents[agent.ID] = agent
	}
	isSubagent := func(id string) bool { return agents[id].Kind == model.AgentSubagent }
	for _, event := range trajectory.Events {
		if isSubagent(event.Agent) {
			children[event.Agent] = append(children[event.Agent], event)
		}
	}
	var out strings.Builder
	for _, agent := range trajectory.Agents {
		if !isSubagent(agent.ID) {
			fmt.Fprintf(&out, "agent %s: main, %s %s, models %s\n", agent.ID, agent.Provider, agent.Harness, strings.Join(agent.Models, ", "))
		}
	}
	summarized := map[string]bool{}
	tools := map[string]string{}
	for _, event := range trajectory.Events {
		if isSubagent(event.Agent) {
			continue
		}
		ref := fmt.Sprintf("%s#%d", event.Agent, event.Turn)
		switch event.Kind {
		case model.EventUser, model.EventAssistant:
			fmt.Fprintf(&out, "[%s %s] %s\n", ref, event.Kind, inline(shortenLong(event.Text, limits.longText)))
		case model.EventToolCall:
			tools[event.CallID] = event.Tool
			fmt.Fprintf(&out, "[%s tool_call %s] %s\n", ref, inline(event.Tool), inline(clip(string(event.Input), limits.toolInput)))
		case model.EventToolResult:
			writeToolResult(&out, ref, event, tools[event.CallID], limits)
		case model.EventCompaction:
			fmt.Fprintf(&out, "[%s compaction]\n", ref)
		case model.EventSpawn:
			fmt.Fprintf(&out, "[%s spawn %s]\n", ref, inline(event.Child))
			if event.Child != "" && !summarized[event.Child] {
				summarized[event.Child] = true
				writeSubagent(&out, event.Child, children[event.Child], limits)
			}
		}
	}
	for _, agent := range trajectory.Agents {
		if isSubagent(agent.ID) && !summarized[agent.ID] {
			writeSubagent(&out, agent.ID, children[agent.ID], limits)
		}
	}
	return out.String()
}

func writeToolResult(out *strings.Builder, ref string, event model.Event, tool string, limits digestLimits) {
	isError := event.IsError != nil && *event.IsError
	if isError {
		fmt.Fprintf(out, "[%s tool_error %s] %s\n", ref, inline(tool), inline(clip(event.Text, limits.errorResult)))
		return
	}
	if limits.otherResult == 0 {
		fmt.Fprintf(out, "[%s tool_result %s] ok (%d chars)\n", ref, inline(tool), len(event.Text))
		return
	}
	fmt.Fprintf(out, "[%s tool_result %s] %s\n", ref, inline(tool), inline(clip(event.Text, limits.otherResult)))
}

func writeSubagent(out *strings.Builder, id string, events []model.Event, limits digestLimits) {
	var prompt, result string
	var usage model.Usage
	calls := 0
	for _, event := range events {
		switch event.Kind {
		case model.EventUser:
			if prompt == "" {
				prompt = event.Text
			}
		case model.EventAssistant:
			if strings.TrimSpace(event.Text) != "" {
				result = event.Text
			}
		case model.EventToolCall:
			calls++
		}
		if event.Usage != nil {
			usage.Input += event.Usage.Input
			usage.Output += event.Usage.Output
			usage.CacheRead += event.Usage.CacheRead
			usage.CacheWrite5m += event.Usage.CacheWrite5m + event.Usage.CacheWrite1h
		}
	}
	fmt.Fprintf(out, "  [subagent %s summary] prompt: %s\n  result: %s\n  usage: %d tool calls, input %d, cache read %d, cache write %d, output %d tokens\n",
		id, inline(clip(prompt, limits.subagent)), inline(clip(result, limits.subagent)), calls, usage.Input, usage.CacheRead, usage.CacheWrite5m, usage.Output)
}

func clip(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8Start(text[cut]) {
		cut--
	}
	return text[:cut] + fmt.Sprintf("… [+%d chars]", len(text)-cut)
}

func shortenLong(text string, keep int) string {
	if keep == 0 || len(text) <= keep*2 {
		return text
	}
	head := clip(text, keep)
	tailStart := len(text) - keep
	for tailStart < len(text) && !utf8Start(text[tailStart]) {
		tailStart++
	}
	return head + " … " + text[tailStart:]
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
