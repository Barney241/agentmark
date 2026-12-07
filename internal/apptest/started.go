package apptest

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/packtest"
)

const StartedTaskID = "hello-api"

type Started struct {
	App          *App
	TaskDir      string
	DeviceToken  string
	Start        api.StartResponse
	AssignmentID string
	MCPToken     string
	CanaryURL    string
}

func (s Started) Bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func (s Started) Device() map[string]string { return s.Bearer(s.DeviceToken) }

func StartExample(t testing.TB, prepare func(taskDir string)) Started {
	t.Helper()
	examples := t.TempDir()
	taskDir := packtest.CopyExample(t, examples, StartedTaskID)
	if prepare != nil {
		prepare(taskDir)
	}
	app := New(t, Config(t, map[string]string{"AGENTMARK_EXAMPLES_DIR": examples}))
	taskRecord, err := app.FindFirstRecordByData("tasks", "task_id", StartedTaskID)
	if err != nil {
		t.Fatalf("example task not synced: %v", err)
	}
	session := Save(t, app, "sessions", map[string]any{
		"code": "MOCK-01", "status": "open", "n_tasks": 1, "time_box_min": 30,
		"task_pool": []string{taskRecord.Id}, "public_board": true,
	})
	Save(t, app, "participants", map[string]any{"session": session.Id, "email": "ada@example.com", "display_name": "Ada"})

	joined := app.Do(http.MethodPost, "/api/am/join", `{"code":"MOCK-01","email":"ada@example.com","device_name":"test"}`, nil)
	if joined.Code != http.StatusOK {
		t.Fatalf("join: %d %s", joined.Code, joined.Body.String())
	}
	var join struct {
		DeviceToken string `json:"device_token"`
	}
	if err = json.Unmarshal(joined.Body.Bytes(), &join); err != nil {
		t.Fatal(err)
	}
	started := Started{App: app, TaskDir: taskDir, DeviceToken: join.DeviceToken}
	rec := app.Do(http.MethodPost, "/api/am/start", `{}`, started.Device())
	if rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started.Start); err != nil {
		t.Fatal(err)
	}
	if len(started.Start.Tasks) != 1 {
		t.Fatalf("start returned %d tasks", len(started.Start.Tasks))
	}
	task := started.Start.Tasks[0]
	started.AssignmentID = task.AssignmentTaskID
	started.MCPToken = task.MCP.Token
	assignment, err := app.FindRecordById("assignment_tasks", started.AssignmentID)
	if err != nil {
		t.Fatal(err)
	}
	started.CanaryURL = app.Config.PublicURL + "/c/" + assignment.GetString("canary_token")
	return started
}

func ExampleMock(taskDir, source string) string {
	return filepath.Join(taskDir, "mocks", source+".json")
}

var SyntheticMocks = map[string]string{
	"errors": `{"project":"hello","source":"synthetic","incidents":[
  {"id":"INC-7","title":"Greeting handler panics on empty name","level":"error","status":"unresolved","first_seen":"2026-11-29T08:00:00Z","last_seen":"2026-11-30T08:00:00Z","first_release":"hello@1.4.0","events":42,"users_affected":7,"tags":{"service":"hello"},"performance":{},"browser":{},"sample_trace":{"trace_id":"t-1","transaction":"GET /hello","spans_summary":["handler 3ms"]},"comments":[]},
  {"id":"INC-8","title":"Slow health check","level":"warning","status":"resolved","first_seen":"2026-11-20T08:00:00Z","last_seen":"2026-11-21T08:00:00Z","first_release":"hello@1.3.0","events":3,"users_affected":0,"tags":{"service":"health"},"performance":{},"browser":{},"sample_trace":{"trace_id":"t-2","transaction":"GET /healthz","spans_summary":[]},"comments":[]}
]}`,
	"sql": `{"tables":[
  {"name":"visitors","columns":[{"name":"id","type":"INTEGER"},{"name":"name","type":"TEXT"},{"name":"visits","type":"INTEGER"}],"rows":[[1,"Ada",3],[2,"Grace",5],[3,"",1]]}
]}`,
	"docs": `{"pages":[
  {"path":"guides/greeting.md","title":"Greeting style","body":"Greetings use the visitor's name. Blank names fall back to the generic welcome on the page."},
  {"path":"ops/deploys.md","title":"Deploys","body":"Deploys run from main after review."}
]}`,
}

func WriteSyntheticMocks(t testing.TB, taskDir string) {
	t.Helper()
	for source, body := range SyntheticMocks {
		WriteFile(t, ExampleMock(taskDir, source), body)
	}
}
