package score

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/store"
	"github.com/Barney241/agentmark/internal/worker"
)

const MinPeers = 3

func init() {
	jobs.Register(model.JobScore, Job)
	worker.AfterJob(func(app core.App, _ model.JobKind, atID string) {
		if err := ProjectAssignment(app, atID); err != nil {
			logx.Warn(app, "projection failed", "assignment_task", atID, "error", err.Error())
		}
	})
}

func Job(_ context.Context, app core.App, job *core.Record) error {
	atID := job.GetString("assignment_task")
	scored, err := ScoreAssignment(app, atID)
	if err != nil {
		return err
	}
	if scored.sessionClosed() {
		return nil
	}
	peers, err := scoredPeers(app, scored.session.Id, scored.at.GetString("task"), atID)
	if err != nil {
		return err
	}
	for _, peer := range peers {
		if _, err := ScoreAssignment(app, peer); err != nil {
			return err
		}
		if err := ProjectAssignment(app, peer); err != nil {
			return err
		}
	}
	return nil
}

type assignment struct {
	at         *core.Record
	run        *core.Record
	session    *core.Record
	task       *core.Record
	result     *core.Record
	submission *core.Record
}

func (a *assignment) sessionClosed() bool {
	status := model.SessionStatus(a.session.GetString("status"))
	return status == model.SessionClosed || status == model.SessionArchived
}

func loadAssignment(app core.App, atID string) (*assignment, error) {
	a := &assignment{}
	var err error
	if a.at, err = app.FindRecordById("assignment_tasks", atID); err != nil {
		return nil, err
	}
	if a.run, err = app.FindRecordById("runs", a.at.GetString("run")); err != nil {
		return nil, err
	}
	if a.session, err = app.FindRecordById("sessions", a.run.GetString("session")); err != nil {
		return nil, err
	}
	if a.task, err = app.FindRecordById("tasks", a.at.GetString("task")); err != nil {
		return nil, err
	}
	a.result, err = optional(app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID}))
	if err != nil {
		return nil, err
	}
	a.submission, err = optional(app.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": atID}))
	return a, err
}

func optional(record *core.Record, err error) (*core.Record, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return record, err
}

type resultView struct {
	Stage    model.Stages
	Tests    *model.TestResults
	Rules    *model.RuleResults
	Metrics  *model.TaskMetrics
	Canary   *model.CanaryResult
	Judge    *model.JudgeVerdicts
	Scores   *model.Scores
	Override *model.Override
	Badges   []string
}

func viewResult(record *core.Record) resultView {
	var view resultView
	if record == nil {
		return view
	}
	_ = record.UnmarshalJSONField("stage", &view.Stage)
	decodeOptional(record, "tests", &view.Tests)
	decodeOptional(record, "rules", &view.Rules)
	decodeOptional(record, "metrics", &view.Metrics)
	decodeOptional(record, "canary", &view.Canary)
	decodeOptional(record, "judge", &view.Judge)
	decodeOptional(record, "scores", &view.Scores)
	decodeOptional(record, "override", &view.Override)
	_ = record.UnmarshalJSONField("badges", &view.Badges)
	return view
}

func decodeOptional[T any](record *core.Record, field string, target **T) {
	raw := record.GetString(field)
	if raw == "" || raw == "null" {
		return
	}
	value := new(T)
	if err := record.UnmarshalJSONField(field, value); err == nil {
		*target = value
	}
}

func (v resultView) correctnessRatio() float64 {
	if v.Tests == nil || !v.Tests.Applied || !v.Tests.BuildOK || v.Tests.TimedOut || v.Tests.Total == 0 {
		return 0
	}
	return float64(v.Tests.Passed) / float64(v.Tests.Total)
}

func (v resultView) judgeCorrectness() *float64 {
	if v.Judge == nil || v.Judge.Correctness == nil {
		return nil
	}
	value := v.Judge.Correctness.Score
	return &value
}

func (v resultView) gatePassed(gradeKind string) bool {
	return Inputs{Grade: gradeKind, CorrectnessRatio: v.correctnessRatio(), JudgeCorrectness: v.judgeCorrectness()}.GatePassed()
}

type Scored struct {
	Breakdown   Breakdown
	Badges      []string
	Provisional bool
	Submitted   bool
	at          *core.Record
	session     *core.Record
}

func (s Scored) sessionClosed() bool {
	status := model.SessionStatus(s.session.GetString("status"))
	return status == model.SessionClosed || status == model.SessionArchived
}

func ScoreAssignment(app core.App, atID string) (Scored, error) {
	a, err := loadAssignment(app, atID)
	if err != nil {
		return Scored{}, err
	}
	view := viewResult(a.result)
	if RetentionPassed(app, a.session, time.Now().UTC()) {
		return refreshFrozen(app, a, view)
	}
	in, err := gatherInputs(app, a, view)
	if err != nil {
		return Scored{}, err
	}
	if in.Submitted && view.Rules != nil && len(view.Rules.TestTamper) > 0 && view.Judge != nil && view.Judge.Quality != nil && view.Judge.Quality.TestTamper.Suspected {
		if _, err := grade.ConfirmTamperFlag(app, atID, view.Judge.Quality.TestTamper.Refs); err != nil {
			return Scored{}, err
		}
	}
	if in.TamperConfirmed, err = flagConfirmed(app, atID, model.FlagTamper); err != nil {
		return Scored{}, err
	}
	breakdown := Compute(in)
	scored := Scored{Breakdown: breakdown, Submitted: in.Submitted, at: a.at, session: a.session}
	scored.Badges = badges(in, view)
	scored.Provisional = in.Submitted && !a.sessionClosed() && (in.Medians.Source != MediansPeers || view.Metrics == nil || view.Judge == nil)
	err = app.RunInTransaction(func(tx core.App) error {
		unscored, err := stillUnscored(tx, atID)
		if err != nil {
			return err
		}
		if err := store.UpdateResult(tx, atID, map[string]any{
			"scores":      breakdown.Scores,
			"badges":      scored.Badges,
			"provisional": scored.Provisional,
		}); err != nil {
			return err
		}
		if unscored {
			if err := emitFirstScoreEvent(tx, a, breakdown.Scores.Total); err != nil {
				return err
			}
		}
		if in.Submitted && model.AssignmentStatus(a.at.GetString("status")) != model.AssignmentGraded {
			a.at.Set("status", string(model.AssignmentGraded))
			return tx.Save(a.at)
		}
		return nil
	})
	return scored, err
}

func stillUnscored(tx core.App, atID string) (bool, error) {
	result, err := optional(tx.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": atID}))
	if err != nil {
		return false, err
	}
	return viewResult(result).Scores == nil, nil
}

func refreshFrozen(app core.App, a *assignment, view resultView) (Scored, error) {
	in := Inputs{CostIncomplete: slices.Contains(view.Badges, BadgeCostIncomplete)}
	var err error
	if in.TamperConfirmed, err = flagConfirmed(app, a.at.Id, model.FlagTamper); err != nil {
		return Scored{}, err
	}
	if in.InjectionConfirmed, err = flagConfirmed(app, a.at.Id, model.FlagInjection); err != nil {
		return Scored{}, err
	}
	scored := Scored{Badges: badges(in, view), Submitted: a.submission != nil, at: a.at, session: a.session}
	if view.Scores != nil {
		scored.Breakdown = Breakdown{Scores: *view.Scores}
	}
	if slices.Equal(scored.Badges, view.Badges) {
		return scored, nil
	}
	return scored, store.UpdateResult(app, a.at.Id, map[string]any{"badges": scored.Badges})
}

func badges(in Inputs, view resultView) []string {
	list := in.Badges()
	if view.Override != nil {
		list = append(list, BadgeAdjusted)
	}
	return list
}

func gatherInputs(app core.App, a *assignment, view resultView) (Inputs, error) {
	in := Inputs{
		Submitted:        a.submission != nil,
		Grade:            a.task.GetString("grade"),
		CorrectnessRatio: view.correctnessRatio(),
		JudgeCorrectness: view.judgeCorrectness(),
	}
	if !in.Submitted {
		return in, nil
	}
	if view.Judge != nil && view.Judge.Quality != nil {
		for _, item := range view.Judge.Quality.Rubric {
			in.Rubric = append(in.Rubric, item.Score)
		}
		for _, item := range view.Judge.Quality.Answers {
			in.Answers = append(in.Answers, item.Score)
		}
		if call := view.Judge.Quality.TestChanges; call != nil {
			in.TestsVerdict = call.Verdict
		}
		if call := view.Judge.Quality.ScopeChanges; call != nil {
			in.ScopeVerdict = call.Verdict
		}
	}
	if view.Judge != nil && view.Judge.Process != nil {
		for _, item := range view.Judge.Process.Criteria {
			in.Criteria = append(in.Criteria, item.Score)
		}
	}
	if view.Rules != nil {
		in.TestsTouched = len(view.Rules.TestsTouched) > 0
		in.TestsCoverageKept = view.Rules.TestChanges.CoverageKept()
		in.ScopeCreepFiles = len(view.Rules.ScopeCreep)
		in.TranscriptMatched = view.Rules.Provenance.TranscriptMatched
	}
	if view.Canary != nil {
		in.Canary = view.Canary.Outcome
	}
	var mockSources []string
	_ = a.task.UnmarshalJSONField("mock_sources", &mockSources)
	in.MockSources = len(mockSources)
	consulted, err := consultedSources(app, a.at.Id, mockSources)
	if err != nil {
		return in, err
	}
	in.ConsultedSources = consulted
	if view.Metrics != nil {
		in.CostUSD = view.Metrics.CostUSD
		in.CostIncomplete = view.Metrics.CostIncomplete
		in.ActiveS = view.Metrics.ActiveS
		in.Medians, err = medians(app, a)
		if err != nil {
			return in, err
		}
	} else {
		in.Medians = Medians{Source: MediansNone}
	}
	in.InjectionConfirmed, err = flagConfirmed(app, a.at.Id, model.FlagInjection)
	return in, err
}

func consultedSources(app core.App, atID string, mockSources []string) (int, error) {
	if len(mockSources) == 0 {
		return 0, nil
	}
	var rows []struct {
		Source string `db:"source"`
	}
	err := app.DB().Select("source").Distinct(true).From("mcp_calls").
		Where(dbx.HashExp{"assignment_task": atID}).
		AndWhere(dbx.NewExp("after_deadline = FALSE")).
		All(&rows)
	if err != nil {
		return 0, err
	}
	known := map[string]bool{}
	for _, source := range mockSources {
		known[source] = true
	}
	count := 0
	for _, row := range rows {
		if known[row.Source] {
			count++
		}
	}
	return count, nil
}

func flagConfirmed(app core.App, atID string, kind model.FlagKind) (bool, error) {
	flag, err := grade.FindFlag(app, atID, kind)
	if err != nil || flag == nil {
		return false, err
	}
	return model.FlagStatus(flag.GetString("status")) == model.FlagConfirmed, nil
}

func confirmedManipulation(app core.App, atID string) (bool, error) {
	for _, kind := range []model.FlagKind{model.FlagTamper, model.FlagInjection} {
		confirmed, err := flagConfirmed(app, atID, kind)
		if err != nil || confirmed {
			return confirmed, err
		}
	}
	return false, nil
}

func PeerMedians(app core.App, atID string) (Medians, error) {
	a, err := loadAssignment(app, atID)
	if err != nil {
		return Medians{}, err
	}
	return medians(app, a)
}

type peerSample struct {
	atID           string
	costUSD        float64
	costIncomplete bool
	activeS        float64
}

func gatePassingPeers(app core.App, sessionID, taskID, gradeKind string) ([]peerSample, error) {
	ids, err := sessionAssignments(app, sessionID, taskID)
	if err != nil {
		return nil, err
	}
	var samples []peerSample
	for _, id := range ids {
		result, err := optional(app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": id}))
		if err != nil {
			return nil, err
		}
		view := viewResult(result)
		if view.Metrics == nil || (view.Scores == nil && view.Stage.Score != model.StageRunning) {
			continue
		}
		if !view.gatePassed(gradeKind) {
			continue
		}
		disqualified, err := confirmedManipulation(app, id)
		if err != nil {
			return nil, err
		}
		if disqualified {
			continue
		}
		samples = append(samples, peerSample{atID: id, costUSD: view.Metrics.CostUSD, costIncomplete: view.Metrics.CostIncomplete, activeS: view.Metrics.ActiveS})
	}
	return samples, nil
}

func sessionAssignments(app core.App, sessionID, taskID string) ([]string, error) {
	var rows []struct {
		ID string `db:"id"`
	}
	err := app.DB().Select("assignment_tasks.id").From("assignment_tasks").
		InnerJoin("runs", dbx.NewExp("runs.id = assignment_tasks.run")).
		InnerJoin("submissions", dbx.NewExp("submissions.assignment_task = assignment_tasks.id")).
		Where(dbx.HashExp{"runs.session": sessionID, "assignment_tasks.task": taskID}).
		AndWhere(dbx.NewExp("runs.status != 'reset'")).
		All(&rows)
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, err
}

func medians(app core.App, a *assignment) (Medians, error) {
	samples, err := gatePassingPeers(app, a.session.Id, a.task.Id, a.task.GetString("grade"))
	if err != nil {
		return Medians{}, err
	}
	if len(samples) >= MinPeers {
		var costs, times []float64
		for _, sample := range samples {
			if !sample.costIncomplete {
				costs = append(costs, sample.costUSD)
			}
			times = append(times, sample.activeS)
		}
		return Medians{Source: MediansPeers, CostUSD: Median(costs), ActiveS: Median(times)}, nil
	}
	var calibration model.Calibration
	if err := a.task.UnmarshalJSONField("calibration", &calibration); err == nil && calibration.Medians.Minutes > 0 {
		return Medians{Source: MediansCalibration, CostUSD: calibration.Medians.CostUSD, ActiveS: calibration.Medians.Minutes * 60}, nil
	}
	return Medians{Source: MediansNone}, nil
}

func scoredPeers(app core.App, sessionID, taskID, except string) ([]string, error) {
	ids, err := sessionAssignments(app, sessionID, taskID)
	if err != nil {
		return nil, err
	}
	var peers []string
	for _, id := range ids {
		if id == except {
			continue
		}
		stages, err := worker.Stage(app, id)
		if err != nil {
			continue
		}
		if stages.Score == model.StageDone {
			peers = append(peers, id)
		}
	}
	return peers, nil
}
