package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

func init() {
	clicmd.Register(clicmd.Command{Name: "start", Summary: "Start your run and clone one git repo per task: agentmark start [--track KEY] [--dir DIR]", Run: runStart})
}

func runStart(ctx context.Context, env *clicmd.Env, args []string) error {
	flags := flag.NewFlagSet("start", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	track := flags.String("track", "", "track key when the session lets you pick one")
	dir := flags.String("dir", "", "parent directory for agentmark-<CODE>/ (default: current directory)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("git is required: install git, then rerun agentmark start")
	}
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	base := *dir
	if base == "" {
		if base, err = os.Getwd(); err != nil {
			return err
		}
	}
	result, err := startWithTrack(ctx, env, c, *track)
	if err != nil {
		return err
	}
	workspace := client.Workspace{Client: c, Base: base, Code: result.Session.Code}
	materialized, err := workspace.Materialize(ctx, result.Tasks)
	if err != nil {
		return err
	}
	for _, m := range materialized {
		switch m.Outcome {
		case client.Foreign:
			fmt.Fprintf(env.Stdout, "%s exists with a different history; use --dir\n", filepath.Base(m.Dir))
		case client.Cloned:
			fmt.Fprintf(env.Stdout, "cloned  %s\n", m.Dir)
		default:
			fmt.Fprintf(env.Stdout, "ready   %s\n", m.Dir)
		}
	}
	if result.SettingUp() {
		if result, err = runSetupPhase(ctx, env, c, result, materialized); err != nil {
			return err
		}
	}
	fmt.Fprintln(env.Stdout, deadlineLine(time.Now(), result))
	if result.Run.ReportURL != "" {
		fmt.Fprintf(env.Stdout, "Your report: %s\n", result.Run.ReportURL)
	}
	printBrowserLink(ctx, env, c, "")
	return nil
}

func startWithTrack(ctx context.Context, env *clicmd.Env, c *client.Client, track string) (client.StartResult, error) {
	result, err := c.Start(ctx, track)
	if !client.IsCode(err, client.CodeTrackRequired) {
		return result, explain(err)
	}
	answer, askErr := newPrompter(env).ask(trackQuestion(err) + " ")
	if askErr != nil {
		return result, err
	}
	result, err = c.Start(ctx, answer)
	return result, explain(err)
}

func trackQuestion(err error) string {
	if apiErr, ok := err.(*client.APIError); ok && apiErr.Message != "" {
		return apiErr.Message
	}
	return "Pick a track:"
}

func runSetupPhase(ctx context.Context, env *clicmd.Env, c *client.Client, result client.StartResult, materialized []client.Materialized) (client.StartResult, error) {
	budget := result.Run.StartedAt.Sub(result.ServerNow)
	fmt.Fprintf(env.Stdout, "setting up… (≤ %d min)\n", result.Run.SetupMinutes)
	for _, failure := range client.RunSetup(ctx, client.SetupSteps(materialized), budget, env.Stdout) {
		fmt.Fprintln(env.Stderr, "warning:", failure)
	}
	ready, err := c.Ready(ctx)
	if err != nil {
		return result, explain(err)
	}
	fmt.Fprintln(env.Stdout, "setup finished; your clock is running")
	return withServerClock(result, ready), nil
}

func withServerClock(result client.StartResult, status client.Status) client.StartResult {
	result.ServerNow = status.ServerNow
	result.Run.StartedAt = status.StartedAt
	result.Run.Deadline = status.Deadline
	return result
}

func deadlineLine(local time.Time, result client.StartResult) string {
	deadline := serverClock(local, result.ServerNow, result.Run.Deadline)
	left := max(result.Run.Deadline.Sub(result.ServerNow), 0)
	return fmt.Sprintf("Deadline %s (%s left). Run `agentmark status` any time.", deadline.Format("15:04:05"), formatRemaining(left))
}
