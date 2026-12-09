package judge_test

import (
	"context"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/judge"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/score"
	"github.com/Barney241/agentmark/internal/worker"
)

func (e *env) runSetupSummary(atID string) {
	e.t.Helper()
	if err := judge.EnqueueSetupSummary(e.app, atID); err != nil {
		e.t.Fatal(err)
	}
	job, err := e.app.FindFirstRecordByFilter(worker.JobsCollection, "kind = {:kind} && status = 'queued'", dbx.Params{"kind": string(model.JobSetupSummary)})
	if err != nil {
		e.t.Fatal("no setup_summary job queued")
	}
	if err := judge.SetupSummaryJob(context.Background(), e.app, job); err != nil {
		e.t.Fatal(err)
	}
	job.Set("status", string(model.JobDone))
	if err := e.app.Save(job); err != nil {
		e.t.Fatal(err)
	}
}

func TestSetupSummaryTurnsTaskNotesIntoRecommendations(t *testing.T) {
	e := newEnv(t, nil, nil)
	at := e.submitted("Ada", hello())
	e.judge(at)
	if err := judge.EnqueueSetupSummary(e.app, at.Id); err != nil {
		t.Fatal(err)
	}
	if count, _ := e.app.CountRecords(worker.JobsCollection, dbx.HashExp{"kind": string(model.JobSetupSummary)}); count != 0 {
		t.Fatal("summary must wait until every task is graded or expired")
	}
	if _, err := score.ScoreAssignment(e.app, at.Id); err != nil {
		t.Fatal(err)
	}
	at.Set("status", string(model.AssignmentGraded))
	if err := e.app.Save(at); err != nil {
		t.Fatal(err)
	}
	if err := score.ProjectAssignment(e.app, at.Id); err != nil {
		t.Fatal(err)
	}

	e.runSetupSummary(at.Id)
	calls := e.fake.RequestsOf(judge.KindSetupSummary)
	if len(calls) != 1 || !strings.Contains(calls[0].Text, "<run_notes>") || !strings.Contains(calls[0].Text, "tests run early") {
		t.Fatalf("summary call must carry the task notes: %+v", calls)
	}
	report, err := e.app.FindFirstRecordByFilter("reports", "run = {:run}", dbx.Params{"run": at.GetString("run")})
	if err != nil {
		t.Fatal(err)
	}
	var doc score.ReportDoc
	if err := report.UnmarshalJSONField("doc", &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Setup == nil || doc.Setup.Summary == "" || len(doc.Setup.Recommendations) != 1 || doc.Setup.Recommendations[0].Title != "Keep running tests before submitting" {
		t.Fatalf("report setup summary %+v", doc.Setup)
	}

	e.runSetupSummary(at.Id)
	if calls := e.fake.RequestsOf(judge.KindSetupSummary); len(calls) != 1 {
		t.Fatalf("unchanged notes must not call the judge again, got %d calls", len(calls))
	}
}
