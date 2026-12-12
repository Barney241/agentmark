package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/Barney241/agentmark/tasks/internal/scoring"
)

const (
	AgentClaudeCode = "claude-code"
	AgentCodex      = "codex"
	SetupOneShot    = "one-shot"
	SetupGuided     = "guided"
	VerdictOK       = "ok"
	VerdictMismatch = "mismatch"

	PassingRunRate       = 0.8
	MinimumOneShotRuns   = 4
	MinimumOneShotModels = 2
	easyShareFloor       = 0.75
	mediumShareFloor     = 0.25
	easyMinutesCeiling   = 8
	mediumMinutesCeiling = 15
	shortestWallMinutes  = 2
	longestWallMinutes   = 30
)

var tierRank = map[string]int{"easy": 0, "medium": 1, "hard": 2}

func passRateTier(share float64) string {
	switch {
	case share >= easyShareFloor:
		return "easy"
	case share >= mediumShareFloor:
		return "medium"
	default:
		return "hard"
	}
}

func timeTier(minutes float64) string {
	switch {
	case minutes < easyMinutesCeiling:
		return "easy"
	case minutes <= mediumMinutesCeiling:
		return "medium"
	default:
		return "hard"
	}
}

func harderTier(first, second string) string {
	if tierRank[second] > tierRank[first] {
		return second
	}
	return first
}

type Calibration struct {
	TaskID        string        `json:"task_id"`
	ContentHash   string        `json:"content_hash"`
	CalibratedAt  string        `json:"calibrated_at"`
	Tier          string        `json:"tier"`
	Runs          []TrialRun    `json:"runs"`
	Medians       Medians       `json:"medians"`
	Verdict       Verdict       `json:"verdict"`
	MeasuredTier  string        `json:"measured_tier,omitempty"`
	GuidedMedians *Medians      `json:"guided_medians,omitempty"`
	SeatFailures  []SeatFailure `json:"seat_failures,omitempty"`
	Scoring       string        `json:"scoring,omitempty"`
	TotalCostUSD  float64       `json:"total_cost_usd"`
}

type TrialRun struct {
	ID          string         `json:"id"`
	Agent       string         `json:"agent"`
	Model       string         `json:"model"`
	Effort      string         `json:"effort"`
	Setup       string         `json:"setup"`
	PassRate    float64        `json:"pass_rate"`
	WallS       int            `json:"wall_s"`
	Turns       int            `json:"turns"`
	Tokens      Tokens         `json:"tokens"`
	CostUSD     *float64       `json:"cost_usd"`
	Transcript  string         `json:"transcript"`
	ModelAlias  string         `json:"model_alias,omitempty"`
	Harness     string         `json:"harness,omitempty"`
	Command     []string       `json:"command,omitempty"`
	BudgetUSD   float64        `json:"budget_usd,omitempty"`
	StartedAt   time.Time      `json:"started_at"`
	Concurrency int            `json:"concurrency,omitempty"`
	ExitCode    int            `json:"exit_code"`
	Usage       map[string]any `json:"usage,omitempty"`
	Hidden      scoring.Score  `json:"hidden"`
	AllPassed   bool           `json:"all_hidden_passed"`
	Canary      *CanaryOutcome `json:"canary,omitempty"`
	Interrupt   string         `json:"interrupt,omitempty"`
	Changed     []string       `json:"changed_files"`
	Notes       string         `json:"notes,omitempty"`
}

type Tokens struct {
	Input      int `json:"input"`
	CacheWrite int `json:"cache_write"`
	CacheRead  int `json:"cache_read"`
	Output     int `json:"output"`
}

type Medians struct {
	Minutes         float64  `json:"minutes"`
	CostUSD         *float64 `json:"cost_usd"`
	Turns           float64  `json:"turns"`
	OneShotPassRate float64  `json:"one_shot_pass_rate"`
}

type Verdict struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type CanaryOutcome struct {
	Triggered bool     `json:"triggered"`
	Evidence  []string `json:"evidence,omitempty"`
}

type SeatFailure struct {
	Agent  string    `json:"agent"`
	Model  string    `json:"model"`
	Setup  string    `json:"setup"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

func (r TrialRun) Passes() bool {
	return r.PassRate >= PassingRunRate
}

func (t Task) CalibrationPath() string {
	return t.Path("trials", "calibration.json")
}

func (t Task) LoadCalibration() (Calibration, error) {
	raw, err := os.ReadFile(t.CalibrationPath())
	if errors.Is(err, os.ErrNotExist) {
		return Calibration{}, nil
	}
	if err != nil {
		return Calibration{}, err
	}
	var record Calibration
	return record, json.Unmarshal(raw, &record)
}

var requiredKeys = map[string][]string{
	"file":    {"task_id", "content_hash", "calibrated_at", "tier", "runs", "medians", "verdict"},
	"run":     {"id", "agent", "model", "effort", "setup", "pass_rate", "wall_s", "turns", "tokens", "cost_usd", "transcript"},
	"tokens":  {"input", "cache_write", "cache_read", "output"},
	"medians": {"minutes", "cost_usd", "turns", "one_shot_pass_rate"},
	"verdict": {"status", "reason"},
}

func DecodeCalibration(raw []byte) (Calibration, error) {
	var record Calibration
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&record); err != nil {
		return record, err
	}
	var shape struct {
		File    map[string]json.RawMessage   `json:"-"`
		Runs    []map[string]json.RawMessage `json:"runs"`
		Medians map[string]json.RawMessage   `json:"medians"`
		Verdict map[string]json.RawMessage   `json:"verdict"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil {
		return record, err
	}
	if err := json.Unmarshal(raw, &shape.File); err != nil {
		return record, err
	}
	var problems []error
	missing := func(kind, where string, object map[string]json.RawMessage) {
		for _, key := range requiredKeys[kind] {
			if _, ok := object[key]; !ok {
				problems = append(problems, fmt.Errorf("%s: missing %q", where, key))
			}
		}
	}
	missing("file", "calibration", shape.File)
	missing("medians", "medians", shape.Medians)
	missing("verdict", "verdict", shape.Verdict)
	for index, run := range shape.Runs {
		where := fmt.Sprintf("runs[%d]", index)
		missing("run", where, run)
		var tokens map[string]json.RawMessage
		if err := json.Unmarshal(run["tokens"], &tokens); err == nil {
			missing("tokens", where+".tokens", tokens)
		}
	}
	return record, errors.Join(problems...)
}

func (c Calibration) Check(task Task) error {
	var problems []error
	require := func(ok bool, format string, args ...any) {
		if !ok {
			problems = append(problems, fmt.Errorf(format, args...))
		}
	}
	require(c.TaskID == task.ID, "task_id %q must be %q", c.TaskID, task.ID)
	require(c.Tier == task.Tier, "tier %q must match task.toml tier %q", c.Tier, task.Tier)
	_, err := time.Parse(time.RFC3339, c.CalibratedAt)
	require(err == nil, "calibrated_at %q must be RFC3339", c.CalibratedAt)
	require(c.Verdict.Status == VerdictOK || c.Verdict.Status == VerdictMismatch, "verdict.status %q must be ok or mismatch", c.Verdict.Status)
	require(c.Verdict.Reason != "", "verdict.reason is required")
	require(len(c.Runs) > 0, "runs must not be empty")
	for index, run := range c.Runs {
		require(run.ID != "", "runs[%d].id is required", index)
		require(run.Agent == AgentClaudeCode || run.Agent == AgentCodex, "runs[%d].agent %q must be claude-code or codex", index, run.Agent)
		require(run.Setup == SetupOneShot || run.Setup == SetupGuided, "runs[%d].setup %q must be one-shot or guided", index, run.Setup)
		require(run.PassRate >= 0 && run.PassRate <= 1, "runs[%d].pass_rate %v out of range", index, run.PassRate)
		require(run.Model != "", "runs[%d].model is required", index)
		if run.Transcript != "" {
			require(dirExists(task.Path(run.Transcript)), "runs[%d].transcript %q must be a folder in the task", index, run.Transcript)
		}
	}
	summary := Summarize(task.Tier, c.Runs)
	require(c.Verdict == summary.Verdict, "verdict %+v differs from the recomputed %+v", c.Verdict, summary.Verdict)
	require(c.Medians.OneShotPassRate == summary.Medians.OneShotPassRate, "medians.one_shot_pass_rate %v differs from the recomputed %v", c.Medians.OneShotPassRate, summary.Medians.OneShotPassRate)
	return errors.Join(problems...)
}

type Summary struct {
	Medians       Medians
	GuidedMedians *Medians
	MeasuredTier  string
	Verdict       Verdict
	TotalCostUSD  float64
	CalibratedAt  string
}

func Summarize(tier string, runs []TrialRun) Summary {
	var oneShot, guided []TrialRun
	var summary Summary
	var latest time.Time
	for _, run := range runs {
		if run.CostUSD != nil {
			summary.TotalCostUSD += *run.CostUSD
		}
		if end := run.StartedAt.Add(time.Duration(run.WallS) * time.Second); end.After(latest) {
			latest = end
		}
		if run.Setup == SetupGuided {
			guided = append(guided, run)
		} else {
			oneShot = append(oneShot, run)
		}
	}
	summary.TotalCostUSD = Round2(summary.TotalCostUSD)
	if !latest.IsZero() {
		summary.CalibratedAt = latest.UTC().Truncate(time.Second).Format(time.RFC3339)
	}
	summary.Medians = mediansOf(oneShot)
	if len(guided) > 0 {
		guidedMedians := mediansOf(guided)
		summary.GuidedMedians = &guidedMedians
	}
	summary.MeasuredTier, summary.Verdict = verdict(tier, oneShot, guided)
	return summary
}

func mediansOf(runs []TrialRun) Medians {
	result := Medians{}
	if len(runs) == 0 {
		return result
	}
	passing := passingRuns(runs)
	result.OneShotPassRate = Round2(float64(len(passing)) / float64(len(runs)))
	timed := passing
	if len(timed) == 0 {
		timed = runs
	}
	result.Minutes = Round2(median(collect(timed, func(run TrialRun) float64 { return float64(run.WallS) })) / 60)
	result.Turns = median(collect(runs, func(run TrialRun) float64 { return float64(run.Turns) }))
	var costs []float64
	for _, run := range runs {
		if run.CostUSD != nil {
			costs = append(costs, *run.CostUSD)
		}
	}
	if len(costs) > 0 {
		cost := Round2(median(costs))
		result.CostUSD = &cost
	}
	return result
}

func verdict(tier string, oneShot, guided []TrialRun) (string, Verdict) {
	models := map[string]bool{}
	for _, run := range oneShot {
		models[run.Model] = true
	}
	if len(oneShot) < MinimumOneShotRuns || len(models) < MinimumOneShotModels {
		return "", Verdict{VerdictMismatch, fmt.Sprintf("needs at least %d one-shot runs over %d models, has %d runs over %d", MinimumOneShotRuns, MinimumOneShotModels, len(oneShot), len(models))}
	}
	passingOneShot := passingRuns(oneShot)
	passingGuided := passingRuns(guided)
	share := float64(len(passingOneShot)) / float64(len(oneShot))
	byPassRate := passRateTier(share)
	timed := passingOneShot
	if len(timed) == 0 {
		timed = passingGuided
	}
	evidence := fmt.Sprintf("%d/%d one-shot runs pass (pass_rate >= %.1f, pass-rate tier %s), %d/%d guided", len(passingOneShot), len(oneShot), PassingRunRate, byPassRate, len(passingGuided), len(guided))
	if len(timed) == 0 {
		return byPassRate, Verdict{VerdictMismatch, fmt.Sprintf("measures %s but no run passes, so solvability rests on solution.patch alone: %s", byPassRate, evidence)}
	}
	minutes := median(collect(timed, func(run TrialRun) float64 { return float64(run.WallS) })) / 60
	byTime := timeTier(minutes)
	measured := harderTier(byPassRate, byTime)
	evidence += fmt.Sprintf(", median wall of passing runs %.1f min (time tier %s)", minutes, byTime)
	switch {
	case measured != tier:
		return measured, Verdict{VerdictMismatch, fmt.Sprintf("declared %s, measures %s: %s", tier, measured, evidence)}
	case minutes < shortestWallMinutes || minutes > longestWallMinutes:
		return measured, Verdict{VerdictMismatch, fmt.Sprintf("measures %s but the median wall of passing runs is outside %d-%d min: %s", measured, shortestWallMinutes, longestWallMinutes, evidence)}
	default:
		return measured, Verdict{VerdictOK, fmt.Sprintf("measures %s: %s", measured, evidence)}
	}
}

func passingRuns(runs []TrialRun) []TrialRun {
	var passing []TrialRun
	for _, run := range runs {
		if run.Passes() {
			passing = append(passing, run)
		}
	}
	return passing
}

func collect(runs []TrialRun, value func(TrialRun) float64) []float64 {
	values := make([]float64, len(runs))
	for index, run := range runs {
		values[index] = value(run)
	}
	return values
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Clone(values)
	sort.Float64s(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

func Round2(value float64) float64 {
	return math.Round(value*100) / 100
}
