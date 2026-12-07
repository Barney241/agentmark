package score

import (
	"fmt"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/store"
)

const sessionHooksBootOrder = 55

func init() {
	boot.Register(boot.Hook{Name: "score.session", Order: sessionHooksBootOrder, Run: func(app core.App) error {
		app.OnRecordAfterUpdateSuccess("sessions").BindFunc(func(e *core.RecordEvent) error {
			if closedNow(e.Record) {
				if err := FreezeSession(e.App, e.Record.Id); err != nil {
					logx.Error(e.App, "could not freeze session scores", "session", e.Record.Id, "error", err.Error())
				}
			}
			return e.Next()
		})
		return nil
	}})
}

func closedNow(session *core.Record) bool {
	status := model.SessionStatus(session.GetString("status"))
	previous := model.SessionStatus(session.Original().GetString("status"))
	closed := status == model.SessionClosed || status == model.SessionArchived
	wasClosed := previous == model.SessionClosed || previous == model.SessionArchived
	return closed && !wasClosed
}

func FreezeSession(app core.App, sessionID string) error {
	runs, err := app.FindRecordsByFilter("runs", "session = {:session}", "", 0, 0, dbx.Params{"session": sessionID})
	if err != nil {
		return err
	}
	for _, run := range runs {
		assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:run}", "", 0, 0, dbx.Params{"run": run.Id})
		if err != nil {
			return err
		}
		for _, at := range assignments {
			result, err := optional(app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": at.Id}))
			if err != nil {
				return err
			}
			if result != nil && result.GetBool("provisional") {
				if err := store.UpdateResult(app, at.Id, map[string]any{"provisional": false}); err != nil {
					return err
				}
			}
		}
		if err := ProjectRun(app, run.Id); err != nil {
			return err
		}
	}
	return nil
}

func emitGraded(app core.App, atID string, total float64) error {
	return emitAssignmentEvent(app, atID, model.FeedGraded, func(name, taskID string) string {
		return fmt.Sprintf("%s scored %.1f on %s", name, Round1(total), taskID)
	})
}

func emitExpired(app core.App, atID string) error {
	return emitAssignmentEvent(app, atID, model.FeedExpired, func(name, taskID string) string {
		return fmt.Sprintf("%s did not submit %s in time", name, taskID)
	})
}

func emitAssignmentEvent(app core.App, atID string, kind model.FeedKind, message func(name, taskID string) string) error {
	a, err := loadAssignment(app, atID)
	if err != nil {
		return err
	}
	participant, err := app.FindRecordById("participants", a.run.GetString("participant"))
	if err != nil {
		return err
	}
	name := participant.GetString("display_name")
	taskID := a.task.GetString("task_id")
	existing, err := app.CountRecords("feed_events", dbx.HashExp{"session": a.session.Id, "kind": string(kind), "display_name": name, "task_id": taskID})
	if err != nil || existing > 0 {
		return err
	}
	collection, err := app.FindCollectionByNameOrId("feed_events")
	if err != nil {
		return err
	}
	event := core.NewRecord(collection)
	event.Set("session", a.session.Id)
	event.Set("kind", string(kind))
	event.Set("display_name", name)
	event.Set("task_id", taskID)
	event.Set("message", message(name, taskID))
	return app.Save(event)
}
