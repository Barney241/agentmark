package api_test

import (
	"context"
	"testing"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
)

func TestDeletedParticipantIsNeitherExpiredNorInterrupted(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	a := apptest.NewAssignment(t, app, "withdrawn")
	a.Run.Set("started_at", time.Now().Add(-2*time.Hour))
	a.Run.Set("deadline", time.Now().Add(-time.Hour))
	if err := app.Save(a.Run); err != nil {
		t.Fatal(err)
	}
	apptest.Save(t, app, "board_rows", map[string]any{"session": a.Session.Id, "run": a.Run.Id, "display_name": "Ada"})
	if _, err := api.Tombstone(app, a.Participant.Id); err != nil {
		t.Fatal(err)
	}
	if rows, _ := app.FindRecordsByFilter("board_rows", "session = {:s}", "", 0, 0, dbx.Params{"s": a.Session.Id}); len(rows) != 0 {
		t.Fatalf("%d board rows survive the tombstone", len(rows))
	}
	for _, kind := range []model.JobKind{model.JobExpire, model.JobInterrupt} {
		job := apptest.Save(t, app, "jobs", map[string]any{
			"kind": string(kind), "assignment_task": a.AssignmentTask.Id, "status": "queued", "run_after": time.Now(),
			"payload": map[string]any{"after_min": 1},
		})
		if err := jobs.Dispatch(context.Background(), app, job); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	assignment, err := app.FindRecordById("assignment_tasks", a.AssignmentTask.Id)
	if err != nil {
		t.Fatal(err)
	}
	if assignment.GetString("status") != string(model.AssignmentAssigned) || !assignment.GetDateTime("interrupt_at").IsZero() {
		t.Fatalf("withdrawn assignment changed: status %s, interrupt_at %s", assignment.GetString("status"), assignment.GetDateTime("interrupt_at"))
	}
	if events, _ := app.FindRecordsByFilter("feed_events", "session = {:s}", "", 0, 0, dbx.Params{"s": a.Session.Id}); len(events) != 0 {
		t.Fatalf("%d feed events for a deleted participant", len(events))
	}
}
