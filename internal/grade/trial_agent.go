package grade

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	claudeCredentialsFile = ".credentials.json"
	codexCredentialsFile  = "auth.json"
	claudeOAuthKey        = "claudeAiOauth"
	credentialMargin      = 10 * time.Minute
	transcriptBufferMax   = 64 << 20
	claudeSandboxSettings = `{"sandbox":{"enabled":true,"autoAllowBashIfSandboxed":true,"allowUnsandboxedCommands":false,"filesystem":{"allowWrite":["~/.cache/go-build"]}}}`
)

var strippedEnvPrefixes = []string{"CLAUDE", "CODEX", "ANTHROPIC", "OPENAI", "AGENTMARK", "T3", "GH_", "GITHUB_", "GIT_"}

type AgentSpec struct {
	Harness string
	Model   string
	Effort  string
}

func ParseAgentSpecs(raw string) ([]AgentSpec, error) {
	var specs []AgentSpec
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.Split(entry, ":")
		spec := AgentSpec{Harness: parts[0]}
		if len(parts) > 1 {
			spec.Model = parts[1]
		}
		if len(parts) > 2 {
			spec.Effort = parts[2]
		}
		if spec.Harness != HarnessClaude && spec.Harness != HarnessCodex {
			return nil, fmt.Errorf("unknown harness %q in %q (want claude[:model[:effort]] or codex[:model[:effort]])", spec.Harness, entry)
		}
		specs = append(specs, spec)
	}
	if len(specs) == 0 {
		return nil, errors.New("no agents given")
	}
	return specs, nil
}

func (a AgentSpec) Label() string {
	return strings.Join(nonEmpty(a.Harness, a.Model, a.Effort), "-")
}

func nonEmpty(values ...string) []string {
	var kept []string
	for _, value := range values {
		if value != "" {
			kept = append(kept, value)
		}
	}
	return kept
}

type AgentHome struct {
	Harness string
	Dir     string
}

type CredentialSources struct {
	ClaudeDir string
	CodexDir  string
}

func DefaultCredentialSources() CredentialSources {
	home, _ := os.UserHomeDir()
	return CredentialSources{
		ClaudeDir: firstSet(os.Getenv("AGENTMARK_CLAUDE_SOURCE_HOME"), filepath.Join(home, ".claude")),
		CodexDir:  firstSet(os.Getenv("AGENTMARK_CODEX_SOURCE_HOME"), filepath.Join(home, ".codex")),
	}
}

func firstSet(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func PrepareAgentHome(harness, dir string, sources CredentialSources, lifetime time.Duration) (AgentHome, error) {
	home := AgentHome{Harness: harness, Dir: filepath.Join(dir, harness)}
	if err := os.MkdirAll(home.Dir, 0o700); err != nil {
		return AgentHome{}, err
	}
	if err := os.WriteFile(filepath.Join(home.Dir, "gitconfig"), nil, 0o600); err != nil {
		return AgentHome{}, err
	}
	if harness == HarnessCodex {
		raw, err := os.ReadFile(filepath.Join(sources.CodexDir, codexCredentialsFile))
		if err != nil {
			return AgentHome{}, fmt.Errorf("codex credentials: %w", err)
		}
		return home, os.WriteFile(filepath.Join(home.Dir, codexCredentialsFile), raw, 0o600)
	}
	raw, err := os.ReadFile(filepath.Join(sources.ClaudeDir, claudeCredentialsFile))
	if err != nil {
		return AgentHome{}, fmt.Errorf("claude credentials: %w", err)
	}
	oauth, err := claudeOAuthOnly(raw, time.Now().Add(lifetime+credentialMargin))
	if err != nil {
		return AgentHome{}, err
	}
	return home, os.WriteFile(filepath.Join(home.Dir, claudeCredentialsFile), oauth, 0o600)
}

func claudeOAuthOnly(raw []byte, needUntil time.Time) ([]byte, error) {
	var credentials map[string]json.RawMessage
	if err := json.Unmarshal(raw, &credentials); err != nil {
		return nil, fmt.Errorf("claude credentials: %w", err)
	}
	oauth, ok := credentials[claudeOAuthKey]
	if !ok {
		return nil, errors.New("claude credentials: no OAuth login to copy")
	}
	var expiry struct {
		ExpiresAt int64 `json:"expiresAt"`
	}
	if err := json.Unmarshal(oauth, &expiry); err != nil {
		return nil, fmt.Errorf("claude credentials: %w", err)
	}
	if expires := time.UnixMilli(expiry.ExpiresAt); expires.Before(needUntil) {
		return nil, fmt.Errorf("claude access token expires at %s, before the trial could finish; refresh the main login first so the isolated copy never rotates it", expires.Format(time.RFC3339))
	}
	return json.Marshal(map[string]json.RawMessage{claudeOAuthKey: oauth})
}

func (h AgentHome) Env() []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !hasAnyPrefix(name, strippedEnvPrefixes) {
			env = append(env, entry)
		}
	}
	env = append(env, "GIT_CONFIG_GLOBAL="+filepath.Join(h.Dir, "gitconfig"), "GIT_CONFIG_NOSYSTEM=1")
	if h.Harness == HarnessCodex {
		return append(env, "CODEX_HOME="+h.Dir)
	}
	return append(env, "CLAUDE_CONFIG_DIR="+h.Dir)
}

func hasAnyPrefix(value string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

func (h AgentHome) TranscriptRoot() string {
	if h.Harness == HarnessCodex {
		return filepath.Join(h.Dir, "sessions")
	}
	return filepath.Join(h.Dir, "projects")
}

func (h AgentHome) NativeTranscripts() ([]string, error) {
	var found []string
	err := filepath.WalkDir(h.TranscriptRoot(), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && filepath.Ext(path) == ".jsonl" {
			found = append(found, path)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s wrote no native session under %s", h.Harness, h.TranscriptRoot())
	}
	sort.Strings(found)
	return found, err
}

func (a AgentSpec) Command(binary, prompt, workdir string, budgetUSD float64) []string {
	if a.Harness == HarnessCodex {
		args := []string{binary, "exec", "--json", "-c", `approval_policy="never"`, "--skip-git-repo-check", "--sandbox", "workspace-write", "-C", workdir}
		if a.Model != "" {
			args = append(args, "--model", a.Model)
		}
		if a.Effort != "" {
			args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", a.Effort))
		}
		return append(args, prompt)
	}
	args := []string{binary, "-p", prompt,
		"--output-format", "stream-json", "--verbose",
		"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`,
		"--disable-slash-commands",
		"--permission-mode", "acceptEdits",
		"--allowedTools", "Bash",
		"--settings", claudeSandboxSettings,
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

type AgentUsage struct {
	Turns         int
	Input         int64
	Output        int64
	CacheRead     int64
	CacheWrite    int64
	CostUSD       float64
	ResolvedModel string
	Failure       string
}

func executeAgent(ctx context.Context, command, env []string, workdir, stdoutPath, stderrPath string, timeout time.Duration) error {
	stdout, err := os.Create(stdoutPath)
	if err != nil {
		return err
	}
	defer stdout.Close()
	stderr, err := os.Create(stderrPath)
	if err != nil {
		return err
	}
	defer stderr.Close()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	process := exec.CommandContext(ctx, command[0], command[1:]...)
	process.Dir = workdir
	process.Env = env
	process.Stdout = stdout
	process.Stderr = stderr
	process.WaitDelay = trialProcessGrace
	err = process.Run()
	var exitErr *exec.ExitError
	if err == nil || errors.As(err, &exitErr) {
		return nil
	}
	return err
}

func ParseAgentStream(harness, path string) (AgentUsage, error) {
	file, err := os.Open(path)
	if err != nil {
		return AgentUsage{}, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), transcriptBufferMax)
	var usage AgentUsage
	for scanner.Scan() {
		var event map[string]any
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if harness == HarnessCodex {
			usage.absorbCodex(event)
		} else {
			usage.absorbClaude(event)
		}
	}
	return usage, scanner.Err()
}

func (u *AgentUsage) absorbClaude(event map[string]any) {
	switch event["type"] {
	case "system":
		if model, ok := event["model"].(string); ok && u.ResolvedModel == "" {
			u.ResolvedModel = model
		}
	case "result":
		u.Turns = int(numberOf(event["num_turns"]))
		u.CostUSD = numberOf(event["total_cost_usd"])
		if isError, _ := event["is_error"].(bool); isError {
			u.Failure, _ = event["result"].(string)
		}
		totals, _ := event["usage"].(map[string]any)
		u.Input = int64(numberOf(totals["input_tokens"]))
		u.Output = int64(numberOf(totals["output_tokens"]))
		u.CacheRead = int64(numberOf(totals["cache_read_input_tokens"]))
		u.CacheWrite = int64(numberOf(totals["cache_creation_input_tokens"]))
	}
}

func (u *AgentUsage) absorbCodex(event map[string]any) {
	switch event["type"] {
	case "turn.failed", "error":
		if message, ok := event["message"].(string); ok {
			u.Failure = message
		}
		if failure, ok := event["error"].(map[string]any); ok {
			u.Failure, _ = failure["message"].(string)
		}
	case "turn.completed":
		u.Turns++
		totals, _ := event["usage"].(map[string]any)
		u.Input += int64(numberOf(totals["input_tokens"]))
		u.CacheRead += int64(numberOf(totals["cached_input_tokens"]))
		u.Output += int64(numberOf(totals["output_tokens"]))
	case "thread.started", "session.configured":
		if model, ok := event["model"].(string); ok {
			u.ResolvedModel = model
		}
	}
}

func numberOf(value any) float64 {
	number, _ := value.(float64)
	return number
}
