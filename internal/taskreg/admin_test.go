package taskreg_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/pocketbase/dbx"
	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/taskreg"
)

func adminApp(t *testing.T) *apptest.App {
	t.Helper()
	examples := t.TempDir()
	packtest.CopyExample(t, examples, packtest.ExampleTaskID)
	routes.Guard(routes.Admin, func(e *pbcore.RequestEvent) error {
		e.Set(routes.ActorKey, "organizer")
		return nil
	})
	t.Cleanup(func() { routes.ClearGuard(routes.Admin) })
	return apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_EXAMPLES_DIR": examples}))
}

func TestAdminListsTasksWithEffectiveSandboxLimits(t *testing.T) {
	app := adminApp(t)
	rec := app.Do(http.MethodGet, "/api/am/admin/tasks", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Tasks []taskreg.AdminTask `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Tasks) != 1 {
		t.Fatalf("tasks = %+v", body.Tasks)
	}
	task := body.Tasks[0]
	if task.TaskID != packtest.ExampleTaskID || !task.Active || task.ContentHash == "" || task.Sandbox.MemoryBytes == 0 || task.Sandbox.TimeoutS == 0 {
		t.Fatalf("task row = %+v", task)
	}
}

func TestAdminTogglesActiveAndPublicWithAnAuditEntry(t *testing.T) {
	app := adminApp(t)
	task, err := app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
	if err != nil {
		t.Fatal(err)
	}
	rec := app.Do(http.MethodPatch, "/api/am/admin/tasks/"+task.Id, `{"active":false,"public":false}`, map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body.String())
	}
	var updated taskreg.AdminTask
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil || updated.Active || updated.Public {
		t.Fatalf("patched row = %+v, %v", updated, err)
	}
	stored, err := app.FindRecordById("tasks", task.Id)
	if err != nil || stored.GetBool("active") || stored.GetBool("public") {
		t.Fatalf("stored row active=%v public=%v, %v", stored.GetBool("active"), stored.GetBool("public"), err)
	}
	entry, err := app.FindFirstRecordByFilter("audit_log", "action = 'task.update' && target = {:target}", dbx.Params{"target": "tasks/" + task.Id})
	if err != nil {
		t.Fatalf("no audit entry: %v", err)
	}
	if entry.GetString("actor") != "organizer" || entry.GetString("before") != `{"active":true,"public":true}` || entry.GetString("after") != `{"active":false,"public":false}` {
		t.Fatalf("audit entry actor=%q before=%s after=%s", entry.GetString("actor"), entry.GetString("before"), entry.GetString("after"))
	}
}

func TestAdminTaskPatchRejectsAnythingButTheTwoFlags(t *testing.T) {
	app := adminApp(t)
	task, err := app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{``, `{}`, `{"active":"yes"}`, `{"active":null}`, `{"title":"renamed"}`, `{"active":true,"content_hash":"x"}`} {
		rec := app.Do(http.MethodPatch, "/api/am/admin/tasks/"+task.Id, body, map[string]string{"Content-Type": "application/json"})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("body %q: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if rec := app.Do(http.MethodPatch, "/api/am/admin/tasks/nosuchtask00000", `{"active":false}`, map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown task: %d %s", rec.Code, rec.Body.String())
	}
	stored, err := app.FindRecordById("tasks", task.Id)
	if err != nil || stored.GetString("title") == "renamed" || !stored.GetBool("active") {
		t.Fatalf("rejected patches changed the row: %v", err)
	}
}
