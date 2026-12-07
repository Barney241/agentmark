package worker

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/taskpack"
)

const DefaultTestsMemoryBudget = 8 << 30

func TestsMemoryBudget(app core.App) int64 {
	row, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return DefaultTestsMemoryBudget
	}
	budget, err := taskpack.ParseSize(row.GetString("tests_memory_budget"))
	if err != nil {
		return DefaultTestsMemoryBudget
	}
	return budget
}

func JobTaskMemory(app core.App, job *core.Record) int64 {
	limits := taskpack.SandboxLimits{}
	if at, err := app.FindRecordById("assignment_tasks", job.GetString("assignment_task")); err == nil {
		if task, err := app.FindRecordById("tasks", at.GetString("task")); err == nil {
			_ = task.UnmarshalJSONField(taskpack.SandboxKey, &limits)
		}
	}
	return limits.OrDefaults(taskpack.DefaultSandboxLimits).MemoryBytes
}

func (w *Worker) memoryOf(p *pool, job *core.Record) int64 {
	if p.budget == nil {
		return 0
	}
	return JobTaskMemory(w.app, job)
}

func (w *Worker) reserveMemory(p *pool, memory int64) bool {
	if p.budget == nil {
		return true
	}
	budget := p.budget(w.app)
	w.mu.Lock()
	defer w.mu.Unlock()
	if p.reserved > 0 && p.reserved+memory > budget {
		return false
	}
	p.reserved += memory
	return true
}

func (w *Worker) releaseMemory(p *pool, memory int64) {
	if memory <= 0 {
		return
	}
	w.mu.Lock()
	p.reserved -= memory
	w.mu.Unlock()
}
