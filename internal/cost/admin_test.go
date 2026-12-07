package cost_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/pocketbase/dbx"
	pbcore "github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/cost"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/transcript"
)

func newApp(t *testing.T) *apptest.App {
	t.Helper()
	app := apptest.New(t, apptest.Config(t, nil))
	routes.Guard(routes.Admin, func(e *pbcore.RequestEvent) error {
		e.Set(routes.ActorKey, "cost-test")
		return nil
	})
	t.Cleanup(func() { routes.ClearGuard(routes.Admin) })
	return app
}

func priceRecord(t *testing.T, app *apptest.App, modelID string) *pbcore.Record {
	t.Helper()
	record, err := app.FindFirstRecordByFilter("model_prices", "model = {:m}", dbx.Params{"m": modelID})
	if err != nil {
		t.Fatalf("price %s: %v", modelID, err)
	}
	return record
}

func TestSeedLoadsSnapshotAndKeepsAdminRows(t *testing.T) {
	app := newApp(t)
	snapshot, err := cost.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	stored, err := cost.StoredPrices(app)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != len(snapshot.Rows) {
		t.Fatalf("stored %d rows, snapshot has %d", len(stored), len(snapshot.Rows))
	}
	sonnet := priceRecord(t, app, "claude-sonnet-5-5")
	rec := app.Do(http.MethodPatch, "/api/am/admin/prices/"+sonnet.Id, `{"output": 99}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body.String())
	}
	opus := priceRecord(t, app, "claude-opus-5-5")
	opus.Set("input", 0.01)
	if err := app.Save(opus); err != nil {
		t.Fatal(err)
	}
	if err := cost.SeedPrices(app); err != nil {
		t.Fatal(err)
	}
	sonnet = priceRecord(t, app, "claude-sonnet-5-5")
	if sonnet.GetFloat("output") != 99 || sonnet.GetString("origin") != string(model.PriceAdmin) {
		t.Fatalf("admin row overwritten: output %v origin %s", sonnet.GetFloat("output"), sonnet.GetString("origin"))
	}
	if priceRecord(t, app, "claude-opus-5-5").GetFloat("input") == 0.01 {
		t.Fatal("seed row not updated")
	}
	audit, err := app.FindFirstRecordByFilter("audit_log", "action = {:a}", dbx.Params{"a": cost.ActionPriceUpdate})
	if err != nil || audit.GetString("actor") != "cost-test" {
		t.Fatalf("audit: %v %v", audit, err)
	}
}

func TestAdminPriceRoutesValidate(t *testing.T) {
	app := newApp(t)
	rec := app.Do(http.MethodGet, cost.PricesPath, "", nil)
	var listed struct {
		Prices []model.ModelPrice `json:"prices"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &listed) != nil || len(listed.Prices) == 0 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if rec := app.Do(http.MethodPost, cost.PricesPath, `{"model":"claude-sonnet-5-5","input":1,"output":1}`, nil); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate create: %d", rec.Code)
	}
	if rec := app.Do(http.MethodPost, cost.PricesPath, `{"model":"x","input":-1}`, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("negative price: %d", rec.Code)
	}
	if rec := app.Do(http.MethodPatch, "/api/am/admin/prices/missing", `{"output":1}`, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing row: %d", rec.Code)
	}
}

func TestAdminPriceRoutesNeedGuard(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	routes.ClearGuard(routes.Admin)
	if rec := app.Do(http.MethodGet, cost.PricesPath, "", nil); rec.Code != http.StatusNotImplemented {
		t.Fatalf("no guard: %d", rec.Code)
	}
	disabled := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_ADMIN_SECRET": ""}))
	if rec := disabled.Do(http.MethodGet, cost.PricesPath, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("admin disabled: %d", rec.Code)
	}
}

func submitTrajectory(t *testing.T, app *apptest.App, trajectory *model.Trajectory, added, removed int) apptest.Assignment {
	t.Helper()
	assignment := apptest.NewAssignment(t, app, "metrics-task")
	encoded, err := transcript.Encode(trajectory)
	if err != nil {
		t.Fatal(err)
	}
	file, err := filesystem.NewFileFromBytes(encoded, "trajectory.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	collection, err := app.FindCollectionByNameOrId("submissions")
	if err != nil {
		t.Fatal(err)
	}
	submission := pbcore.NewRecord(collection)
	submission.Set("assignment_task", assignment.AssignmentTask.Id)
	submission.Set("diff_stats", model.DiffStats{Added: added, Removed: removed})
	submission.Set("trajectory", file)
	if err := app.Save(submission); err != nil {
		t.Fatal(err)
	}
	return assignment
}

func mysteryTrajectory() *model.Trajectory {
	usage := model.Usage{Output: 1_000_000}
	return &model.Trajectory{
		Version: model.TrajectoryVersion, ParserVersion: transcript.ParserVersion, TaskID: "metrics-task",
		Agents: []model.Agent{{ID: "a1", Provider: "claude", Harness: "claude-code", Kind: model.AgentMain, ParentLink: model.ParentNone, Match: model.MatchRootCommit, Models: []string{"mystery-1"}}},
		Events: []model.Event{
			{Seq: 1, Agent: "a1", Turn: 1, TS: "2026-12-07T14:00:00.000Z", Kind: model.EventUser, Text: "go"},
			{Seq: 2, Agent: "a1", Turn: 1, TS: "2026-12-07T14:01:00.000Z", Kind: model.EventAssistant, Model: "mystery-1", Usage: &usage},
		},
	}
}

func storedMetrics(t *testing.T, app *apptest.App, assignmentTask string) (model.TaskMetrics, string) {
	t.Helper()
	result, err := app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": assignmentTask})
	if err != nil {
		t.Fatal(err)
	}
	var metrics model.TaskMetrics
	if err := result.UnmarshalJSONField("metrics", &metrics); err != nil {
		t.Fatal(err)
	}
	var stage map[string]string
	_ = result.UnmarshalJSONField("stage", &stage)
	return metrics, stage["metrics"]
}

func TestUnknownModelRecomputeClearsFlag(t *testing.T) {
	app := newApp(t)
	assignment := submitTrajectory(t, app, mysteryTrajectory(), 30, 10)
	at := assignment.AssignmentTask.Id
	if _, err := cost.RecomputeAssignment(context.Background(), app, at); err != nil {
		t.Fatal(err)
	}
	metrics, stage := storedMetrics(t, app, at)
	if len(metrics.UnpricedModels) != 1 || metrics.UnpricedModels[0] != "mystery-1" || metrics.LinesChanged != 40 || stage != string(model.StageDone) {
		t.Fatalf("first pass: %+v stage %q", metrics, stage)
	}
	rec := app.Do(http.MethodPost, cost.PricesPath, `{"model":"mystery-1","provider":"acme","input":1,"output":7,"source_ref":"admin"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	rec = app.Do(http.MethodPost, cost.RecomputePath, `{"model":"mystery-1"}`, nil)
	var queued struct{ Affected, Queued int }
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &queued) != nil || queued.Affected != 1 || queued.Queued != 1 {
		t.Fatalf("recompute: %d %s", rec.Code, rec.Body.String())
	}
	if rec := app.Do(http.MethodPost, cost.RecomputePath, `{"model":"mystery-1"}`, nil); !json.Valid(rec.Body.Bytes()) || rec.Code != http.StatusAccepted {
		t.Fatalf("second recompute: %d", rec.Code)
	}
	jobs, err := app.FindRecordsByFilter("jobs", "kind = 'metrics' && assignment_task = {:at}", "", 0, 0, dbx.Params{"at": at})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs: %d %v", len(jobs), err)
	}
	if _, err := cost.RecomputeAssignment(context.Background(), app, at); err != nil {
		t.Fatal(err)
	}
	metrics, _ = storedMetrics(t, app, at)
	if len(metrics.UnpricedModels) != 0 || metrics.CostUSD != 7 {
		t.Fatalf("after price: %+v", metrics)
	}
}
