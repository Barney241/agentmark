package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Barney241/agentmark/e2e/fixture"
	"github.com/Barney241/agentmark/e2e/harness"
	"github.com/Barney241/agentmark/internal/packtest"
)

func init() {
	register("run", "replay recorded fixture participants against a real agentmarkd and check scores, report and board", runReplay)
	register("record", "record a fixture participant with a real `claude -p` run against a real agentmarkd", runRecord)
}

type common struct {
	tasks    string
	fixtures string
	judge    string
	keep     bool
	timeout  time.Duration
}

func (c *common) bind(flags interface {
	StringVar(*string, string, string, string)
	BoolVar(*bool, string, bool, string)
	DurationVar(*time.Duration, string, time.Duration, string)
}) {
	root := packtest.RepoRoot()
	flags.StringVar(&c.tasks, "tasks", envOr("AGENTMARK_TASKS_DIR", filepath.Join(root, "examples", "tasks")), "task pack dir holding the fixture tasks (AGENTMARK_TASKS_DIR)")
	flags.StringVar(&c.fixtures, "fixtures", envOr("AGENTMARK_E2E_FIXTURES", filepath.Join(root, "e2e", "fixtures")), "fixtures dir laid out as <task>/<run>/ (AGENTMARK_E2E_FIXTURES)")
	flags.StringVar(&c.judge, "judge", envOr("AGENTMARK_E2E_JUDGE", judgeReplay), "judge: replay (fake Anthropic server replaying judge/*.json), real (ANTHROPIC_API_KEY_FILE), none")
	flags.BoolVar(&c.keep, "keep", false, "keep the work dir (pb_data, participant home, agentmarkd.log)")
	flags.DurationVar(&c.timeout, "timeout", harness.DefaultGradeTimeout, "how long to wait for grading")
}

func (c *common) prepare(ctx context.Context) (harness.Config, func(), error) {
	work, err := os.MkdirTemp("", "agentmark-e2e-")
	if err != nil {
		return harness.Config{}, nil, err
	}
	cleanup := func() {
		if c.keep {
			fmt.Fprintf(os.Stderr, "kept %s\n", work)
			return
		}
		_ = os.RemoveAll(work)
	}
	logf("building agentmarkd and agentmark")
	bins, err := harness.Build(ctx, packtest.RepoRoot(), filepath.Join(work, "bin"), "e2e")
	if err != nil {
		cleanup()
		return harness.Config{}, nil, err
	}
	tasks, err := filepath.Abs(c.tasks)
	if err != nil {
		cleanup()
		return harness.Config{}, nil, err
	}
	return harness.Config{
		RepoRoot: packtest.RepoRoot(), TasksDir: tasks, WorkRoot: work, Binaries: bins,
		GradeTimeout: c.timeout, Log: os.Stdout,
	}, cleanup, nil
}

func logf(format string, args ...any) { fmt.Printf(format+"\n", args...) }

func runReplay(ctx context.Context, args []string) error {
	var c common
	flags := newFlags("run")
	c.bind(flags)
	runs := flags.String("runs", "", "comma list of <task>/<run> to replay (default: the first run of every task)")
	rebaseline := flags.Bool("rebaseline", false, "with -judge real and one fixture: store the real judge responses and the observed scores as the fixture's new judge/ and expected.json")
	if err := flags.Parse(args); err != nil {
		return err
	}
	fixtures, err := selectFixtures(c.fixtures, *runs)
	if err != nil {
		return err
	}
	if *rebaseline && (c.judge != judgeReal || len(fixtures) != 1) {
		return fmt.Errorf("-rebaseline needs -judge real and exactly one fixture (-runs task/run)")
	}
	cfg, cleanup, err := c.prepare(ctx)
	if err != nil {
		return err
	}
	defer cleanup()
	judge, err := startJudge(c.judge, cfg.TasksDir, fixtures, "")
	if err != nil {
		return err
	}
	defer judge.Close()
	cfg.ServerEnv = judge.Env
	cfg.NoJudge = c.judge == judgeNone
	replay := &harness.Replay{Fixtures: fixtures, Log: logf}
	if *rebaseline {
		replay.Rebaseline = judge.RecordedDir()
	}
	outcome, err := harness.Run(ctx, cfg, replay)
	if err != nil {
		return err
	}
	printOutcome(outcome)
	return judge.Report()
}

func selectFixtures(dir, runs string) ([]*fixture.Fixture, error) {
	all, err := fixture.Discover(dir)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("no fixtures under %s", dir)
	}
	if runs == "" {
		return fixture.OnePerTask(all), nil
	}
	var picked []*fixture.Fixture
	for _, name := range strings.Split(runs, ",") {
		found := false
		for _, fx := range all {
			if fx.Name() == strings.TrimSpace(name) {
				picked, found = append(picked, fx), true
			}
		}
		if !found {
			return nil, fmt.Errorf("no fixture %s under %s", name, dir)
		}
	}
	return picked, nil
}

func printOutcome(outcome harness.Outcome) {
	fmt.Println("== e2e result ==")
	fmt.Printf("session %s  report %s\n", outcome.SessionCode, outcome.ReportURL)
	if outcome.Report.Doc.Total != nil {
		fmt.Printf("report total %.2f (status %s, rank %d of %d)\n", *outcome.Report.Doc.Total, outcome.Report.Doc.Status, outcome.Report.Doc.Rank, outcome.Report.Doc.Of)
	}
	for _, task := range outcome.Tasks {
		fmt.Printf("  %-22s total %6.2f  tests %d/%d  scores %v\n", task.TaskID, task.Expected.Total, task.Expected.Tests.Passed, task.Expected.Tests.Total, task.Expected.Scores)
	}
	fmt.Printf("board row: %s  total %.2f  rank %d  cost $%.4f  report_id %s\n", outcome.Board.DisplayName, outcome.Board.Total, outcome.Board.Rank, outcome.Board.CostUSD, outcome.Board.ReportID)
	fmt.Println("PASS")
}

func runRecord(ctx context.Context, args []string) error {
	var c common
	flags := newFlags("record")
	c.bind(flags)
	task := flags.String("task", "hello-api", "task id to record")
	run := flags.String("run", "r1", "run id (fixture dir name)")
	out := flags.String("out", "", "fixture dir (default <fixtures>/<task>/<run>)")
	claude := flags.String("claude", "claude", "claude executable")
	model := flags.String("model", harness.DefaultRecordModel, "model for the recorded run")
	budget := flags.Float64("budget", harness.DefaultRecordBudget, "max USD for the claude run (--max-budget-usd)")
	keyFile := flags.String("api-key-file", envOr("ANTHROPIC_API_KEY_FILE", ""), "file holding the Anthropic API key (ANTHROPIC_API_KEY_FILE); never printed")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *keyFile == "" {
		return fmt.Errorf("-api-key-file (or ANTHROPIC_API_KEY_FILE) is required")
	}
	if *out == "" {
		*out = filepath.Join(c.fixtures, *task, *run)
	}
	cfg, cleanup, err := c.prepare(ctx)
	if err != nil {
		return err
	}
	defer cleanup()
	judgeDir := filepath.Join(cfg.WorkRoot, "judge-recorded")
	judge, err := startJudge(c.judge, cfg.TasksDir, nil, judgeDir)
	if err != nil {
		return err
	}
	defer judge.Close()
	cfg.ServerEnv = judge.Env
	cfg.NoJudge = c.judge == judgeNone
	recorder := &harness.Recorder{
		TaskID: *task, Run: *run, OutDir: *out, ClaudeBin: *claude, Model: *model, BudgetUSD: *budget,
		APIKeyFile: *keyFile, JudgeDir: judge.RecordedDir(), Log: logf,
	}
	outcome, err := harness.Run(ctx, cfg, recorder)
	if err != nil {
		return err
	}
	printOutcome(outcome)
	return judge.Report()
}
