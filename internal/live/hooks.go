package live

import (
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/boot"
)

const (
	decayJobID    = "agentmark_live_decay"
	decaySchedule = "* * * * *"
)

func init() {
	boot.Register(boot.Hook{Name: "live.submission_cleanup", Order: 41, Run: bindHooks})
}

func bindHooks(app core.App) error {
	app.OnRecordAfterCreateSuccess("submissions").Bind(&hook.Handler[*core.RecordEvent]{
		Id: "agentmark.live.submission",
		Func: func(e *core.RecordEvent) error {
			err := e.Next()
			if cleanupErr := DropDeltas(app, e.Record.GetString("assignment_task")); cleanupErr != nil {
				app.Logger().Warn("live deltas not dropped", "assignment_task", e.Record.GetString("assignment_task"), "error", cleanupErr)
			}
			return err
		},
	})
	app.OnRecordAfterUpdateSuccess("assignment_tasks").Bind(&hook.Handler[*core.RecordEvent]{
		Id: "agentmark.live.expired",
		Func: func(e *core.RecordEvent) error {
			err := e.Next()
			if e.Record.GetString("status") != string(model.AssignmentExpired) {
				return err
			}
			if cleanupErr := DropDeltas(app, e.Record.Id); cleanupErr != nil {
				app.Logger().Warn("live deltas not dropped", "assignment_task", e.Record.Id, "error", cleanupErr)
			}
			return err
		},
	})
	app.OnRecordAfterUpdateSuccess("runs").Bind(&hook.Handler[*core.RecordEvent]{
		Id: "agentmark.live.run_ended",
		Func: func(e *core.RecordEvent) error {
			err := e.Next()
			if e.Record.GetString("status") == string(model.RunRunning) {
				return err
			}
			if cleanupErr := RefreshBoard(app, e.Record.Id); cleanupErr != nil {
				app.Logger().Warn("live board fields not cleared", "run", e.Record.Id, "error", cleanupErr)
			}
			return err
		},
	})
	app.Cron().MustAdd(decayJobID, decaySchedule, func() {
		if err := DecayIdleAgents(app, api.Clock()); err != nil {
			app.Logger().Warn("idle live agents not decayed", "error", err)
		}
	})
	return nil
}

func DecayIdleAgents(app core.App, now time.Time) error {
	cutoff := now.Add(-ActiveWindow).UTC().Format(types.DefaultDateLayout)
	idle, err := app.FindRecordsByFilter("live_metrics", "active_agents > 0 && updated < {:cutoff}", "", 0, 0, dbx.Params{"cutoff": cutoff})
	if err != nil {
		return err
	}
	for _, metrics := range idle {
		if err := decay(app, metrics); err != nil {
			return err
		}
	}
	return nil
}

func decay(app core.App, metrics *core.Record) error {
	assignment, err := app.FindRecordById("assignment_tasks", metrics.GetString("assignment_task"))
	if err != nil {
		return err
	}
	metrics.Set("active_agents", 0)
	if err := app.Save(metrics); err != nil {
		return err
	}
	return RefreshBoard(app, assignment.GetString("run"))
}

func DropDeltas(app core.App, assignmentID string) error {
	assignment, err := app.FindRecordById("assignment_tasks", assignmentID)
	if err != nil {
		return err
	}
	return app.RunInTransaction(func(tx core.App) error {
		if _, err := tx.DB().NewQuery("DELETE FROM live_metrics WHERE assignment_task = {:a}").Bind(dbx.Params{"a": assignmentID}).Execute(); err != nil {
			return err
		}
		return refreshBoardRow(tx, assignment.GetString("run"))
	})
}
