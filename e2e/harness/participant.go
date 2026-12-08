package harness

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/client"
)

const (
	cliWait          = 3 * time.Minute
	participantEmail = "ada@example.com"
	participantName  = "Ada Lovelace"
)

var mcpTokenLine = regexp.MustCompile(`Bearer (amm_[A-Za-z0-9_-]+)`)

type Participant struct {
	CLI    string
	Server string
	Home   string
	Work   string
	Email  string
	Name   string
}

func NewParticipant(cli, server, root string) (*Participant, error) {
	p := &Participant{CLI: cli, Server: server, Home: filepath.Join(root, "home"), Work: filepath.Join(root, "work"), Email: participantEmail, Name: participantName}
	for _, dir := range []string{filepath.Join(p.Home, ".config"), p.ClaudeConfigDir(), p.CodexHome(), p.Work} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (p *Participant) ClaudeConfigDir() string { return filepath.Join(p.Home, "claude-config") }

func (p *Participant) CodexHome() string { return filepath.Join(p.Home, "codex-home") }

func (p *Participant) env() []string {
	return []string{
		"HOME=" + p.Home, "XDG_CONFIG_HOME=" + filepath.Join(p.Home, ".config"), "PATH=" + os.Getenv("PATH"),
		"CLAUDE_CONFIG_DIR=" + p.ClaudeConfigDir(), "CODEX_HOME=" + p.CodexHome(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=e2e", "GIT_AUTHOR_EMAIL=e2e@example.com", "GIT_COMMITTER_NAME=e2e", "GIT_COMMITTER_EMAIL=e2e@example.com",
		"PAGER=", "TMPDIR=" + os.TempDir(),
	}
}

type CLIResult struct {
	Stdout, Stderr string
}

func (p *Participant) Run(ctx context.Context, dir string, args ...string) (CLIResult, error) {
	ctx, cancel := context.WithTimeout(ctx, cliWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.CLI, args...)
	cmd.Dir = dir
	cmd.Env = p.env()
	cmd.Stdin = strings.NewReader("")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := CLIResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if err != nil {
		return result, fmt.Errorf("agentmark %s: %w\n%s%s", strings.Join(args, " "), err, result.Stdout, result.Stderr)
	}
	return result, nil
}

func (p *Participant) Join(ctx context.Context, code string) error {
	_, err := p.Run(ctx, p.Work, "join", "--server", p.Server, "--email", p.Email, code)
	return err
}

func (p *Participant) Start(ctx context.Context) (CLIResult, error) {
	return p.Run(ctx, p.Work, "start")
}

func (p *Participant) Submit(ctx context.Context, taskDir string, answers [2]string) (CLIResult, error) {
	return p.Run(ctx, taskDir, "submit", "--yes", "--answer1", answers[0], "--answer2", answers[1])
}

func (p *Participant) Client() (*client.Client, error) {
	cfg, err := cliconfig.Load(filepath.Join(p.Home, ".config", "agentmark", "config.json"))
	if err != nil {
		return nil, err
	}
	if cfg.DeviceToken == "" {
		return nil, fmt.Errorf("participant has no device token yet")
	}
	return client.New(p.Server, cfg.DeviceToken, "e2e"), nil
}

func (p *Participant) Status(ctx context.Context) (client.Status, error) {
	c, err := p.Client()
	if err != nil {
		return client.Status{}, err
	}
	return c.Status(ctx)
}

type TaskCheckout struct {
	Dir      string
	Local    client.LocalTask
	MCPToken string
}

func (p *Participant) Checkout(ctx context.Context, code string, task client.StatusTask) (TaskCheckout, error) {
	dir := filepath.Join(p.Work, "agentmark-"+code, client.TaskDirName(task.Position, task.TaskID))
	local, ok := client.FindLocalTask(ctx, dir)
	if !ok {
		return TaskCheckout{}, fmt.Errorf("%s is not a started task dir", dir)
	}
	if local.Root != task.RootCommit {
		return TaskCheckout{}, fmt.Errorf("%s root %s, want %s", dir, local.Root, task.RootCommit)
	}
	brief, err := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if err != nil {
		return TaskCheckout{}, err
	}
	checkout := TaskCheckout{Dir: local.Dir, Local: local}
	if match := mcpTokenLine.FindSubmatch(brief); match != nil {
		checkout.MCPToken = string(match[1])
	}
	return checkout, nil
}
