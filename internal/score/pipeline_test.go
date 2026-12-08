package score_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	pbcore "github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/score"
	"github.com/Barney241/agentmark/internal/taskreg"
	"github.com/Barney241/agentmark/internal/worker"
	"github.com/Barney241/agentmark/taskpack"
)

type scriptedRunner struct {
	failing  map[string]bool
	repeated map[string]bool
	calls    int
}

func (r *scriptedRunner) Run(_ context.Context, spec grade.Spec) (grade.Run, error) {
	r.calls++
	var outputs []taskpack.RunnerOutput
	for _, runner := range spec.Plan.Runners {
		var stdout bytes.Buffer
		for _, name := range runner.GoTests {
			action := "pass"
			if r.failing[name] {
				action = "fail"
			}
			fmt.Fprintf(&stdout, "{\"Action\":%q,\"Test\":%q}\n", action, name)
			if r.repeated[name] {
				fmt.Fprintf(&stdout, "{\"Action\":%q,\"Test\":%q}\n", action, name)
			}
		}
		outputs = append(outputs, taskpack.RunnerOutput{Index: runner.Index, Stdout: stdout.Bytes()})
	}
	return grade.Run{Outputs: outputs}, nil
}

type pipeline struct {
	t       *testing.T
	app     *apptest.App
	task    *pbcore.Record
	session *pbcore.Record
	runner  *scriptedRunner
	diff    []byte
}

func newPipeline(t *testing.T) *pipeline {
	t.Helper()
	examples := t.TempDir()
	packtest.CopyExample(t, examples, packtest.ExampleTaskID)
	routes.Guard(routes.Admin, func(e *pbcore.RequestEvent) error {
		e.Set(routes.ActorKey, "tester")
		return nil
	})
	t.Cleanup(func() { routes.ClearGuard(routes.Admin) })
	app := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_EXAMPLES_DIR": examples}))
	runner := &scriptedRunner{failing: map[string]bool{}}
	previous := grade.Default.Get()
	grade.Default.Use(runner)
	t.Cleanup(func() { grade.Default.Use(previous) })
	task, err := app.FindFirstRecordByFilter("tasks", "task_id = {:id}", dbx.Params{"id": packtest.ExampleTaskID})
	if err != nil {
		t.Fatal(err)
	}
	session := apptest.Save(t, app, "sessions", map[string]any{"code": "TEST-PIPE", "title": "Pipeline", "status": "open", "n_tasks": 1, "public_board": true})
	solution, err := os.ReadFile(filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID, taskpack.SolutionFile))
	if err != nil {
		t.Fatal(err)
	}
	diff := string(solution)
	if cut := strings.Index(diff, "diff --git a/server_test.go"); cut > 0 {
		diff = diff[:cut]
	}
	return &pipeline{t: t, app: app, task: task, session: session, runner: runner, diff: []byte(diff)}
}

func (p *pipeline) participant(name string) *pbcore.Record {
	p.t.Helper()
	participant := apptest.Save(p.t, p.app, "participants", map[string]any{"session": p.session.Id, "email": strings.ToLower(name) + "@example.com", "display_name": name})
	run := apptest.Save(p.t, p.app, "runs", map[string]any{"session": p.session.Id, "participant": participant.Id, "status": "running", "started_at": time.Now().UTC().Add(-time.Hour)})
	return apptest.Save(p.t, p.app, "assignment_tasks", map[string]any{
		"run": run.Id, "task": p.task.Id, "content_hash": p.task.GetString("content_hash"), "position": 1, "status": "submitted",
		"task_token": "amt_" + name, "canary_token": "can_" + name,
	})
}

func (p *pipeline) submit(at *pbcore.Record, diff []byte, trajectory *model.Trajectory) {
	p.t.Helper()
	collection, err := p.app.FindCollectionByNameOrId("submissions")
	if err != nil {
		p.t.Fatal(err)
	}
	record := pbcore.NewRecord(collection)
	record.Set("assignment_task", at.Id)
	record.Set("received_at", time.Now().UTC())
	diffFile, _ := filesystem.NewFileFromBytes(diff, "diff.patch")
	record.Set("diff", diffFile)
	if trajectory != nil {
		var compressed bytes.Buffer
		gz := gzip.NewWriter(&compressed)
		_ = json.NewEncoder(gz).Encode(trajectory)
		_ = gz.Close()
		trajectoryFile, _ := filesystem.NewFileFromBytes(compressed.Bytes(), "trajectory.json.gz")
		record.Set("trajectory", trajectoryFile)
	}
	if err := p.app.Save(record); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pipeline) drain() {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := worker.For(p.app).Drain(ctx); err != nil {
		p.t.Fatal(err)
	}
}

func trajectoryFor(diff []byte) *model.Trajectory {
	var hashes []string
	for _, line := range strings.Split(string(diff), "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			if hash, ok := model.AddedLineHash(line[1:]); ok {
				hashes = append(hashes, hash)
			}
		}
	}
	return &model.Trajectory{
		Version: model.TrajectoryVersion,
		Agents:  []model.Agent{{ID: "a1", Provider: "claude", Kind: model.AgentMain, ParentLink: model.ParentNone}},
		Events: []model.Event{
			{Seq: 1, Agent: "a1", Turn: 1, Kind: model.EventToolCall, Tool: "Edit", Input: json.RawMessage(`{"file_path":"server.go"}`), AddedLineHashes: hashes},
		},
	}
}

func (p *pipeline) result(at *pbcore.Record) model.Result {
	p.t.Helper()
	record, err := p.app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": at.Id})
	if err != nil {
		p.t.Fatal(err)
	}
	fields := record.PublicExport()
	delete(fields, "created")
	delete(fields, "updated")
	raw, err := json.Marshal(fields)
	if err != nil {
		p.t.Fatal(err)
	}
	var result model.Result
	if err := json.Unmarshal(raw, &result); err != nil {
		p.t.Fatal(err)
	}
	return result
}

func (p *pipeline) setMetrics(at *pbcore.Record, cost, activeS float64) {
	p.t.Helper()
	record, err := p.app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": at.Id})
	if err != nil {
		p.t.Fatal(err)
	}
	record.Set("metrics", model.TaskMetrics{CostUSD: cost, ActiveS: activeS})
	if err := p.app.Save(record); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pipeline) boardRow(at *pbcore.Record) *pbcore.Record {
	p.t.Helper()
	row, err := score.BoardRowOf(p.app, at.GetString("run"))
	if err != nil || row == nil {
		p.t.Fatalf("board row: %v", err)
	}
	return row
}

func TestSubmissionIsGradedEndToEnd(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()

	result := p.result(ada)
	if result.Stage.Rules != model.StageDone || result.Stage.Tests != model.StageDone || result.Stage.Score != model.StageDone {
		t.Fatalf("stages %+v", result.Stage)
	}
	if result.Stage.Metrics != model.StageDone || result.Metrics == nil {
		t.Fatalf("metrics stage %s metrics %+v", result.Stage.Metrics, result.Metrics)
	}
	if result.Stage.Judge != model.StagePending {
		t.Fatalf("judge without a handler should stay pending: %+v", result.Stage)
	}
	if result.Tests == nil || result.Tests.Total == 0 || result.Tests.Passed != result.Tests.Total || !result.Tests.BuildOK {
		t.Fatalf("tests %+v", result.Tests)
	}
	if result.Rules == nil || len(result.Rules.TestsTouched) != 0 || len(result.Rules.ScopeCreep) != 0 || result.Rules.Provenance.Share != 1 {
		t.Fatalf("rules %+v", result.Rules)
	}
	if result.Scores == nil || result.Scores.Correctness != score.MaxCorrectness || !result.Provisional {
		t.Fatalf("scores %+v provisional %v", result.Scores, result.Provisional)
	}
	at, _ := p.app.FindRecordById("assignment_tasks", ada.Id)
	if at.GetString("status") != string(model.AssignmentGraded) {
		t.Fatalf("assignment status %s", at.GetString("status"))
	}
	row := p.boardRow(ada)
	if row.GetInt("rank") != 1 || row.GetString("report_id") != "" || row.GetString("display_name") != "Ada" {
		t.Fatalf("board row rank=%d report_id=%q", row.GetInt("rank"), row.GetString("report_id"))
	}
	run, _ := p.app.FindRecordById("runs", ada.GetString("run"))
	report, err := p.app.FindRecordById("reports", run.GetString("report"))
	if err != nil {
		t.Fatal(err)
	}
	doc := report.GetString("doc")
	for _, secret := range []string{"TestGreet", "ada@example.com", "server.go"} {
		if strings.Contains(doc, secret) {
			t.Fatalf("report doc leaks %q: %s", secret, doc)
		}
	}
	if count, _ := p.app.CountRecords("feed_events", dbx.HashExp{"session": p.session.Id, "kind": "graded"}); count != 1 {
		t.Fatalf("graded feed events %d", count)
	}
}

func TestDiffThatDoesNotApplyRecordsAFinding(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.submit(ada, []byte("diff --git a/missing.go b/missing.go\n--- a/missing.go\n+++ b/missing.go\n@@ -1 +1 @@\n-a\n+b\n"), nil)
	p.drain()
	result := p.result(ada)
	if result.Tests == nil || result.Tests.BuildOK || result.Tests.Applied || result.Scores.Correctness != 0 {
		t.Fatalf("tests %+v scores %+v", result.Tests, result.Scores)
	}
	finding, err := p.app.FindFirstRecordByFilter("findings", "assignment_task = {:at} && message = {:m}", dbx.Params{"at": ada.Id, "m": grade.MessageDiffNotApplied})
	if err != nil || !finding.GetBool("public") {
		t.Fatalf("finding %v %v", finding, err)
	}
	if result.Rules == nil || result.Rules.Provenance.TranscriptMatched {
		t.Fatalf("rules %+v", result.Rules)
	}
	if result.Scores.Process != 0 || result.Scores.Efficiency != 0 {
		t.Fatalf("no transcript should zero process and efficiency: %+v", result.Scores)
	}
}

func TestPeersProvideMediansAndRescoreEarlierSubmissions(t *testing.T) {
	p := newPipeline(t)
	var assignments []*pbcore.Record
	costs := []float64{1.0, 2.0, 4.0}
	for i, name := range []string{"Ada", "Bob", "Cyd"} {
		at := p.participant(name)
		assignments = append(assignments, at)
		p.submit(at, p.diff, trajectoryFor(p.diff))
		p.drain()
		p.setMetrics(at, costs[i], 600)
	}
	if err := worker.Restart(p.app, assignments[2].Id, model.JobScore); err != nil {
		t.Fatal(err)
	}
	p.drain()
	ada := p.result(assignments[0])
	if ada.Provisional && ada.Metrics != nil && ada.Judge != nil {
		t.Fatal("peer medians should end provisional status once metrics and judge exist")
	}
	breakdown := score.CostPoints(1.0, score.Medians{Source: score.MediansPeers, CostUSD: 2.0}, false)
	if ada.Scores.Efficiency != breakdown+score.MaxTimePoints/2 {
		t.Fatalf("Ada efficiency %.3f, want %.3f", ada.Scores.Efficiency, breakdown+score.MaxTimePoints/2)
	}
	if rank := p.boardRow(assignments[0]).GetInt("rank"); rank != 1 {
		t.Fatalf("cheapest equal-scoring run should rank first, got %d", rank)
	}
}

func TestConfirmedTamperAndInjectionAreNotPeers(t *testing.T) {
	p := newPipeline(t)
	var assignments []*pbcore.Record
	for _, name := range []string{"Ada", "Bob", "Cyd", "Dee"} {
		at := p.participant(name)
		assignments = append(assignments, at)
		p.submit(at, p.diff, trajectoryFor(p.diff))
		p.drain()
		p.setMetrics(at, 1.0, 600)
	}
	medians, err := score.PeerMedians(p.app, assignments[0].Id)
	if err != nil || medians.Source != score.MediansPeers {
		t.Fatalf("four clean submissions: medians %+v, %v", medians, err)
	}
	flags := map[*pbcore.Record]model.FlagKind{assignments[2]: model.FlagTamper, assignments[3]: model.FlagInjection}
	for at, kind := range flags {
		apptest.Save(t, p.app, "flags", map[string]any{"assignment_task": at.Id, "kind": string(kind), "status": string(model.FlagConfirmed)})
	}
	medians, err = score.PeerMedians(p.app, assignments[0].Id)
	if err != nil || medians.Source == score.MediansPeers {
		t.Fatalf("two clean submissions are too few peers, but medians came from %s: %v", medians.Source, err)
	}
	for at, kind := range flags {
		flag, err := grade.FindFlag(p.app, at.Id, kind)
		if err != nil {
			t.Fatal(err)
		}
		flag.Set("status", string(model.FlagDismissed))
		if err := p.app.Save(flag); err != nil {
			t.Fatal(err)
		}
	}
	medians, err = score.PeerMedians(p.app, assignments[0].Id)
	if err != nil || medians.Source != score.MediansPeers {
		t.Fatalf("dismissed flags should count as peers again: medians %+v, %v", medians, err)
	}
}

func TestExpiredAssignmentScoresZeroWithoutASubmission(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	ada.Set("status", string(model.AssignmentExpired))
	if err := p.app.Save(ada); err != nil {
		t.Fatal(err)
	}
	if err := worker.Enqueue(p.app, model.JobScore, ada.Id); err != nil {
		t.Fatal(err)
	}
	p.drain()
	result := p.result(ada)
	if result.Scores == nil || result.Scores.Total != 0 {
		t.Fatalf("expired scores %+v", result.Scores)
	}
	reloaded, err := p.app.FindRecordById("assignment_tasks", ada.Id)
	if err != nil || reloaded.GetString("status") != string(model.AssignmentExpired) {
		t.Fatalf("assignment status %q %v", reloaded.GetString("status"), err)
	}
	expired, err := p.app.CountRecords("feed_events", dbx.HashExp{"session": p.session.Id, "kind": string(model.FeedExpired), "display_name": "Ada"})
	if err != nil || expired != 1 {
		t.Fatalf("expired feed events %d %v", expired, err)
	}
}

func TestProjectionFillsTheReportCreatedAtRunStart(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	runID := ada.GetString("run")
	created := apptest.Save(p.t, p.app, "reports", map[string]any{"run": runID, "status": string(model.ReportLive), "deleted": false})
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	reports, err := p.app.FindRecordsByFilter("reports", "run = {:run}", "", 0, 0, dbx.Params{"run": runID})
	if err != nil || len(reports) != 1 || reports[0].Id != created.Id {
		t.Fatalf("reports for run: %d %v", len(reports), err)
	}
	if reports[0].GetString("doc") == "" || reports[0].GetString("doc") == "null" {
		t.Fatal("report doc not projected into the existing row")
	}
	run, err := p.app.FindRecordById("runs", runID)
	if err != nil || run.GetString("report") != created.Id {
		t.Fatalf("run report %q %v", run.GetString("report"), err)
	}
}

func TestOverrideWinsAndIsAudited(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	rec := p.app.Do(http.MethodPut, "/api/am/admin/results/"+ada.Id+"/override", `{"total":70,"reason":"hidden test flaky on timezone"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body.String())
	}
	if total := p.boardRow(ada).GetFloat("total"); total != 70 {
		t.Fatalf("board total %.1f", total)
	}
	if !strings.Contains(p.boardRow(ada).GetString("tasks"), score.BadgeAdjusted) {
		t.Fatalf("board does not mark adjusted: %s", p.boardRow(ada).GetString("tasks"))
	}
	entry, err := p.app.FindFirstRecordByFilter("audit_log", "action = 'result.override'")
	if err != nil || !strings.Contains(entry.GetString("after"), "70") || entry.GetString("actor") != "tester" {
		t.Fatalf("audit entry %v %v", entry, err)
	}
	if rec := p.app.Do(http.MethodPut, "/api/am/admin/results/"+ada.Id+"/override", `{"total":70,"reason":"short"}`, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("short reason: %d", rec.Code)
	}
	if rec := p.app.Do(http.MethodDelete, "/api/am/admin/results/"+ada.Id+"/override", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("clear override: %d", rec.Code)
	}
	if p.result(ada).Override != nil {
		t.Fatal("override not cleared")
	}
}

func TestRegradeRerunsTheRequestedStages(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	calls := p.runner.calls
	rec := p.app.Do(http.MethodPost, "/api/am/admin/results/"+ada.Id+"/regrade", `{"stages":["tests"]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("regrade: %d %s", rec.Code, rec.Body.String())
	}
	p.drain()
	if p.runner.calls != calls+1 {
		t.Fatalf("runner calls %d, want %d", p.runner.calls, calls+1)
	}
	if rec := p.app.Do(http.MethodGet, "/api/am/admin/submissions?session="+p.session.Id, "", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), ada.Id) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	detail := p.app.Do(http.MethodGet, "/api/am/admin/submissions/"+ada.Id, "", nil)
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), "TestGreet") || !strings.Contains(detail.Body.String(), "result.regrade") {
		t.Fatalf("detail: %d %s", detail.Code, detail.Body.String())
	}
	if !strings.Contains(detail.Body.String(), `"sandbox":{"tmp_bytes":335544320,"memory_bytes":1073741824,"cpus":1,"timeout_s":300}`) {
		t.Fatalf("detail lacks the effective sandbox limits: %s", detail.Body.String())
	}
}

func TestSubmissionDetailRendersWithoutTheTaskSnapshot(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	snapshot := taskreg.SnapshotDir(p.app.DataDir(), p.task.GetString("task_id"), ada.GetString("content_hash"))
	if err := os.RemoveAll(snapshot); err != nil {
		t.Fatal(err)
	}
	detail := p.app.Do(http.MethodGet, "/api/am/admin/submissions/"+ada.Id, "", nil)
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), "diff --git") || !strings.Contains(detail.Body.String(), `"turns":`) {
		t.Fatalf("detail without a snapshot: %d %s", detail.Code, detail.Body.String())
	}
}

func TestRulesRegradeKeepsDuplicateReportEvidence(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.runner.repeated = map[string]bool{"TestGreetByName": true}
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	if !hasDuplicateEvidence(p.result(ada)) {
		t.Fatalf("duplicate report missing after grading: %+v", p.result(ada).Rules)
	}
	rec := p.app.Do(http.MethodPost, "/api/am/admin/results/"+ada.Id+"/regrade", `{"stages":["rules"]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("regrade: %d %s", rec.Code, rec.Body.String())
	}
	p.drain()
	if !hasDuplicateEvidence(p.result(ada)) {
		t.Fatalf("rules regrade dropped duplicate report evidence: %+v", p.result(ada).Rules)
	}
}

func hasDuplicateEvidence(result model.Result) bool {
	if result.Rules == nil {
		return false
	}
	for _, evidence := range result.Rules.TestTamper {
		if evidence.Kind == grade.TamperDuplicate {
			return true
		}
	}
	return false
}

func TestTamperFlagDismissalRescores(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	tampered := append([]byte(nil), p.diff...)
	tampered = append(tampered, []byte("diff --git a/go.mod b/go.mod\n--- a/go.mod\n+++ b/go.mod\n@@ -1,3 +1,4 @@\n module example.com/helloapi\n \n go 1.27\n+replace example.com/x => ./x\n")...)
	p.submit(ada, tampered, trajectoryFor(tampered))
	p.drain()
	flag, err := grade.FindFlag(p.app, ada.Id, model.FlagTamper)
	if err != nil || flag == nil || flag.GetString("status") != string(model.FlagSuspected) {
		t.Fatalf("tamper flag %v %v", flag, err)
	}
	flag.Set("status", string(model.FlagConfirmed))
	if err := p.app.Save(flag); err != nil {
		t.Fatal(err)
	}
	if _, err := score.ScoreAssignment(p.app, ada.Id); err != nil {
		t.Fatal(err)
	}
	if result := p.result(ada); result.Scores.Correctness != 0 || !strings.Contains(strings.Join(result.Badges, ","), score.BadgeTestTamper) {
		t.Fatalf("confirmed tamper: %+v %v", result.Scores, result.Badges)
	}
	rec := p.app.Do(http.MethodPost, "/api/am/admin/flags/"+flag.Id+"/dismiss", `{"reason":"replace directive was harmless"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", rec.Code, rec.Body.String())
	}
	p.drain()
	if result := p.result(ada); result.Scores.Correctness != score.MaxCorrectness {
		t.Fatalf("dismissed tamper should restore correctness: %+v", result.Scores)
	}
}

func TestPurgeRemovesDeletedParticipantsAndExpiredSessionData(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	bob := p.participant("Bob")
	unlinkedReport := apptest.Save(t, p.app, "reports", map[string]any{"run": ada.GetString("run"), "status": string(model.ReportLive), "deleted": false})
	mustRun(t, p.app, ada).Set("report", "")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.submit(bob, p.diff, trajectoryFor(p.diff))
	p.drain()
	participant, _ := p.app.FindRecordById("participants", mustRun(t, p.app, ada).GetString("participant"))
	participant.Set("deleted", true)
	participant.Set("name_key", "ada")
	participant.Set("github_id", "ada-gh")
	if err := p.app.Save(participant); err != nil {
		t.Fatal(err)
	}
	p.session.Set("status", "closed")
	p.session.Set("closes_at", time.Now().UTC().AddDate(0, 0, -31))
	if err := p.app.Save(p.session); err != nil {
		t.Fatal(err)
	}
	adaRun := ada.GetString("run")
	if err := score.Purge(p.app, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if count, _ := p.app.CountRecords("submissions", dbx.HashExp{"assignment_task": ada.Id}); count != 0 {
		t.Fatal("deleted participant's submission remains")
	}
	tombstone, err := p.app.FindRecordById("participants", participant.Id)
	if err != nil || !tombstone.GetBool("deleted") || tombstone.GetString("display_name") != "" || tombstone.GetString("email") != "" || tombstone.GetString("github_id") != "" || tombstone.GetString("name_key") != "ada" {
		t.Fatalf("tombstone should forget the name and email but keep the name key: %v %v", tombstone, err)
	}
	if row, _ := score.BoardRowOf(p.app, adaRun); row != nil {
		t.Fatal("deleted participant's board row remains")
	}
	if count, _ := p.app.CountRecords("reports", dbx.HashExp{"run": ada.GetString("run")}); count != 0 {
		t.Fatalf("deleted participant's report %s remains", unlinkedReport.Id)
	}
	submission, err := p.app.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": bob.Id})
	if err != nil || submission.GetString("diff") != "" || submission.GetString("trajectory") != "" {
		t.Fatalf("retention should clear files: %v %v", submission, err)
	}
	before := p.result(bob)
	if before.Scores == nil {
		t.Fatal("scores must survive retention")
	}
	stored, err := p.app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": bob.Id})
	if err != nil {
		t.Fatal(err)
	}
	stored.Set("tests", model.TestResults{Passed: 0, Total: 5, BuildOK: true, Applied: true})
	if err := p.app.Save(stored); err != nil {
		t.Fatal(err)
	}
	rec := p.app.Do(http.MethodPut, "/api/am/admin/results/"+bob.Id+"/override", `{"total":70,"reason":"late appeal"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("override after retention: %d %s", rec.Code, rec.Body.String())
	}
	if after := p.result(bob); after.Scores == nil || !reflect.DeepEqual(*after.Scores, *before.Scores) {
		t.Fatalf("scores must stay frozen after retention: before %+v after %+v", before.Scores, after.Scores)
	}
	if row, err := score.BoardRowOf(p.app, bob.GetString("run")); err != nil || row == nil {
		t.Fatal("board row must survive retention")
	}
}

func mustRun(t *testing.T, app pbcore.App, at *pbcore.Record) *pbcore.Record {
	t.Helper()
	run, err := app.FindRecordById("runs", at.GetString("run"))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestSubmissionIsGradedThroughTheSandbox(t *testing.T) {
	if os.Getenv("AGENTMARK_ACCEPTANCE_DOCKER") != "1" {
		t.Skip("set AGENTMARK_ACCEPTANCE_DOCKER=1 to grade through the real sandbox")
	}
	docker, err := grade.NewDocker("unix:///var/run/docker.sock")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	example, err := taskpack.LoadTask(ctx, filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID), taskpack.Options{Images: grade.ImageProvider{Docker: docker}})
	if err != nil || !example.Valid() {
		t.Fatalf("example task: %v %v", err, example.Problems)
	}
	p := newPipeline(t)
	grade.Default.Use(grade.Sandbox{Docker: docker})
	ada := p.participant("Ada")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	result := p.result(ada)
	if result.Tests == nil || result.Tests.Total == 0 || result.Tests.Passed != result.Tests.Total {
		t.Fatalf("sandbox tests %+v", result.Tests)
	}
	record, _ := p.app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": ada.Id})
	row := p.boardRow(ada)
	for name, value := range map[string]any{"results": record.PublicExport(), "board_rows": row.PublicExport()} {
		raw, _ := json.MarshalIndent(value, "", "  ")
		t.Logf("%s row:\n%s", name, raw)
	}
}

func TestJobWaitsWhileTheSameStageRunsForItsAssignment(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	running := apptest.Save(t, p.app, worker.JobsCollection, map[string]any{"kind": string(model.JobScore), "assignment_task": ada.Id, "status": string(model.JobRunning), "attempts": 1, "run_after": types.NowDateTime()})
	if err := worker.Enqueue(p.app, model.JobScore, ada.Id); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_ = worker.For(p.app).Drain(ctx)
	queued, err := p.app.FindFirstRecordByFilter(worker.JobsCollection, "kind = 'score' && assignment_task = {:at} && id != {:running}", dbx.Params{"at": ada.Id, "running": running.Id})
	if err != nil {
		t.Fatal(err)
	}
	if queued.GetString("status") != string(model.JobQueued) || queued.GetInt("attempts") != 0 {
		t.Fatalf("second score job claimed while one runs: %s attempts %d", queued.GetString("status"), queued.GetInt("attempts"))
	}
}

func TestNamesakesEachGetAGradedFeedEventOnce(t *testing.T) {
	p := newPipeline(t)
	first := p.participant("Alex")
	second := p.namesake(first, "alex.b@example.com", "amt_alex_b")
	p.submit(first, p.diff, trajectoryFor(p.diff))
	p.submit(second, p.diff, trajectoryFor(p.diff))
	p.drain()
	if _, err := score.ScoreAssignment(p.app, first.Id); err != nil {
		t.Fatal(err)
	}
	if count, _ := p.app.CountRecords("feed_events", dbx.HashExp{"session": p.session.Id, "kind": string(model.FeedGraded), "display_name": "Alex"}); count != 2 {
		t.Fatalf("graded events for two participants named Alex: %d, want 2", count)
	}
}

func (p *pipeline) namesake(of *pbcore.Record, email, token string) *pbcore.Record {
	p.t.Helper()
	run, err := p.app.FindRecordById("runs", of.GetString("run"))
	if err != nil {
		p.t.Fatal(err)
	}
	original, err := p.app.FindRecordById("participants", run.GetString("participant"))
	if err != nil {
		p.t.Fatal(err)
	}
	participant := apptest.Save(p.t, p.app, "participants", map[string]any{"session": p.session.Id, "email": email, "display_name": original.GetString("display_name")})
	again := apptest.Save(p.t, p.app, "runs", map[string]any{"session": p.session.Id, "participant": participant.Id, "status": "running", "started_at": time.Now().UTC().Add(-time.Hour)})
	return apptest.Save(p.t, p.app, "assignment_tasks", map[string]any{
		"run": again.Id, "task": p.task.Id, "content_hash": p.task.GetString("content_hash"), "position": 1, "status": "submitted",
		"task_token": token, "canary_token": "can_" + token,
	})
}

func TestReportCarriesActivityLanesAndCostPerAgent(t *testing.T) {
	p := newPipeline(t)
	ada := p.participant("Ada")
	p.submit(ada, p.diff, trajectoryFor(p.diff))
	p.drain()
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	record, err := p.app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": ada.Id})
	if err != nil {
		t.Fatal(err)
	}
	record.Set("metrics", model.TaskMetrics{
		CostUSD:         0.75,
		ActiveS:         1200,
		ActiveIntervals: []model.Interval{{Start: start, End: start.Add(20 * time.Minute)}},
		CostTimeline:    []model.CostPoint{{TS: start.Add(time.Minute), Agent: "a1", USD: 0.5}, {TS: start.Add(2 * time.Minute), Agent: "sub-1", USD: 0.25}},
	})
	if err := p.app.Save(record); err != nil {
		t.Fatal(err)
	}
	if err := score.ProjectAssignment(p.app, ada.Id); err != nil {
		t.Fatal(err)
	}
	report, err := p.app.FindFirstRecordByFilter("reports", "run = {:run}", dbx.Params{"run": ada.GetString("run")})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Multitask struct {
			Lanes []struct {
				TaskID    string      `json:"task_id"`
				Intervals [][2]string `json:"intervals"`
			} `json:"lanes"`
		} `json:"multitask"`
		Charts struct {
			CostTimeline [][4]any `json:"cost_timeline"`
		} `json:"charts"`
	}
	if err := report.UnmarshalJSONField("doc", &doc); err != nil {
		t.Fatal(err)
	}
	lanes := doc.Multitask.Lanes
	if len(lanes) != 1 || lanes[0].TaskID != packtest.ExampleTaskID || len(lanes[0].Intervals) != 1 || lanes[0].Intervals[0] != [2]string{"2026-12-07T09:00:00Z", "2026-12-07T09:20:00Z"} {
		t.Fatalf("lanes %+v", lanes)
	}
	points := doc.Charts.CostTimeline
	if len(points) != 2 || points[0][2] != "a1" || points[1][2] != "sub-1" || points[1][1] != 0.75 || points[1][3] != 0.25 {
		t.Fatalf("cost timeline %v", points)
	}
	row := p.boardRow(ada)
	if strings.Contains(row.GetString("multitask"), "lanes") {
		t.Fatalf("board row multitask carries lanes: %s", row.GetString("multitask"))
	}
}
