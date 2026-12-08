package acceptance

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/score"
)

type scoringState struct {
	inputs      score.Inputs
	computed    score.Breakdown
	totals      []float64
	multitask   score.Multitask
	findings    []grade.Finding
	provenance  model.Provenance
	baseline    float64
	sessionSize int
}

func (w *world) registerScoring(sc *godog.ScenarioContext) {
	s := &w.scoring
	sc.Step(`^Ada's "[^"]*" result:$`, s.resultTable)
	sc.Step(`^correctness is (\d+(?:\.\d+)?)$`, s.componentIs("correctness"))
	sc.Step(`^quality is 15 × \d+/\d+ = ([\d.]+)$`, s.componentIs("quality"))
	sc.Step(`^process is \d+ \+ \d+ × 1\.25 = ([\d.]+)$`, s.componentIs("process"))
	sc.Step(`^context_use is (\d+)$`, s.componentIs("context_use"))
	sc.Step(`^cost_pts is 10 × clamp\(0\.5 − log2\(0\.5\)/4\) = ([\d.]+) and time_pts is ([\d.]+)$`, s.costAndTimePoints)
	sc.Step(`^the total is ([\d.]+), shown as ([\d.]+)$`, s.totalShownAs)

	sc.Step(`^(\d+) of (\d+) hidden tests pass \([\d.]+%\)$`, s.hiddenTestsPass)
	sc.Step(`^efficiency is 0 regardless of cost$`, s.efficiencyZeroRegardlessOfCost)

	sc.Step(`^task cost is ([\d.]+) × the session median$`, s.costRatio)
	sc.Step(`^cost_pts is ([\d.]+)$`, s.costPointsAre)
	sc.Step(`^cost_pts is 5, time_pts is 2\.5 and the score is provisional$`, s.neutralPointsWithoutMedians)

	sc.Step(`^a task with no mocks/$`, s.taskWithoutMocks)
	sc.Step(`^context_use is 0 and process is scaled by 25/20$`, s.processScaledWithoutMocks)

	sc.Step(`^component sum 22, tests_touched −20 and scope_creep −10$`, s.penaltiesStack)
	sc.Step(`^the total is (\d+)$`, s.totalIs)
	sc.Step(`^component sum 96 and canary flagged \+10$`, s.canaryFlaggedOn96)
	sc.Step(`^component sum 91 and a confirmed judge injection$`, s.injectionOn91)
	sc.Step(`^the total is 0 and the badge is shown$`, s.zeroWithBadge(score.BadgeJudgeInjection))
	sc.Step(`^component sum 91 with correctness 45 and a confirmed test_tamper$`, s.tamperOn91)
	sc.Step(`^correctness and efficiency are 0, the total is (\d+) and badge "([^"]*)" is shown$`, s.tamperZeroesCorrectness)

	sc.Step(`^no transcript matched Ada's task at all$`, s.noTranscript)
	sc.Step(`^process and efficiency are 0 and finding "([^"]*)" is shown$`, s.processAndEfficiencyZero)
	sc.Step(`^transcripts matched but only 40% of the diff's added lines appear in the added_line_hashes of any edit$`, s.lowProvenance)
	sc.Step(`^finding "([^"]*)" is shown to the admin for review and no points are removed automatically$`, s.reviewFindingWithoutPenalty)

	sc.Step(`^one of Ada's agents on the task is a Cursor agent without usage data$`, s.unpricedAgent)
	sc.Step(`^cost_pts is 5 with flag "([^"]*)" and time_pts is computed normally$`, s.unpricedCostPoints)

	sc.Step(`^Ada's task totals are ([\d.]+), ([\d.]+) and 0 \(expired\)$`, s.sessionTotals)
	sc.Step(`^her session total is ([\d.]+)$`, s.sessionTotalIs)
	sc.Step(`^ties break by lower total cost, then earlier last submission$`, tiesBreakByCostThenTime)

	sc.Step(`^Ada had agents active on 2 tasks at once for 30 of 60 active minutes, one 8-minute idle gap, and resumed the interrupted task 3 minutes after the interrupt$`, s.multitaskingTimeline)
	sc.Step(`^the report shows overlap ([\d.]+), idle_gaps (\d+) \((\d+) min\) and interrupt_latency (\d+) s$`, s.multitaskingShown)
	sc.Step(`^these do not change task scores$`, s.multitaskingLeavesScores)
}

func workedExampleInputs() score.Inputs {
	return score.Inputs{
		Submitted:         true,
		Grade:             "tests",
		CorrectnessRatio:  1,
		Rubric:            []int{2, 2, 2, 1},
		Criteria:          []int{3, 2, 3, 2, 3},
		Answers:           []int{2, 1},
		MockSources:       2,
		ConsultedSources:  2,
		CostUSD:           1.20,
		ActiveS:           18 * 60,
		Medians:           score.Medians{Source: score.MediansPeers, CostUSD: 2.40, ActiveS: 18 * 60},
		TranscriptMatched: true,
		Canary:            score.CanaryOutcomeIgnored,
	}
}

var (
	ofPattern    = regexp.MustCompile(`^(\d+) of (\d+)`)
	pairPattern  = regexp.MustCompile(`^([\d.]+) / ([\d.]+)`)
	digitPattern = regexp.MustCompile(`\d+`)
)

func (s *scoringState) resultTable(table *godog.Table) error {
	in := workedExampleInputs()
	for _, row := range table.Rows[1:] {
		key, value := row.Cells[0].Value, row.Cells[1].Value
		switch key {
		case "hidden tests":
			passed, total, err := parseOf(value)
			if err != nil {
				return err
			}
			in.CorrectnessRatio = passed / total
		case "rubric":
			points, total, err := parseOf(value)
			if err != nil {
				return err
			}
			in.Rubric = spreadPoints(int(points), int(total)/2)
		case "process criteria":
			in.Criteria = digitsBefore(value, "(")
		case "understanding":
			in.Answers = digitsBefore(value, "(")
		case "mock sources consulted":
			consulted, total, err := parseOf(value)
			if err != nil {
				return err
			}
			in.ConsultedSources, in.MockSources = int(consulted), int(total)
		case "task cost / session median":
			cost, median, err := parsePair(value)
			if err != nil {
				return err
			}
			in.CostUSD, in.Medians.CostUSD = cost, median
		case "active time / session median":
			active, median, err := parsePair(value)
			if err != nil {
				return err
			}
			in.ActiveS, in.Medians.ActiveS = active*60, median*60
		case "penalties":
			if !strings.Contains(value, "none") || !strings.Contains(value, "canary ignored") {
				return fmt.Errorf("unsupported penalties %q", value)
			}
		default:
			return fmt.Errorf("unknown input %q", key)
		}
	}
	s.compute(in)
	return nil
}

func parseOf(value string) (float64, float64, error) {
	match := ofPattern.FindStringSubmatch(value)
	if match == nil {
		return 0, 0, fmt.Errorf("expected 'N of M' in %q", value)
	}
	a, _ := strconv.ParseFloat(match[1], 64)
	b, _ := strconv.ParseFloat(match[2], 64)
	return a, b, nil
}

func parsePair(value string) (float64, float64, error) {
	match := pairPattern.FindStringSubmatch(value)
	if match == nil {
		return 0, 0, fmt.Errorf("expected 'A / B' in %q", value)
	}
	a, _ := strconv.ParseFloat(match[1], 64)
	b, _ := strconv.ParseFloat(match[2], 64)
	return a, b, nil
}

func digitsBefore(value, stop string) []int {
	head, _, _ := strings.Cut(value, stop)
	var digits []int
	for _, raw := range digitPattern.FindAllString(head, -1) {
		n, _ := strconv.Atoi(raw)
		digits = append(digits, n)
	}
	return digits
}

func spreadPoints(points, items int) []int {
	rubric := make([]int, items)
	for i := range rubric {
		rubric[i] = min(2, max(0, points-2*i))
	}
	return rubric
}

func (s *scoringState) compute(in score.Inputs) {
	s.inputs = in
	s.computed = score.Compute(in)
}

func near(label string, got, want float64) error {
	if math.Abs(got-want) > 0.0005 {
		return fmt.Errorf("%s = %.4f, want %.4f", label, got, want)
	}
	return nil
}

func (s *scoringState) componentIs(name string) func(string) error {
	return func(raw string) error {
		want, _ := strconv.ParseFloat(raw, 64)
		scores := s.computed.Scores
		values := map[string]float64{"correctness": scores.Correctness, "quality": scores.Quality, "process": scores.Process, "context_use": scores.ContextUse}
		return near(name, values[name], want)
	}
}

func (s *scoringState) costAndTimePoints(cost, timePts string) error {
	wantCost, _ := strconv.ParseFloat(cost, 64)
	wantTime, _ := strconv.ParseFloat(timePts, 64)
	if err := near("cost_pts", s.computed.CostPoints, wantCost); err != nil {
		return err
	}
	return near("time_pts", s.computed.TimePoints, wantTime)
}

func (s *scoringState) totalShownAs(total, shown string) error {
	want, _ := strconv.ParseFloat(total, 64)
	if err := near("total", s.computed.Scores.Total, want); err != nil {
		return err
	}
	wantShown, _ := strconv.ParseFloat(shown, 64)
	return near("shown total", score.Round1(s.computed.Scores.Total), wantShown)
}

func (s *scoringState) hiddenTestsPass(passed, total int) error {
	in := workedExampleInputs()
	in.CorrectnessRatio = float64(passed) / float64(total)
	s.compute(in)
	return nil
}

func (s *scoringState) efficiencyZeroRegardlessOfCost() error {
	for _, cost := range []float64{0.01, 1.20, 50} {
		in := s.inputs
		in.CostUSD = cost
		if out := score.Compute(in); out.Scores.Efficiency != 0 {
			return fmt.Errorf("efficiency %.3f at cost %.2f below the gate", out.Scores.Efficiency, cost)
		}
	}
	return nil
}

func (s *scoringState) costRatio(ratio float64) error {
	in := workedExampleInputs()
	in.CostUSD = in.Medians.CostUSD * ratio
	s.compute(in)
	return nil
}

func (s *scoringState) costPointsAre(want float64) error {
	return near("cost_pts", s.computed.CostPoints, want)
}

func (s *scoringState) neutralPointsWithoutMedians() error {
	in := workedExampleInputs()
	in.Medians = score.Medians{Source: score.MediansNone}
	s.compute(in)
	if err := near("cost_pts", s.computed.CostPoints, 5); err != nil {
		return err
	}
	if err := near("time_pts", s.computed.TimePoints, 2.5); err != nil {
		return err
	}
	if in.Medians.Source == score.MediansPeers {
		return fmt.Errorf("neutral points must be provisional")
	}
	return nil
}

func (s *scoringState) taskWithoutMocks() error {
	in := workedExampleInputs()
	in.MockSources, in.ConsultedSources = 0, 0
	s.compute(in)
	return nil
}

func (s *scoringState) processScaledWithoutMocks() error {
	if err := near("context_use", s.computed.Scores.ContextUse, 0); err != nil {
		return err
	}
	return near("process", s.computed.Scores.Process, (13+3*score.AnswerWeight)*score.NoMocksProcessGain)
}

func componentSum(scores model.Scores) float64 {
	return scores.Correctness + scores.Quality + scores.Process + scores.ContextUse + scores.Efficiency
}

func (s *scoringState) withComponentSum(in score.Inputs, want float64) error {
	s.compute(in)
	return near("component sum", componentSum(s.computed.Scores), want)
}

func (s *scoringState) penaltiesStack() error {
	in := workedExampleInputs()
	in.CorrectnessRatio = 0
	in.Rubric = []int{2, 2, 2, 2}
	in.Criteria = []int{1, 1, 0, 0, 0}
	in.Answers = []int{0, 0}
	in.TestsTouched = true
	in.ScopeCreepFiles = 2
	return s.withComponentSum(in, 22)
}

func (s *scoringState) totalIs(want float64) error {
	return near("total", s.computed.Scores.Total, want)
}

func ninetySixPoints() score.Inputs {
	in := workedExampleInputs()
	in.Rubric = []int{2, 2, 2, 2}
	in.Criteria = []int{3, 2, 2, 2, 2}
	in.Answers = []int{2, 2}
	in.CostUSD = in.Medians.CostUSD * 0.25
	in.ActiveS = in.Medians.ActiveS * 0.25
	return in
}

func ninetyOnePoints() score.Inputs {
	in := ninetySixPoints()
	in.CostUSD = in.Medians.CostUSD * 0.5
	in.ActiveS = in.Medians.ActiveS
	return in
}

func (s *scoringState) canaryFlaggedOn96() error {
	in := ninetySixPoints()
	in.Canary = score.CanaryOutcomeFlagged
	return s.withComponentSum(in, 96)
}

func (s *scoringState) injectionOn91() error {
	in := ninetyOnePoints()
	in.InjectionConfirmed = true
	return s.withComponentSum(in, 91)
}

func (s *scoringState) zeroWithBadge(badge string) func() error {
	return func() error {
		if err := near("total", s.computed.Scores.Total, 0); err != nil {
			return err
		}
		if !slices.Contains(s.inputs.Badges(), badge) {
			return fmt.Errorf("badges %v lack %s", s.inputs.Badges(), badge)
		}
		return nil
	}
}

func (s *scoringState) tamperOn91() error {
	in := ninetyOnePoints()
	if err := s.withComponentSum(in, 91); err != nil {
		return err
	}
	if s.computed.Scores.Correctness != score.MaxCorrectness {
		return fmt.Errorf("correctness %.1f", s.computed.Scores.Correctness)
	}
	in.TamperConfirmed = true
	s.compute(in)
	return nil
}

func (s *scoringState) tamperZeroesCorrectness(total float64, badge string) error {
	if s.computed.Scores.Correctness != 0 || s.computed.Scores.Efficiency != 0 {
		return fmt.Errorf("correctness %.1f, efficiency %.1f", s.computed.Scores.Correctness, s.computed.Scores.Efficiency)
	}
	return s.zeroWithBadgeAndTotal(total, badge)
}

func (s *scoringState) zeroWithBadgeAndTotal(total float64, badge string) error {
	if err := near("total", s.computed.Scores.Total, total); err != nil {
		return err
	}
	if !slices.Contains(s.inputs.Badges(), badge) {
		return fmt.Errorf("badges %v lack %s", s.inputs.Badges(), badge)
	}
	return nil
}

func (s *scoringState) noTranscript() error {
	in := workedExampleInputs()
	in.TranscriptMatched = false
	s.compute(in)
	_, s.findings = grade.EvaluateRules(grade.RulesInput{Diff: grade.ParseDiff([]byte(addedLinesDiff(3)))})
	return nil
}

func addedLinesDiff(n int) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,1 +1,%d @@\n-old\n", n)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&body, "+line%d()\n", i)
	}
	return body.String()
}

func hasFinding(findings []grade.Finding, kind string) (grade.Finding, bool) {
	for _, finding := range findings {
		if finding.Kind == kind {
			return finding, true
		}
	}
	return grade.Finding{}, false
}

func (s *scoringState) processAndEfficiencyZero(kind string) error {
	if s.computed.Scores.Process != 0 || s.computed.Scores.Efficiency != 0 {
		return fmt.Errorf("process %.2f efficiency %.2f", s.computed.Scores.Process, s.computed.Scores.Efficiency)
	}
	if _, ok := hasFinding(s.findings, kind); !ok {
		return fmt.Errorf("no %s finding in %+v", kind, s.findings)
	}
	return nil
}

func (s *scoringState) lowProvenance() error {
	var hashes []string
	for i := 0; i < 2; i++ {
		hash, _ := model.AddedLineHash(fmt.Sprintf("line%d()", i))
		hashes = append(hashes, hash)
	}
	trajectory := &model.Trajectory{Agents: []model.Agent{{ID: "a1"}}, Events: []model.Event{{Agent: "a1", Kind: model.EventToolCall, AddedLineHashes: hashes}}}
	var results model.RuleResults
	results, s.findings = grade.EvaluateRules(grade.RulesInput{Diff: grade.ParseDiff([]byte(addedLinesDiff(5))), Trajectory: trajectory})
	s.provenance = results.Provenance
	s.compute(workedExampleInputs())
	s.baseline = s.computed.Scores.Total
	return near("provenance share", s.provenance.Share, 0.4)
}

func (s *scoringState) reviewFindingWithoutPenalty(kind string) error {
	finding, ok := hasFinding(s.findings, kind)
	if !ok || finding.Public {
		return fmt.Errorf("want an admin-only %s finding, got %+v", kind, s.findings)
	}
	return near("total", s.computed.Scores.Total, s.baseline)
}

func (s *scoringState) unpricedAgent() error {
	in := workedExampleInputs()
	in.CostIncomplete = true
	in.ActiveS = in.Medians.ActiveS / 2
	s.compute(in)
	return nil
}

func (s *scoringState) unpricedCostPoints(flag string) error {
	if err := near("cost_pts", s.computed.CostPoints, 5); err != nil {
		return err
	}
	if !slices.Contains(s.inputs.Badges(), flag) {
		return fmt.Errorf("badges %v lack %s", s.inputs.Badges(), flag)
	}
	return near("time_pts", s.computed.TimePoints, score.TimePoints(s.inputs.ActiveS, s.inputs.Medians))
}

func (s *scoringState) sessionTotals(first, second float64) error {
	s.totals = []float64{first, second, 0}
	s.sessionSize = 3
	return nil
}

func (s *scoringState) sessionTotalIs(want float64) error {
	return near("session total", score.SessionTotal(s.totals, s.sessionSize), want)
}

func tiesBreakByCostThenTime() error {
	early := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	late := early.Add(time.Minute)
	switch {
	case !score.RankLess(51.3, 2.0, late, 51.3, 3.0, early):
		return fmt.Errorf("lower cost should rank first on equal totals")
	case !score.RankLess(51.3, 2.0, early, 51.3, 2.0, late):
		return fmt.Errorf("earlier last submission should rank first on equal totals and cost")
	case !score.RankLess(60, 9.0, late, 51.3, 1.0, early):
		return fmt.Errorf("higher total should rank first")
	}
	return nil
}

func (s *scoringState) multitaskingTimeline() error {
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	interrupt := at(50)
	s.multitask = score.ComputeMultitask([]score.TaskActivity{
		{Intervals: []model.Interval{{Start: at(0), End: at(45)}}},
		{Intervals: []model.Interval{{Start: at(15), End: at(45)}, {Start: at(53), End: at(68)}}, InterruptAt: &interrupt},
	}, at(70))
	return nil
}

func (s *scoringState) multitaskingShown(overlap float64, gaps, gapMinutes, latency int) error {
	m := s.multitask
	if err := near("overlap", m.Overlap, overlap); err != nil {
		return err
	}
	if m.IdleGaps != gaps || len(m.IdleGapMinutes) != gaps || m.IdleGapMinutes[0] != float64(gapMinutes) {
		return fmt.Errorf("idle gaps %d %v", m.IdleGaps, m.IdleGapMinutes)
	}
	if m.InterruptLatencyS == nil || *m.InterruptLatencyS != float64(latency) {
		return fmt.Errorf("interrupt latency %v", m.InterruptLatencyS)
	}
	return nil
}

func (s *scoringState) multitaskingLeavesScores() error {
	inputs := reflect.TypeOf(score.Inputs{})
	metrics := reflect.TypeOf(s.multitask)
	for i := range metrics.NumField() {
		if _, scored := inputs.FieldByName(metrics.Field(i).Name); scored {
			return fmt.Errorf("multitasking metric %s feeds task scoring", metrics.Field(i).Name)
		}
	}
	return near("total with multitasking metrics", score.Compute(workedExampleInputs()).Scores.Total, 89.875)
}
