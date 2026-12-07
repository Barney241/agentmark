package acceptance

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/taskreg"
	"github.com/Barney241/agentmark/internal/worker"
	"github.com/Barney241/agentmark/taskpack"
)

const gib = 1 << 30

func (w *world) registerSandbox(sc *godog.ScenarioContext) {
	sc.Step(`^the task declares \[sandbox\] (.+)$`, w.taskDeclaresSandbox)
	sc.Step(`^the container gets (tmpfs /tmp 3g|memory 3g and swap 3g|2\.5 cpus|a 600 s timeout and validation allows the solution 300 s)$`, w.containerGets)
	sc.Step(`^settings\.sandbox_max_memory is "([^"]*)"$`, w.sandboxMaxMemory)
	sc.Step(`^pack validate and registry sync both reject the task with "([^"]*)" naming "([^"]*)"$`, w.sandboxRejected)
	sc.Step(`^only its \[sandbox\] table changes and tasks are synced$`, w.changeSandboxAndSync)
	sc.Step(`^settings\.tests_memory_budget is "([^"]*)" and (\d+) queued tests jobs whose tasks declare memory "([^"]*)"$`, w.queuedBigTestsJobs)
	sc.Step(`^at most (\d+) of them hold the sandbox at once and all (\d+) finish$`, w.memoryBudgetHolds)
}

func appendToDefinition(taskDir, text string) error {
	path := filepath.Join(taskDir, taskpack.DefinitionFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(raw) > 0 && !bytes.HasSuffix(raw, []byte("\n")) {
		raw = append(raw, '\n')
	}
	return os.WriteFile(path, append(raw, []byte(text+"\n")...), 0o644)
}

func (w *world) taskDeclaresSandbox(setting string) error {
	table := "[sandbox]\n" + setting
	if err := appendToDefinition(w.grading.dir, table); err != nil {
		return err
	}
	w.grading.pendingSandbox = table
	return w.grading.load()
}

func (w *world) containerGets(limit string) error {
	host := w.grading.config.HostConfig
	var ok bool
	switch limit {
	case "tmpfs /tmp 3g":
		ok = strings.Contains(host.Tmpfs["/tmp"], "size=3g")
	case "memory 3g and swap 3g":
		ok = host.Memory == 3*gib && host.MemorySwap == 3*gib
	case "2.5 cpus":
		ok = host.NanoCPUs == 2_500_000_000
	default:
		ok = w.grading.task.Limits.Timeout() == 600*time.Second && grade.SolutionTimeLimit(w.grading.task.Limits) == 300*time.Second
	}
	if !ok {
		return fmt.Errorf("container %+v, limits %+v", host, w.grading.task.Limits)
	}
	return nil
}

func (w *world) settingsRow() (*core.Record, error) {
	if err := w.boot(); err != nil {
		return nil, err
	}
	return w.app.FindFirstRecordByFilter("settings", "id != ''")
}

func (w *world) sandboxMaxMemory(size string) error {
	settings, err := w.settingsRow()
	if err != nil {
		return err
	}
	settings.Set("sandbox_max_memory", size)
	return w.app.Save(settings)
}

func (w *world) sandboxRejected(reason, detail string) error {
	if !slices.ContainsFunc(w.grading.task.Problems, func(p taskpack.Problem) bool { return p.Reason == reason && p.Detail == detail }) {
		return fmt.Errorf("pack validate problems %v", w.grading.task.Problems)
	}
	if err := appendToDefinition(w.taskDir(interruptTask), w.grading.pendingSandbox); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	rejected := slices.ContainsFunc(w.syncResult.Rejected, func(r taskreg.Rejection) bool {
		return r.TaskID == interruptTask && slices.Contains(r.Reasons, reason)
	})
	record, err := w.app.FindFirstRecordByData("tasks", "task_id", interruptTask)
	if err != nil {
		return err
	}
	if !rejected || record.GetBool("active") {
		return fmt.Errorf("sync %+v, task active=%v", w.syncResult, record.GetBool("active"))
	}
	return nil
}

func (w *world) changeSandboxAndSync() error {
	if err := appendToDefinition(filepath.Join(w.packDir, w.taskID), "[sandbox]\nmemory = \"2g\"\ntimeout_s = 450"); err != nil {
		return err
	}
	return w.sync()
}

type budgetProbe struct {
	mu      sync.Mutex
	maxHeld int
	done    int
	jobIDs  []string
}

func (w *world) queuedBigTestsJobs(budget string, count int, memory string) error {
	settings, err := w.settingsRow()
	if err != nil {
		return err
	}
	settings.Set("tests_memory_budget", budget)
	settings.Set("workers_tests", count+1)
	if err := w.app.Save(settings); err != nil {
		return err
	}
	memoryBytes, err := taskpack.ParseSize(memory)
	if err != nil {
		return err
	}
	probe := &budgetProbe{}
	for i := range count {
		jobID, err := w.queueTestsJobWithMemory(fmt.Sprintf("budget-%d", i), memoryBytes)
		if err != nil {
			return err
		}
		probe.jobIDs = append(probe.jobIDs, jobID)
	}
	w.grading.probe = probe
	return nil
}

func (w *world) queueTestsJobWithMemory(taskID string, memory int64) (string, error) {
	save := func(collection string, fields map[string]any) (*core.Record, error) {
		target, err := w.app.FindCollectionByNameOrId(collection)
		if err != nil {
			return nil, err
		}
		record := core.NewRecord(target)
		for name, value := range fields {
			record.Set(name, value)
		}
		return record, w.app.SaveNoValidate(record)
	}
	task, err := save("tasks", map[string]any{"task_id": taskID, "title": taskID, "sandbox": taskpack.SandboxLimits{MemoryBytes: memory}})
	if err != nil {
		return "", err
	}
	at, err := save("assignment_tasks", map[string]any{"task": task.Id, "task_token": "amt_" + taskID, "canary_token": "can_" + taskID})
	if err != nil {
		return "", err
	}
	job, err := save(worker.JobsCollection, map[string]any{"kind": string(model.JobTests), "assignment_task": at.Id, "status": string(model.JobQueued), "run_after": types.NowDateTime().Add(-time.Minute)})
	if err != nil {
		return "", err
	}
	return job.Id, nil
}

func (w *world) memoryBudgetHolds(most, all int) error {
	probe := w.grading.probe
	original, registered := jobs.Lookup(model.JobTests)
	jobs.Unregister(model.JobTests)
	jobs.Register(model.JobTests, func(_ context.Context, app core.App, job *core.Record) error {
		if !slices.Contains(probe.jobIDs, job.Id) {
			return nil
		}
		held, err := app.CountRecords(worker.JobsCollection, dbx.HashExp{"kind": string(model.JobTests), "status": string(model.JobRunning)})
		if err != nil {
			return err
		}
		probe.mu.Lock()
		probe.maxHeld = max(probe.maxHeld, int(held))
		probe.done++
		probe.mu.Unlock()
		return nil
	})
	defer func() {
		jobs.Unregister(model.JobTests)
		if registered {
			jobs.Register(model.JobTests, original)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := worker.For(w.app).Drain(ctx); err != nil {
		return err
	}
	if probe.maxHeld == 0 || probe.maxHeld > most || probe.done != all {
		return fmt.Errorf("at most %d held at once (want 1..%d), %d of %d finished", probe.maxHeld, most, probe.done, all)
	}
	return nil
}
