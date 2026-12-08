package acceptance

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/taskreg"
)

var registryLoopTasks = append([]loopTask{{"hello-api", "backend", "easy"}, {"csv-import", "backend", "easy"}}, defaultLoopTasks...)

func (w *world) registerAdminTasks(sc *godog.ScenarioContext) {
	sc.Step(`^I see every task with area, stack tags, tier, minutes, calibration status and stats$`, w.adminSeesEveryTask)
	sc.Step(`^I mark "([^"]*)" public$`, w.adminMarksPublic)
	sc.Step(`^its card appears on "/tasks" without brief, canary or hidden details$`, w.publicCardWithoutSecrets)
	sc.Step(`^I disable "([^"]*)"$`, w.adminDisablesTask)
	sc.Step(`^new sessions cannot pick it, even after the next sync, and existing runs keep it$`, w.disabledTaskKeptByRuns)
}

func (w *world) adminTasks() ([]taskreg.AdminTask, error) {
	if err := w.ensureLoopTasks(registryLoopTasks); err != nil {
		return nil, err
	}
	var body struct {
		Tasks []taskreg.AdminTask `json:"tasks"`
	}
	err := w.adminOK(http.MethodGet, "/api/am/admin/tasks", nil, &body)
	return body.Tasks, err
}

func (w *world) adminTask(taskID string) (taskreg.AdminTask, error) {
	tasks, err := w.adminTasks()
	if err != nil {
		return taskreg.AdminTask{}, err
	}
	for _, task := range tasks {
		if task.TaskID == taskID {
			return task, nil
		}
	}
	return taskreg.AdminTask{}, fmt.Errorf("task %q not in the admin list", taskID)
}

func (w *world) adminSeesEveryTask() error {
	tasks, err := w.adminTasks()
	if err != nil {
		return err
	}
	if len(tasks) != len(registryLoopTasks) {
		return fmt.Errorf("admin list has %d tasks, want %d", len(tasks), len(registryLoopTasks))
	}
	for _, task := range tasks {
		if task.Area == "" || len(task.Stack) == 0 || task.Tier == "" || task.Minutes <= 0 || task.CalibrationStatus == "" || len(task.Calibration) == 0 || task.Sandbox.TimeoutS == 0 {
			return fmt.Errorf("incomplete admin row %+v", task)
		}
	}
	return nil
}

func (w *world) patchAdminTask(taskID string, flags map[string]any) error {
	task, err := w.adminTask(taskID)
	if err != nil {
		return err
	}
	w.loop().notes["patched-task"] = task.ID
	return w.adminOK(http.MethodPatch, "/api/am/admin/tasks/"+task.ID, flags, nil)
}

func (w *world) adminMarksPublic(taskID string) error {
	w.loop().notes["public-task"] = taskID
	return w.patchAdminTask(taskID, map[string]any{"public": true})
}

func (w *world) publicCardWithoutSecrets() error {
	taskID := w.loop().notes["public-task"]
	rec := w.app.Do(http.MethodGet, "/api/am/tasks", "", nil)
	if rec.Code != http.StatusOK {
		return fmt.Errorf("public list: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"task_id":"`+taskID+`"`) {
		return fmt.Errorf("public list lacks %s: %s", taskID, body)
	}
	for _, secret := range []string{"brief", "canary_", "has_canary", "hidden", "allowed_paths", "test_cmd"} {
		if strings.Contains(body, secret) {
			return fmt.Errorf("public list exposes %q: %s", secret, body)
		}
	}
	return w.auditedTaskUpdate(map[string]any{"public": true})
}

func (w *world) auditedTaskUpdate(after map[string]any) error {
	target := "tasks/" + w.loop().notes["patched-task"]
	entry, err := w.app.FindFirstRecordByFilter("audit_log", "action = 'task.update' && target = {:target}", dbx.Params{"target": target})
	if err != nil {
		return fmt.Errorf("no task.update audit row for %s: %w", target, err)
	}
	var logged map[string]any
	if err := entry.UnmarshalJSONField("after", &logged); err != nil {
		return err
	}
	for field, value := range after {
		if logged[field] != value {
			return fmt.Errorf("audit after = %v, want %s=%v", logged, field, value)
		}
	}
	return nil
}

func (w *world) adminDisablesTask(taskID string) error {
	if _, err := w.adminTask(taskID); err != nil {
		return err
	}
	if err := w.existingRunOn(taskID); err != nil {
		return err
	}
	w.loop().notes["disabled-task"] = taskID
	return w.patchAdminTask(taskID, map[string]any{"active": false})
}

func (w *world) existingRunOn(taskID string) error {
	task, err := w.app.FindFirstRecordByData("tasks", "task_id", taskID)
	if err != nil {
		return err
	}
	return w.withT(func(t *testingT) {
		session := apptest.Save(t, w.app, "sessions", map[string]any{"code": "REG-KEEP", "title": "Registry", "status": "open", "n_tasks": 1})
		participant := apptest.Save(t, w.app, "participants", map[string]any{"session": session.Id, "email": "keeper@example.com", "display_name": "Keeper"})
		run := apptest.Save(t, w.app, "runs", map[string]any{"session": session.Id, "participant": participant.Id, "status": "running", "started_at": time.Now().UTC()})
		at := apptest.Save(t, w.app, "assignment_tasks", map[string]any{
			"run": run.Id, "task": task.Id, "content_hash": task.GetString("content_hash"), "position": 1, "status": "started",
			"task_token": "amt_keeper", "canary_token": "can_keeper",
		})
		w.loop().notes["kept-assignment"] = at.Id
	})
}

func (w *world) disabledTaskKeptByRuns() error {
	taskID := w.loop().notes["disabled-task"]
	if err := w.auditedTaskUpdate(map[string]any{"active": false}); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	var all []*core.Record
	if err := w.app.RecordQuery("tasks").All(&all); err != nil {
		return err
	}
	ids := make([]string, 0, len(all))
	for _, task := range all {
		ids = append(ids, task.Id)
	}
	for seed := range 10 {
		picked, err := api.SelectTasks(w.app, api.Selection{NTasks: 1, Seed: fmt.Sprint(seed), TierMix: map[string]int{"easy": 1}, TaskPool: ids}, nil)
		if err != nil {
			return err
		}
		for _, task := range picked {
			if task.GetString("task_id") == taskID {
				return fmt.Errorf("a new session picked the disabled task %s", taskID)
			}
		}
	}
	material, err := grade.LoadMaterial(w.app, w.loop().notes["kept-assignment"])
	if !errors.Is(err, grade.ErrNoSubmission) || material == nil || material.Task == nil || material.Task.Definition.ID != taskID {
		return fmt.Errorf("the existing run lost its task %s: %v", taskID, err)
	}
	return nil
}
