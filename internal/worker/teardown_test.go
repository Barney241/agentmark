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

type heldJob struct {
	started  chan struct{}
	release  chan struct{}
	finished chan error
}

func holdPurgeJobsIgnoringCancel(t *testing.T) heldJob {
	t.Helper()
	held := heldJob{started: make(chan struct{}, 1), release: make(chan struct{}), finished: make(chan error, 1)}
	jobs.Register(model.JobPurge, func(_ context.Context, app core.App, _ *core.Record) error {
		held.started <- struct{}{}
		<-held.release
		_, err := app.CountRecords(JobsCollection)
		held.finished <- err
		return err
	})
	t.Cleanup(func() { jobs.Unregister(model.JobPurge) })
	return held
}

func TestTeardownWaitsForRunningJobsBeforeTheDatabaseCloses(t *testing.T) {
	app := migratedApp(t)
	held := holdPurgeJobsIgnoringCancel(t)
	saveRecord(t, app, JobsCollection, map[string]any{"kind": string(model.JobPurge), "status": string(model.JobQueued), "run_after": types.NowDateTime()})
	if err := startWorker(app); err != nil {
		t.Fatal(err)
	}
	w := For(app)
	select {
	case <-held.started:
	case <-time.After(5 * PollInterval):
		t.Fatal("the worker never picked up the job")
	}
	teardown := make(chan error, 1)
	go func() { teardown <- app.ResetBootstrapState() }()
	select {
	case err := <-teardown:
		t.Fatalf("teardown returned while a job was still running: %v", err)
	case <-time.After(2 * PollInterval):
	}
	close(held.release)
	if err := <-held.finished; err != nil {
		t.Fatalf("the job lost its database during teardown: %v", err)
	}
	if err := <-teardown; err != nil {
		t.Fatal(err)
	}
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
