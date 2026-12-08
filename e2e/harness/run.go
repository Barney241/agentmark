package harness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Barney241/agentmark/e2e/fixture"
	"github.com/Barney241/agentmark/internal/client"
)

const (
	DefaultTolerance    = 0.1
	DefaultGradeTimeout = 15 * time.Minute
	pollEvery           = 2 * time.Second
	sessionTimeBoxMin   = 120
)

type Config struct {
	RepoRoot     string
	TasksDir     string
	WorkRoot     string
	Binaries     Binaries
	ServerEnv    []string
	Tolerance    float64
	GradeTimeout time.Duration
	NoJudge      bool
	Log          io.Writer
}

type Solving struct {
	Task        client.StatusTask
	Checkout    TaskCheckout
	Participant *Participant
	StartedAt   time.Time
	ServerURL   string
}

func (s Solving) Live() fixture.Live {
	return fixture.Live{
		TaskDir: s.Checkout.Dir, TaskToken: s.Checkout.Local.Meta.TaskToken, ServerURL: s.ServerURL, MCPToken: s.Checkout.MCPToken,
		StartedAt: s.StartedAt, ClaudeConfigDir: s.Participant.ClaudeConfigDir(), CodexHome: s.Participant.CodexHome(), Home: s.Participant.Home,
	}
}

type Solver interface {
	TaskIDs() []string
	Solve(ctx context.Context, s Solving) ([2]string, error)
	Graded(ctx context.Context, s Solving, got Graded) error
}

type Graded struct {
	TaskID    string
	Expected  fixture.Expected
	ReportURL string
}

type Outcome struct {
	SessionCode string
	SessionID   string
	ReportURL   string
	Report      Report
	Board       BoardRow
	Tasks       []Graded
	ServerURL   string
}

func (c Config) logf(format string, args ...any) {
	if c.Log != nil {
		fmt.Fprintf(c.Log, format+"\n", args...)
	}
}

func (c Config) tolerance() float64 {
	if c.Tolerance > 0 {
		return c.Tolerance
	}
	return DefaultTolerance
}

func (c Config) gradeTimeout() time.Duration {
	if c.GradeTimeout > 0 {
		return c.GradeTimeout
	}
	return DefaultGradeTimeout
}

func Run(ctx context.Context, cfg Config, solver Solver) (Outcome, error) {
	var outcome Outcome
	taskIDs := solver.TaskIDs()
	if len(taskIDs) == 0 {
		return outcome, errors.New("no tasks to run")
	}
	server, stop, err := startPackServer(ctx, cfg, taskIDs)
	if err != nil {
		return outcome, err
	}
	defer stop()
	outcome.ServerURL = server.URL
	err = drive(ctx, cfg, solver, server, taskIDs, &outcome)
	if err != nil {
		err = fmt.Errorf("%w\n--- agentmarkd log tail ---\n%s", err, tail(server.Log(), 60))
	}
	return outcome, err
}

func startPackServer(ctx context.Context, cfg Config, taskIDs []string) (*Server, func(), error) {
	pack := filepath.Join(cfg.WorkRoot, "pack")
	if err := StagePack(cfg.TasksDir, pack, taskIDs); err != nil {
		return nil, nil, err
	}
	examples := filepath.Join(cfg.WorkRoot, "examples")
	if err := os.MkdirAll(examples, 0o755); err != nil {
		return nil, nil, err
	}
	server, err := StartServer(ctx, ServerConfig{
		Binary: cfg.Binaries.Server, DataDir: filepath.Join(cfg.WorkRoot, "pb_data"), TasksDir: pack, ExamplesDir: examples, Env: cfg.ServerEnv,
	})
	if err != nil {
		return nil, nil, err
	}
	stop := func() {
		server.Stop()
		if cfg.Log != nil {
			_ = os.WriteFile(filepath.Join(cfg.WorkRoot, "agentmarkd.log"), []byte(server.Log()), 0o644)
		}
	}
	cfg.logf("agentmarkd up at %s (pack %s)", server.URL, strings.Join(taskIDs, ", "))
	return server, stop, nil
}

type startedSession struct {
	Admin       *Admin
	Session     SessionView
	Participant *Participant
	Status      client.Status
}

func startSession(ctx context.Context, cfg Config, server *Server, taskIDs []string) (startedSession, error) {
	var started startedSession
	admin, err := LoginAdmin(ctx, server.URL)
	if err != nil {
		return started, err
	}
	session, err := admin.CreateSession(ctx, map[string]any{
		"title": "e2e " + strings.Join(taskIDs, " "), "n_tasks": len(taskIDs), "time_box_min": sessionTimeBoxMin,
		"seed": "e2e", "public_board": true,
	})
	if err != nil {
		return started, err
	}
	started.Admin, started.Session = admin, session
	if err := admin.Act(ctx, session.ID, "open"); err != nil {
		return started, err
	}
	participant, err := NewParticipant(cfg.Binaries.CLI, server.URL, filepath.Join(cfg.WorkRoot, "participant"))
	if err != nil {
		return started, err
	}
	started.Participant = participant
	if err := admin.Roster(ctx, session.ID, participant.Email, participant.Name); err != nil {
		return started, err
	}
	if err := participant.Join(ctx, session.Code); err != nil {
		return started, err
	}
	result, err := participant.Start(ctx)
	if err != nil {
		return started, err
	}
	cfg.logf("agentmark start:\n%s", strings.TrimSpace(result.Stdout))
	if started.Status, err = participant.Status(ctx); err != nil {
		return started, err
	}
	return started, sameTasks(started.Status, taskIDs)
}

func drive(ctx context.Context, cfg Config, solver Solver, server *Server, taskIDs []string, outcome *Outcome) error {
	started, err := startSession(ctx, cfg, server, taskIDs)
	outcome.SessionCode, outcome.SessionID = started.Session.Code, started.Session.ID
	if err != nil {
		return err
	}
	admin, session, participant, status := started.Admin, started.Session, started.Participant, started.Status
	solvings := make([]Solving, 0, len(status.Tasks))
	for _, task := range status.Tasks {
		checkout, err := participant.Checkout(ctx, session.Code, task)
		if err != nil {
			return err
		}
		solving := Solving{Task: task, Checkout: checkout, Participant: participant, StartedAt: status.StartedAt, ServerURL: server.URL}
		answers, err := solver.Solve(ctx, solving)
		if err != nil {
			return fmt.Errorf("%s: %w", task.TaskID, err)
		}
		submitted, err := participant.Submit(ctx, checkout.Dir, answers)
		if err != nil {
			return err
		}
		cfg.logf("agentmark submit %s:\n%s", task.TaskID, strings.TrimSpace(submitted.Stdout))
		solvings = append(solvings, solving)
	}
	report, err := waitGraded(ctx, cfg, participant)
	if err != nil {
		return err
	}
	outcome.Report = report
	for _, solving := range solvings {
		graded, err := gradedTask(report, solving.Task.TaskID)
		if err != nil {
			return err
		}
		graded.ReportURL = solving.Task.ReportURL
		outcome.Tasks = append(outcome.Tasks, graded)
		if err := solver.Graded(ctx, solving, graded); err != nil {
			return err
		}
	}
	if len(status.Tasks) > 0 {
		outcome.ReportURL = status.Tasks[0].ReportURL
	}
	return checkPublicViews(ctx, cfg, admin, outcome)
}

func sameTasks(status client.Status, want []string) error {
	var got []string
	for _, task := range status.Tasks {
		got = append(got, task.TaskID)
	}
	sort.Strings(got)
	wanted := append([]string(nil), want...)
	sort.Strings(wanted)
	if strings.Join(got, ",") != strings.Join(wanted, ",") {
		return fmt.Errorf("run got tasks %v, want %v", got, wanted)
	}
	return nil
}

func waitGraded(ctx context.Context, cfg Config, p *Participant) (Report, error) {
	deadline := time.Now().Add(cfg.gradeTimeout())
	api := NewAPI(p.Server)
	var last string
	for {
		status, err := p.Status(ctx)
		if err != nil {
			return Report{}, err
		}
		progress, done := gradingProgress(status)
		var report Report
		if len(status.Tasks) > 0 {
			if report, err = api.Report(ctx, ReportSlug(status.Tasks[0].ReportURL)); err != nil {
				return report, err
			}
			progress += " | report " + reportProgress(report)
		}
		if progress != last {
			cfg.logf("grading: %s", progress)
			last = progress
		}
		if done && reportSettled(report, cfg.NoJudge) {
			return report, nil
		}
		if time.Now().After(deadline) {
			return report, fmt.Errorf("grading did not finish within %s: %s", cfg.gradeTimeout(), progress)
		}
		select {
		case <-ctx.Done():
			return Report{}, ctx.Err()
		case <-time.After(pollEvery):
		}
	}
}

func reportProgress(report Report) string {
	parts := []string{report.Doc.Status}
	for _, task := range report.Doc.Tasks {
		stages := make([]string, 0, len(task.Stage))
		for name, stage := range task.Stage {
			stages = append(stages, name+":"+stage)
		}
		sort.Strings(stages)
		parts = append(parts, task.TaskID+"{"+strings.Join(stages, " ")+"}")
	}
	return strings.Join(parts, " ")
}

func gradingProgress(status client.Status) (string, bool) {
	done := true
	var parts []string
	for _, task := range status.Tasks {
		parts = append(parts, task.TaskID+"="+task.Status)
		if task.Status != "graded" || task.Score == nil {
			done = false
		}
	}
	return strings.Join(parts, " "), done
}

func reportSettled(report Report, noJudge bool) bool {
	if report.Doc.Total == nil {
		return false
	}
	for _, task := range report.Doc.Tasks {
		if task.Total == nil {
			return false
		}
		for name, stage := range task.Stage {
			if noJudge && name == "judge" {
				continue
			}
			if stage == "pending" || stage == "running" {
				return false
			}
		}
	}
	return true
}

func gradedTask(report Report, taskID string) (Graded, error) {
	for _, task := range report.Doc.Tasks {
		if task.TaskID != taskID {
			continue
		}
		graded := Graded{TaskID: taskID, Expected: fixture.Expected{Total: *task.Total, Scores: numericScores(task.Scores)}}
		if task.Tests != nil {
			graded.Expected.Tests = fixture.ExpectedTests{Passed: task.Tests.Passed, Total: task.Tests.Total}
		}
		return graded, nil
	}
	return Graded{}, fmt.Errorf("report has no task %s", taskID)
}

func numericScores(scores map[string]any) map[string]float64 {
	numbers := map[string]float64{}
	for name, value := range scores {
		if number, ok := value.(float64); ok {
			numbers[name] = number
		}
	}
	return numbers
}

func checkPublicViews(ctx context.Context, cfg Config, admin *Admin, outcome *Outcome) error {
	public := NewAPI(admin.Base)
	slug := ReportSlug(outcome.ReportURL)
	rows, err := public.BoardRows(ctx, outcome.SessionID)
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return fmt.Errorf("board has %d rows, want 1", len(rows))
	}
	row := rows[0]
	if !near(row.Total, *outcome.Report.Doc.Total, cfg.tolerance()) {
		return fmt.Errorf("board total %.2f, report total %.2f", row.Total, *outcome.Report.Doc.Total)
	}
	for _, task := range outcome.Tasks {
		if !boardHasScore(row, task.TaskID, task.Expected.Total, cfg.tolerance()) {
			return fmt.Errorf("board row %+v does not show %s at %.2f", row.Tasks, task.TaskID, task.Expected.Total)
		}
	}
	if err := admin.Act(ctx, outcome.SessionID, "close"); err != nil {
		return err
	}
	closed, err := public.BoardRows(ctx, outcome.SessionID)
	if err != nil {
		return err
	}
	if len(closed) != 1 || closed[0].ReportID != slug {
		return fmt.Errorf("closed board row report_id %q, want %q", firstReportID(closed), slug)
	}
	outcome.Board = closed[0]
	for _, page := range []string{"/r/" + slug, "/s/" + outcome.SessionCode} {
		code, err := public.Status(ctx, page)
		if err != nil {
			return err
		}
		if code != http.StatusOK {
			return fmt.Errorf("GET %s: %d", page, code)
		}
	}
	return nil
}

func firstReportID(rows []BoardRow) string {
	if len(rows) == 0 {
		return ""
	}
	return rows[0].ReportID
}

func boardHasScore(row BoardRow, taskID string, total, tolerance float64) bool {
	for _, task := range row.Tasks {
		if task.TaskID == taskID && task.Score != nil && near(*task.Score, total, tolerance) {
			return true
		}
	}
	return false
}

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance+1e-9 }

func CompareExpected(want, got fixture.Expected, tolerance float64) error {
	var problems []string
	if !near(want.Total, got.Total, tolerance) {
		problems = append(problems, fmt.Sprintf("total %.2f, want %.2f±%.1f", got.Total, want.Total, tolerance))
	}
	for name, value := range want.Scores {
		if actual, ok := got.Scores[name]; !ok || !near(value, actual, tolerance) {
			problems = append(problems, fmt.Sprintf("%s %.2f, want %.2f±%.1f", name, actual, value, tolerance))
		}
	}
	if want.Tests != got.Tests {
		problems = append(problems, fmt.Sprintf("tests %d/%d, want %d/%d", got.Tests.Passed, got.Tests.Total, want.Tests.Passed, want.Tests.Total))
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	return errors.New(strings.Join(problems, "; "))
}

func tail(text string, lines int) string {
	split := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(split) > lines {
		split = split[len(split)-lines:]
	}
	return strings.Join(split, "\n")
}

func ApplyDiff(ctx context.Context, dir string, patch []byte) error {
	if len(strings.TrimSpace(string(patch))) == 0 {
		return nil
	}
	cmd := exec.CommandContext(ctx, "git", "apply", "--whitespace=nowarn", "-")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(string(patch))
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git apply in %s: %w: %s", dir, err, output)
	}
	return nil
}
