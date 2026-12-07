package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"
)

type SetupStep struct {
	Dir     string
	TaskID  string
	Command string
}

func SetupSteps(materialized []Materialized) []SetupStep {
	var steps []SetupStep
	for _, m := range materialized {
		if m.Task.Setup != "" && m.Outcome != Foreign {
			steps = append(steps, SetupStep{Dir: m.Dir, TaskID: m.Task.TaskID, Command: m.Task.Setup})
		}
	}
	return steps
}

func RunSetup(ctx context.Context, steps []SetupStep, budget time.Duration, out io.Writer) []error {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var failures []error
	for _, step := range steps {
		fmt.Fprintf(out, "  %s: %s\n", step.TaskID, step.Command)
		cmd := shellCommand(ctx, step.Command)
		cmd.Dir = step.Dir
		cmd.Stdout, cmd.Stderr = out, out
		cmd.Env = os.Environ()
		if err := cmd.Run(); err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = fmt.Errorf("setup allowance of %s used up", budget)
			}
			failures = append(failures, fmt.Errorf("%s setup: %w", step.TaskID, err))
		}
	}
	return failures
}

func shellCommand(ctx context.Context, command string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.CommandContext(ctx, "cmd", "/C", command)
	}
	return exec.CommandContext(ctx, "sh", "-c", command)
}
