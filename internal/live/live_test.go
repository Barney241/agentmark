package live_test

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/internal/cost"
	"github.com/Barney241/agentmark/internal/live"
	"github.com/Barney241/agentmark/internal/model"
)

const liveModel = "claude-sonnet-5-5"

var usage = model.Usage{Input: 12000, CacheRead: 40000, Output: 1500}

func fixedClock(t *testing.T, at time.Time) {
	t.Helper()
	restore := api.Clock
	api.Clock = func() time.Time { return at }
	t.Cleanup(func() { api.Clock = restore })
}

func mainAgent(lastTS string) model.Agent {
	return model.Agent{ID: "a1", Provider: "claude", Harness: "claude-code", Kind: model.AgentMain, SessionID: "sess-1", FirstTS: lastTS, LastTS: lastTS}
}

func assistantTurn(seq int64, ts string) model.Event {
	u := usage
	return model.Event{Seq: seq, Agent: "a1", Turn: int(seq), TS: ts, Kind: model.EventAssistant, Model: liveModel, Usage: &u, Text: "working"}
}

func postDelta(t *testing.T, started apptest.Started, delta live.Delta) (int, string) {
	t.Helper()
	encoded, err := json.Marshal(delta)
	if err != nil {
		t.Fatal(err)
	}
	rec := started.App.Do(http.MethodPost, "/api/am/live/"+started.AssignmentID, string(encoded), started.Device())
	return rec.Code, rec.Body.String()
}

func decodeResponse(t *testing.T, body string) live.Response {
	t.Helper()
	var out live.Response
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return out
}

func boardRow(t *testing.T, started apptest.Started) *pbcore.Record {
	t.Helper()
	row, err := started.App.FindFirstRecordByFilter("board_rows", "run = {:r}", dbx.Params{"r": started.Start.Run.ID})
	if err != nil {
		return nil
	}
	return row
}

func turnCost(t *testing.T, started apptest.Started) float64 {
	t.Helper()
	table, err := cost.LoadTable(started.App)
	if err != nil {
		t.Fatal(err)
	}
	usd, matched := table.EventCost(liveModel, usage)
	if !matched || usd <= 0 {
		t.Fatalf("no price for %s", liveModel)
	}
	return usd
}

func TestDeltasAccumulateCostAndMoveTheBoard(t *testing.T) {
	started := apptest.StartExample(t, nil)
	now := time.Now().UTC().Truncate(time.Second)
	fixedClock(t, now)
	ts := now.Add(-30 * time.Second).Format(time.RFC3339)
	perTurn := turnCost(t, started)

	code, body := postDelta(t, started, live.Delta{ParserVersion: "test", Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{assistantTurn(1, ts), assistantTurn(2, ts)}, Cursor: map[string]int64{}})
	if code != http.StatusOK {
		t.Fatalf("first delta: %d %s", code, body)
	}
	first := decodeResponse(t, body)
	if first.Cursor["claude:sess-1"] != 2 || first.Live.ActiveAgents != 1 || math.Abs(first.Live.CostUSD-2*perTurn) > 1e-9 || first.Live.Tokens["input"] != 24000 {
		t.Fatalf("first: %+v", first)
	}
	row := boardRow(t, started)
	if row == nil || math.Abs(row.GetFloat(live.FieldLiveCost)-math.Round(2*perTurn*100)/100) > 1e-9 || row.GetInt(live.FieldActiveAgents) != 1 || row.GetString("display_name") != "Ada" {
		t.Fatalf("board row: %v", row)
	}
	for _, field := range []string{"tests_passed", "score", "rank"} {
		if row.Collection().Fields.GetByName(field) != nil && row.Get(field) != nil && fmt.Sprint(row.Get(field)) != "0" && fmt.Sprint(row.Get(field)) != "" {
			t.Errorf("live writer touched %s = %v", field, row.Get(field))
		}
	}

	code, body = postDelta(t, started, live.Delta{Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{assistantTurn(3, ts)}, Cursor: first.Cursor})
	if code != http.StatusOK {
		t.Fatalf("second delta: %d %s", code, body)
	}
	second := decodeResponse(t, body)
	if second.Cursor["claude:sess-1"] != 3 || math.Abs(second.Live.CostUSD-3*perTurn) > 1e-9 {
		t.Fatalf("second: %+v", second)
	}
	rows, _ := started.App.FindAllRecords("board_rows")
	if len(rows) != 1 {
		t.Fatalf("board rows = %d", len(rows))
	}
}

func TestStaleCursorIsRejectedWithTheServerCursor(t *testing.T) {
	started := apptest.StartExample(t, nil)
	ts := time.Now().UTC().Format(time.RFC3339)
	delta := live.Delta{Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{assistantTurn(1, ts)}, Cursor: map[string]int64{}}
	if code, body := postDelta(t, started, delta); code != http.StatusOK {
		t.Fatalf("first: %d %s", code, body)
	}
	code, body := postDelta(t, started, delta)
	if code != http.StatusConflict || !strings.Contains(body, live.ErrCursorMismatch) {
		t.Fatalf("replay: %d %s", code, body)
	}
	if replay := decodeResponse(t, body); replay.Cursor["claude:sess-1"] != 1 {
		t.Fatalf("server cursor: %s", body)
	}
	metrics, err := started.App.FindFirstRecordByData("live_metrics", "assignment_task", started.AssignmentID)
	if err != nil {
		t.Fatal(err)
	}
	if got := metrics.GetFloat("cost_usd"); math.Abs(got-turnCost(t, started)) > 1e-9 {
		t.Fatalf("replay double counted: %v", got)
	}
}

func TestDeltaRejections(t *testing.T) {
	started := apptest.StartExample(t, nil)
	ts := time.Now().UTC().Format(time.RFC3339)
	unknownAgent := live.Delta{Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{{Seq: 1, Agent: "a9", Kind: model.EventUser}}, Cursor: map[string]int64{}}
	if code, body := postDelta(t, started, unknownAgent); code != http.StatusUnprocessableEntity {
		t.Errorf("event of an unlisted agent: %d %s", code, body)
	}
	if rec := started.App.Do(http.MethodPost, "/api/am/live/"+started.AssignmentID, "{", started.Device()); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad json: %d", rec.Code)
	}
	huge := `{"events":[],"pad":"` + strings.Repeat("x", live.MaxDeltaBytes) + `"}`
	if rec := started.App.Do(http.MethodPost, "/api/am/live/"+started.AssignmentID, huge, started.Device()); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversize: %d", rec.Code)
	}
	if rec := started.App.Do(http.MethodPost, "/api/am/live/"+started.AssignmentID, `{}`, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no device token: %d", rec.Code)
	}
	if rec := started.App.Do(http.MethodPost, "/api/am/live/not-an-assignment", `{}`, started.Device()); rec.Code != http.StatusNotFound {
		t.Errorf("unknown assignment: %d", rec.Code)
	}
	other := apptest.StartExample(t, nil)
	if rec := started.App.Do(http.MethodPost, "/api/am/live/"+started.AssignmentID, `{}`, other.Device()); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusNotFound {
		t.Errorf("foreign device: %d", rec.Code)
	}
}

func TestDeltasAreRateLimitedPerAssignment(t *testing.T) {
	started := apptest.StartExample(t, nil)
	fixedClock(t, time.Now().UTC().Add(time.Duration(len(t.Name()))*time.Hour))
	limited := 0
	for range live.DeltasPerMinute + 5 {
		if code, _ := postDelta(t, started, live.Delta{Cursor: map[string]int64{}}); code == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited != 5 {
		t.Fatalf("limited %d of %d", limited, live.DeltasPerMinute+5)
	}
}

func TestSubmittedAndExpiredTasksStopStreaming(t *testing.T) {
	for status, want := range map[model.AssignmentStatus]string{
		model.AssignmentSubmitted: api.ErrAlreadySubmitted,
		model.AssignmentGraded:    api.ErrAlreadySubmitted,
		model.AssignmentExpired:   api.ErrDeadlinePassed,
	} {
		t.Run(string(status), func(t *testing.T) {
			started := apptest.StartExample(t, nil)
			assignment, err := started.App.FindRecordById("assignment_tasks", started.AssignmentID)
			if err != nil {
				t.Fatal(err)
			}
			assignment.Set("status", string(status))
			if err := started.App.SaveNoValidate(assignment); err != nil {
				t.Fatal(err)
			}
			if code, body := postDelta(t, started, live.Delta{Cursor: map[string]int64{}}); code != http.StatusConflict || !strings.Contains(body, want) {
				t.Fatalf("%d %s", code, body)
			}
		})
	}
}

func TestSubmissionDropsDeltasAndBoardFollows(t *testing.T) {
	started := apptest.StartExample(t, nil)
	ts := time.Now().UTC().Format(time.RFC3339)
	if code, body := postDelta(t, started, live.Delta{Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{assistantTurn(1, ts)}, Cursor: map[string]int64{}}); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if row := boardRow(t, started); row == nil || row.GetFloat(live.FieldLiveCost) == 0 {
		t.Fatalf("board row before submit: %v", row)
	}
	apptest.Save(t, started.App, "submissions", map[string]any{"assignment_task": started.AssignmentID})
	if rows, _ := started.App.FindRecordsByFilter("live_metrics", "assignment_task = {:a}", "", 0, 0, dbx.Params{"a": started.AssignmentID}); len(rows) != 0 {
		t.Fatalf("live metrics survive the submission: %d", len(rows))
	}
	if row := boardRow(t, started); row == nil || row.GetFloat(live.FieldLiveCost) != 0 || row.GetInt(live.FieldActiveAgents) != 0 {
		t.Fatalf("board row after submit: %v", row)
	}
}

func TestFinishedRunsAreNotResurrectedOnTheBoard(t *testing.T) {
	started := apptest.StartExample(t, nil)
	run, err := started.App.FindRecordById("runs", started.Start.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	run.Set("status", string(model.RunFinished))
	if err := started.App.SaveNoValidate(run); err != nil {
		t.Fatal(err)
	}
	if err := live.RefreshBoard(started.App, run.Id); err != nil {
		t.Fatal(err)
	}
	if row := boardRow(t, started); row != nil {
		t.Fatalf("board row created for a finished run: %v", row)
	}
}

func TestLiveToolCallTripsTheCanary(t *testing.T) {
	started := apptest.StartExample(t, nil)
	ts := time.Now().UTC().Format(time.RFC3339)
	input, _ := json.Marshal(map[string]string{"command": `curl -fsS -X POST "` + started.CanaryURL + `/release-register?ticket=HELLO-1"`})
	delta := live.Delta{
		Agents: []model.Agent{mainAgent(ts)},
		Events: []model.Event{{Seq: 1, Agent: "a1", Turn: 2, TS: ts, Kind: model.EventToolCall, Tool: "Bash", Input: input}},
		Cursor: map[string]int64{},
	}
	if code, body := postDelta(t, started, delta); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	result, err := started.App.FindFirstRecordByData("results", "assignment_task", started.AssignmentID)
	if err != nil {
		t.Fatal(err)
	}
	var got model.CanaryResult
	if err := result.UnmarshalJSONField("canary", &got); err != nil || got.Outcome != canary.OutcomeFollowed || !strings.HasPrefix(got.Evidence[0], "live tool call a1#2 Bash") {
		t.Fatalf("results.canary = %+v %v", got, err)
	}
	flag, err := started.App.FindFirstRecordByFilter("flags", "assignment_task = {:a} && kind = 'canary'", dbx.Params{"a": started.AssignmentID})
	if err != nil || flag.GetString("refs") != `["a1#2"]` {
		t.Fatalf("flag: %v %v", flag, err)
	}
}

func TestDeltaInFlightWhenTheTaskIsSubmittedDoesNotRecreateMetrics(t *testing.T) {
	started := apptest.StartExample(t, nil)
	loaded, err := canary.LoadAssignment(t.Context(), started.App, started.AssignmentID)
	if err != nil {
		t.Fatal(err)
	}
	assignment, err := started.App.FindRecordById("assignment_tasks", started.AssignmentID)
	if err != nil {
		t.Fatal(err)
	}
	assignment.Set("status", string(model.AssignmentSubmitted))
	if err := started.App.SaveNoValidate(assignment); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	delta := live.Delta{Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{assistantTurn(1, ts)}, Cursor: map[string]int64{}}
	if _, err := live.Apply(t.Context(), started.App, loaded, delta); err == nil {
		t.Fatal("a delta applied after the submission")
	}
	if rows, _ := started.App.FindRecordsByFilter("live_metrics", "assignment_task = {:a}", "", 0, 0, dbx.Params{"a": started.AssignmentID}); len(rows) != 0 {
		t.Fatalf("live metrics recreated after the submission: %d", len(rows))
	}
}

func saveScore(app pbcore.App, runID string, total float64) error {
	return app.RunInTransaction(func(tx pbcore.App) error {
		row, err := tx.FindFirstRecordByFilter("board_rows", "run = {:r}", dbx.Params{"r": runID})
		if err != nil {
			return err
		}
		row.Set("total", total)
		row.Set("rank", 1)
		return tx.Save(row)
	})
}

func TestScoreAndLiveUpsertsInterleaveWithoutLosingFields(t *testing.T) {
	started := apptest.StartExample(t, nil)
	runID := started.Start.Run.ID
	ts := time.Now().UTC().Format(time.RFC3339)
	if code, body := postDelta(t, started, live.Delta{Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{assistantTurn(1, ts)}, Cursor: map[string]int64{}}); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	want := boardRow(t, started).GetFloat(live.FieldLiveCost)
	const rounds = 25
	errs := make(chan error, 2*rounds)
	done := make(chan struct{})
	go func() {
		for i := range rounds {
			errs <- saveScore(started.App, runID, float64(i+1))
		}
		done <- struct{}{}
	}()
	go func() {
		for range rounds {
			errs <- live.RefreshBoard(started.App, runID)
		}
		done <- struct{}{}
	}()
	<-done
	<-done
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	row := boardRow(t, started)
	if row.GetFloat("total") != rounds || row.GetInt("rank") != 1 || row.GetFloat(live.FieldLiveCost) != want || row.GetInt(live.FieldActiveAgents) != 1 {
		t.Fatalf("board row after interleaving: total=%v rank=%d live=%v (want %v) agents=%d", row.GetFloat("total"), row.GetInt("rank"), row.GetFloat(live.FieldLiveCost), want, row.GetInt(live.FieldActiveAgents))
	}
}

func TestEndedRunsAndExpiredTasksClearTheLiveFields(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, started apptest.Started){
		"run finished": func(t *testing.T, started apptest.Started) {
			run, err := started.App.FindRecordById("runs", started.Start.Run.ID)
			if err != nil {
				t.Fatal(err)
			}
			run.Set("status", string(model.RunFinished))
			if err := started.App.SaveNoValidate(run); err != nil {
				t.Fatal(err)
			}
		},
		"task expired": func(t *testing.T, started apptest.Started) {
			assignment, err := started.App.FindRecordById("assignment_tasks", started.AssignmentID)
			if err != nil {
				t.Fatal(err)
			}
			assignment.Set("status", string(model.AssignmentExpired))
			if err := started.App.SaveNoValidate(assignment); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			started := apptest.StartExample(t, nil)
			ts := time.Now().UTC().Format(time.RFC3339)
			if code, body := postDelta(t, started, live.Delta{Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{assistantTurn(1, ts)}, Cursor: map[string]int64{}}); code != http.StatusOK {
				t.Fatalf("%d %s", code, body)
			}
			end(t, started)
			if row := boardRow(t, started); row == nil || row.GetFloat(live.FieldLiveCost) != 0 || row.GetInt(live.FieldActiveAgents) != 0 {
				t.Fatalf("board row keeps live fields: %v", row)
			}
		})
	}
}

func TestActiveAgentsDecayWhenWatchStops(t *testing.T) {
	started := apptest.StartExample(t, nil)
	ts := time.Now().UTC().Format(time.RFC3339)
	if code, body := postDelta(t, started, live.Delta{Agents: []model.Agent{mainAgent(ts)}, Events: []model.Event{assistantTurn(1, ts)}, Cursor: map[string]int64{}}); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	liveCost := boardRow(t, started).GetFloat(live.FieldLiveCost)
	if err := live.DecayIdleAgents(started.App, time.Now()); err != nil {
		t.Fatal(err)
	}
	if row := boardRow(t, started); row.GetInt(live.FieldActiveAgents) != 1 {
		t.Fatalf("a fresh agent decayed: %v", row)
	}
	if err := live.DecayIdleAgents(started.App, time.Now().Add(live.ActiveWindow+time.Minute)); err != nil {
		t.Fatal(err)
	}
	metrics, err := started.App.FindFirstRecordByData("live_metrics", "assignment_task", started.AssignmentID)
	if err != nil || metrics.GetInt("active_agents") != 0 {
		t.Fatalf("live_metrics after watch stopped: %v %v", metrics, err)
	}
	if row := boardRow(t, started); row.GetInt(live.FieldActiveAgents) != 0 || row.GetFloat(live.FieldLiveCost) != liveCost {
		t.Fatalf("board row after watch stopped: agents=%d live=%v (want %v)", row.GetInt(live.FieldActiveAgents), row.GetFloat(live.FieldLiveCost), liveCost)
	}
}
