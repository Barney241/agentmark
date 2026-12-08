package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/client"
)

const notStartedYet = "you have not started yet: run `agentmark start` when the organizer says go"

type taskFinder func(task client.StatusTask) string

func folderFinder(ctx context.Context, cwd string, cfg *cliconfig.Config) taskFinder {
	sessionDir := storedSessionDir(cfg)
	return func(task client.StatusTask) string {
		name := client.TaskDirName(task.Position, task.TaskID)
		if stored := filepath.Join(sessionDir, name); sessionDir != "" && isDir(stored) {
			return stored
		}
		if dir, ok := client.LocateTaskDir(ctx, cwd, task); ok {
			return dir
		}
		if sessionDir != "" {
			return filepath.Join(sessionDir, name)
		}
		return filepath.Join(client.SessionDir("", cfg.SessionCode), name)
	}
}

func storedSessionDir(cfg *cliconfig.Config) string {
	if cfg.SessionDir == "" || filepath.Base(cfg.SessionDir) != client.SessionDir("", cfg.SessionCode) {
		return ""
	}
	return cfg.SessionDir
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func nextAction(status client.Status, find taskFinder) string {
	if status.SettingUp {
		return "Next: wait for setup to finish, then follow the steps `agentmark start` printed (also saved in " + startHereFile + ")."
	}
	open := status.Open()
	if len(open) == 0 || status.Remaining() == 0 {
		return finishedLine(status, open)
	}
	task := open[0]
	return fmt.Sprintf("Next: open %s in your agent and work on %s, then run `agentmark submit` inside that folder.", find(task), taskName(task))
}

func finishedLine(status client.Status, open []client.StatusTask) string {
	reason := "all your tasks are handed in"
	if len(open) > 0 || !anySubmitted(status) {
		reason = "time is up"
	}
	if status.ReportURL == "" {
		return "Next: " + reason + ". Your report fills in as tasks are graded."
	}
	return "Next: " + reason + ". Your report: " + status.ReportURL
}

func anySubmitted(status client.Status) bool {
	for _, task := range status.Tasks {
		if task.Submitted() {
			return true
		}
	}
	return false
}

func taskName(task client.StatusTask) string {
	if task.Title != "" {
		return task.Title
	}
	return task.TaskID
}

func afterSubmit(status client.Status, find taskFinder) string {
	open := status.Open()
	if len(open) == 0 {
		return "That was your last task. " + finishedLine(status, open)
	}
	if status.Remaining() == 0 {
		return finishedLine(status, open)
	}
	left := fmt.Sprintf("%d tasks left", len(open))
	if len(open) == 1 {
		left = "1 task left"
	}
	return fmt.Sprintf("%s, %s of time. %s", left, formatRemaining(status.Remaining()), nextAction(status, find))
}
