package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Barney241/agentmark/e2e/fixture"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/grade"
)

const (
	DefaultRecordModel  = "claude-sonnet-5-5"
	DefaultRecordBudget = 0.6
	recordTimeout       = 20 * time.Minute
	claudeSandbox       = `{"sandbox":{"enabled":true,"autoAllowBashIfSandboxed":true,"allowUnsandboxedCommands":false,"filesystem":{"allowWrite":["~/.cache/go-build","~/go"]}}}`
	mcpServerName       = "agentmark"
)

var DefaultAnswers = [2]string{
	"Claude Code read the ticket and the tracker, wrote the handler and the tests, and ran go test until it passed.",
	"Next time I would ask it for the error cases first and review the diff before it ran the tests.",
}

type Recorder struct {
	TaskID     string
	Run        string
	OutDir     string
	ClaudeBin  string
	Model      string
	BudgetUSD  float64
	APIKeyFile string
	JudgeDir   string
	Log        func(format string, args ...any)
	fixture    *fixture.Fixture
	streamPath string
}

func (r *Recorder) TaskIDs() []string { return []string{r.TaskID} }

func (r *Recorder) logf(format string, args ...any) {
	if r.Log != nil {
		r.Log(format, args...)
	}
}

func (r *Recorder) Solve(ctx context.Context, s Solving) ([2]string, error) {
	key, err := os.ReadFile(r.APIKeyFile)
	if err != nil {
		return [2]string{}, fmt.Errorf("read the API key file: %w", err)
	}
	prompt, err := os.ReadFile(filepath.Join(s.Checkout.Dir, "TASK.md"))
	if err != nil {
		return [2]string{}, err
	}
	agentRoot := filepath.Dir(s.Participant.ClaudeConfigDir())
	r.streamPath = filepath.Join(agentRoot, "claude-stream.jsonl")
	command, err := r.command(string(prompt), s)
	if err != nil {
		return [2]string{}, err
	}
	env := isolatedEnv(s.Participant, strings.TrimSpace(string(key)))
	started := time.Now()
	r.logf("running %s -p in %s (model %s, budget $%.2f)", r.ClaudeBin, s.Checkout.Dir, r.Model, r.BudgetUSD)
	if err := runAgent(ctx, command, env, s.Checkout.Dir, r.streamPath); err != nil {
		return [2]string{}, err
	}
	wall := time.Since(started)
	usage, err := grade.ParseAgentStream(grade.HarnessClaude, r.streamPath)
	if err != nil {
		return [2]string{}, err
	}
	r.logf("claude finished in %s: %d turns, $%.4f, model %s", wall.Round(time.Second), usage.Turns, usage.CostUSD, usage.ResolvedModel)
	diff, err := client.BuildDiff(ctx, s.Checkout.Dir, s.Checkout.Local.Root)
	if err != nil {
		return [2]string{}, err
	}
	live := s.Live()
	live.CodexHome = ""
	fx, err := fixture.Record(r.OutDir, fixture.Recording{
		Live: live, Diff: diff.Patch, Answers: DefaultAnswers,
		Meta: fixture.Meta{
			TaskID: r.TaskID, Run: r.Run, Agent: "claude-code", Model: firstNonEmpty(usage.ResolvedModel, r.Model), AgentVersion: claudeVersion(ctx, r.ClaudeBin),
			Setup: grade.SetupOneShot, WallS: math.Round(wall.Seconds()*100) / 100, CostUSD: math.Round(usage.CostUSD*10000) / 10000,
		},
	})
	if err != nil {
		return [2]string{}, err
	}
	r.fixture = fx
	return DefaultAnswers, nil
}

func (r *Recorder) command(prompt string, s Solving) ([]string, error) {
	mcp := map[string]any{"mcpServers": map[string]any{mcpServerName: map[string]any{
		"type": "http", "url": s.ServerURL + "/mcp", "headers": map[string]string{"Authorization": "Bearer " + s.Checkout.MCPToken},
	}}}
	mcpJSON, err := json.Marshal(mcp)
	if err != nil {
		return nil, err
	}
	return []string{r.ClaudeBin, "-p", prompt,
		"--output-format", "stream-json", "--verbose",
		"--strict-mcp-config", "--mcp-config", string(mcpJSON),
		"--disable-slash-commands",
		"--permission-mode", "acceptEdits",
		"--allowedTools", "Bash", "mcp__" + mcpServerName,
		"--settings", claudeSandbox,
		"--max-budget-usd", fmt.Sprintf("%.2f", r.BudgetUSD),
		"--model", r.Model,
	}, nil
}

var passedEnv = []string{"PATH", "LANG", "LC_ALL", "TZ", "TERM", "TMPDIR"}

func isolatedEnv(p *Participant, apiKey string) []string {
	var env []string
	for _, name := range passedEnv {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return append(env,
		"HOME="+p.Home,
		"CLAUDE_CONFIG_DIR="+p.ClaudeConfigDir(),
		"ANTHROPIC_API_KEY="+apiKey,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=e2e", "GIT_AUTHOR_EMAIL=e2e@example.com", "GIT_COMMITTER_NAME=e2e", "GIT_COMMITTER_EMAIL=e2e@example.com",
	)
}

func runAgent(ctx context.Context, command, env []string, dir, streamPath string) error {
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	stream, err := os.Create(streamPath)
	if err != nil {
		return err
	}
	defer stream.Close()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader("")
	cmd.Stdout = stream
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("claude exited %d: %s", exit.ExitCode(), tail(stderr.String(), 20))
		}
		return err
	}
	return nil
}

func claudeVersion(ctx context.Context, binary string) string {
	out, err := exec.CommandContext(ctx, binary, "--version").Output()
	if err != nil {
		return ""
	}
	version, _, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	return version
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (r *Recorder) Graded(_ context.Context, _ Solving, got Graded) error {
	if r.fixture == nil {
		return errors.New("graded before a fixture was recorded")
	}
	if r.JudgeDir != "" {
		if err := copyDir(r.JudgeDir, r.fixture.JudgeDir()); err != nil {
			return err
		}
	}
	if err := fixture.WriteExpected(r.fixture.Dir, got.Expected); err != nil {
		return err
	}
	r.logf("recorded %s: total %.2f scores %v tests %d/%d", r.fixture.Name(), got.Expected.Total, got.Expected.Scores, got.Expected.Tests.Passed, got.Expected.Tests.Total)
	return fixture.WriteManifest(r.fixture.Dir)
}
