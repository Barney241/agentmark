package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
)

const (
	JobsCollection      = "jobs"
	PollInterval        = time.Second
	DefaultTestsWorkers = 2
	DefaultJudgeWorkers = 4
	GeneralWorkers      = 4
	storeKey            = "agentmark.worker"
	errorMaxLength      = 2000
	drainBackoff        = 20 * time.Millisecond
)

var RetryBackoff = []time.Duration{10 * time.Second, 60 * time.Second, 300 * time.Second}

var WaitingRecheck = 5 * time.Minute

var ErrWaiting = errors.New("waiting for a dependency that is not configured")

type pool struct {
	name     string
	kinds    []model.JobKind
	size     func(app core.App) int
	busy     int
	budget   func(app core.App) int64
	reserved int64
}

type claimedJob struct {
	record *core.Record
	memory int64
}

type Worker struct {
	app      core.App
	mu       sync.Mutex
	pools    []*pool
	inflight inflightJobs
	started  sync.Once
	loopDone chan struct{}
	cancel   context.CancelFunc
	ctx      context.Context
	now      func() time.Time
}

type inflightJobs struct {
	mu    sync.Mutex
	idle  *sync.Cond
	count int
}

func (j *inflightJobs) add() {
	j.mu.Lock()
	j.count++
	j.mu.Unlock()
}

func (j *inflightJobs) done() {
	j.mu.Lock()
	j.count--
	if j.count == 0 && j.idle != nil {
		j.idle.Broadcast()
	}
	j.mu.Unlock()
}

func (j *inflightJobs) wait() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.idle == nil {
		j.idle = sync.NewCond(&j.mu)
	}
	for j.count > 0 {
		j.idle.Wait()
	}
}

func newPools() []*pool {
	return []*pool{
		{name: "tests", kinds: []model.JobKind{model.JobTests}, size: func(app core.App) int { return settingInt(app, "workers_tests", DefaultTestsWorkers) }, budget: TestsMemoryBudget},
		{name: "judge", kinds: []model.JobKind{model.JobJudge, model.JobInjectionConfirm, model.JobSetupSummary}, size: func(app core.App) int { return settingInt(app, "workers_judge", DefaultJudgeWorkers) }},
		{name: "general", kinds: []model.JobKind{model.JobRules, model.JobMetrics, model.JobScore, model.JobInterrupt, model.JobExpire, model.JobPurge}, size: func(core.App) int { return GeneralWorkers }},
	}
}

func For(app core.App) *Worker {
	if existing, ok := app.Store().GetOk(storeKey); ok {
		return existing.(*Worker)
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &Worker{app: app, pools: newPools(), ctx: ctx, cancel: cancel, now: time.Now, loopDone: make(chan struct{})}
	app.Store().Set(storeKey, w)
	return w
}

func (w *Worker) Start() {
	w.started.Do(func() {
		go func() {
			defer close(w.loopDone)
			w.loop()
		}()
	})
}

func (w *Worker) Stop() {
	w.cancel()
	w.started.Do(func() { close(w.loopDone) })
	<-w.loopDone
	w.inflight.wait()
}

func (w *Worker) loop() {
	ticker := time.NewTicker(PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-ticker.C:
		}
		if !w.app.IsBootstrapped() {
			w.cancel()
			return
		}
		if _, err := w.dispatchDue(false); err != nil && w.app.IsBootstrapped() {
			logx.Warn(w.app, "worker poll failed", "error", err.Error())
		}
	}
}

func (w *Worker) Drain(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		started, err := w.dispatchDue(true)
		if err != nil {
			return err
		}
		w.inflight.wait()
		if started > 0 {
			continue
		}
		due, err := w.dueCount()
		if err != nil || due == 0 {
			return err
		}
		time.Sleep(drainBackoff)
	}
}

func (w *Worker) dueCount() (int, error) {
	var kinds []model.JobKind
	for _, p := range w.pools {
		kinds = append(kinds, p.kinds...)
	}
	registered := registeredKinds(kinds)
	if len(registered) == 0 {
		return 0, nil
	}
	var count int
	err := w.app.DB().Select("COUNT(*)").From(JobsCollection).
		Where(dbx.In("kind", registered...)).
		AndWhere(dbx.NewExp("(status = {:running} OR (status = {:queued} AND run_after <= {:now}))", dbx.Params{
			"running": string(model.JobRunning), "queued": string(model.JobQueued), "now": types.NowDateTime().String(),
		})).
		Row(&count)
	return count, err
}

func (w *Worker) dispatchDue(wait bool) (int, error) {
	started := 0
	for _, p := range w.pools {
		free := w.reserve(p)
		if free <= 0 {
			continue
		}
		claimed, err := w.claim(p, free)
		w.release(p, free-len(claimed))
		if err != nil {
			return started, err
		}
		for _, job := range claimed {
			started++
			w.inflight.add()
			run := func(job claimedJob) {
				defer w.inflight.done()
				defer w.release(p, 1)
				defer w.releaseMemory(p, job.memory)
				w.execute(job.record)
			}
			if wait {
				run(job)
			} else {
				go run(job)
			}
		}
	}
	return started, nil
}

func (w *Worker) reserve(p *pool) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	free := p.size(w.app) - p.busy
	if free < 0 {
		free = 0
	}
	p.busy += free
	return free
}

func (w *Worker) release(p *pool, n int) {
	if n <= 0 {
		return
	}
	w.mu.Lock()
	p.busy -= n
	w.mu.Unlock()
}

func registeredKinds(kinds []model.JobKind) []any {
	var out []any
	for _, kind := range kinds {
		if _, ok := jobs.Lookup(kind); ok {
			out = append(out, string(kind))
		}
	}
	return out
}

func (w *Worker) claim(p *pool, limit int) ([]claimedJob, error) {
	kinds := registeredKinds(p.kinds)
	if len(kinds) == 0 {
		return nil, nil
	}
	var due []*core.Record
	err := w.app.RecordQuery(JobsCollection).
		AndWhere(dbx.HashExp{"status": string(model.JobQueued)}).
		AndWhere(dbx.In("kind", kinds...)).
		AndWhere(dbx.NewExp("run_after <= {:now}", dbx.Params{"now": types.NowDateTime().String()})).
		OrderBy("run_after ASC", "created ASC").
		Limit(int64(limit * 4)).
		All(&due)
	if err != nil {
		return nil, err
	}
	var claimed []claimedJob
	for _, job := range due {
		if len(claimed) == limit {
			break
		}
		memory := w.memoryOf(p, job)
		if !w.reserveMemory(p, memory) {
			break
		}
		ok, err := w.claimOne(job)
		if err != nil || !ok {
			w.releaseMemory(p, memory)
		}
		if err != nil {
			return claimed, err
		}
		if ok {
			claimed = append(claimed, claimedJob{record: job, memory: memory})
		}
	}
	return claimed, nil
}

const notAlreadyRunning = " AND (assignment_task = '' OR NOT EXISTS (SELECT 1 FROM jobs AS sibling WHERE sibling.kind = jobs.kind AND sibling.assignment_task = jobs.assignment_task AND sibling.status = {:running}))"

func (w *Worker) claimOne(job *core.Record) (bool, error) {
	result, err := w.app.DB().NewQuery("UPDATE jobs SET status = {:running}, attempts = attempts + 1, updated = {:now} WHERE id = {:id} AND status = {:queued}" + notAlreadyRunning).
		Bind(dbx.Params{"running": string(model.JobRunning), "queued": string(model.JobQueued), "id": job.Id, "now": types.NowDateTime().String()}).
		Execute()
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		return false, err
	}
	fresh, err := w.app.FindRecordById(JobsCollection, job.Id)
	if err != nil {
		return false, err
	}
	*job = *fresh
	return true, nil
}

func (w *Worker) execute(job *core.Record) {
	kind := model.JobKind(job.GetString("kind"))
	atID := job.GetString("assignment_task")
	if isStage(kind) && atID != "" {
		_ = setStage(w.app, atID, kind, model.StageRunning)
		runJobHooks(w.app, kind, atID)
	}
	err := runHandler(w.ctx, w.app, job)
	if err == nil {
		w.finish(job, kind, atID)
		return
	}
	if errors.Is(err, context.Canceled) && w.ctx.Err() != nil {
		w.requeue(job, w.now())
		return
	}
	if errors.Is(err, ErrWaiting) {
		w.wait(job, kind, atID, err)
		return
	}
	w.fail(job, kind, atID, err)
}

func runHandler(ctx context.Context, app core.App, job *core.Record) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("handler panic: %v", recovered)
		}
	}()
	return jobs.Dispatch(ctx, app, job)
}

func (w *Worker) finish(job *core.Record, kind model.JobKind, atID string) {
	job.Set("status", string(model.JobDone))
	job.Set("error", "")
	if err := w.app.Save(job); err != nil {
		logx.Warn(w.app, "worker could not mark job done", "job", job.Id, "error", err.Error())
	}
	if isStage(kind) && atID != "" {
		_ = setStage(w.app, atID, kind, model.StageDone)
	}
	if err := Advance(w.app, kind, atID); err != nil {
		logx.Warn(w.app, "worker could not advance pipeline", "job", job.Id, "error", err.Error())
	}
	if atID != "" {
		runJobHooks(w.app, kind, atID)
	}
}

func (w *Worker) fail(job *core.Record, kind model.JobKind, atID string, cause error) {
	attempts := job.GetInt("attempts")
	message := truncate(cause.Error(), errorMaxLength)
	job.Set("error", message)
	if attempts <= len(RetryBackoff) {
		job.Set("status", string(model.JobQueued))
		job.Set("run_after", types.NowDateTime().Add(RetryBackoff[attempts-1]))
		if isStage(kind) && atID != "" {
			_ = setStage(w.app, atID, kind, model.StagePending)
		}
		_ = w.app.Save(job)
		return
	}
	job.Set("status", string(model.JobFailed))
	if err := w.app.Save(job); err != nil {
		logx.Warn(w.app, "worker could not mark job failed", "job", job.Id, "error", err.Error())
	}
	logx.Error(w.app, "job failed", "job", job.Id, "kind", string(kind), "error", message)
	if atID == "" {
		return
	}
	if isStage(kind) {
		_ = setStage(w.app, atID, kind, model.StageFailed)
	}
	_ = recordFailure(w.app, atID, kind, message)
	runJobHooks(w.app, kind, atID)
}

func (w *Worker) wait(job *core.Record, kind model.JobKind, atID string, cause error) {
	job.Set("error", truncate(cause.Error(), errorMaxLength))
	w.requeue(job, w.now().Add(WaitingRecheck))
	if isStage(kind) && atID != "" {
		_ = setStage(w.app, atID, kind, model.StagePending)
	}
}

func (w *Worker) requeue(job *core.Record, at time.Time) {
	job.Set("status", string(model.JobQueued))
	job.Set("attempts", max(job.GetInt("attempts")-1, 0))
	job.Set("run_after", at)
	_ = w.app.Save(job)
}

func RequeueRunning(app core.App) (int, error) {
	result, err := app.DB().NewQuery("UPDATE jobs SET status = {:queued}, run_after = {:now} WHERE status = {:running}").
		Bind(dbx.Params{"queued": string(model.JobQueued), "running": string(model.JobRunning), "now": types.NowDateTime().String()}).
		Execute()
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	return int(affected), err
}

func settingInt(app core.App, field string, fallback int) int {
	row, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return fallback
	}
	if value := row.GetInt(field); value > 0 {
		return value
	}
	return fallback
}

func truncate(value string, n int) string {
	if len(value) <= n {
		return value
	}
	return value[:n]
}
