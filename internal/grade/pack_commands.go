package grade

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Barney241/agentmark/internal/registry/packcmd"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	defaultDockerHost  = "unix:///var/run/docker.sock"
	validationDeadline = 20 * time.Minute
)

var ErrValidationFailed = errors.New("task pack validation failed")

func init() {
	packcmd.Register(packcmd.Command{Name: "validate", Usage: "validate <dir>", Summary: "Validate a task pack through the grading sandbox", Run: runValidate})
	packcmd.Register(packcmd.Command{Name: "calibrate", Usage: "calibrate <dir>/<id> [flags]", Summary: "Run blind calibration trials for a task", Run: runCalibrate})
}

func dockerFromEnv(ctx context.Context) (*Docker, error) {
	host := os.Getenv("DOCKER_HOST")
	if host == "" {
		host = defaultDockerHost
	}
	docker, err := NewDocker(host)
	if err != nil {
		return nil, err
	}
	if err := docker.Ping(ctx); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDockerUnavailable, err)
	}
	return docker, nil
}

func runValidate(ctx context.Context, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	flags.SetOutput(out)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: agentmarkd pack validate <dir>")
	}
	docker, err := dockerFromEnv(ctx)
	if err != nil {
		return err
	}
	validator := Validator{Docker: docker, Out: out}
	return validator.Validate(ctx, flags.Arg(0))
}

type Validator struct {
	Docker *Docker
	Out    io.Writer
}

func (v Validator) Validate(ctx context.Context, dir string) error {
	tasks, err := v.load(ctx, dir)
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		return fmt.Errorf("%w: no tasks under %s", ErrValidationFailed, dir)
	}
	failed := 0
	for _, task := range tasks {
		report := v.ValidateTask(ctx, task)
		fmt.Fprintln(v.Out, report)
		if !report.OK() {
			failed++
		}
	}
	fmt.Fprintf(v.Out, "%d/%d tasks valid\n", len(tasks)-failed, len(tasks))
	if failed > 0 {
		return fmt.Errorf("%w: %d of %d tasks", ErrValidationFailed, failed, len(tasks))
	}
	return nil
}

func (v Validator) load(ctx context.Context, dir string) ([]*taskpack.Task, error) {
	options := taskpack.Options{Images: ImageProvider{Docker: v.Docker}}
	if _, err := os.Stat(filepath.Join(dir, taskpack.DefinitionFile)); err == nil {
		task, err := taskpack.LoadTask(ctx, dir, options)
		if err != nil {
			return nil, err
		}
		return []*taskpack.Task{task}, nil
	}
	return taskpack.LoadPack(ctx, dir, options)
}

type TaskReport struct {
	TaskID   string
	Problems []string
	Warnings []string
	Starter  *taskpack.Outcome
	Solution *taskpack.Outcome
	Elapsed  time.Duration
}

func (r TaskReport) OK() bool { return len(r.Problems) == 0 }

func (r TaskReport) String() string {
	status := "ok  "
	if !r.OK() {
		status = "FAIL"
	}
	line := fmt.Sprintf("%s %s", status, r.TaskID)
	if r.Starter != nil {
		line += fmt.Sprintf(": starter passes %d/%d", r.Starter.Passed, r.Starter.Expected)
	}
	if r.Solution != nil {
		line += fmt.Sprintf(", solution passes %d/%d in %.1fs", r.Solution.Passed, r.Solution.Expected, r.Elapsed.Seconds())
	}
	for _, problem := range r.Problems {
		line += "\n     problem: " + problem
	}
	for _, warning := range r.Warnings {
		line += "\n     warning: " + warning
	}
	return line
}

func (v Validator) ValidateTask(ctx context.Context, task *taskpack.Task) TaskReport {
	report := TaskReport{TaskID: task.ID()}
	for _, problem := range task.StaticProblems() {
		report.Problems = append(report.Problems, problem.String())
	}
	report.Warnings = calibrationWarnings(task)
	if task.Calibration != nil && task.Calibration.TaskID != task.ID() {
		report.Problems = append(report.Problems, fmt.Sprintf("trials/calibration.json task_id %q does not match the task", task.Calibration.TaskID))
	}
	if !report.OK() || task.Definition.Grade != "tests" {
		return report
	}
	ctx, cancel := context.WithTimeout(ctx, validationDeadline)
	defer cancel()
	origin, err := OriginFromDir(ctx, filepath.Join(task.Dir, taskpack.RepoDir))
	if err != nil {
		report.Problems = append(report.Problems, "repo/: "+err.Error())
		return report
	}
	defer origin.Close()
	sandbox := Sandbox{Docker: v.Docker}
	starter, err := Grade(ctx, sandbox, Attempt{JobID: "validate-" + task.ID(), Task: task, Origin: origin})
	if err != nil {
		report.Problems = append(report.Problems, "starter run: "+err.Error())
		return report
	}
	report.Starter = &starter.Outcome
	if starter.Outcome.Expected == 0 {
		report.Problems = append(report.Problems, "no hidden test cases found")
	} else if starter.Outcome.AllPassed() {
		report.Problems = append(report.Problems, "repo/ already passes every hidden case")
	}
	solution, err := os.ReadFile(filepath.Join(task.Dir, taskpack.SolutionFile))
	if err != nil {
		report.Problems = append(report.Problems, "solution.patch: "+err.Error())
		return report
	}
	solved, err := Grade(ctx, sandbox, Attempt{JobID: "validate-" + task.ID(), Task: task, Origin: origin, Diff: solution})
	if err != nil {
		report.Problems = append(report.Problems, "solution run: "+err.Error())
		return report
	}
	report.Solution = &solved.Outcome
	report.Elapsed = solved.Run.Elapsed
	switch {
	case !solved.Workspace.Applied:
		report.Problems = append(report.Problems, "solution.patch does not apply to repo/")
	case !solved.Outcome.AllPassed():
		report.Problems = append(report.Problems, "solution fails hidden cases:\n"+solved.Run.LogTail)
	case solved.Run.Elapsed > SolutionTimeLimit(task.Limits):
		report.Problems = append(report.Problems, fmt.Sprintf("solution took %s, over half the %s timeout", solved.Run.Elapsed.Round(time.Second), task.Limits.Timeout()))
	}
	return report
}

func calibrationWarnings(task *taskpack.Task) []string {
	calibration := task.Calibration
	if calibration == nil {
		if _, err := os.Stat(filepath.Join(task.Dir, filepath.FromSlash(taskpack.CalibrationFile))); err != nil {
			return []string{"no trials/calibration.json"}
		}
		return nil
	}
	var warnings []string
	if calibration.ContentHash != task.ContentHash {
		warnings = append(warnings, "calibration.json is stale: content_hash differs")
	}
	if calibration.Verdict.Status != taskpack.VerdictOK {
		warnings = append(warnings, "calibration verdict "+calibration.Verdict.Status+": "+calibration.Verdict.Reason)
	}
	return warnings
}
