package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/cost"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/transcript"
	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

const pricedTaskID = "priced-task"

type costWorld struct {
	rows           []model.ModelPrice
	modelID        string
	usage          model.Usage
	trajectory     *model.Trajectory
	lines          int
	metrics        model.TaskMetrics
	compareCosts   []float64
	globRow        string
	assignmentTask string
	editedModel    string
	editedOutput   float64
	tamperedModel  string
	tamperedInput  float64
	codexUsage     model.Usage
	clock          time.Time
}

func (w *world) costs() *costWorld {
	if w.pricing == nil {
		w.pricing = &costWorld{clock: tt.At("14:00")}
	}
	return w.pricing
}

func (w *world) registerCost(sc *godog.ScenarioContext) {
	sc.Step(`^model_prices has "([^"]*)" with input ([0-9.]+), cache_write_5m ([0-9.]+), cache_write_1h ([0-9.]+), cache_read ([0-9.]+), output ([0-9.]+) USD per 1M tokens, fast_multiplier ([0-9.]+), context_window (\d+)$`, w.modelPriceRow)
	sc.Step(`^usage input (\d+), cache_write_5m (\d+), cache_read (\d+), output (\d+) on "([^"]*)"$`, w.usageOnModel)
	sc.Step(`^the same usage with speed "([^"]*)"$`, w.sameUsageWithSpeed)
	sc.Step(`^the event cost is .* = ([0-9.]+) USD$`, w.eventCostIs)
	sc.Step(`^the task has a main Claude agent \(([0-9.]+)\), two subagents \(([0-9.]+), ([0-9.]+)\), a Codex agent from T3 Code \(([0-9.]+)\) and a parallel attempt in a worktree \(([0-9.]+)\)$`, w.taskWithAgentCosts)
	sc.Step(`^task cost is ([0-9.]+) USD$`, w.taskCostIs)
	sc.Step(`^Ada used a subscription and Bob an API key with identical token usage$`, w.subscriptionAndAPIKey)
	sc.Step(`^their costs are equal$`, w.costsEqual)
	sc.Step(`^no exact row for "([^"]*)" and a row "([^"]*)"$`, w.globRowOnly)
	sc.Step(`^the glob row prices it$`, w.globRowPrices)

	sc.Step(`^usage on model "([^"]*)"$`, w.storedUsageOnModel)
	sc.Step(`^it is priced with the "default" row and flagged "unpriced_model"$`, w.pricedWithDefault)
	sc.Step(`^the admin adds a price for "([^"]*)" and regrades metrics$`, w.adminAddsPriceAndRegrades)
	sc.Step(`^the cost is recomputed and the flag is cleared$`, w.flagCleared)
	sc.Step(`^the admin edited the output price of "([^"]*)"$`, w.adminEditedOutputPrice)
	sc.Step(`^a new release migrates the vendored price snapshot$`, w.releaseMigratesSnapshot)
	sc.Step(`^the admin value is kept and seed rows update$`, w.adminValueKept)
	sc.Step(`^agentmarkd never fetches prices at runtime$`, w.noRuntimePriceFetch)

	sc.Step(`^a Codex response with input_tokens (\d+) and cached_input_tokens (\d+)$`, w.codexResponse)
	sc.Step(`^it is priced as (\d+) input \+ (\d+) cache_read$`, w.pricedAsInputAndCacheRead)
	sc.Step(`^the cost of agentmark's own judge calls never appears in participant cost$`, pendingUntil("T5 tracks judge cost separately"))

	sc.Step(`^an agent whose largest request had input (\d+) \+ cache_write (\d+) \+ cache_read (\d+)$`, w.largestRequest)
	sc.Step(`^peak_context is (\d+) and peak_ratio is ([0-9.]+)$`, w.peakContextIs)
	sc.Step(`^an agent with (\d+) compact_boundary events, cache_read total (\d+)k and input \+ cache_write total (\d+)k$`, w.compactionsAndCache)
	sc.Step(`^compactions is (\d+) and cache_hit is ([0-9.]+)$`, w.compactionsAndCacheHitAre)
	sc.Step(`^two non-subagent agents on one task with overlapping activity in different worktrees$`, w.parallelAgents)
	sc.Step(`^finding "([^"]*)" is recorded$`, w.findingRecorded)
	sc.Step(`^an agent ran "([^"]*)" (\d+) times in a row and each returned an error with no edits between$`, w.retryLoop)
	sc.Step(`^finding "([^"]*)" cites the (\d+) turns$`, w.findingCitesTurns)
	sc.Step(`^([0-9.]+)M total tokens and a (\d+)-line diff while the session median for the task is (\d+)k tokens per line$`, w.tokensAndDiff)
	sc.Step(`^tokens_per_line is (\d+) and it is flagged$`, w.tokensPerLineFlagged)
	sc.Step(`^a Codex agent with effort "([^"]*)" and a (\d+)-line diff$`, w.codexEffortDiff)
	sc.Step(`^a Cursor transcript with no token data$`, w.cursorWithoutTokens)
	sc.Step(`^its agent is "unpriced", excluded from cost, and the report says "([^"]*)"$`, w.cursorExcluded)
	sc.Step(`^the task's cost_pts is the neutral 5 with flag "cost_incomplete", and peer medians are not rescaled$`, pendingUntil("T4 scores cost_pts"))

	sc.Step(`^I change the output price of "([^"]*)"$`, w.adminEditedOutputPrice)
	sc.Step(`^the row origin becomes "admin" and affected metrics can be recomputed with one click$`, w.originAdminAndRecompute)
	sc.Step(`^I set the default judge model$`, pendingUntil("T5 owns judge settings"))
	sc.Step(`^new judge jobs use it$`, pendingUntil("T5 owns judge settings"))
}

func (c *costWorld) table() *cost.Table {
	rows := slices.Clone(c.rows)
	if !slices.ContainsFunc(rows, func(row model.ModelPrice) bool { return row.Model == cost.DefaultModel }) {
		fallback, _ := cost.EmbeddedTable().Lookup(cost.DefaultModel)
		fallback.Model = cost.DefaultModel
		rows = append(rows, fallback)
	}
	return cost.NewTable(rows)
}

func (w *world) modelPriceRow(modelID string, input, write5m, write1h, read, output, fast float64, window int) error {
	c := w.costs()
	c.rows = append(c.rows, model.ModelPrice{
		Model: modelID, Provider: "anthropic", Input: input, CacheWrite5m: write5m, CacheWrite1h: write1h,
		CacheRead: read, Output: output, FastMultiplier: fast, ContextWindow: window, Origin: model.PriceSeed,
	})
	c.modelID = modelID
	return nil
}

func (w *world) usageOnModel(input, write5m, read, output int64, modelID string) error {
	c := w.costs()
	c.usage = model.Usage{Input: input, CacheWrite5m: write5m, CacheRead: read, Output: output, Speed: "standard"}
	c.modelID = modelID
	return nil
}

func (w *world) sameUsageWithSpeed(speed string) error {
	c := w.costs()
	if c.usage == (model.Usage{}) {
		c.usage = model.Usage{Input: 1000, CacheWrite5m: 20000, CacheRead: 50000, Output: 2000}
	}
	c.usage.Speed = speed
	return nil
}

func roughlyEqual(got, want, tolerance float64) bool { return math.Abs(got-want) <= tolerance }

func (w *world) eventCostIs(want float64) error {
	c := w.costs()
	got, priced := c.table().EventCost(c.modelID, c.usage)
	if !priced || !roughlyEqual(got, want, 1e-9) {
		return fmt.Errorf("event cost %.9f (priced %v), want %v", got, priced, want)
	}
	return nil
}

func (c *costWorld) newTrajectory() *model.Trajectory {
	return &model.Trajectory{Version: model.TrajectoryVersion, ParserVersion: transcript.ParserVersion, TaskID: pricedTaskID, Agents: []model.Agent{}, Events: []model.Event{}}
}

func addAgent(trajectory *model.Trajectory, agent model.Agent) {
	if agent.ParentLink == "" {
		agent.ParentLink = model.ParentNone
	}
	if agent.Kind == "" {
		agent.Kind = model.AgentMain
	}
	if agent.Match == "" {
		agent.Match = model.MatchRootCommit
	}
	trajectory.Agents = append(trajectory.Agents, agent)
}

func (c *costWorld) addEvent(trajectory *model.Trajectory, offset time.Duration, event model.Event) {
	event.Seq = int64(len(trajectory.Events) + 1)
	event.TS = c.clock.Add(offset).UTC().Format("2006-01-02T15:04:05.000Z")
	if event.Turn == 0 {
		event.Turn = 1
	}
	trajectory.Events = append(trajectory.Events, event)
}

func (c *costWorld) spend(trajectory *model.Trajectory, offset time.Duration, agent, modelID string, usage model.Usage) {
	c.addEvent(trajectory, offset, model.Event{Agent: agent, Kind: model.EventAssistant, Model: modelID, Usage: &usage})
}

func (c *costWorld) compute() {
	c.metrics = cost.Compute(c.trajectory, c.table(), cost.Inputs{LinesChanged: c.lines})
}

func (c *costWorld) usageFor(usd float64) model.Usage {
	row, _ := c.table().Lookup(c.modelID)
	return model.Usage{Output: int64(math.Round(usd * 1e6 / row.Output))}
}

func (w *world) taskWithAgentCosts(main, sub1, sub2, codex, parallel float64) error {
	c := w.costs()
	c.trajectory = c.newTrajectory()
	parent := "a1"
	addAgent(c.trajectory, model.Agent{ID: "a1", Provider: "claude", Harness: "claude-code", Cwd: "<task>"})
	addAgent(c.trajectory, model.Agent{ID: "a2", Provider: "claude", Harness: "claude-code", Kind: model.AgentSubagent, Parent: &parent, ParentLink: model.ParentNative, Match: model.MatchParent, Cwd: "<task>"})
	addAgent(c.trajectory, model.Agent{ID: "a3", Provider: "claude", Harness: "claude-code", Kind: model.AgentSubagent, Parent: &parent, ParentLink: model.ParentNative, Match: model.MatchParent, Cwd: "<task>"})
	addAgent(c.trajectory, model.Agent{ID: "a4", Provider: "codex", Harness: "codex", Originator: "T3 Code", Parent: &parent, ParentLink: model.ParentTime, Cwd: "<task>"})
	addAgent(c.trajectory, model.Agent{ID: "a5", Provider: "claude", Harness: "claude-code", Cwd: "<task>/../wt-2"})
	for i, usd := range []float64{main, sub1, sub2, codex, parallel} {
		c.spend(c.trajectory, time.Duration(i)*time.Minute, fmt.Sprintf("a%d", i+1), c.modelID, c.usageFor(usd))
	}
	c.compute()
	return nil
}

func (w *world) taskCostIs(want float64) error {
	got := w.costs().metrics.CostUSD
	if !roughlyEqual(got, want, 0.005) {
		return fmt.Errorf("task cost %.4f, want %.2f", got, want)
	}
	return nil
}

func (w *world) subscriptionAndAPIKey() error {
	c := w.costs()
	c.compareCosts = nil
	for _, tier := range []string{"", "standard"} {
		c.trajectory = c.newTrajectory()
		addAgent(c.trajectory, model.Agent{ID: "a1", Provider: "claude", Harness: "claude-code", Cwd: "<task>"})
		c.spend(c.trajectory, 0, "a1", c.modelID, model.Usage{Input: 120, CacheWrite5m: 4000, CacheRead: 90000, Output: 2500, ServiceTier: tier, Speed: "standard"})
		c.compute()
		c.compareCosts = append(c.compareCosts, c.metrics.CostUSD)
	}
	return nil
}

func (w *world) costsEqual() error {
	costs := w.costs().compareCosts
	if len(costs) != 2 || costs[0] != costs[1] || costs[0] == 0 {
		return fmt.Errorf("costs %v", costs)
	}
	return nil
}

func (w *world) globRowOnly(modelID, glob string) error {
	c := w.costs()
	row := c.rows[0]
	row.Model = glob
	row.Output = 17
	c.rows = append(c.rows, row)
	c.modelID = modelID
	c.globRow = glob
	return nil
}

func (w *world) globRowPrices() error {
	c := w.costs()
	row, matched := c.table().Lookup(c.modelID)
	if !matched || row.Model != c.globRow {
		return fmt.Errorf("%s priced by %q (matched %v), want %q", c.modelID, row.Model, matched, c.globRow)
	}
	return nil
}

func (w *world) bootPricing() error {
	if err := w.boot(); err != nil {
		return err
	}
	routes.Guard(routes.Admin, func(e *core.RequestEvent) error {
		e.Set(routes.ActorKey, "acceptance")
		return nil
	})
	c := w.costs()
	for _, row := range c.rows {
		record, err := w.app.FindFirstRecordByFilter("model_prices", "model = {:m}", dbx.Params{"m": row.Model})
		if err != nil {
			return err
		}
		for field, value := range map[string]any{
			"input": row.Input, "output": row.Output, "cache_write_5m": row.CacheWrite5m, "cache_write_1h": row.CacheWrite1h,
			"cache_read": row.CacheRead, "fast_multiplier": row.FastMultiplier, "context_window": row.ContextWindow,
		} {
			record.Set(field, value)
		}
		if err := w.app.Save(record); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) submitStoredTrajectory(trajectory *model.Trajectory) error {
	c := w.costs()
	return w.withT(func(t *testingT) {
		assignment := apptest.NewAssignment(t, w.app, pricedTaskID)
		encoded, err := transcript.Encode(trajectory)
		if err != nil {
			t.Fatal(err)
		}
		file, err := filesystem.NewFileFromBytes(encoded, "trajectory.json.gz")
		if err != nil {
			t.Fatal(err)
		}
		apptest.Save(t, w.app, "submissions", map[string]any{
			"assignment_task": assignment.AssignmentTask.Id,
			"diff_stats":      model.DiffStats{Added: 30, Removed: 5},
			"trajectory":      file,
		})
		c.assignmentTask = assignment.AssignmentTask.Id
	})
}

func (w *world) storedMetrics() (model.TaskMetrics, error) {
	var metrics model.TaskMetrics
	result, err := w.app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": w.costs().assignmentTask})
	if err != nil {
		return metrics, err
	}
	return metrics, result.UnmarshalJSONField("metrics", &metrics)
}

func (w *world) storedUsageOnModel(modelID string) error {
	if err := w.bootPricing(); err != nil {
		return err
	}
	c := w.costs()
	c.modelID = modelID
	c.usage = model.Usage{Input: 1000, CacheRead: 20000, Output: 3000, Speed: "standard"}
	trajectory := c.newTrajectory()
	addAgent(trajectory, model.Agent{ID: "a1", Provider: "claude", Harness: "claude-code", Cwd: "<task>", Models: []string{modelID}})
	c.addEvent(trajectory, 0, model.Event{Agent: "a1", Kind: model.EventUser, Text: "go"})
	c.spend(trajectory, time.Minute, "a1", modelID, c.usage)
	if err := w.submitStoredTrajectory(trajectory); err != nil {
		return err
	}
	_, err := cost.RecomputeAssignment(context.Background(), w.app, c.assignmentTask)
	return err
}

func (w *world) pricedWithDefault() error {
	metrics, err := w.storedMetrics()
	if err != nil {
		return err
	}
	c := w.costs()
	table, err := cost.LoadTable(w.app)
	if err != nil {
		return err
	}
	fallback, matched := table.Lookup(c.modelID)
	if matched || fallback.Model != cost.DefaultModel {
		return fmt.Errorf("%s resolved to %q", c.modelID, fallback.Model)
	}
	want := cost.UsageCost(fallback, c.usage)
	if !slices.Contains(metrics.UnpricedModels, c.modelID) || !roughlyEqual(metrics.CostUSD, want, 1e-9) {
		return fmt.Errorf("metrics cost %v unpriced %v, want %v flagged", metrics.CostUSD, metrics.UnpricedModels, want)
	}
	return nil
}

func (w *world) adminAddsPriceAndRegrades(modelID string) error {
	body := fmt.Sprintf(`{"model":%q,"provider":"acme","input":1,"output":5,"cache_read":0.1,"context_window":100000,"source_ref":"organizer"}`, modelID)
	if rec := w.app.Do(http.MethodPost, cost.PricesPath, body, nil); rec.Code != http.StatusCreated {
		return fmt.Errorf("create price: %d %s", rec.Code, rec.Body.String())
	}
	rec := w.app.Do(http.MethodPost, cost.RecomputePath, fmt.Sprintf(`{"model":%q}`, modelID), nil)
	var queued struct{ Affected, Queued int }
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &queued) != nil || queued.Queued != 1 {
		return fmt.Errorf("recompute: %d %s", rec.Code, rec.Body.String())
	}
	return w.runQueuedMetricsJobs()
}

func (w *world) runQueuedMetricsJobs() error {
	queued, err := w.app.FindRecordsByFilter("jobs", "kind = {:kind} && status = 'queued'", "", 0, 0, dbx.Params{"kind": string(model.JobMetrics)})
	if err != nil {
		return err
	}
	for _, job := range queued {
		if err := jobs.Dispatch(context.Background(), w.app, job); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) flagCleared() error {
	metrics, err := w.storedMetrics()
	if err != nil {
		return err
	}
	c := w.costs()
	want := (float64(c.usage.Input)*1 + float64(c.usage.CacheRead)*0.1 + float64(c.usage.Output)*5) / 1e6
	if len(metrics.UnpricedModels) != 0 || !roughlyEqual(metrics.CostUSD, want, 1e-9) {
		return fmt.Errorf("after recompute cost %v unpriced %v, want %v", metrics.CostUSD, metrics.UnpricedModels, want)
	}
	return nil
}

func (w *world) adminEditedOutputPrice(modelID string) error {
	if err := w.bootPricing(); err != nil {
		return err
	}
	record, err := w.app.FindFirstRecordByFilter("model_prices", "model = {:m}", dbx.Params{"m": modelID})
	if err != nil {
		return err
	}
	c := w.costs()
	c.editedModel, c.editedOutput = modelID, record.GetFloat("output")+4.5
	w.response = w.app.Do(http.MethodPatch, "/api/am/admin/prices/"+record.Id, fmt.Sprintf(`{"output":%v}`, c.editedOutput), nil)
	if w.response.Code != http.StatusOK {
		return fmt.Errorf("edit price: %d %s", w.response.Code, w.response.Body.String())
	}
	return nil
}

func (w *world) priceRecord(modelID string) (*core.Record, error) {
	return w.app.FindFirstRecordByFilter("model_prices", "model = {:m}", dbx.Params{"m": modelID})
}

func (w *world) releaseMigratesSnapshot() error {
	c := w.costs()
	c.tamperedModel = "claude-opus-5-5"
	record, err := w.priceRecord(c.tamperedModel)
	if err != nil {
		return err
	}
	c.tamperedInput = record.GetFloat("input")
	record.Set("input", c.tamperedInput+100)
	if err := w.app.Save(record); err != nil {
		return err
	}
	return cost.SeedPrices(w.app)
}

func (w *world) adminValueKept() error {
	c := w.costs()
	edited, err := w.priceRecord(c.editedModel)
	if err != nil {
		return err
	}
	if edited.GetFloat("output") != c.editedOutput || edited.GetString("origin") != string(model.PriceAdmin) {
		return fmt.Errorf("admin row output %v origin %s, want %v admin", edited.GetFloat("output"), edited.GetString("origin"), c.editedOutput)
	}
	seed, err := w.priceRecord(c.tamperedModel)
	if err != nil {
		return err
	}
	if seed.GetFloat("input") != c.tamperedInput || seed.GetString("origin") != string(model.PriceSeed) {
		return fmt.Errorf("seed row input %v, want snapshot value %v", seed.GetFloat("input"), c.tamperedInput)
	}
	return nil
}

var httpClientCalls = []string{"Get", "Post", "PostForm", "Head", "NewRequest", "NewRequestWithContext", "Client", "DefaultClient", "DefaultTransport", "Transport"}

func (w *world) noRuntimePriceFetch() error {
	dir := filepath.Join(packtest.RepoRoot(), "internal", "cost")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	files := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(files, filepath.Join(dir, name), nil, 0)
		if err != nil {
			return err
		}
		var found error
		ast.Inspect(parsed, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == "http" && slices.Contains(httpClientCalls, selector.Sel.Name) {
				found = fmt.Errorf("%s uses http.%s", name, selector.Sel.Name)
			}
			return found == nil
		})
		if found != nil {
			return found
		}
	}
	snapshot, err := cost.Snapshot()
	if err != nil {
		return err
	}
	stored, err := cost.StoredPrices(w.app)
	if err != nil {
		return err
	}
	if len(stored) != len(snapshot.Rows) {
		return fmt.Errorf("stored %d price rows, vendored snapshot has %d", len(stored), len(snapshot.Rows))
	}
	return nil
}

func (w *world) codexResponse(input, cached int64) error {
	c := w.costs()
	path := filepath.Join(w.root, "codex-cost.jsonl")
	start := tt.At("14:00")
	if err := tt.NewCodex("codex-cost").Meta(start, "/work", "codex_cli_rs", "").TurnContext(start, "/work", "gpt-6.2-sol", "medium").
		UsageRecord(start, "gpt-6.2-sol", tt.CodexTokens(input, cached, 0, 0)).Write(path); err != nil {
		return err
	}
	session, err := transcript.ParseFile(path)
	if err != nil {
		return err
	}
	c.codexUsage = model.Usage{}
	for _, event := range session.Events {
		if event.Usage != nil {
			c.codexUsage.Input += event.Usage.Input
			c.codexUsage.CacheRead += event.Usage.CacheRead
		}
	}
	return nil
}

func (w *world) pricedAsInputAndCacheRead(input, cacheRead int64) error {
	c := w.costs()
	if c.codexUsage.Input != input || c.codexUsage.CacheRead != cacheRead {
		return fmt.Errorf("codex usage %+v, want input %d cache_read %d", c.codexUsage, input, cacheRead)
	}
	table := cost.EmbeddedTable()
	row, _ := table.Lookup("gpt-6.2-sol")
	got, _ := table.EventCost("gpt-6.2-sol", c.codexUsage)
	want := (float64(input)*row.Input + float64(cacheRead)*row.CacheRead) / 1e6
	if !roughlyEqual(got, want, 1e-12) {
		return fmt.Errorf("codex cost %v, want %v", got, want)
	}
	return nil
}

func (w *world) singleAgentTrajectory(agent model.Agent) *model.Trajectory {
	c := w.costs()
	c.trajectory = c.newTrajectory()
	if agent.ID == "" {
		agent = model.Agent{ID: "a1", Provider: "claude", Harness: "claude-code", Cwd: "<task>"}
	}
	addAgent(c.trajectory, agent)
	return c.trajectory
}

func (w *world) largestRequest(input, cacheWrite, cacheRead int64) error {
	c := w.costs()
	trajectory := w.singleAgentTrajectory(model.Agent{})
	c.spend(trajectory, 0, "a1", c.modelID, model.Usage{Input: 10, CacheWrite5m: 500, CacheRead: 1000, Output: 20})
	c.spend(trajectory, time.Minute, "a1", c.modelID, model.Usage{Input: input, CacheWrite5m: cacheWrite, CacheRead: cacheRead, Output: 50})
	c.compute()
	return nil
}

func (w *world) peakContextIs(peak int64, ratio float64) error {
	agent := w.costs().metrics.Agents[0]
	if agent.PeakContext != peak || math.Round(agent.PeakRatio*100)/100 != ratio {
		return fmt.Errorf("peak_context %d ratio %.4f, want %d %.2f", agent.PeakContext, agent.PeakRatio, peak, ratio)
	}
	return nil
}

func (w *world) compactionsAndCache(compactions int, cacheReadK, freshK int64) error {
	c := w.costs()
	trajectory := w.singleAgentTrajectory(model.Agent{})
	for i := range compactions {
		c.addEvent(trajectory, time.Duration(i)*time.Minute, model.Event{Agent: "a1", Kind: model.EventCompaction})
	}
	input := freshK * 1000 * 2 / 5
	c.spend(trajectory, 10*time.Minute, "a1", c.modelID, model.Usage{Input: input, CacheWrite5m: freshK*1000 - input, CacheRead: cacheReadK * 1000, Output: 100})
	c.compute()
	return nil
}

func (w *world) compactionsAndCacheHitAre(compactions int, hit float64) error {
	agent := w.costs().metrics.Agents[0]
	if agent.Compactions != compactions || !roughlyEqual(agent.CacheHit, hit, 1e-9) {
		return fmt.Errorf("compactions %d cache_hit %v, want %d %v", agent.Compactions, agent.CacheHit, compactions, hit)
	}
	return nil
}

func (w *world) parallelAgents() error {
	c := w.costs()
	c.trajectory = c.newTrajectory()
	addAgent(c.trajectory, model.Agent{ID: "a1", Provider: "claude", Harness: "claude-code", Cwd: "<task>"})
	addAgent(c.trajectory, model.Agent{ID: "a2", Provider: "codex", Harness: "codex", Cwd: "<task>/../wt-2"})
	for i := range 4 {
		c.spend(c.trajectory, time.Duration(i)*time.Minute, fmt.Sprintf("a%d", i%2+1), c.modelID, model.Usage{Output: 100})
	}
	c.lines = 80
	c.compute()
	return nil
}

func (w *world) findSignal(name string) (model.Signal, bool) {
	for _, signal := range w.costs().metrics.Signals {
		if signal.Kind == name || signal.Detail == name {
			return signal, true
		}
	}
	return model.Signal{}, false
}

func (w *world) findingRecorded(name string) error {
	if _, ok := w.findSignal(name); !ok {
		return fmt.Errorf("finding %q not in %+v", name, w.costs().metrics.Signals)
	}
	return nil
}

func (w *world) retryLoop(command string, times int) error {
	c := w.costs()
	trajectory := w.singleAgentTrajectory(model.Agent{})
	input, err := json.Marshal(map[string]any{"command": command})
	if err != nil {
		return err
	}
	failed := true
	for i := range times {
		turn := i + 4
		callID := fmt.Sprintf("bash-%d", i)
		c.addEvent(trajectory, time.Duration(i)*time.Minute, model.Event{Agent: "a1", Turn: turn, Kind: model.EventUser, Text: "try again"})
		c.addEvent(trajectory, time.Duration(i)*time.Minute, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolCall, Tool: "Bash", CallID: callID, Input: input})
		c.addEvent(trajectory, time.Duration(i)*time.Minute, model.Event{Agent: "a1", Turn: turn, Kind: model.EventToolResult, CallID: callID, IsError: &failed, Text: "FAIL"})
	}
	c.lines = 80
	c.compute()
	return nil
}

func (w *world) findingCitesTurns(name string, turns int) error {
	signal, ok := w.findSignal(name)
	if !ok {
		return fmt.Errorf("finding %q not recorded", name)
	}
	var want []string
	for i := range turns {
		want = append(want, fmt.Sprintf("a1#%d", i+4))
	}
	if !slices.Equal(signal.Refs, want) {
		return fmt.Errorf("refs %v, want %v", signal.Refs, want)
	}
	return nil
}

func (w *world) tokensAndDiff(millions float64, lines int, medianK float64) error {
	c := w.costs()
	trajectory := w.singleAgentTrajectory(model.Agent{})
	c.spend(trajectory, 0, "a1", c.modelID, model.Usage{CacheRead: int64(millions * 1e6)})
	c.lines = lines
	c.compute()
	c.compareCosts = []float64{medianK * 1000}
	return nil
}

func (w *world) tokensPerLineFlagged(want float64) error {
	c := w.costs()
	if c.metrics.TokensPerLine != want {
		return fmt.Errorf("tokens_per_line %v, want %v", c.metrics.TokensPerLine, want)
	}
	if !cost.FlagTokensPerLine(&c.metrics, c.compareCosts[0]) {
		return fmt.Errorf("not flagged against median %v", c.compareCosts[0])
	}
	_, ok := w.findSignal(cost.SignalTokensPerLine)
	if !ok {
		return fmt.Errorf("tokens_per_line finding missing")
	}
	return nil
}

func (w *world) codexEffortDiff(effort string, lines int) error {
	c := w.costs()
	trajectory := w.singleAgentTrajectory(model.Agent{ID: "a1", Provider: "codex", Harness: "codex", Cwd: "<task>", Effort: effort})
	c.spend(trajectory, 0, "a1", "gpt-6.2-sol", model.Usage{Output: 100})
	c.lines = lines
	c.compute()
	return nil
}

func (w *world) cursorWithoutTokens() error {
	c := w.costs()
	c.trajectory = c.newTrajectory()
	addAgent(c.trajectory, model.Agent{ID: "a1", Provider: "claude", Harness: "claude-code", Cwd: "<task>"})
	addAgent(c.trajectory, model.Agent{ID: "a2", Provider: "cursor", Harness: "cursor", Cwd: "<task>", Unpriced: true})
	c.spend(c.trajectory, 0, "a1", c.modelID, model.Usage{Output: 1000})
	c.addEvent(c.trajectory, time.Minute, model.Event{Agent: "a2", Kind: model.EventAssistant, Text: "implemented"})
	c.compute()
	return nil
}

func (w *world) cursorExcluded(note string) error {
	c := w.costs()
	cursor := c.metrics.Agents[1]
	claudeCost := c.metrics.Agents[0].CostUSD
	if !cursor.Unpriced || cursor.CostUSD != 0 || c.metrics.CostUSD != claudeCost || !c.metrics.CostIncomplete || c.metrics.CostNote != note {
		return fmt.Errorf("metrics %+v", c.metrics)
	}
	return nil
}

func (w *world) originAdminAndRecompute() error {
	c := w.costs()
	record, err := w.priceRecord(c.editedModel)
	if err != nil {
		return err
	}
	if record.GetString("origin") != string(model.PriceAdmin) {
		return fmt.Errorf("origin %q", record.GetString("origin"))
	}
	var changed struct {
		Recompute string `json:"recompute"`
	}
	if err := json.Unmarshal(w.response.Body.Bytes(), &changed); err != nil || changed.Recompute != cost.RecomputePath {
		return fmt.Errorf("price change response %s", w.response.Body.String())
	}
	trajectory := c.newTrajectory()
	addAgent(trajectory, model.Agent{ID: "a1", Provider: "claude", Harness: "claude-code", Cwd: "<task>"})
	c.spend(trajectory, 0, "a1", c.editedModel, model.Usage{Output: 1_000_000})
	if err := w.submitStoredTrajectory(trajectory); err != nil {
		return err
	}
	if _, err := cost.RecomputeAssignment(context.Background(), w.app, c.assignmentTask); err != nil {
		return err
	}
	rec := w.app.Do(http.MethodPost, cost.RecomputePath, fmt.Sprintf(`{"price_id":%q}`, record.Id), nil)
	if rec.Code != http.StatusAccepted {
		return fmt.Errorf("recompute: %d %s", rec.Code, rec.Body.String())
	}
	if err := w.runQueuedMetricsJobs(); err != nil {
		return err
	}
	metrics, err := w.storedMetrics()
	if err != nil {
		return err
	}
	if !roughlyEqual(metrics.CostUSD, c.editedOutput, 1e-9) {
		return fmt.Errorf("recomputed cost %v, want %v", metrics.CostUSD, c.editedOutput)
	}
	return nil
}
