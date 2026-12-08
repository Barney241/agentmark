package taskreg_test

import (
	"context"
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
	if err != nil || !stored.GetBool("disabled") || stored.GetBool("public") {
		t.Fatalf("stored row disabled=%v public=%v, %v", stored.GetBool("disabled"), stored.GetBool("public"), err)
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

func patchTask(t *testing.T, app *apptest.App, id, body string) (int, taskreg.AdminTask) {
	t.Helper()
	rec := app.Do(http.MethodPatch, "/api/am/admin/tasks/"+id, body, map[string]string{"Content-Type": "application/json"})
	var row taskreg.AdminTask
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, row
}

func TestAdminDisabledTaskStaysOffAcrossSyncs(t *testing.T) {
	app := adminApp(t)
	task, err := app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if code, row := patchTask(t, app, task.Id, `{"active":false}`); code != http.StatusOK || row.Active || !row.Available {
		t.Fatalf("disable: %d %+v", code, row)
	}
	if _, err := taskreg.Sync(context.Background(), app); err != nil {
		t.Fatal(err)
	}
	if cards, err := taskreg.PublicCards(app); err != nil || len(cards) != 0 {
		t.Fatalf("a disabled task is listed publicly after a sync: %+v %v", cards, err)
	}
	rec := app.Do(http.MethodGet, "/api/am/admin/tasks", "", nil)
	var body struct {
		Tasks []taskreg.AdminTask `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Tasks) != 1 || body.Tasks[0].Active {
		t.Fatalf("sync re-enabled the task: %+v %v", body.Tasks, err)
	}
	if code, row := patchTask(t, app, task.Id, `{"active":true}`); code != http.StatusOK || !row.Active {
		t.Fatalf("enable: %d %+v", code, row)
	}
}

func TestAdminCannotEnableATaskTheSyncDeactivated(t *testing.T) {
	app := adminApp(t)
	task, err := app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
	if err != nil {
		t.Fatal(err)
	}
	task.Set("active", false)
	if err := app.Save(task); err != nil {
		t.Fatal(err)
	}
	if code, _ := patchTask(t, app, task.Id, `{"active":true}`); code != http.StatusConflict {
		t.Fatalf("enabling an unavailable task: %d, want 409", code)
	}
	stored, err := app.FindRecordById("tasks", task.Id)
	if err != nil || stored.GetBool("active") || stored.GetBool("disabled") {
		t.Fatalf("a rejected enable changed the row: %v", err)
	}
}

func TestAdminTaskPatchWithoutAChangeWritesNoAudit(t *testing.T) {
	app := adminApp(t)
	task, err := app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if code, row := patchTask(t, app, task.Id, `{"active":true,"public":true}`); code != http.StatusOK || !row.Active || !row.Public {
		t.Fatalf("no-op patch: %d %+v", code, row)
	}
	if count, err := app.CountRecords("audit_log", dbx.HashExp{"action": "task.update"}); err != nil || count != 0 {
		t.Fatalf("no-op patch wrote %d audit rows, %v", count, err)
	}
}

func TestAdminTaskRoutesRefuseRequestsWithoutAnAdminSession(t *testing.T) {
	examples := t.TempDir()
	packtest.CopyExample(t, examples, packtest.ExampleTaskID)
	app := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_EXAMPLES_DIR": examples}))
	task, err := app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if rec := app.Do(http.MethodGet, "/api/am/admin/tasks", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("list without admin: %d", rec.Code)
	}
	if code, _ := patchTask(t, app, task.Id, `{"active":false}`); code != http.StatusUnauthorized {
		t.Fatalf("patch without admin: %d", code)
	}
	stored, err := app.FindRecordById("tasks", task.Id)
	if err != nil || stored.GetBool("disabled") {
		t.Fatalf("an unauthenticated patch changed the row: %v", err)
	}
}
