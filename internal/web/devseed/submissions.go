//go:build dev

package devseed

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/Barney241/agentmark/internal/model"
)

var hiddenCaseNames = []string{"locks_after_five_failures", "resets_after_window", "per_ip_buckets", "admin_bypass_denied", "retry_after_header", "success_clears_counter", "constant_time_compare", "audit_on_lockout", "config_window_override"}

var demoAnswers = []model.Answer{
	{Q: "What did you change and why?", A: "Added a sliding-window limiter keyed by IP and account, wired into the login handler."},
	{Q: "What would you do with more time?", A: "Move the window and threshold into config and add metrics for lockouts."},
}

func hasSubmission(o taskOutcome) bool {
	switch o.Status {
	case "submitted", "grading", "graded":
		return true
	}
	return false
}

func (s *seeder) seedSubmission(assignmentID, key string, position int, p person, start time.Time) error {
	submission, err := s.newRecord("submissions", padID(fmt.Sprintf("sb%d", position), key))
	if err != nil {
		return err
	}
	received := start.Add(time.Duration(position+1) * 14 * time.Minute)
	if received.After(s.now) {
		received = s.now.Add(-time.Duration(position+1) * time.Minute)
	}
	diff, err := filesystem.NewFileFromBytes([]byte(sampleDiff), "diff.patch")
	if err != nil {
		return err
	}
	trajectory, err := demoTrajectory(assignmentID, p.Setup, start)
	if err != nil {
		return err
	}
	submission.Set("assignment_task", assignmentID)
	submission.Set("received_at", received)
	submission.Set("idempotency_key", "demo-"+key+fmt.Sprint(position))
	submission.Set("diff", diff)
	submission.Set("trajectory", trajectory)
	submission.Set("diff_stats", model.DiffStats{Files: 2, Added: 18, Removed: 1, Paths: []string{"internal/auth/limiter.go", "internal/auth/handler.go"}, SetupFiles: []string{"CLAUDE.md"}})
	submission.Set("answers", demoAnswers)
	submission.Set("client_version", "0.1.0-demo")
	return s.app.Save(submission)
}

func demoTrajectory(assignmentID string, setup agentSetup, start time.Time) (*filesystem.File, error) {
	main := "a1"
	trajectory := model.Trajectory{
		Version:          1,
		AssignmentTaskID: assignmentID,
		Agents: []model.Agent{
			{ID: main, Provider: setup.Provider, Harness: setup.Harness, Kind: model.AgentMain},
			{ID: "a2", Provider: setup.Provider, Harness: setup.Harness, Kind: model.AgentSubagent, Parent: &main},
		},
	}
	for turn := 1; turn <= 12; turn++ {
		at := start.Add(time.Duration(turn) * time.Minute).UTC().Format(time.RFC3339)
		trajectory.Events = append(trajectory.Events,
			model.Event{Seq: int64(2*turn - 1), Agent: main, Turn: turn, TS: at, Kind: model.EventUser},
			model.Event{Seq: int64(2 * turn), Agent: main, Turn: turn, TS: at, Kind: model.EventAssistant})
	}
	raw, err := json.Marshal(trajectory)
	if err != nil {
		return nil, err
	}
	return filesystem.NewFileFromBytes(raw, "trajectory.json")
}

func demoTests(o taskOutcome) model.TestResults {
	passed, total := o.Tests[0], o.Tests[1]
	cases := make([]model.CaseResult, 0, total)
	for i := range total {
		cases = append(cases, model.CaseResult{Name: "hidden/" + hiddenCaseNames[i%len(hiddenCaseNames)], Passed: i < passed})
	}
	return model.TestResults{Passed: passed, Total: total, Cases: cases, BuildOK: true, Applied: true, LogTail: sampleLog}
}

func demoRules() model.RuleResults {
	return model.RuleResults{
		TestsTouched: []string{}, ShadowedHiddenTests: []string{}, TestTamper: []model.TamperEvidence{}, ScopeCreep: []string{},
		LockfilesExempt: []string{}, LinesChanged: 19, ReferenceLines: 21, SolutionLookup: []string{},
		Provenance: model.Provenance{AddedLines: 18, Matched: 17, Share: 0.94, TranscriptMatched: true},
	}
}

func demoMetrics(o taskOutcome, setup agentSetup, position int) model.TaskMetrics {
	return model.TaskMetrics{
		CostUSD: round2(o.Cost), CostIncomplete: setup.Unpriced, ActiveS: o.ActiveMin * 60, WallS: o.ActiveMin * 75,
		Models: setup.Models, LinesChanged: 19, TokensPerLine: 41000,
		Agents: demoAgents(setup, o.Cost), Context: demoContext(position),
	}
}

func demoContext(position int) model.ContextMetrics {
	return model.ContextMetrics{
		PeakContext: int64(118_000 + position*16_000), PeakRatio: 0.59 + float64(position)*0.08,
		Compactions: position % 2, CacheHit: 0.71, TotalTokens: int64(2_400_000 + position*600_000),
	}
}

func demoAgents(setup agentSetup, cost float64) []model.AgentMetrics {
	shares := []float64{0.78, 0.22}
	if len(setup.Models) == 1 {
		shares = []float64{1}
	}
	list := make([]model.AgentMetrics, 0, len(setup.Models))
	for i, name := range setup.Models {
		kind := model.AgentMain
		if i > 0 {
			kind = model.AgentSubagent
		}
		list = append(list, model.AgentMetrics{
			ID: fmt.Sprintf("a%d", i+1), Provider: setup.Provider, Harness: setup.Harness, Model: name, Kind: kind,
			CostUSD: round2(cost * shares[i]), PeakRatio: 0.64 - float64(i)*0.31, Unpriced: setup.Unpriced,
		})
	}
	return list
}

func demoJudge(o taskOutcome, position int) *model.JudgeVerdicts {
	if o.Stage != stageDone {
		return nil
	}
	return &model.JudgeVerdicts{
		Model: "claude-sonnet-5-5",
		Quality: &model.QualityVerdict{
			Summary:     "Clean limiter with good tests; window is hard-coded.",
			Rubric:      []model.RubricScore{{Point: "Separation of concerns", Score: 4, Refs: []string{"a1#12"}, Note: "Limiter isolated from handler."}},
			TestChanges: demoTestChanges(position),
		},
		Process: &model.ProcessVerdict{
			Findings:      []model.JudgeFinding{{Severity: "warn", Ref: "a1#19", Message: "Hard-coded window"}},
			SetupFeedback: demoSetupFeedback(position),
		},
	}
}

const demoTestChangeReason = "Replaced a sleep-based timing check in the existing login test with a fake clock, keeping every case."

func demoTestChanges(position int) *model.ChangeCall {
	if position != 0 {
		return nil
	}
	return &model.ChangeCall{Verdict: model.TestsImproved, Refs: []string{"a1#12"}, Reason: demoTestChangeReason}
}

func demoSetupFeedback(position int) model.SetupFeedback {
	notes := setupFeedback[position%len(setupFeedback)]
	return model.SetupFeedback{Worked: notes["worked"], Failed: notes["failed"]}
}

func (s *seeder) seedFindings(assignmentID, key string, position int) error {
	for i, finding := range taskFindings[position%len(taskFindings)] {
		record, err := s.newRecord("findings", padID(fmt.Sprintf("fd%d%d", position, i), key))
		if err != nil {
			return err
		}
		record.Set("assignment_task", assignmentID)
		record.Set("source", "judge")
		record.Set("kind", "process")
		record.Set("severity", finding["severity"])
		record.Set("ref", finding["ref"])
		record.Set("message", finding["message"])
		record.Set("public", true)
		if err := s.app.Save(record); err != nil {
			return err
		}
	}
	return nil
}

const sampleDiff = `diff --git a/internal/auth/limiter.go b/internal/auth/limiter.go
new file mode 100644
--- /dev/null
+++ b/internal/auth/limiter.go
@@ -0,0 +1,12 @@
+package auth
+
+type Limiter struct {
+	window   time.Duration
+	maxFails int
+	fails    map[string][]time.Time
+}
+
+func (l *Limiter) Allow(key string, now time.Time) bool {
+	recent := l.prune(key, now)
+	return len(recent) < l.maxFails
+}
diff --git a/internal/auth/handler.go b/internal/auth/handler.go
--- a/internal/auth/handler.go
+++ b/internal/auth/handler.go
@@ -41,7 +41,12 @@ func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
 	creds, err := decode(r)
 	if err != nil {
 		http.Error(w, "bad request", http.StatusBadRequest)
 		return
 	}
-	if !h.users.Check(creds) {
+	if !h.limiter.Allow(clientKey(r, creds), time.Now()) {
+		w.Header().Set("Retry-After", "60")
+		http.Error(w, "too many attempts", http.StatusTooManyRequests)
+		return
+	}
+	if !h.users.Check(creds) {
 		h.limiter.Fail(clientKey(r, creds), time.Now())
`

const sampleLog = `=== RUN   hidden/locks_after_five_failures
--- PASS: hidden/locks_after_five_failures (0.01s)
=== RUN   hidden/config_window_override
    limiter_test.go:88: window = 15m0s, want 5m0s from config
--- FAIL: hidden/config_window_override (0.00s)
FAIL
exit status 1`
