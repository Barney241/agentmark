package score

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/model"
)

const boardRowIDLength = 15

type ReportSession struct {
	Code  string `json:"code"`
	Title string `json:"title"`
}

type ReportTests struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
}

type ReportAgent struct {
	ID        string  `json:"id"`
	Provider  string  `json:"provider"`
	Model     string  `json:"model"`
	CostUSD   float64 `json:"cost_usd"`
	PeakRatio float64 `json:"peak_ratio"`
}

type ReportFinding struct {
	Severity model.Severity `json:"severity"`
	Ref      string         `json:"ref"`
	Message  string         `json:"message"`
}

type ReportTask struct {
	TaskID           string               `json:"task_id"`
	Title            string               `json:"title"`
	Area             string               `json:"area"`
	Tier             string               `json:"tier"`
	Status           string               `json:"status"`
	Stage            model.Stages         `json:"stage"`
	Scores           *model.Scores        `json:"scores"`
	Total            float64              `json:"total"`
	Adjusted         bool                 `json:"adjusted"`
	Provisional      bool                 `json:"provisional"`
	Tests            *ReportTests         `json:"tests"`
	TestsOutcome     string               `json:"tests_outcome,omitempty"`
	CostUSD          float64              `json:"cost_usd"`
	CostIncomplete   bool                 `json:"cost_incomplete"`
	ActiveMin        float64              `json:"active_min"`
	Agents           []ReportAgent        `json:"agents"`
	Context          model.ContextMetrics `json:"context"`
	Signals          []model.Signal       `json:"signals"`
	Findings         []ReportFinding      `json:"findings"`
	SetupFeedback    model.SetupFeedback  `json:"setup_feedback"`
	Canary           string               `json:"canary"`
	InterruptHandled *bool                `json:"interrupt_handled"`
	Badges           []string             `json:"badges"`
	CostTimeline     []model.CostPoint    `json:"-"`
	Activity         TaskActivity         `json:"-"`
	SubmittedAt      time.Time            `json:"-"`
}

type QualityVsCost struct {
	You   [2]float64   `json:"you"`
	Peers [][2]float64 `json:"peers"`
}

type ReportCharts struct {
	CostTimeline  [][4]any      `json:"cost_timeline"`
	QualityVsCost QualityVsCost `json:"quality_vs_cost"`
}

type ReportDoc struct {
	Participant string             `json:"participant"`
	Session     ReportSession      `json:"session"`
	Status      model.ReportStatus `json:"status"`
	Total       float64            `json:"total"`
	Rank        int                `json:"rank"`
	Of          int                `json:"of"`
	Tasks       []ReportTask       `json:"tasks"`
	Multitask   ReportMultitask    `json:"multitask"`
	Charts      ReportCharts       `json:"charts"`
}

type ReportMultitask struct {
	Multitask
	Lanes []ActivityLane `json:"lanes"`
}

type ActivityLane struct {
	TaskID    string      `json:"task_id"`
	Intervals [][2]string `json:"intervals"`
}

func activityLane(task ReportTask) ActivityLane {
	lane := ActivityLane{TaskID: task.TaskID, Intervals: make([][2]string, 0, len(task.Activity.Intervals))}
	for _, interval := range task.Activity.Intervals {
		lane.Intervals = append(lane.Intervals, [2]string{interval.Start.UTC().Format(time.RFC3339), interval.End.UTC().Format(time.RFC3339)})
	}
	return lane
}

func BoardRowID(participantID string) string {
	sum := sha256.Sum256([]byte("board:" + participantID))
	return hex.EncodeToString(sum[:])[:boardRowIDLength]
}

func ProjectAssignment(app core.App, atID string) error {
	at, err := app.FindRecordById("assignment_tasks", atID)
	if err != nil {
		return err
	}
	return ProjectRun(app, at.GetString("run"))
}

func ProjectRun(app core.App, runID string) error {
	return app.RunInTransaction(func(tx core.App) error {
		run, err := tx.FindRecordById("runs", runID)
		if err != nil {
			return err
		}
		session, err := tx.FindRecordById("sessions", run.GetString("session"))
		if err != nil {
			return err
		}
		participant, err := tx.FindRecordById("participants", run.GetString("participant"))
		if err != nil {
			return err
		}
		if participant.GetBool("deleted") {
			return removeBoardRow(tx, participant.Id)
		}
		if run.GetString("status") == string(model.RunReset) {
			return removeResetRunRow(tx, run, participant.Id)
		}
		tasks, err := reportTasks(tx, run)
		if err != nil {
			return err
		}
		doc := buildDoc(run, session, participant, tasks)
		if err := upsertBoardRow(tx, run, session, participant, doc); err != nil {
			return err
		}
		if err := rankSession(tx, session.Id); err != nil {
			return err
		}
		row, err := tx.FindRecordById("board_rows", BoardRowID(participant.Id))
		if err != nil {
			return err
		}
		doc.Rank = row.GetInt("rank")
		doc.Of, err = countBoardRows(tx, session.Id)
		if err != nil {
			return err
		}
		doc.Charts.QualityVsCost, err = qualityVsCost(tx, session.Id, participant.Id, doc)
		if err != nil {
			return err
		}
		return saveReport(tx, run, doc)
	})
}

func reportTasks(app core.App, run *core.Record) ([]ReportTask, error) {
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:run}", "position", 0, 0, dbx.Params{"run": run.Id})
	if err != nil {
		return nil, err
	}
	tasks := make([]ReportTask, 0, len(assignments))
	for _, at := range assignments {
		task, err := app.FindRecordById("tasks", at.GetString("task"))
		if err != nil {
			return nil, err
		}
		result, err := optional(app.FindFirstRecordByFilter("results", "assignment_task = {:at}", dbx.Params{"at": at.Id}))
		if err != nil {
			return nil, err
		}
		submission, err := optional(app.FindFirstRecordByFilter("submissions", "assignment_task = {:at}", dbx.Params{"at": at.Id}))
		if err != nil {
			return nil, err
		}
		findings, err := publicFindings(app, at.Id)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, reportTask(at, task, result, submission, findings))
	}
	return tasks, nil
}

func reportTask(at, task, result, submission *core.Record, findings []ReportFinding) ReportTask {
	view := viewResult(result)
	item := ReportTask{
		TaskID:        task.GetString("task_id"),
		Title:         task.GetString("title"),
		Area:          task.GetString("area"),
		Tier:          task.GetString("tier"),
		Status:        at.GetString("status"),
		Stage:         view.Stage,
		Scores:        view.Scores,
		Agents:        []ReportAgent{},
		Signals:       []model.Signal{},
		Findings:      findings,
		Badges:        []string{},
		SetupFeedback: model.SetupFeedback{Worked: []string{}, Failed: []string{}},
	}
	if view.Badges != nil {
		item.Badges = view.Badges
	}
	if result != nil {
		item.Provisional = result.GetBool("provisional")
	}
	item.Total = EffectiveTotal(view.Scores, view.Override)
	item.Adjusted = view.Override != nil
	if view.Tests != nil && task.GetString("grade") != GradeJudge {
		passed := view.Tests.Passed
		if !view.Tests.BuildOK || view.Tests.TimedOut {
			passed = 0
		}
		item.Tests = &ReportTests{Passed: passed, Total: view.Tests.Total}
		switch {
		case !view.Tests.Applied:
			item.TestsOutcome = "diff did not apply"
		case view.Tests.TimedOut:
			item.TestsOutcome = "tests timed out"
		case !view.Tests.BuildOK:
			item.TestsOutcome = "build failed"
		}
	}
	if m := view.Metrics; m != nil {
		item.CostUSD = m.CostUSD
		item.CostIncomplete = m.CostIncomplete
		item.ActiveMin = round2(m.ActiveS / 60)
		item.Context = m.Context
		item.CostTimeline = m.CostTimeline
		item.Activity.Intervals = m.ActiveIntervals
		if m.Signals != nil {
			item.Signals = m.Signals
		}
		for _, agent := range m.Agents {
			item.Agents = append(item.Agents, ReportAgent{ID: agent.ID, Provider: agent.Provider, Model: agent.Model, CostUSD: agent.CostUSD, PeakRatio: agent.PeakRatio})
		}
	}
	if interrupt := at.GetDateTime("interrupt_at"); !interrupt.IsZero() {
		at := interrupt.Time()
		item.Activity.InterruptAt = &at
	}
	if view.Canary != nil {
		item.Canary = view.Canary.Outcome
	}
	if view.Judge != nil && view.Judge.Process != nil {
		item.SetupFeedback = view.Judge.Process.SetupFeedback
	}
	if view.Judge != nil && view.Judge.Quality != nil {
		item.InterruptHandled = view.Judge.Quality.InterruptHandled
	}
	if submission != nil {
		item.SubmittedAt = submission.GetDateTime("received_at").Time()
		if item.SubmittedAt.IsZero() {
			item.SubmittedAt = submission.GetDateTime("created").Time()
		}
	}
	return item
}

func EffectiveTotal(scores *model.Scores, override *model.Override) float64 {
	if override != nil {
		return override.Total
	}
	if scores == nil {
		return 0
	}
	return scores.Total
}

func publicFindings(app core.App, atID string) ([]ReportFinding, error) {
	records, err := app.FindRecordsByFilter("findings", "assignment_task = {:at} && public = true", "created", 0, 0, dbx.Params{"at": atID})
	if err != nil {
		return nil, err
	}
	findings := make([]ReportFinding, 0, len(records))
	for _, record := range records {
		findings = append(findings, ReportFinding{Severity: model.Severity(record.GetString("severity")), Ref: record.GetString("ref"), Message: record.GetString("message")})
	}
	return findings, nil
}

func buildDoc(run, session, participant *core.Record, tasks []ReportTask) ReportDoc {
	doc := ReportDoc{
		Participant: participant.GetString("display_name"),
		Session:     ReportSession{Code: session.GetString("code"), Title: session.GetString("title")},
		Tasks:       tasks,
		Charts:      ReportCharts{CostTimeline: [][4]any{}, QualityVsCost: QualityVsCost{Peers: [][2]float64{}}},
	}
	doc.Status = reportStatus(run, session, tasks)
	totals := make([]float64, 0, len(tasks))
	var activity []TaskActivity
	lanes := make([]ActivityLane, 0, len(tasks))
	var timeline []model.CostPoint
	var lastSubmission time.Time
	for _, task := range tasks {
		totals = append(totals, task.Total)
		activity = append(activity, task.Activity)
		lanes = append(lanes, activityLane(task))
		timeline = append(timeline, task.CostTimeline...)
		if task.SubmittedAt.After(lastSubmission) {
			lastSubmission = task.SubmittedAt
		}
	}
	doc.Total = SessionTotal(totals, len(tasks))
	doc.Multitask = ReportMultitask{Multitask: ComputeMultitask(activity, lastSubmission), Lanes: lanes}
	sort.Slice(timeline, func(i, j int) bool { return timeline[i].TS.Before(timeline[j].TS) })
	cumulative := 0.0
	for _, point := range timeline {
		cumulative += point.USD
		doc.Charts.CostTimeline = append(doc.Charts.CostTimeline, [4]any{point.TS, round2(cumulative*100) / 100, point.Agent, point.USD})
	}
	return doc
}

func reportStatus(run, session *core.Record, tasks []ReportTask) model.ReportStatus {
	status := model.SessionStatus(session.GetString("status"))
	if status == model.SessionClosed || status == model.SessionArchived {
		return model.ReportFinal
	}
	if model.RunStatus(run.GetString("status")) == model.RunRunning {
		return model.ReportLive
	}
	for _, task := range tasks {
		if task.Stage.Score != model.StageDone && task.Status != string(model.AssignmentExpired) {
			return model.ReportLive
		}
	}
	return model.ReportPartial
}

func (d ReportDoc) costUSD() float64 {
	total := 0.0
	for _, task := range d.Tasks {
		total += task.CostUSD
	}
	return total
}

func (d ReportDoc) badges() []string {
	seen := map[string]bool{}
	list := []string{}
	for _, task := range d.Tasks {
		for _, badge := range task.Badges {
			if !seen[badge] {
				seen[badge] = true
				list = append(list, badge)
			}
		}
	}
	return list
}

func (d ReportDoc) lastSubmission() time.Time {
	var last time.Time
	for _, task := range d.Tasks {
		if task.SubmittedAt.After(last) {
			last = task.SubmittedAt
		}
	}
	return last
}

func boardTasks(doc ReportDoc) []model.BoardTask {
	list := make([]model.BoardTask, 0, len(doc.Tasks))
	for _, task := range doc.Tasks {
		item := model.BoardTask{TaskID: task.TaskID, Status: task.Status}
		if task.Scores != nil || task.Adjusted {
			total := Round1(task.Total)
			item.Score = &total
		}
		if task.Adjusted {
			item.Status = BadgeAdjusted
		}
		list = append(list, item)
	}
	return list
}

func upsertBoardRow(app core.App, run, session, participant *core.Record, doc ReportDoc) error {
	id := BoardRowID(participant.Id)
	row, err := optional(app.FindRecordById("board_rows", id))
	if err != nil {
		return err
	}
	if row == nil {
		collection, err := app.FindCollectionByNameOrId("board_rows")
		if err != nil {
			return err
		}
		row = core.NewRecord(collection)
		row.Id = id
	}
	reportID := ""
	if doc.Status == model.ReportFinal {
		reportID = run.GetString("report")
	}
	row.Set("session", session.Id)
	row.Set("display_name", participant.GetString("display_name"))
	row.Set("report_id", reportID)
	row.Set("tasks", boardTasks(doc))
	row.Set("total", Round1(doc.Total))
	row.Set("cost_usd", round2(doc.costUSD()))
	row.Set("badges", doc.badges())
	row.Set("multitask", doc.Multitask.Multitask)
	return app.Save(row)
}

func removeBoardRow(app core.App, participantID string) error {
	row, err := optional(app.FindRecordById("board_rows", BoardRowID(participantID)))
	if err != nil || row == nil {
		return err
	}
	return app.Delete(row)
}

func removeResetRunRow(app core.App, run *core.Record, participantID string) error {
	active, err := app.CountRecords("runs", dbx.HashExp{"participant": participantID}, dbx.NewExp("status != {:reset}", dbx.Params{"reset": string(model.RunReset)}))
	if err != nil || active > 0 {
		return err
	}
	return removeBoardRow(app, participantID)
}

type rankedRow struct {
	record         *core.Record
	total          float64
	cost           float64
	lastSubmission time.Time
}

func rankSession(app core.App, sessionID string) error {
	rows, err := app.FindRecordsByFilter("board_rows", "session = {:session}", "", 0, 0, dbx.Params{"session": sessionID})
	if err != nil {
		return err
	}
	runs, err := app.FindRecordsByFilter("runs", "session = {:session} && status != {:reset}", "", 0, 0, dbx.Params{"session": sessionID, "reset": string(model.RunReset)})
	if err != nil {
		return err
	}
	runByRow := map[string]string{}
	for _, run := range runs {
		runByRow[BoardRowID(run.GetString("participant"))] = run.Id
	}
	ranked := make([]rankedRow, 0, len(rows))
	for _, row := range rows {
		last, err := lastSubmission(app, runByRow[row.Id])
		if err != nil {
			return err
		}
		ranked = append(ranked, rankedRow{record: row, total: row.GetFloat("total"), cost: row.GetFloat("cost_usd"), lastSubmission: last})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		return RankLess(a.total, a.cost, a.lastSubmission, b.total, b.cost, b.lastSubmission)
	})
	for i, row := range ranked {
		if row.record.GetInt("rank") == i+1 {
			continue
		}
		row.record.Set("rank", i+1)
		if err := app.Save(row.record); err != nil {
			return err
		}
	}
	return nil
}

func RankLess(totalA, costA float64, lastA time.Time, totalB, costB float64, lastB time.Time) bool {
	if totalA != totalB {
		return totalA > totalB
	}
	if costA != costB {
		return costA < costB
	}
	if lastA.IsZero() != lastB.IsZero() {
		return !lastA.IsZero()
	}
	return lastA.Before(lastB)
}

func lastSubmission(app core.App, runID string) (time.Time, error) {
	if runID == "" {
		return time.Time{}, nil
	}
	var out struct {
		Last string `db:"last"`
	}
	err := app.DB().Select("MAX(submissions.received_at) AS last").From("submissions").
		InnerJoin("assignment_tasks", dbx.NewExp("assignment_tasks.id = submissions.assignment_task")).
		Where(dbx.HashExp{"assignment_tasks.run": runID}).
		One(&out)
	if err != nil || out.Last == "" {
		return time.Time{}, err
	}
	parsed, err := types.ParseDateTime(out.Last)
	if err != nil {
		return time.Time{}, nil
	}
	return parsed.Time(), nil
}

func countBoardRows(app core.App, sessionID string) (int, error) {
	total, err := app.CountRecords("board_rows", dbx.HashExp{"session": sessionID})
	return int(total), err
}

func qualityVsCost(app core.App, sessionID, participantID string, doc ReportDoc) (QualityVsCost, error) {
	out := QualityVsCost{You: [2]float64{round2(doc.costUSD()), Round1(doc.Total)}, Peers: [][2]float64{}}
	rows, err := app.FindRecordsByFilter("board_rows", "session = {:session}", "rank", 0, 0, dbx.Params{"session": sessionID})
	if err != nil {
		return out, err
	}
	self := BoardRowID(participantID)
	for _, row := range rows {
		if row.Id != self {
			out.Peers = append(out.Peers, [2]float64{row.GetFloat("cost_usd"), row.GetFloat("total")})
		}
	}
	return out, nil
}

func saveReport(app core.App, run *core.Record, doc ReportDoc) error {
	reportID := run.GetString("report")
	var report *core.Record
	var err error
	if reportID != "" {
		report, err = optional(app.FindRecordById("reports", reportID))
		if err != nil {
			return err
		}
	}
	if report == nil {
		report, err = optional(app.FindFirstRecordByFilter("reports", "run = {:run}", dbx.Params{"run": run.Id}))
		if err != nil {
			return err
		}
	}
	if report == nil {
		collection, err := app.FindCollectionByNameOrId("reports")
		if err != nil {
			return err
		}
		report = core.NewRecord(collection)
		report.Set("run", run.Id)
		report.Set("deleted", false)
	}
	report.Set("doc", doc)
	report.Set("status", string(doc.Status))
	if err := app.Save(report); err != nil {
		return err
	}
	if run.GetString("report") != report.Id {
		run.Set("report", report.Id)
		if err := app.Save(run); err != nil {
			return fmt.Errorf("link report to run: %w", err)
		}
		if doc.Status == model.ReportFinal {
			row, err := app.FindRecordById("board_rows", BoardRowID(run.GetString("participant")))
			if err == nil {
				row.Set("report_id", report.Id)
				return app.Save(row)
			}
		}
	}
	return nil
}
