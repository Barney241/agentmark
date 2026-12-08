package acceptance

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
)

const (
	interruptTask = "login-rate-limit"
	interruptText = "Product changed its mind: the limit is now 3 attempts per minute."
	clockLayout   = "15:04:05"
)

var joinCodeShape = regexp.MustCompile(`^[A-Z0-9]{4}-[A-Z0-9]{4}$`)

func (w *world) registerSessions(sc *godog.ScenarioContext) {
	sc.Step(`^the registry has active tasks:$`, w.registryHasTasks)
	sc.Step(`^the admin creates a session with n_tasks (\d+), time_box (\d+) min, seed "([^"]*)", tier_mix easy (\d+) medium (\d+) hard (\d+)$`, w.adminCreatesMixedSession)
	sc.Step(`^the session gets a unique join code like "([^"]*)"$`, w.sessionGetsCode)
	sc.Step(`^its status is "([^"]*)"$`, w.sessionStatusIs)
	sc.Step(`^the admin creates a session with tag filter area \["([^"]*)"\] and tier_mix hard (\d+)$`, w.adminCreatesFilteredSession)
	sc.Step(`^creation fails with "([^"]*)"$`, w.creationFails)
	sc.Step(`^an open session with n_tasks (\d+) and seed "([^"]*)"$`, w.openSessionWithSeed)
	sc.Step(`^Ada and Bob start$`, w.adaAndBobStart)
	sc.Step(`^both get the same (\d+) tasks in the same order$`, w.sameTasksForBoth)
	sc.Step(`^a session with tag filter area \["([^"]*)"\] and n_tasks (\d+)$`, w.areaSession)
	sc.Step(`^Ada starts$`, w.adaStarted)
	sc.Step(`^all her tasks have area "([^"]*)"$`, w.allTasksHaveArea)
	sc.Step(`^a session with track_choice true and tracks "fe" \(frontend\) and "be" \(backend\)$`, w.trackSession)
	sc.Step(`^Ada runs "agentmark start" without a track$`, w.adaStartsWithoutTrack)
	sc.Step(`^she gets 409 "track_required" and the CLI asks "([^"]*)"$`, w.trackRequired)
	sc.Step(`^she picks "([^"]*)"$`, w.adaPicksTrack)
	sc.Step(`^all her tasks are backend tasks$`, w.allTasksBackend)
	sc.Step(`^a later "agentmark start --track fe" keeps track "be"$`, w.laterTrackKept)
	sc.Step(`^Ada started at (\d\d:\d\d:\d\d) server time with a (\d+) min time box$`, w.adaStartedAt)
	sc.Step(`^she runs "agentmark start" again at (\d\d:\d\d) on another linked machine$`, w.startAgainElsewhere)
	sc.Step(`^she gets the same tasks, root commits and deadline (\d\d:\d\d:\d\d)$`, w.sameTasksAndDeadline)
	sc.Step(`^the clock was not reset$`, w.clockNotReset)
	sc.Step(`^the session closes_at is (\d\d:\d\d)$`, w.sessionClosesAt)
	sc.Step(`^Ada starts at (\d\d:\d\d) with a (\d+) min time box$`, w.adaStartsAtWithBox)
	sc.Step(`^her deadline is (\d\d:\d\d)$`, w.deadlineIs)
	sc.Step(`^Ada's laptop clock is (\d+) minutes fast$`, w.laptopClockFast)
	sc.Step(`^she runs "agentmark status"$`, w.adaRunsStatus)
	sc.Step(`^the remaining time is computed from server_now and the deadline$`, w.remainingFromServer)
	sc.Step(`^the session is "draft"$`, w.sessionIsDraft)
	sc.Step(`^Ada runs "agentmark start"$`, w.adaRunsStart)
	sc.Step(`^she gets 409 "not_open" and no clock starts$`, w.notOpenNoClock)
	sc.Step(`^Ada submitted (\d+) of (\d+) tasks$`, w.adaSubmittedSome)
	sc.Step(`^her deadline plus the 120 s upload grace passes$`, w.graceExpires)
	sc.Step(`^the expire job marks the third task "expired" with score 0$`, w.thirdTaskExpired)
	sc.Step(`^the session has interrupt task "([^"]*)" after (\d+) min$`, w.sessionWithInterrupt)
	sc.Step(`^the task has interrupt\.md$`, w.taskHasInterrupt)
	sc.Step(`^(\d+) minutes pass since Ada started$`, w.minutesPass)
	sc.Step(`^Ada's login-rate-limit assignment gets interrupt_at set$`, w.interruptDelivered)
	sc.Step(`^"agentmark status" shows the interrupt text$`, w.statusShowsInterrupt)
	sc.Step(`^the mock tracker issue gets a new comment with the interrupt text$`, w.trackerShowsInterrupt)
	sc.Step(`^the feed shows an interrupt event$`, w.feedHasInterrupt)
	sc.Step(`^the admin sends the interrupt for "([^"]*)" to Ada only$`, w.manualInterruptForAda)
	sc.Step(`^only Ada's assignment is interrupted$`, w.onlyAdaInterrupted)
	sc.Step(`^the admin sends an interrupt for "([^"]*)"$`, w.adminSendsInterrupt)
	sc.Step(`^it fails with "([^"]*)"$`, w.responseMentions)
	sc.Step(`^Ada already submitted "([^"]*)"$`, w.adaAlreadySubmitted)
	sc.Step(`^the scheduled interrupt fires$`, w.scheduledInterruptFires)
	sc.Step(`^it is skipped for Ada and recorded as "([^"]*)"$`, w.interruptSkipped)
	sc.Step(`^Ada started$`, w.adaStarted)
	sc.Step(`^the admin changes n_tasks, seed, tier_mix, task pool, tag filter, track_choice or tracks$`, w.adminChangesLockedFields)
	sc.Step(`^the change is rejected with "([^"]*)"$`, w.allLockedRejected)
	sc.Step(`^time box and closes_at can still be extended$`, w.timeBoxExtendable)
	sc.Step(`^the admin closes the session$`, w.adminClosesSession)
	sc.Step(`^every running run's deadline becomes the close time$`, w.deadlineIsClose)
	sc.Step(`^an upload within 120 s of the close is still accepted$`, w.uploadInCloseGrace)
	sc.Step(`^after the grace all running runs end, unsubmitted tasks expire, efficiency medians are final and scores stop being provisional$`, w.closeFreezes)
	sc.Step(`^task "([^"]*)" has setup "([^"]*)" with setup_minutes (\d+)$`, w.taskWithSetup)
	sc.Step(`^the CLI prints "([^"]*)" and runs the setup in the task dir$`, w.setupRan)
	sc.Step(`^her clock starts when setup finishes, not later than (\d+) minutes after start$`, w.clockAfterSetup)
}

func (w *world) registryHasTasks(table *godog.Table) error {
	var tasks []loopTask
	for _, row := range table.Rows[1:] {
		tasks = append(tasks, loopTask{id: row.Cells[0].Value, area: row.Cells[1].Value, tier: row.Cells[2].Value})
	}
	w.loop()
	if err := w.ensureLoopTasks(tasks); err != nil {
		return err
	}
	return w.serve()
}

func (w *world) ensureSession() error {
	if err := w.serve(); err != nil {
		return err
	}
	l := w.loop()
	if l.session != nil {
		return nil
	}
	if err := w.writeInterrupt(interruptTask); err != nil {
		return err
	}
	return w.openSessionWith(map[string]any{"interrupts": []map[string]any{{"task_id": interruptTask, "after_min": 30}}})
}

func (w *world) writeInterrupt(taskID string) error {
	if err := os.WriteFile(filepath.Join(w.taskDir(taskID), "interrupt.md"), []byte(interruptText+"\n"), 0o644); err != nil {
		return err
	}
	return w.sync()
}

func (w *world) adminCreatesMixedSession(n, box int, seed string, easy, medium, hard int) error {
	res, err := w.adminDo(http.MethodPost, "/api/am/admin/sessions", map[string]any{
		"n_tasks": n, "time_box_min": box, "seed": seed, "tier_mix": map[string]int{"easy": easy, "medium": medium, "hard": hard},
	})
	w.loop().response = res
	return err
}

func (w *world) createdSession() (map[string]any, error) {
	var created map[string]any
	if err := jsonUnmarshal(w.loop().response.body, &created); err != nil || w.loop().response.status >= 300 {
		return nil, fmt.Errorf("create: %d %s", w.loop().response.status, w.loop().response.body)
	}
	return created, nil
}

func (w *world) sessionGetsCode(string) error {
	created, err := w.createdSession()
	if err != nil {
		return err
	}
	if code, _ := created["code"].(string); !joinCodeShape.MatchString(code) {
		return fmt.Errorf("code %q", code)
	}
	return nil
}

func (w *world) sessionStatusIs(status string) error {
	created, err := w.createdSession()
	if err != nil {
		return err
	}
	if created["status"] != status {
		return fmt.Errorf("status %v", created["status"])
	}
	return nil
}

func (w *world) adminCreatesFilteredSession(area string, hard int) error {
	res, err := w.adminDo(http.MethodPost, "/api/am/admin/sessions", map[string]any{
		"n_tasks": hard, "tier_mix": map[string]int{"hard": hard}, "tag_filter": map[string][]string{"area": {area}},
	})
	w.loop().response = res
	return err
}

func (w *world) creationFails(message string) error {
	res := w.loop().response
	if res.status < 400 || !strings.Contains(res.body, message) {
		return fmt.Errorf("got %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) openSessionWith(fields map[string]any) error {
	if err := w.serve(); err != nil {
		return err
	}
	if err := w.defaultPool(fields); err != nil {
		return err
	}
	if err := w.createLoopSession(loopSessionCode, fields); err != nil {
		return err
	}
	if err := w.openSession(); err != nil {
		return err
	}
	return w.importRoster([2]string{"ada@example.com", "Ada L."}, [2]string{"bob@example.com", "Bob K."})
}

func (w *world) defaultPool(fields map[string]any) error {
	for _, narrowing := range []string{"task_pool", "tag_filter", "tracks"} {
		if _, set := fields[narrowing]; set {
			return nil
		}
	}
	var ids []string
	for _, task := range defaultLoopTasks {
		ids = append(ids, task.id)
	}
	pool, err := w.poolOf(ids...)
	if err != nil {
		return err
	}
	fields["task_pool"] = pool
	if _, set := fields["seed"]; !set {
		fields["seed"] = w.seedLeadingWith(interruptTask, pool)
	}
	return nil
}

func (w *world) seedLeadingWith(taskID string, pool []string) string {
	for i := range 200 {
		seed := fmt.Sprintf("ws-2026-12-%d", i)
		tasks, err := api.SelectTasks(w.app, api.Selection{NTasks: len(pool), Seed: seed, TaskPool: pool}, nil)
		if err == nil && len(tasks) > 0 && tasks[0].GetString("task_id") == taskID {
			return seed
		}
	}
	return "ws-2026-12"
}

func (w *world) openSessionWithSeed(n int, seed string) error {
	return w.openSessionWith(map[string]any{"n_tasks": n, "seed": seed})
}

func (w *world) adaAndBobStart() error {
	if err := w.started(w.person("Ada")); err != nil {
		return err
	}
	return w.started(w.person("Bob"))
}

func (w *world) taskIDsOf(p *person) ([]string, error) {
	run, err := w.activeRun(p)
	if err != nil {
		return nil, err
	}
	assignments, err := w.assignmentsOf(run)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(assignments))
	for _, assignment := range assignments {
		task, err := w.app.FindRecordById("tasks", assignment.GetString("task"))
		if err != nil {
			return nil, err
		}
		ids = append(ids, task.GetString("task_id"))
	}
	return ids, nil
}

func (w *world) sameTasksForBoth(n int) error {
	ada, err := w.taskIDsOf(w.person("Ada"))
	if err != nil {
		return err
	}
	bob, err := w.taskIDsOf(w.person("Bob"))
	if err != nil {
		return err
	}
	if len(ada) != n || strings.Join(ada, ",") != strings.Join(bob, ",") {
		return fmt.Errorf("Ada %v, Bob %v", ada, bob)
	}
	return nil
}

func (w *world) areaSession(area string, n int) error {
	return w.openSessionWith(map[string]any{"n_tasks": n, "tag_filter": map[string][]string{"area": {area}}})
}

func (w *world) areasOf(p *person) ([]string, error) {
	ids, err := w.taskIDsOf(p)
	if err != nil {
		return nil, err
	}
	areas := make([]string, 0, len(ids))
	for _, id := range ids {
		task, err := w.app.FindFirstRecordByData("tasks", "task_id", id)
		if err != nil {
			return nil, err
		}
		areas = append(areas, task.GetString("area"))
	}
	return areas, nil
}

func (w *world) allTasksHaveArea(area string) error {
	areas, err := w.areasOf(w.person("Ada"))
	if err != nil {
		return err
	}
	for _, got := range areas {
		if got != area {
			return fmt.Errorf("areas %v", areas)
		}
	}
	if len(areas) == 0 {
		return fmt.Errorf("no tasks")
	}
	return nil
}

func (w *world) trackSession() error {
	return w.openSessionWith(map[string]any{
		"n_tasks": 2, "track_choice": true,
		"tracks": []map[string]any{{"key": "fe", "area": []string{"frontend"}}, {"key": "be", "area": []string{"backend"}}},
	})
}

func (w *world) adaStartsWithoutTrack() error {
	ada := w.person("Ada")
	if err := w.joined(ada); err != nil {
		return err
	}
	_, err := w.runCLI(ada, "", "", "start")
	return err
}

func (w *world) trackRequired(question string) error {
	if err := w.cliPrints(question); err != nil {
		return err
	}
	res, err := w.deviceAPI(w.person("Ada"), http.MethodPost, "/api/am/start", map[string]string{})
	if err != nil {
		return err
	}
	if res.status != http.StatusConflict || res.field("error") != "track_required" {
		return fmt.Errorf("start without track: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) adaPicksTrack(track string) error {
	result, err := w.runCLI(w.person("Ada"), "", track+"\n", "start")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("start with track: %s", result.output())
	}
	return nil
}

func (w *world) allTasksBackend() error { return w.allTasksHaveArea("backend") }

func (w *world) laterTrackKept() error {
	ada := w.person("Ada")
	if result, err := w.runCLI(ada, "", "", "start", "--track", "fe"); err != nil || result.code != 0 {
		return fmt.Errorf("start --track fe: %v %s", err, result.output())
	}
	record, err := w.participantRecord(ada)
	if err != nil {
		return err
	}
	if record.GetString("track") != "be" {
		return fmt.Errorf("track %q", record.GetString("track"))
	}
	return w.allTasksBackend()
}

func today(clock string) (time.Time, error) {
	if len(clock) == len("15:04") {
		clock += ":00"
	}
	parsed, err := time.Parse(clockLayout, clock)
	if err != nil {
		return time.Time{}, err
	}
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), parsed.Hour(), parsed.Minute(), parsed.Second(), 0, time.UTC), nil
}

func (w *world) adaStartedAt(clock string, box int) error {
	at, err := today(clock)
	if err != nil {
		return err
	}
	if err := w.serve(); err != nil {
		return err
	}
	w.setClock(at)
	if err := w.openSessionWith(map[string]any{"time_box_min": box}); err != nil {
		return err
	}
	if err := w.started(w.person("Ada")); err != nil {
		return err
	}
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	assignments, _ := w.assignmentsOf(run)
	w.loop().notes["roots"] = rootsOf(assignments)
	return nil
}

func rootsOf(assignments []*core.Record) string {
	var roots []string
	for _, a := range assignments {
		roots = append(roots, a.GetString("root_commit"))
	}
	return strings.Join(roots, ",")
}

func (w *world) linkSecondDevice(p *person, name string) error {
	res, err := w.deviceAPI(p, http.MethodPost, "/api/am/link", struct{}{})
	if err != nil {
		return err
	}
	code := res.field("link_code")
	if _, err := w.deviceOf(p, name); err != nil {
		return err
	}
	result, err := w.runCLI(p, "", "", "link", "--server", w.loop().url, code)
	if err != nil || result.code != 0 {
		return fmt.Errorf("link: %v %s", err, result.output())
	}
	return nil
}

func (w *world) startAgainElsewhere(clock string) error {
	at, err := today(clock)
	if err != nil {
		return err
	}
	w.setClock(at)
	ada := w.person("Ada")
	if err := w.linkSecondDevice(ada, "machine B"); err != nil {
		return err
	}
	other := filepath.Join(w.root, "work", "Ada-machine-B")
	if err := os.MkdirAll(other, 0o755); err != nil {
		return err
	}
	result, err := w.runCLI(ada, other, "", "start")
	if err != nil || result.code != 0 {
		return fmt.Errorf("start on machine B: %v %s", err, result.output())
	}
	w.loop().notes["machine-b"] = other
	return nil
}

func (w *world) sameTasksAndDeadline(deadline string) error {
	ada := w.person("Ada")
	run, err := w.activeRun(ada)
	if err != nil {
		return err
	}
	runs, _ := w.runsOf(ada)
	if len(runs) != 1 {
		return fmt.Errorf("%d runs", len(runs))
	}
	assignments, _ := w.assignmentsOf(run)
	if rootsOf(assignments) != w.loop().notes["roots"] {
		return fmt.Errorf("root commits changed")
	}
	if got := run.GetDateTime("deadline").Time().UTC().Format(clockLayout); got != deadline {
		return fmt.Errorf("deadline %s", got)
	}
	entries, err := os.ReadDir(filepath.Join(w.loop().notes["machine-b"], "agentmark-"+loopSessionCode))
	taskDirs := 0
	for _, entry := range entries {
		if entry.IsDir() {
			taskDirs++
		}
	}
	if err != nil || taskDirs != len(assignments) {
		return fmt.Errorf("machine B has %d task dirs: %v", taskDirs, err)
	}
	return nil
}

func (w *world) clockNotReset() error {
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	if got := run.GetDateTime("started_at").Time().UTC().Format(clockLayout); got != "14:00:00" {
		return fmt.Errorf("started_at %s", got)
	}
	return nil
}

func (w *world) sessionClosesAt(clock string) error {
	at, err := today(clock)
	if err != nil {
		return err
	}
	return w.openSessionWith(map[string]any{"closes_at": at})
}

func (w *world) adaStartsAtWithBox(clock string, box int) error {
	at, err := today(clock)
	if err != nil {
		return err
	}
	if err := w.adminOK(http.MethodPatch, "/api/am/admin/sessions/"+w.loop().session.Id, map[string]any{"time_box_min": box}, nil); err != nil {
		return err
	}
	w.setClock(at)
	return w.started(w.person("Ada"))
}

func (w *world) deadlineIs(clock string) error {
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	if got := run.GetDateTime("deadline").Time().UTC().Format("15:04"); got != clock {
		return fmt.Errorf("deadline %s", got)
	}
	return nil
}

func (w *world) laptopClockFast(minutes int) error {
	if err := w.serve(); err != nil {
		return err
	}
	w.setClock(time.Now().Add(-time.Duration(minutes) * time.Minute))
	if err := w.ensureSession(); err != nil {
		return err
	}
	return w.started(w.person("Ada"))
}

func (w *world) remainingFromServer() error {
	return w.cliPrints("1h15m left")
}

func (w *world) sessionIsDraft() error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	if err := w.joined(w.person("Ada")); err != nil {
		return err
	}
	session, err := w.refreshSession()
	if err != nil {
		return err
	}
	session.Set("status", "draft")
	return w.app.Save(session)
}

func (w *world) adaRunsStart() error {
	ada := w.person("Ada")
	if err := w.ensureSession(); err != nil {
		return err
	}
	if err := w.joined(ada); err != nil {
		return err
	}
	_, err := w.runCLI(ada, "", "", "start")
	return err
}

func (w *world) notOpenNoClock() error {
	if err := w.cliFailsWith("not open"); err != nil {
		return err
	}
	res, err := w.deviceAPI(w.person("Ada"), http.MethodPost, "/api/am/start", map[string]string{})
	if err != nil {
		return err
	}
	if res.status != http.StatusConflict || res.field("error") != "not_open" {
		return fmt.Errorf("start: %d %s", res.status, res.body)
	}
	runs, _ := w.runsOf(w.person("Ada"))
	if len(runs) != 0 {
		return fmt.Errorf("%d runs exist", len(runs))
	}
	return nil
}

func (w *world) adaSubmittedSome(submitted, total int) error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	ada := w.person("Ada")
	if err := w.started(ada); err != nil {
		return err
	}
	ids, err := w.taskIDsOf(ada)
	if err != nil {
		return err
	}
	if len(ids) != total {
		return fmt.Errorf("Ada has %d tasks", len(ids))
	}
	count := 0
	for _, id := range ids {
		if id == "slow-reports" || count == submitted {
			continue
		}
		if err := w.submitViaAPI(ada, id, sampleDiff, ""); err != nil {
			return err
		}
		count++
	}
	return nil
}

func (w *world) graceExpires() error {
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	w.setClock(run.GetDateTime("deadline").Time().Add(121 * time.Second))
	return w.dispatchDue(string(model.JobExpire))
}

func (w *world) thirdTaskExpired() error {
	assignment, err := w.assignmentFor(w.person("Ada"), "slow-reports")
	if err != nil {
		return err
	}
	if assignment.GetString("status") != "expired" {
		return fmt.Errorf("status %q", assignment.GetString("status"))
	}
	if _, err := w.app.FindFirstRecordByFilter("jobs", "kind = 'score' && assignment_task = {:a}", dbx.Params{"a": assignment.Id}); err != nil {
		return fmt.Errorf("no score job queued for the expired task")
	}
	if _, ok := jobs.Lookup(model.JobScore); !ok {
		return pendingUntil("T4 scores the expired task 0")()
	}
	if err := w.dispatchDue(string(model.JobScore)); err != nil {
		return err
	}
	result, err := w.app.FindFirstRecordByFilter("results", "assignment_task = {:a}", dbx.Params{"a": assignment.Id})
	if err != nil {
		return fmt.Errorf("no result for the expired task")
	}
	var scores model.Scores
	if err := result.UnmarshalJSONField("scores", &scores); err != nil || scores.Total != 0 {
		return fmt.Errorf("scores %v %v", scores, err)
	}
	return nil
}

func (w *world) sessionWithInterrupt(taskID string, after int) error {
	if err := w.serve(); err != nil {
		return err
	}
	if err := w.writeInterrupt(taskID); err != nil {
		return err
	}
	return w.openSessionWith(map[string]any{"interrupts": []map[string]any{{"task_id": taskID, "after_min": after}}})
}

func (w *world) taskHasInterrupt() error {
	task, err := w.app.FindFirstRecordByData("tasks", "task_id", interruptTask)
	if err != nil || !task.GetBool("has_interrupt") {
		return fmt.Errorf("task has no interrupt.md")
	}
	return nil
}

func (w *world) minutesPass(minutes int) error {
	ada := w.person("Ada")
	if err := w.started(ada); err != nil {
		return err
	}
	run, err := w.activeRun(ada)
	if err != nil {
		return err
	}
	w.setClock(run.GetDateTime("started_at").Time().Add(time.Duration(minutes)*time.Minute + time.Second))
	return w.dispatchDue(string(model.JobInterrupt))
}

func (w *world) interruptDelivered() error {
	assignment, err := w.assignmentFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	if assignment.GetDateTime("interrupt_at").IsZero() {
		return fmt.Errorf("interrupt_at not set")
	}
	return nil
}

func (w *world) statusShowsInterrupt() error {
	if _, err := w.runCLI(w.person("Ada"), "", "", "status"); err != nil {
		return err
	}
	return w.cliPrints(interruptText)
}

func (w *world) feedHasInterrupt() error {
	if _, err := w.app.FindFirstRecordByFilter("feed_events", "kind = 'interrupt'", nil); err != nil {
		return fmt.Errorf("no interrupt feed event")
	}
	return nil
}

func (w *world) poolOf(ids ...string) ([]string, error) {
	pool := make([]string, 0, len(ids))
	for _, id := range ids {
		task, err := w.app.FindFirstRecordByData("tasks", "task_id", id)
		if err != nil {
			return nil, err
		}
		pool = append(pool, task.Id)
	}
	return pool, nil
}

func (w *world) manualInterruptForAda(taskID string) error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	ada, bob := w.person("Ada"), w.person("Bob")
	if err := w.started(ada); err != nil {
		return err
	}
	if err := w.started(bob); err != nil {
		return err
	}
	participant, err := w.participantRecord(ada)
	if err != nil {
		return err
	}
	res, err := w.adminDo(http.MethodPost, "/api/am/admin/sessions/"+w.loop().session.Id+"/interrupt", map[string]string{"task_id": taskID, "participant_id": participant.Id})
	w.loop().response = res
	if err == nil && res.status != http.StatusOK {
		err = fmt.Errorf("interrupt: %d %s", res.status, res.body)
	}
	return err
}

func (w *world) onlyAdaInterrupted() error {
	if err := w.interruptDelivered(); err != nil {
		return err
	}
	bob, err := w.assignmentFor(w.person("Bob"), interruptTask)
	if err != nil {
		return err
	}
	if !bob.GetDateTime("interrupt_at").IsZero() {
		return fmt.Errorf("Bob was interrupted too")
	}
	return nil
}

func (w *world) adminSendsInterrupt(taskID string) error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	res, err := w.adminDo(http.MethodPost, "/api/am/admin/sessions/"+w.loop().session.Id+"/interrupt", map[string]string{"task_id": taskID})
	w.loop().response = res
	return err
}

func (w *world) responseMentions(message string) error {
	res := w.loop().response
	if res.status < 400 || !strings.Contains(res.body, message) {
		return fmt.Errorf("got %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) adaAlreadySubmitted(taskID string) error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	ada := w.person("Ada")
	if err := w.started(ada); err != nil {
		return err
	}
	return w.submitViaAPI(ada, taskID, sampleDiff, "")
}

func (w *world) scheduledInterruptFires() error {
	assignment, err := w.assignmentFor(w.person("Ada"), interruptTask)
	if err != nil {
		return err
	}
	job, err := w.app.FindFirstRecordByFilter("jobs", "kind = 'interrupt' && assignment_task = {:a}", dbx.Params{"a": assignment.Id})
	if err != nil {
		return fmt.Errorf("no scheduled interrupt job")
	}
	w.setClock(job.GetDateTime("run_after").Time().Add(time.Second))
	w.loop().notes["interrupt-job"] = job.Id
	return w.dispatchDue(string(model.JobInterrupt))
}

func (w *world) interruptSkipped(outcome string) error {
	job, err := w.app.FindRecordById("jobs", w.loop().notes["interrupt-job"])
	if err != nil {
		return err
	}
	if job.GetString("error") != outcome {
		return fmt.Errorf("job recorded %q", job.GetString("error"))
	}
	assignment, _ := w.assignmentFor(w.person("Ada"), interruptTask)
	if !assignment.GetDateTime("interrupt_at").IsZero() {
		return fmt.Errorf("interrupt delivered anyway")
	}
	return nil
}

func (w *world) adminChangesLockedFields() error {
	pool, err := w.poolOf("login-rate-limit", "table-a11y", "slow-reports")
	if err != nil {
		return err
	}
	changes := []map[string]any{
		{"n_tasks": 2}, {"seed": "other"}, {"tier_mix": map[string]int{"easy": 3}}, {"task_pool": pool}, {"tag_filter": map[string][]string{"area": {"backend"}}},
		{"track_choice": true}, {"tracks": []map[string]any{{"key": "be", "area": []string{"backend"}}}},
	}
	var failures []string
	for _, change := range changes {
		res, err := w.adminDo(http.MethodPatch, "/api/am/admin/sessions/"+w.loop().session.Id, change)
		if err != nil {
			return err
		}
		if res.status != http.StatusConflict || res.field("error") != "locked_after_start" {
			failures = append(failures, fmt.Sprintf("%v: %d %s", change, res.status, res.body))
		}
	}
	w.loop().notes["locked-failures"] = strings.Join(failures, "; ")
	return nil
}

func (w *world) allLockedRejected(string) error {
	if failures := w.loop().notes["locked-failures"]; failures != "" {
		return fmt.Errorf("accepted: %s", failures)
	}
	return nil
}

func (w *world) timeBoxExtendable() error {
	before, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	closes := time.Now().UTC().Add(6 * time.Hour)
	if err := w.adminOK(http.MethodPatch, "/api/am/admin/sessions/"+w.loop().session.Id, map[string]any{"time_box_min": 90, "closes_at": closes}, nil); err != nil {
		return err
	}
	after, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	if !after.GetDateTime("deadline").Time().After(before.GetDateTime("deadline").Time()) {
		return fmt.Errorf("deadline was not extended")
	}
	return nil
}

func (w *world) adminClosesSession() error {
	if err := w.ensureSession(); err != nil {
		return err
	}
	if err := w.started(w.person("Ada")); err != nil {
		return err
	}
	w.setClock(time.Now().Add(10 * time.Minute).Truncate(time.Second))
	return w.adminOK(http.MethodPost, "/api/am/admin/sessions/"+w.loop().session.Id+"/close", nil, nil)
}

func (w *world) deadlineIsClose() error {
	session, err := w.app.FindRecordById("sessions", w.loop().session.Id)
	if err != nil {
		return err
	}
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	closedAt := session.GetDateTime("closes_at").Time()
	if !closedAt.Equal(*w.loop().clock) || !run.GetDateTime("deadline").Time().Equal(closedAt) {
		return fmt.Errorf("closes_at %s, run deadline %s, clock %s", closedAt, run.GetDateTime("deadline"), w.loop().clock)
	}
	if run.GetString("status") != "running" {
		return fmt.Errorf("run ended at close, before the grace: %s", run.GetString("status"))
	}
	return nil
}

func (w *world) uploadInCloseGrace() error {
	w.advance(time.Minute)
	if err := w.dispatchDue("expire"); err != nil {
		return err
	}
	return w.submitViaAPI(w.person("Ada"), interruptTask, sampleDiff, "")
}

func (w *world) closeFreezes() error {
	w.advance(api.UploadGrace)
	if err := w.dispatchDue("expire"); err != nil {
		return err
	}
	runs, err := w.runsOf(w.person("Ada"))
	if err != nil || len(runs) != 1 {
		return fmt.Errorf("runs %d %v", len(runs), err)
	}
	if status := runs[0].GetString("status"); status == "running" {
		return fmt.Errorf("run still running")
	}
	assignments, _ := w.assignmentsOf(runs[0])
	submitted := 0
	for _, assignment := range assignments {
		switch assignment.GetString("status") {
		case "expired":
		case "submitted":
			submitted++
		default:
			return fmt.Errorf("assignment %s is %q", assignment.Id, assignment.GetString("status"))
		}
	}
	if submitted != 1 {
		return fmt.Errorf("%d submitted assignments, want the one uploaded in the grace", submitted)
	}
	return pendingUntil("T4 finalizes efficiency medians and clears provisional scores on close")()
}

func (w *world) taskWithSetup(taskID, command string, minutes int) error {
	w.loop()
	if err := w.ensureLoopTasks(defaultLoopTasks); err != nil {
		return err
	}
	toml := filepath.Join(w.taskDir(taskID), "task.toml")
	raw, err := os.ReadFile(toml)
	if err != nil {
		return err
	}
	updated := strings.Replace(string(raw), "[[runner]]", fmt.Sprintf("setup = %q\nsetup_minutes = %d\n\n[[runner]]", command, minutes), 1)
	if err := os.WriteFile(toml, []byte(updated), 0o644); err != nil {
		return err
	}
	if err := w.serve(); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	w.loop().notes["setup-task"] = taskID
	return w.ensureSession()
}

func (w *world) setupRan(message string) error {
	if err := w.cliPrints(message); err != nil {
		return err
	}
	dir, err := w.taskDirOf(w.person("Ada"), w.loop().notes["setup-task"])
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, ".setup-done")); err != nil {
		return fmt.Errorf("setup did not run in %s", dir)
	}
	return nil
}

func (w *world) clockAfterSetup(minutes int) error {
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	started := run.GetDateTime("started_at").Time()
	created := run.GetDateTime("created").Time()
	if started.After(time.Now()) {
		return fmt.Errorf("clock still waiting for setup: started_at %s", started)
	}
	if started.Sub(created) > time.Duration(minutes)*time.Minute {
		return fmt.Errorf("clock started %s after start", started.Sub(created))
	}
	return nil
}
