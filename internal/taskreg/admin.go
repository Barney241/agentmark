package taskreg

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/store"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	adminTasksPath = "/api/am/admin/tasks"
	adminTaskPath  = "/api/am/admin/tasks/{id}"
)

var editableTaskFlags = []string{"active", "public"}

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: adminTasksPath, Handle: listAdminTasks})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPatch, Path: adminTaskPath, Handle: patchAdminTask})
}

type AdminTask struct {
	ID                string                 `json:"id"`
	TaskID            string                 `json:"task_id"`
	Title             string                 `json:"title"`
	Tier              string                 `json:"tier"`
	Area              string                 `json:"area"`
	Stack             []string               `json:"stack"`
	Minutes           int                    `json:"minutes"`
	SetupMinutes      int                    `json:"setup_minutes"`
	Grade             string                 `json:"grade"`
	Pack              string                 `json:"pack"`
	ContentHash       string                 `json:"content_hash"`
	Calibration       json.RawMessage        `json:"calibration"`
	CalibrationStatus string                 `json:"calibration_status"`
	Sandbox           taskpack.SandboxLimits `json:"sandbox"`
	Public            bool                   `json:"public"`
	Active            bool                   `json:"active"`
	Available         bool                   `json:"available"`
	Updated           string                 `json:"updated"`
}

func adminTask(record *core.Record) AdminTask {
	task := AdminTask{
		ID:                record.Id,
		TaskID:            record.GetString("task_id"),
		Title:             record.GetString("title"),
		Tier:              record.GetString("tier"),
		Area:              record.GetString("area"),
		Stack:             []string{},
		Minutes:           record.GetInt("minutes"),
		SetupMinutes:      record.GetInt("setup_minutes"),
		Grade:             record.GetString("grade"),
		Pack:              record.GetString("pack"),
		ContentHash:       record.GetString("content_hash"),
		Calibration:       json.RawMessage("null"),
		CalibrationStatus: record.GetString("calibration_status"),
		Public:            record.GetBool("public"),
		Active:            selectable(record),
		Available:         record.GetBool("active"),
		Updated:           record.GetDateTime("updated").String(),
	}
	_ = record.UnmarshalJSONField("stack", &task.Stack)
	if raw := record.GetString("calibration"); raw != "" {
		task.Calibration = json.RawMessage(raw)
	}
	var limits taskpack.SandboxLimits
	_ = record.UnmarshalJSONField(taskpack.SandboxKey, &limits)
	task.Sandbox = limits.OrDefaults(taskpack.DefaultSandboxLimits)
	return task
}

func listAdminTasks(e *core.RequestEvent) error {
	records, err := e.App.FindRecordsByFilter(tasksCollection, "", "task_id", 0, 0)
	if err != nil {
		return e.InternalServerError("", err)
	}
	tasks := make([]AdminTask, 0, len(records))
	for _, record := range records {
		tasks = append(tasks, adminTask(record))
	}
	return e.JSON(http.StatusOK, map[string]any{"tasks": tasks})
}

var (
	errUnknownTask     = errors.New("unknown task")
	errTaskUnavailable = errors.New("task unavailable")
)

func selectable(record *core.Record) bool {
	return record.GetBool("active") && !record.GetBool("disabled")
}

func taskFlag(record *core.Record, field string) bool {
	if field == "active" {
		return selectable(record)
	}
	return record.GetBool(field)
}

func setTaskFlag(record *core.Record, field string, value bool) error {
	if field != "active" {
		record.Set(field, value)
		return nil
	}
	if value && !record.GetBool("active") {
		return errTaskUnavailable
	}
	record.Set("disabled", !value)
	return nil
}

func patchAdminTask(e *core.RequestEvent) error {
	changes, ok := decodeTaskFlags(e.Request)
	if !ok {
		return e.JSON(http.StatusUnprocessableEntity, map[string]string{"error": "invalid_payload", "message": "send active and/or public as true or false"})
	}
	var record *core.Record
	err := e.App.RunInTransaction(func(tx core.App) error {
		found, err := tx.FindRecordById(tasksCollection, e.Request.PathValue("id"))
		if errors.Is(err, sql.ErrNoRows) {
			return errUnknownTask
		}
		if err != nil {
			return err
		}
		record = found
		before := map[string]any{}
		after := map[string]any{}
		for field, value := range changes {
			if taskFlag(record, field) == value {
				continue
			}
			before[field] = taskFlag(record, field)
			after[field] = value
			if err := setTaskFlag(record, field, value); err != nil {
				return err
			}
		}
		if len(after) == 0 {
			return nil
		}
		if err := tx.Save(record); err != nil {
			return err
		}
		return store.Audit(tx, e, store.AuditEntry{Action: "task.update", Target: "tasks/" + record.Id, Before: before, After: after})
	})
	switch {
	case errors.Is(err, errUnknownTask):
		return e.JSON(http.StatusNotFound, map[string]string{"error": "not_found", "message": "unknown task"})
	case errors.Is(err, errTaskUnavailable):
		return e.JSON(http.StatusConflict, map[string]string{"error": "task_unavailable", "message": "the last sync deactivated this task; fix it in the pack and sync again"})
	case err != nil:
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, adminTask(record))
}

func decodeTaskFlags(r *http.Request) (map[string]bool, bool) {
	var body map[string]json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4096)).Decode(&body); err != nil || len(body) == 0 {
		return nil, false
	}
	changes := map[string]bool{}
	for field, raw := range body {
		if !slices.Contains(editableTaskFlags, field) {
			return nil, false
		}
		var value bool
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &value) != nil {
			return nil, false
		}
		changes[field] = value
	}
	return changes, true
}
