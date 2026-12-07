package grade

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	DefaultCalibrationAgents = "claude:claude-sonnet-5-5,claude:claude-sonnet-5-5,claude:claude-sonnet-5-5,claude:claude-opus-5-5,codex"
	DefaultBatchCapUSD       = 15.0
	DefaultRunBudgetUSD      = 5.0
	DefaultTrialTimeout      = 40 * time.Minute
	defaultEffort            = "default"
	runIDPrefix              = "r"
)

func runCalibrate(ctx context.Context, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("calibrate", flag.ContinueOnError)
	flags.SetOutput(out)
	agents := flags.String("agents", DefaultCalibrationAgents, "comma-separated harness[:model[:effort]] list, one trial each")
	setup := flags.String("prompt", SetupOneShot, "one-shot (TASK.md only) or guided (TASK.md plus a careful-engineer preamble)")
	budget := flags.Float64("budget", DefaultRunBudgetUSD, "max USD per claude trial")
	capUSD := flags.Float64("cap", DefaultBatchCapUSD, "max USD for the whole batch; remaining runs are skipped")
	timeout := flags.Duration("timeout", DefaultTrialTimeout, "wall-clock limit per trial")
	workRoot := flags.String("work-root", filepath.Join(os.TempDir(), "agentmark-trials"), "where blind trial dirs are created; must be outside the task pack checkout and any dir holding agent instruction files")
	claudeBin := flags.String("claude-bin", HarnessClaude, "claude executable")
	codexBin := flags.String("codex-bin", HarnessCodex, "codex executable")
	keep := flags.Bool("keep-work", false, "keep the blind trial dirs after scoring")
	positional, err := parseInterspersed(flags, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return errors.New("usage: agentmarkd pack calibrate <dir>/<id> [flags]")
	}
	if *setup != SetupOneShot && *setup != SetupGuided {
		return fmt.Errorf("-prompt must be %q or %q", SetupOneShot, SetupGuided)
	}
	specs, err := ParseAgentSpecs(*agents)
	if err != nil {
		return err
	}
	docker, err := dockerFromEnv(ctx)
	if err != nil {
		return err
	}
	task, err := taskpack.LoadTask(ctx, positional[0], taskpack.Options{Images: ImageProvider{Docker: docker}})
	if err != nil {
		return err
	}
	if !task.Valid() {
		return fmt.Errorf("task %s is invalid: %v", task.ID(), task.Problems)
	}
	if err := CheckWorkRoot(*workRoot, task.Dir); err != nil {
		return err
	}
	calibrator := Calibrator{
		Runner:      Sandbox{Docker: docker},
		Out:         out,
		Agents:      specs,
		Setup:       *setup,
		BudgetUSD:   *budget,
		CapUSD:      *capUSD,
		Timeout:     *timeout,
		WorkRoot:    *workRoot,
		Binaries:    map[string]string{HarnessClaude: *claudeBin, HarnessCodex: *codexBin},
		Credentials: DefaultCredentialSources(),
		KeepWork:    *keep,
	}
	_, err = calibrator.Calibrate(ctx, task)
	return err
}

func parseInterspersed(flags *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		args = flags.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

type Calibrator struct {
	Runner      Runner
	Out         io.Writer
	Agents      []AgentSpec
	Setup       string
	BudgetUSD   float64
	CapUSD      float64
	Timeout     time.Duration
	WorkRoot    string
	Binaries    map[string]string
	Credentials CredentialSources
	KeepWork    bool
	Now         func() time.Time
}

type TrialOutcome struct {
	Run     model.CalibrationRun
	Skipped string
	Err     error
}

func (c Calibrator) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c Calibrator) Calibrate(ctx context.Context, task *taskpack.Task) (model.Calibration, error) {
	referencePasses, err := c.referencePasses(ctx, task)
	if err != nil {
		return model.Calibration{}, err
	}
	fmt.Fprintf(c.Out, "%s: reference solution passes: %v\n", task.ID(), referencePasses)
	calibration := c.startingPoint(task)
	spent := 0.0
	var outcomes []TrialOutcome
	for _, agent := range c.Agents {
		outcome := c.trial(ctx, task, agent, len(calibration.Runs)+1, spent)
		outcomes = append(outcomes, outcome)
		switch {
		case outcome.Skipped != "":
			fmt.Fprintf(c.Out, "skipped %s: %s\n", agent.Label(), outcome.Skipped)
		case outcome.Err != nil:
			fmt.Fprintf(c.Out, "failed %s: %v\n", agent.Label(), outcome.Err)
		default:
			run := outcome.Run
			spent += run.CostUSD
			calibration.Runs = append(calibration.Runs, run)
			fmt.Fprintf(c.Out, "%s %s: pass_rate %.2f, %.1f min, %d turns, $%.2f\n", run.ID, agent.Label(), run.PassRate, run.WallS/60, run.Turns, run.CostUSD)
		}
	}
	calibration.CalibratedAt = c.now()
	calibration.Medians = taskpack.Medians(calibration.Runs)
	calibration.Verdict = taskpack.Verdict(taskpack.VerdictInput{Tier: task.Definition.Tier, Runs: calibration.Runs, ReferencePasses: referencePasses})
	if err := writeCalibration(task, calibration); err != nil {
		return calibration, err
	}
	fmt.Fprintf(c.Out, "%s: %d runs, verdict %s (%s), batch cost $%.2f; wrote %s\n", task.ID(), len(calibration.Runs), calibration.Verdict.Status, calibration.Verdict.Reason, spent, taskpack.CalibrationFile)
	return calibration, failedBatch(outcomes)
}

func failedBatch(outcomes []TrialOutcome) error {
	var errs []error
	for _, outcome := range outcomes {
		if outcome.Err != nil {
			errs = append(errs, outcome.Err)
		}
	}
	if len(errs) == len(outcomes) && len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func (c Calibrator) startingPoint(task *taskpack.Task) model.Calibration {
	fresh := model.Calibration{TaskID: task.ID(), ContentHash: task.ContentHash, Tier: task.Definition.Tier, Runs: []model.CalibrationRun{}}
	existing := task.Calibration
	if existing == nil || existing.ContentHash != task.ContentHash || existing.Tier != task.Definition.Tier {
		return fresh
	}
	fresh.Runs = append(fresh.Runs, existing.Runs...)
	return fresh
}

func (c Calibrator) referencePasses(ctx context.Context, task *taskpack.Task) (bool, error) {
	if task.Definition.Grade != "tests" {
		return true, nil
	}
	solution, err := os.ReadFile(filepath.Join(task.Dir, taskpack.SolutionFile))
	if err != nil {
		return false, err
	}
	graded, err := c.score(ctx, task, "reference", solution)
	if err != nil {
		return false, err
	}
	return graded.Outcome.AllPassed(), nil
}

func (c Calibrator) score(ctx context.Context, task *taskpack.Task, label string, diff []byte) (Graded, error) {
	origin, err := OriginFromDir(ctx, filepath.Join(task.Dir, taskpack.RepoDir))
	if err != nil {
		return Graded{}, err
	}
	defer origin.Close()
	return Grade(ctx, c.Runner, Attempt{JobID: "calibrate-" + task.ID() + "-" + label, Task: task, Origin: origin, Diff: diff})
}

func (c Calibrator) trial(ctx context.Context, task *taskpack.Task, agent AgentSpec, number int, spent float64) TrialOutcome {
	binary := c.Binaries[agent.Harness]
	if _, err := exec.LookPath(binary); err != nil {
		return TrialOutcome{Skipped: agent.Harness + " is not installed"}
	}
	remaining := c.CapUSD - spent
	if remaining <= 0 {
		return TrialOutcome{Skipped: fmt.Sprintf("batch cost cap $%.2f reached", c.CapUSD)}
	}
	runID := fmt.Sprintf("%s%d", runIDPrefix, number)
	trial, err := StageTrial(ctx, task, c.WorkRoot, runID)
	if err != nil {
		return TrialOutcome{Err: err}
	}
	if !c.KeepWork {
		defer os.RemoveAll(trial.Root)
	}
	home, err := PrepareAgentHome(agent.Harness, trial.Home, c.Credentials, c.Timeout)
	if err != nil {
		return TrialOutcome{Err: err}
	}
	prompt, err := trialPrompt(trial.Workdir, c.Setup)
	if err != nil {
		return TrialOutcome{Err: err}
	}
	streamPath := filepath.Join(trial.Root, trialStreamFile)
	command := agent.Command(binary, prompt, trial.Workdir, math.Min(c.BudgetUSD, remaining))
	started := time.Now()
	if err := executeAgent(ctx, command, home.Env(), trial.Workdir, streamPath, filepath.Join(trial.Root, trialStderrFile), c.Timeout); err != nil {
		return TrialOutcome{Err: err}
	}
	wall := time.Since(started)
	usage, err := ParseAgentStream(agent.Harness, streamPath)
	if err != nil {
		return TrialOutcome{Err: err}
	}
	if usage.Turns == 0 && usage.Failure != "" {
		return TrialOutcome{Err: fmt.Errorf("agent never started working: %s", usage.Failure)}
	}
	diff, err := trial.Diff(ctx)
	if err != nil {
		return TrialOutcome{Err: err}
	}
	graded, err := c.score(ctx, task, runID, diff)
	if err != nil {
		return TrialOutcome{Err: err}
	}
	redactor, err := NewTrialRedactor(trial, started)
	if err != nil {
		return TrialOutcome{Err: err}
	}
	transcript, err := keepTranscripts(task, home, runID, redactor)
	if err != nil {
		return TrialOutcome{Err: err}
	}
	return TrialOutcome{Run: model.CalibrationRun{
		ID:         runID,
		Agent:      agentName(agent.Harness),
		Model:      firstSet(agent.Model, usage.ResolvedModel, defaultEffort),
		Effort:     firstSet(agent.Effort, defaultEffort),
		Setup:      c.Setup,
		PassRate:   math.Round(graded.Outcome.CorrectnessRatio()*100) / 100,
		WallS:      math.Round(wall.Seconds()*100) / 100,
		Turns:      usage.Turns,
		Tokens:     model.CalibrationTokens{Input: usage.Input, CacheWrite: usage.CacheWrite, CacheRead: usage.CacheRead, Output: usage.Output},
		CostUSD:    math.Round(usage.CostUSD*10000) / 10000,
		Transcript: transcript,
	}}
}

func agentName(harness string) string {
	if harness == HarnessClaude {
		return "claude-code"
	}
	return harness
}

func keepTranscripts(task *taskpack.Task, home AgentHome, runID string, redactor TrialRedactor) (string, error) {
	sessions, err := home.NativeTranscripts()
	if err != nil {
		return "", err
	}
	rel := taskpack.TrialsDir + "/" + runID + "/"
	target := filepath.Join(task.Dir, taskpack.TrialsDir, runID)
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	base := home.TranscriptRoot()
	for _, session := range sessions {
		name, err := filepath.Rel(base, session)
		if err != nil || strings.HasPrefix(name, "..") {
			name = filepath.Base(session)
		}
		if err := redactor.SaveFile(session, filepath.Join(target, redactor.Text(name))); err != nil {
			return "", err
		}
	}
	return rel, nil
}

func writeCalibration(task *taskpack.Task, calibration model.Calibration) error {
	raw, err := json.MarshalIndent(calibration, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(task.Dir, filepath.FromSlash(taskpack.CalibrationFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}
