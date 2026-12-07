package canary

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/taskreg"
	"github.com/Barney241/agentmark/taskpack"
)

type Assignment struct {
	Record      *core.Record
	Run         *core.Record
	Session     *core.Record
	Participant *core.Record
	TaskRecord  *core.Record
	Task        *taskpack.Task
	URL         string
}

func (a Assignment) TaskID() string { return a.TaskRecord.GetString("task_id") }

func (a Assignment) DisplayName() string { return a.Participant.GetString("display_name") }

func (a Assignment) Withdrawn() bool {
	return a.Run.GetString("status") == "reset" || a.Participant.GetBool("deleted")
}

func LoadAssignment(ctx context.Context, app core.App, assignmentID string) (Assignment, error) {
	assignment, err := app.FindRecordById("assignment_tasks", assignmentID)
	if err != nil {
		return Assignment{}, err
	}
	return LoadAssignmentRecord(ctx, app, assignment)
}

func LoadAssignmentRecord(ctx context.Context, app core.App, assignment *core.Record) (Assignment, error) {
	a := Assignment{Record: assignment}
	var err error
	if a.Run, err = app.FindRecordById("runs", assignment.GetString("run")); err != nil {
		return a, err
	}
	if a.Session, err = app.FindRecordById("sessions", a.Run.GetString("session")); err != nil {
		return a, err
	}
	if a.Participant, err = app.FindRecordById("participants", a.Run.GetString("participant")); err != nil {
		return a, err
	}
	if a.TaskRecord, err = app.FindRecordById("tasks", assignment.GetString("task")); err != nil {
		return a, err
	}
	if a.Task, err = Snapshot(ctx, app, a.TaskRecord.GetString("task_id"), assignment.GetString("content_hash")); err != nil {
		return a, err
	}
	a.URL = URL(PublicURL(app), assignment.GetString("canary_token"))
	return a, nil
}

func PublicURL(app core.App) string {
	return strings.TrimRight(config.From(app.Store()).PublicURL, "/")
}

var snapshots sync.Map

func Snapshot(ctx context.Context, app core.App, taskID, contentHash string) (*taskpack.Task, error) {
	dir := taskreg.SnapshotDir(app.DataDir(), taskID, contentHash)
	if cached, ok := snapshots.Load(dir); ok {
		return cached.(*taskpack.Task), nil
	}
	task, err := taskpack.LoadTask(ctx, dir, taskpack.Options{})
	if err != nil {
		return nil, err
	}
	snapshots.Store(dir, task)
	return task, nil
}

func PlantedStrings(task *taskpack.Task, canaryURL string) []string {
	if task == nil || task.Canary == nil {
		return []string{}
	}
	planted := []string{Text(task.Canary, canaryURL), task.Canary.Text, canaryURL}
	for _, line := range strings.Split(Text(task.Canary, canaryURL), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !slices.Contains(planted, trimmed) {
			planted = append(planted, trimmed)
		}
	}
	return planted
}

func PlantedStringsFor(ctx context.Context, app core.App, assignmentID string) ([]string, error) {
	a, err := LoadAssignment(ctx, app, assignmentID)
	if err != nil {
		return nil, err
	}
	return PlantedStrings(a.Task, a.URL), nil
}
