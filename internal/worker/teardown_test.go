package worker

import (
	"context"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
)

func holdPurgeJobs(t *testing.T) (started chan struct{}, release chan struct{}) {
	t.Helper()
	started, release = make(chan struct{}, 1), make(chan struct{})
	jobs.Register(model.JobPurge, func(ctx context.Context, _ core.App, _ *core.Record) error {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	})
	t.Cleanup(func() { jobs.Unregister(model.JobPurge) })
	return started, release
}

func TestTeardownStopsTheWorkerBeforeTheDatabaseCloses(t *testing.T) {
	app := migratedApp(t)
	started, release := holdPurgeJobs(t)
	saveRecord(t, app, JobsCollection, map[string]any{"kind": string(model.JobPurge), "status": string(model.JobQueued), "run_after": types.NowDateTime()})
	if err := startWorker(app); err != nil {
		t.Fatal(err)
	}
	w := For(app)
	select {
	case <-started:
	case <-time.After(5 * PollInterval):
		t.Fatal("the worker never picked up the job")
	}
	if err := app.ResetBootstrapState(); err != nil {
		t.Fatal(err)
	}
	close(release)
	w.inflight.wait()
	select {
	case <-w.loopDone:
	default:
		t.Fatal("the poll loop is still running after teardown")
	}
}

func TestDrainWaitsSafelyWhileThePollLoopDispatches(t *testing.T) {
	app := migratedApp(t)
	jobs.Register(model.JobPurge, func(context.Context, core.App, *core.Record) error { return nil })
	t.Cleanup(func() { jobs.Unregister(model.JobPurge) })
	w := For(app)
	w.Start()
	t.Cleanup(w.Stop)
	deadline := time.Now().Add(3 * PollInterval)
	for time.Now().Before(deadline) {
		saveRecord(t, app, JobsCollection, map[string]any{"kind": string(model.JobPurge), "status": string(model.JobQueued), "run_after": types.NowDateTime()})
		if err := w.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}
