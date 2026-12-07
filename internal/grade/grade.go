package grade

import (
	"context"
	"path/filepath"
	"time"

	"github.com/Barney241/agentmark/taskpack"
)

type Attempt struct {
	JobID   string
	Task    *taskpack.Task
	Origin  *Origin
	Diff    []byte
	Timeout time.Duration
}

type Graded struct {
	Workspace Workspace
	Plan      taskpack.Plan
	Run       Run
	Outcome   taskpack.Outcome
}

func (g Graded) Ran() bool { return g.Workspace.Applied }

func Grade(ctx context.Context, runner Runner, attempt Attempt) (Graded, error) {
	task := attempt.Task
	hidden, err := taskpack.ReadHidden(filepath.Join(task.Dir, taskpack.HiddenDir))
	if err != nil {
		return Graded{}, err
	}
	plan := taskpack.PlanFiles(hidden, task.Definition.Runners)
	workspace, err := attempt.Origin.Build(ctx, WorkspaceRequest{
		Diff:           attempt.Diff,
		ProtectedPaths: task.Definition.ProtectedPaths,
		Hidden:         hidden,
	})
	if err != nil {
		return Graded{}, err
	}
	graded := Graded{Workspace: workspace, Plan: plan}
	if !workspace.Applied {
		graded.Outcome = taskpack.Outcome{Expected: plan.Expected()}
		return graded, nil
	}
	run, err := runner.Run(ctx, Spec{
		JobID:     attempt.JobID,
		Image:     task.GradingImage(),
		Workspace: workspace.Tar,
		Plan:      plan,
		Deps:      task.Definition.Deps,
		Env:       task.GoModuleMode().Env,
		Timeout:   attempt.Timeout,
	})
	if err != nil {
		return Graded{}, err
	}
	graded.Run = run
	graded.Outcome = taskpack.Score(plan, run.Outputs)
	if run.TimedOut {
		graded.Outcome.TimedOut = true
	}
	return graded, nil
}
