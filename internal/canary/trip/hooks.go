package trip

import (
	"context"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"

	"github.com/Barney241/agentmark/internal/registry/boot"
)

func init() {
	boot.Register(boot.Hook{Name: "canary.outcome_hooks", Order: 40, Run: bindHooks})
}

func afterSave(id string, react func(*core.RecordEvent)) *hook.Handler[*core.RecordEvent] {
	return &hook.Handler[*core.RecordEvent]{Id: id, Func: func(e *core.RecordEvent) error {
		err := e.Next()
		react(e)
		return err
	}}
}

func bindHooks(app core.App) error {
	app.OnRecordAfterCreateSuccess("submissions").Bind(afterSave("agentmark.canary.submission", func(e *core.RecordEvent) {
		reevaluate(app, e.Record.GetString("assignment_task"))
	}))
	app.OnRecordAfterCreateSuccess("results").Bind(afterSave("agentmark.canary.results_create", func(e *core.RecordEvent) {
		if judgeWritten(e.Record) {
			reevaluate(app, e.Record.GetString("assignment_task"))
		}
	}))
	app.OnRecordAfterUpdateSuccess("results").Bind(afterSave("agentmark.canary.results_update", func(e *core.RecordEvent) {
		if judgeChanged(e.Record) {
			reevaluate(app, e.Record.GetString("assignment_task"))
		}
	}))
	return nil
}

func judgeWritten(record *core.Record) bool {
	judge := record.GetString("judge")
	return judge != "" && judge != "null"
}

func judgeChanged(record *core.Record) bool {
	return judgeWritten(record) && record.Original().GetString("judge") != record.GetString("judge")
}

func reevaluate(app core.App, assignmentID string) {
	if _, err := Evaluate(context.Background(), app, assignmentID, nil); err != nil {
		app.Logger().Warn("canary outcome not evaluated", "assignment_task", assignmentID, "error", err)
	}
}
