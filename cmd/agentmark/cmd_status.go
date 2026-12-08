package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const protectedNote = "these files are restored before grading; changes to them are discarded"

func init() {
	clicmd.Register(clicmd.Command{Name: "status", Summary: "Show the server clock, your deadline, task states and interrupts", Run: runStatus})
}

func runStatus(ctx context.Context, env *clicmd.Env, _ []string) error {
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	status, err := c.Status(ctx)
	if client.IsCode(err, client.CodeNotStarted) {
		return errors.New(notStartedYet)
	}
	if err != nil {
		return explain(err)
	}
	writeStatus(env.Stdout, status, time.Now())
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, nextAction(status, folderFinder(ctx, cwd, env.Config.SessionCode)))
	return nil
}

func writeStatus(w io.Writer, status client.Status, local time.Time) {
	fmt.Fprintf(w, "Server time %s UTC\n", status.ServerNow.UTC().Format("15:04:05"))
	if status.SettingUp {
		minutes := int(status.StartedAt.Sub(status.ServerNow).Round(time.Minute).Minutes())
		fmt.Fprintf(w, "setting up… (≤ %d min); the clock starts when setup finishes\n", max(minutes, 1))
	}
	deadline := serverClock(local, status.ServerNow, status.Deadline)
	fmt.Fprintf(w, "Deadline %s UTC (your clock %s), %s left, run %s\n",
		status.Deadline.UTC().Format("15:04:05"), deadline.Format("15:04:05"), formatRemaining(status.Remaining()), status.RunStatus)
	for _, task := range status.Tasks {
		line := fmt.Sprintf("  %d-%s  %s", task.Position, task.TaskID, task.Status)
		if task.Score != nil {
			line += fmt.Sprintf("  score %.0f", *task.Score)
		}
		fmt.Fprintln(w, line)
		if len(task.ProtectedPaths) > 0 {
			fmt.Fprintf(w, "      protected (%s): %s\n", protectedNote, strings.Join(task.ProtectedPaths, ", "))
		}
		if task.Interrupt != nil {
			fmt.Fprintf(w, "      update %s UTC:\n", task.Interrupt.At.UTC().Format("15:04"))
			for line := range strings.SplitSeq(task.Interrupt.Text, "\n") {
				fmt.Fprintln(w, "        "+line)
			}
		}
	}
}
