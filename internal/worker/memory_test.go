package worker

import (
	"context"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	_ "github.com/Barney241/agentmark/migrations"
	"github.com/Barney241/agentmark/taskpack"
)

func migratedApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	return app
}

func saveRecord(t *testing.T, app core.App, collection string, data map[string]any) *core.Record {
	t.Helper()
	target, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	record := core.NewRecord(target)
	for key, value := range data {
		record.Set(key, value)
	}
	if err := app.SaveNoValidate(record); err != nil {
		t.Fatal(err)
	}
	return record
}

func queueTestsJob(t *testing.T, app core.App, memory string) {
	t.Helper()
	bytes, err := taskpack.ParseSize(memory)
	if err != nil {
		t.Fatal(err)
	}
	task := saveRecord(t, app, "tasks", map[string]any{"task_id": "t-" + core.GenerateDefaultRandomId(), "sandbox": taskpack.SandboxLimits{MemoryBytes: bytes}})
	at := saveRecord(t, app, "assignment_tasks", map[string]any{"task": task.Id, "task_token": "amt_" + task.Id, "canary_token": "can_" + task.Id})
	saveRecord(t, app, JobsCollection, map[string]any{"kind": string(model.JobTests), "assignment_task": at.Id, "status": string(model.JobQueued), "run_after": types.NowDateTime().AddDate(0, 0, -1)})
}

func setBudget(t *testing.T, app core.App, budget string) {
	t.Helper()
	settings, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		t.Fatal(err)
	}
	settings.Set("tests_memory_budget", budget)
	if err := app.Save(settings); err != nil {
		t.Fatal(err)
	}
}

func claimedMemory(jobs []claimedJob) []int64 {
	var out []int64
	for _, job := range jobs {
		out = append(out, job.memory)
	}
	return out
}

func TestTestsJobsStartOnlyWhileTheirMemoryFitsTheBudget(t *testing.T) {
	if _, ok := jobs.Lookup(model.JobTests); !ok {
		jobs.Register(model.JobTests, func(context.Context, core.App, *core.Record) error { return nil })
		t.Cleanup(func() { jobs.Unregister(model.JobTests) })
	}
	app := migratedApp(t)
	setBudget(t, app, "4g")
	queueTestsJob(t, app, "3g")
	queueTestsJob(t, app, "2g")
	queueTestsJob(t, app, "1g")
	w := &Worker{app: app, pools: newPools()}
	tests := w.pools[0]

	first, err := w.claim(tests, 3)
	if err != nil || len(first) != 1 || first[0].memory != 3<<30 || tests.reserved != 3<<30 {
		t.Fatalf("first claim = %v reserved %d err=%v", claimedMemory(first), tests.reserved, err)
	}
	if more, _ := w.claim(tests, 3); len(more) != 0 {
		t.Fatalf("a job behind the queue head jumped it: %v", claimedMemory(more))
	}
	w.releaseMemory(tests, first[0].memory)
	second, err := w.claim(tests, 3)
	if err != nil || len(second) != 2 || tests.reserved != 3<<30 {
		t.Fatalf("second claim = %v reserved %d err=%v", claimedMemory(second), tests.reserved, err)
	}
}

func TestAJobLargerThanTheBudgetRunsAlone(t *testing.T) {
	if _, ok := jobs.Lookup(model.JobTests); !ok {
		jobs.Register(model.JobTests, func(context.Context, core.App, *core.Record) error { return nil })
		t.Cleanup(func() { jobs.Unregister(model.JobTests) })
	}
	app := migratedApp(t)
	setBudget(t, app, "1g")
	queueTestsJob(t, app, "3g")
	queueTestsJob(t, app, "512m")
	w := &Worker{app: app, pools: newPools()}
	tests := w.pools[0]
	claimed, err := w.claim(tests, 2)
	if err != nil || len(claimed) != 1 || claimed[0].memory != 3<<30 {
		t.Fatalf("claim = %v err=%v", claimedMemory(claimed), err)
	}
}
