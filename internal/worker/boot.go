package worker

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/registry/boot"
)

const BootOrder = 50

func init() {
	boot.Register(boot.Hook{Name: "worker", Order: BootOrder, Run: startWorker})
}

func startWorker(app core.App) error {
	requeued, err := RequeueRunning(app)
	if err != nil {
		return err
	}
	if requeued > 0 {
		logx.Info(app, "re-queued jobs left running", "count", requeued)
	}
	app.OnRecordAfterCreateSuccess("submissions").BindFunc(func(e *core.RecordEvent) error {
		if err := StartPipeline(e.App, e.Record.GetString("assignment_task")); err != nil {
			logx.Error(e.App, "could not queue grading", "submission", e.Record.Id, "error", err.Error())
		}
		return e.Next()
	})
	w := For(app)
	app.OnTerminate().BindFunc(func(e *core.TerminateEvent) error {
		w.Stop()
		return e.Next()
	})
	app.OnBootstrapClear().BindFunc(func(e *core.BootstrapEvent) error {
		w.Stop()
		return e.Next()
	})
	w.Start()
	return nil
}
