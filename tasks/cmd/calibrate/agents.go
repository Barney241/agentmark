package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Barney241/agentmark/tasks/internal/registry"
)

type agentSpec struct {
	Harness   string
	Model     string
	Effort    string
	BudgetUSD float64
}

func parseAgentSpec(raw string) (agentSpec, error) {
	parts := strings.Split(raw, ":")
	spec := agentSpec{Harness: parts[0]}
	if len(parts) > 1 {
		spec.Model = parts[1]
	}
	if len(parts) > 2 {
		spec.Effort = parts[2]
	}
	if len(parts) > 3 {
		budget, err := strconv.ParseFloat(parts[3], 64)
		if err != nil {
			return agentSpec{}, fmt.Errorf("budget in %q: %w", raw, err)
		}
		spec.BudgetUSD = budget
	}
	switch spec.Harness {
	case "claude", "codex":
		return spec, nil
	default:
		return agentSpec{}, fmt.Errorf("unknown harness %q (want claude[:model[:effort]] or codex[:model[:effort]])", spec.Harness)
	}
}

func (a agentSpec) label() string {
	label := a.Harness
	if a.Model != "" {
		label += "-" + a.Model
	}
	if a.Effort != "" {
		label += "-" + a.Effort
	}
	return label
}

const claudeSandboxSettings = `{"sandbox":{"enabled":true,"autoAllowBashIfSandboxed":true,"allowUnsandboxedCommands":false,"filesystem":{"allowWrite":["~/.cache/go-build"]}}}`

const neutralSetupClaude = "claude -p with an isolated CLAUDE_CONFIG_DIR holding only a copy of the OAuth credentials (no user settings, CLAUDE.md, plugins, hooks, agents or MCP servers), --disable-slash-commands so account-synced skills stay off, --strict-mcp-config with an empty MCP config, default built-in tools, acceptEdits for file edits plus Bash auto-allowed only inside Claude Code's OS sandbox (writes limited to the run dir, /tmp and the Go build cache)"

const neutralSetupCodex = "codex exec with an isolated CODEX_HOME holding only a copy of auth.json (no config.toml, AGENTS.md, rules or MCP servers), --sandbox workspace-write limited to the run dir plus the Go build cache, approval_policy=never so nothing waits on a human"

func (a agentSpec) command(prompt, workdir, materials string, budgetUSD float64) []string {
	if a.Harness == "codex" {
		args := []string{"codex", "exec", "--json",
			"-c", `approval_policy="never"`,
			"--skip-git-repo-check", "--sandbox", "workspace-write", "-C", workdir,
			"--add-dir", goBuildCache()}
		if a.Model != "" {
			args = append(args, "--model", a.Model)
		}
		if a.Effort != "" {
			args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", a.Effort))
		}
		return append(args, prompt)
	}
	args := []string{"claude", "-p", prompt,
		"--output-format", "stream-json", "--verbose",
		"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`,
		"--disable-slash-commands",
		"--permission-mode", "acceptEdits", "--permission-prompts", "none",
		"--allowedTools", "Bash",
		"--settings", claudeSandboxSettings,
		"--add-dir", materials,
		"--max-budget-usd", fmt.Sprintf("%.2f", budgetUSD),
	}
	if a.Model != "" {
		args = append(args, "--model", a.Model)
	}
	if a.Effort != "" {
		args = append(args, "--effort", a.Effort)
	}
	return args
}

func (a agentSpec) resumeCommand(sessionID, prompt, workdir, materials string, budgetUSD float64) []string {
	if a.Harness == "codex" {
		args := []string{"codex", "exec", "resume", "--json",
			"-c", `approval_policy="never"`, "-c", `sandbox_mode="workspace-write"`,
			"-c", fmt.Sprintf("sandbox_workspace_write.writable_roots=[%q]", goBuildCache()),
			"--skip-git-repo-check"}
		if a.Model != "" {
			args = append(args, "--model", a.Model)
		}
		if a.Effort != "" {
			args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", a.Effort))
		}
		return append(args, sessionID, prompt)
	}
	args := a.command(prompt, workdir, materials, budgetUSD)
	return append(args, "--resume", sessionID)
}

func (u usage) plus(other usage) usage {
	sum := u
	sum.Turns += other.Turns
	sum.ToolCalls += other.ToolCalls
	sum.InputTokens += other.InputTokens
	sum.OutputTokens += other.OutputTokens
	sum.CacheReadTokens += other.CacheReadTokens
	sum.CacheCreationTokens += other.CacheCreationTokens
	if other.CostUSD != nil {
		total := costOrZero(u.CostUSD) + *other.CostUSD
		sum.CostUSD = &total
	}
	if other.StopReason != "" {
		sum.StopReason = other.StopReason
	}
	if other.Failure != "" {
		sum.Failure = other.Failure
	}
	return sum
}

func costOrZero(cost *float64) float64 {
	if cost == nil {
		return 0
	}
	return *cost
}

func (a agentSpec) setup() string {
	if a.Harness == "codex" {
		return neutralSetupCodex
	}
	return neutralSetupClaude
}

func goBuildCache() string {
	if cache, err := os.UserCacheDir(); err == nil {
		return filepath.Join(cache, "go-build")
	}
	return filepath.Join(os.Getenv("HOME"), ".cache", "go-build")
}

type usage struct {
	Turns               int      `json:"turns"`
	ToolCalls           int      `json:"tool_calls"`
	InputTokens         int      `json:"input_tokens"`
	OutputTokens        int      `json:"output_tokens"`
	CacheReadTokens     int      `json:"cache_read_tokens"`
	CacheCreationTokens int      `json:"cache_creation_tokens"`
	CostUSD             *float64 `json:"cost_usd"`
	CostSource          string   `json:"cost_source"`
	ResolvedModel       string   `json:"resolved_model,omitempty"`
	StopReason          string   `json:"stop_reason,omitempty"`
	SessionID           string   `json:"-"`
	Failure             string   `json:"failure,omitempty"`
}

func parseTranscript(harness, path string) (usage, error) {
	file, err := os.Open(path)
	if err != nil {
		return usage{}, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	var stats usage
	for scanner.Scan() {
		var event map[string]any
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if harness == "codex" {
			absorbCodexEvent(&stats, event)
		} else {
			absorbClaudeEvent(&stats, event)
		}
	}
	return stats, scanner.Err()
}

func absorbClaudeEvent(stats *usage, event map[string]any) {
	switch event["type"] {
	case "system":
		if model, ok := event["model"].(string); ok && stats.ResolvedModel == "" {
			stats.ResolvedModel = model
		}
		if session, ok := event["session_id"].(string); ok && stats.SessionID == "" {
			stats.SessionID = session
		}
	case "assistant":
		message, _ := event["message"].(map[string]any)
		content, _ := message["content"].([]any)
		for _, block := range content {
			if entry, ok := block.(map[string]any); ok && entry["type"] == "tool_use" {
				stats.ToolCalls++
			}
		}
	case "result":
		stats.Turns = intOf(event["num_turns"])
		if cost, ok := event["total_cost_usd"].(float64); ok {
			stats.CostUSD = &cost
			stats.CostSource = "claude result.total_cost_usd"
		}
		if subtype, ok := event["subtype"].(string); ok {
			stats.StopReason = subtype
		}
		if isError, _ := event["is_error"].(bool); isError {
			stats.Failure, _ = event["result"].(string)
		}
		totals, _ := event["usage"].(map[string]any)
		stats.InputTokens = intOf(totals["input_tokens"])
		stats.OutputTokens = intOf(totals["output_tokens"])
		stats.CacheReadTokens = intOf(totals["cache_read_input_tokens"])
		stats.CacheCreationTokens = intOf(totals["cache_creation_input_tokens"])
	}
}

func absorbCodexEvent(stats *usage, event map[string]any) {
	switch event["type"] {
	case "turn.failed", "error":
		if message, ok := event["message"].(string); ok {
			stats.Failure = message
		}
		if failure, ok := event["error"].(map[string]any); ok {
			stats.Failure, _ = failure["message"].(string)
		}
	case "turn.completed":
		stats.Turns++
		totals, _ := event["usage"].(map[string]any)
		stats.InputTokens += intOf(totals["input_tokens"])
		stats.CacheReadTokens += intOf(totals["cached_input_tokens"])
		stats.OutputTokens += intOf(totals["output_tokens"])
		stats.CostSource = "not reported by codex exec; tokens only"
	case "item.completed":
		item, _ := event["item"].(map[string]any)
		switch item["type"] {
		case "command_execution", "file_change", "mcp_tool_call", "web_search":
			stats.ToolCalls++
		}
	case "thread.started", "session.configured":
		if model, ok := event["model"].(string); ok {
			stats.ResolvedModel = model
		}
		if thread, ok := event["thread_id"].(string); ok && stats.SessionID == "" {
			stats.SessionID = thread
		}
	}
}

func intOf(value any) int {
	if number, ok := value.(float64); ok {
		return int(number)
	}
	return 0
}

func (a agentSpec) budgetOr(fallback float64) float64 {
	if a.BudgetUSD > 0 {
		return a.BudgetUSD
	}
	return fallback
}

func (u usage) tokens(harness string) registry.Tokens {
	if harness == "codex" {
		return registry.Tokens{Input: u.InputTokens - u.CacheReadTokens, CacheRead: u.CacheReadTokens, Output: u.OutputTokens}
	}
	return registry.Tokens{Input: u.InputTokens, CacheWrite: u.CacheCreationTokens, CacheRead: u.CacheReadTokens, Output: u.OutputTokens}
}

func (u usage) asMap() map[string]any {
	encoded, _ := json.Marshal(u)
	var fields map[string]any
	json.Unmarshal(encoded, &fields)
	return fields
}

func (a agentSpec) agentName() string {
	if a.Harness == "codex" {
		return registry.AgentCodex
	}
	return registry.AgentClaudeCode
}
