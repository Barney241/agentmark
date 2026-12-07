//go:build dev

package devfixtures

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"
)

func notFound(e *core.RequestEvent) error {
	return e.JSON(http.StatusNotFound, map[string]string{"error": "not_found", "message": "not found"})
}

func taskView(r *core.Record) map[string]any {
	return map[string]any{"id": r.Id, "task_id": r.GetString("task_id"), "title": r.GetString("title"), "tier": r.GetString("tier"),
		"area": r.GetString("area"), "stack": r.Get("stack"), "minutes": r.GetInt("minutes"), "grade": r.GetString("grade"),
		"pack": r.GetString("pack"), "content_hash": r.GetString("content_hash"), "calibration": r.Get("calibration"),
		"calibration_status": r.GetString("calibration_status"), "public": r.GetBool("public"), "active": r.GetBool("active"), "updated": r.GetString("updated")}
}

func listTasks(e *core.RequestEvent) error {
	records, err := e.App.FindRecordsByFilter("tasks", "", "task_id", 0, 0)
	if err != nil {
		return err
	}
	list := make([]map[string]any, 0, len(records))
	for _, r := range records {
		list = append(list, taskView(r))
	}
	return e.JSON(http.StatusOK, map[string]any{"tasks": list})
}

func patchTask(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("tasks", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	var body map[string]any
	_ = e.BindBody(&body)
	for _, field := range []string{"active", "public"} {
		if value, ok := body[field]; ok {
			record.Set(field, value)
		}
	}
	if err := e.App.Save(record); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, taskView(record))
}

func rejudge(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{"jobs": []map[string]string{{"id": "jobrejudge00001", "kind": "judge", "status": "queued"}}})
}
