package apptest

import (
	"testing"

	pbcore "github.com/pocketbase/pocketbase/core"
)

type Assignment struct {
	Session        *pbcore.Record
	Participant    *pbcore.Record
	Run            *pbcore.Record
	Task           *pbcore.Record
	AssignmentTask *pbcore.Record
}

func Save(t testing.TB, app pbcore.App, collection string, data map[string]any) *pbcore.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	record := pbcore.NewRecord(c)
	record.Load(data)
	if err := app.Save(record); err != nil {
		t.Fatalf("save %s: %v", collection, err)
	}
	return record
}

func NewAssignment(t testing.TB, app pbcore.App, taskID string) Assignment {
	t.Helper()
	var a Assignment
	a.Session = Save(t, app, "sessions", map[string]any{"code": "TEST-" + taskID, "status": "open", "n_tasks": 1})
	a.Participant = Save(t, app, "participants", map[string]any{"session": a.Session.Id, "email": taskID + "@example.com", "display_name": "Ada"})
	a.Run = Save(t, app, "runs", map[string]any{"session": a.Session.Id, "participant": a.Participant.Id, "status": "running"})
	a.Task = Save(t, app, "tasks", map[string]any{"task_id": taskID, "title": taskID, "active": true})
	a.AssignmentTask = Save(t, app, "assignment_tasks", map[string]any{
		"run": a.Run.Id, "task": a.Task.Id, "position": 1, "status": "assigned",
		"task_token": "amt_" + taskID, "canary_token": "can_" + taskID,
	})
	return a
}
