package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
)

func progressOf(t *testing.T, started apptest.Started, reportID string) (int, api.Progress, string) {
	t.Helper()
	rec := started.App.Do(http.MethodGet, "/api/am/reports/"+reportID+"/progress", "", nil)
	var progress api.Progress
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &progress); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, progress, rec.Body.String()
}

func TestReportProgressShowsOpenTasksWhileTheRunIsGoing(t *testing.T) {
	started := apptest.StartExample(t, nil)
	run, err := started.App.FindRecordById("runs", started.Start.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	reportID := run.GetString("report")
	code, progress, body := progressOf(t, started, reportID)
	if code != http.StatusOK || !progress.Active || progress.Deadline == nil || len(progress.Tasks) != 1 {
		t.Fatalf("progress %d %s", code, body)
	}
	task := progress.Tasks[0]
	if task.Folder != "1-hello-api" || task.Submitted || task.Title == "" {
		t.Fatalf("task %+v", task)
	}
	for _, private := range []string{"amt_", "amm_", "root_commit", "assignment_task", "/home", "token"} {
		if strings.Contains(body, private) {
			t.Fatalf("progress leaks %q: %s", private, body)
		}
	}
	assignment, err := started.App.FindRecordById("assignment_tasks", started.AssignmentID)
	if err != nil {
		t.Fatal(err)
	}
	assignment.Set("status", "submitted")
	if err := started.App.Save(assignment); err != nil {
		t.Fatal(err)
	}
	if _, done, body := progressOf(t, started, reportID); done.Active || len(done.Tasks) != 0 {
		t.Fatalf("all submitted still active: %s", body)
	}
	if code, _, _ := progressOf(t, started, "nosuchreport00"); code != http.StatusNotFound {
		t.Fatalf("unknown report answered %d", code)
	}
}

func TestStartAndSessionCarryTheRequirements(t *testing.T) {
	started := apptest.StartExample(t, nil)
	if got := started.Start.Requirements; len(got) != 2 || got[0].Tool != "git" || got[1].String() != "go>=1.27" {
		t.Fatalf("start requirements = %+v", got)
	}
	if task := started.Start.Tasks[0]; task.Tier != "easy" || task.Minutes != 8 {
		t.Fatalf("start task = %+v", task)
	}
	rec := started.App.Do(http.MethodGet, "/api/am/session", "", started.Device())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"requirements":[{"tool":"git"},{"tool":"go","min_version":"1.27"}]`) {
		t.Fatalf("session %d %s", rec.Code, rec.Body.String())
	}
}
