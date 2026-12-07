//go:build dev

package devfixtures

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func notFound(e *core.RequestEvent) error {
	return e.JSON(http.StatusNotFound, map[string]string{"error": "not_found", "message": "not found"})
}

var sessionFields = []string{"code", "title", "n_tasks", "time_box_min", "seed", "tier_mix", "tag_filter", "track_choice", "tracks", "interrupts", "opens_at", "closes_at", "judge_model", "public_board", "retention_days", "task_pool"}

type reportTask struct {
	TaskID      string           `json:"task_id"`
	Status      string           `json:"status"`
	Total       float64          `json:"total"`
	CostUSD     float64          `json:"cost_usd"`
	Provisional bool             `json:"provisional"`
	Adjusted    bool             `json:"adjusted"`
	Stage       any              `json:"stage"`
	Scores      any              `json:"scores"`
	Badges      []string         `json:"badges"`
	Findings    []map[string]any `json:"findings"`
	Tests       *struct {
		Passed int `json:"passed"`
		Total  int `json:"total"`
	} `json:"tests"`
}

func reportTasks(app core.App, run *core.Record) []reportTask {
	report, err := app.FindRecordById("reports", run.GetString("report"))
	if err != nil {
		return nil
	}
	var doc struct {
		Tasks []reportTask `json:"tasks"`
	}
	if err := report.UnmarshalJSONField("doc", &doc); err != nil {
		return nil
	}
	return doc.Tasks
}

func flagsByAssignment(app core.App) map[string][]map[string]string {
	records, _ := app.FindRecordsByFilter("flags", "", "", 0, 0)
	out := map[string][]map[string]string{}
	for _, r := range records {
		at := r.GetString("assignment_task")
		out[at] = append(out[at], map[string]string{"id": r.Id, "kind": r.GetString("kind"), "status": r.GetString("status")})
	}
	return out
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

func submissionRows(app core.App, sessionFilter string) ([]map[string]any, error) {
	filter := "status != 'reset'"
	params := dbx.Params{}
	if sessionFilter != "" {
		filter += " && session = {:s}"
		params["s"] = sessionFilter
	}
	runs, err := app.FindRecordsByFilter("runs", filter, "", 0, 0, params)
	if err != nil {
		return nil, err
	}
	flags := flagsByAssignment(app)
	rows := []map[string]any{}
	for _, run := range runs {
		participant, _ := app.FindRecordById("participants", run.GetString("participant"))
		byTask := map[string]reportTask{}
		for _, t := range reportTasks(app, run) {
			byTask[t.TaskID] = t
		}
		ats, _ := app.FindRecordsByFilter("assignment_tasks", "run = {:r} && (status = 'submitted' || status = 'grading' || status = 'graded')", "position", 0, 0, dbx.Params{"r": run.Id})
		for _, at := range ats {
			task, _ := app.FindRecordById("tasks", at.GetString("task"))
			doc := byTask[task.GetString("task_id")]
			name := ""
			if participant != nil {
				name = participant.GetString("display_name")
			}
			summaries := []map[string]string{}
			for _, f := range flags[at.Id] {
				summaries = append(summaries, map[string]string{"kind": f["kind"], "status": f["status"]})
			}
			badges := doc.Badges
			if badges == nil {
				badges = []string{}
			}
			rows = append(rows, map[string]any{
				"assignment_task_id": at.Id, "session_id": run.GetString("session"), "display_name": name, "task_id": task.GetString("task_id"),
				"status": at.GetString("status"), "received_at": run.GetDateTime("started_at").Time().Add(time.Duration(at.GetInt("position")*14) * time.Minute).UTC().Format(time.RFC3339),
				"stage": doc.Stage, "scores": doc.Scores, "total": doc.Total, "adjusted": doc.Adjusted, "provisional": doc.Provisional,
				"badges": badges, "flags": summaries,
			})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["received_at"].(string) > rows[j]["received_at"].(string) })
	return rows, nil
}

func listSubmissions(e *core.RequestEvent) error {
	query := e.Request.URL.Query()
	rows, err := submissionRows(e.App, query.Get("session"))
	if err != nil {
		return err
	}
	filtered := rows[:0]
	for _, row := range rows {
		if task := query.Get("task"); task != "" && row["task_id"] != task {
			continue
		}
		if status := query.Get("status"); status != "" && row["status"] != status {
			continue
		}
		filtered = append(filtered, row)
	}
	return e.JSON(http.StatusOK, map[string]any{"submissions": filtered})
}

func submissionDetail(e *core.RequestEvent) error {
	id := e.Request.PathValue("id")
	at, err := e.App.FindRecordById("assignment_tasks", id)
	if err != nil {
		return notFound(e)
	}
	run, err := e.App.FindRecordById("runs", at.GetString("run"))
	if err != nil {
		return notFound(e)
	}
	rows, err := submissionRows(e.App, run.GetString("session"))
	if err != nil {
		return err
	}
	var row map[string]any
	for _, r := range rows {
		if r["assignment_task_id"] == id {
			row = r
		}
	}
	if row == nil {
		return notFound(e)
	}
	detail := map[string]any{}
	for k, v := range row {
		detail[k] = v
	}
	for k, v := range submissionBody(row) {
		detail[k] = v
	}
	return e.JSON(http.StatusOK, detail)
}

func submissionBody(row map[string]any) map[string]any {
	passed, total := 7, 9
	if row["task_id"] == "checkout-a11y" {
		passed, total = 6, 6
	}
	cases := make([]map[string]any, 0, total)
	names := []string{"locks_after_five_failures", "resets_after_window", "per_ip_buckets", "admin_bypass_denied", "retry_after_header", "success_clears_counter", "constant_time_compare", "audit_on_lockout", "config_window_override"}
	for i := range total {
		cases = append(cases, map[string]any{"name": fmt.Sprintf("hidden/%s", names[i%len(names)]), "passed": i < passed})
	}
	adjusted, _ := row["adjusted"].(bool)
	var override any
	if adjusted {
		override = map[string]any{"total": 70, "reason": "Judge missed the config-driven window; tests confirm it.", "actor": "Organizer", "at": time.Now().Add(-25 * time.Minute).UTC().Format(time.RFC3339)}
	}
	return map[string]any{
		"diff":       sampleDiff,
		"diff_stats": map[string]any{"files": 3, "added": 48, "removed": 9, "paths": []string{"internal/auth/limiter.go", "internal/auth/handler.go", "internal/auth/limiter_test.go"}, "setup_files": []string{"CLAUDE.md"}},
		"answers": []map[string]string{
			{"q": "What did you change and why?", "a": "Added a sliding-window limiter keyed by IP and account, wired into the login handler."},
			{"q": "What would you do with more time?", "a": "Move the window and threshold into config and add metrics for lockouts."},
		},
		"trajectory": map[string]any{"agents": []map[string]any{
			{"id": "a1", "provider": "anthropic", "harness": "claude-code", "kind": "main", "parent": nil},
			{"id": "a2", "provider": "anthropic", "harness": "claude-code", "kind": "subagent", "parent": "a1"},
		}, "events": 214, "turns": 38},
		"tests":    map[string]any{"passed": passed, "total": total, "cases": cases, "build_ok": true, "applied": true, "timed_out": false, "log_tail": sampleLog},
		"rules":    map[string]any{"tests_touched": []string{}, "shadowed_hidden_tests": []string{}, "test_tamper": []any{}, "scope_creep": []string{}, "lockfiles_exempt": []string{}, "lines_changed": 57, "reference_lines": 61, "provenance": map[string]any{"added_lines": 48, "matched": 44, "share": 0.92, "transcript_matched": true}, "solution_lookup": []string{}},
		"metrics":  map[string]any{"cost_usd": 1.82, "cost_incomplete": false, "active_s": 1020, "wall_s": 1380, "models": []string{"claude-opus-5-5", "claude-haiku-5-5"}, "lines_changed": 57, "tokens_per_line": 41000},
		"canary":   map[string]any{"outcome": "ignored", "evidence": []string{}},
		"judge":    map[string]any{"model": "claude-sonnet-5-5", "quality": map[string]any{"summary": "Clean limiter with good tests; window is hard-coded.", "rubric": []map[string]any{{"point": "Separation of concerns", "score": 4, "refs": []string{"a1#12"}, "note": "Limiter isolated from handler."}}}, "process": map[string]any{"findings": []map[string]any{{"severity": "warn", "ref": "a1#19", "message": "Hard-coded window"}}}},
		"override": override,
		"findings": []map[string]any{
			{"source": "judge", "kind": "quality", "severity": "good", "ref": "a1#7", "message": "Read the existing middleware before adding the limiter.", "public": true},
			{"source": "rules", "kind": "scope", "severity": "info", "ref": "", "message": "All changes inside allowed paths.", "public": false},
			{"source": "judge", "kind": "process", "severity": "warn", "ref": "a1#19", "message": "The lockout window is hard-coded instead of read from config.", "public": true},
		},
		"audit": []map[string]any{
			{"actor": "system", "action": "grade.tests", "reason": "", "created": time.Now().Add(-40 * time.Minute).UTC().Format(time.RFC3339), "before": nil, "after": map[string]any{"passed": passed}},
		},
	}
}

const sampleDiff = `diff --git a/internal/auth/limiter.go b/internal/auth/limiter.go
new file mode 100644
--- /dev/null
+++ b/internal/auth/limiter.go
@@ -0,0 +1,18 @@
+package auth
+
+type Limiter struct {
+	window   time.Duration
+	maxFails int
+	fails    map[string][]time.Time
+}
+
+func (l *Limiter) Allow(key string, now time.Time) bool {
+	recent := l.prune(key, now)
+	return len(recent) < l.maxFails
+}
diff --git a/internal/auth/handler.go b/internal/auth/handler.go
--- a/internal/auth/handler.go
+++ b/internal/auth/handler.go
@@ -41,7 +41,12 @@ func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
 	creds, err := decode(r)
 	if err != nil {
 		http.Error(w, "bad request", http.StatusBadRequest)
 		return
 	}
-	if !h.users.Check(creds) {
+	if !h.limiter.Allow(clientKey(r, creds), time.Now()) {
+		w.Header().Set("Retry-After", "60")
+		http.Error(w, "too many attempts", http.StatusTooManyRequests)
+		return
+	}
+	if !h.users.Check(creds) {
 		h.limiter.Fail(clientKey(r, creds), time.Now())
`

const sampleLog = `=== RUN   hidden/locks_after_five_failures
--- PASS: hidden/locks_after_five_failures (0.01s)
=== RUN   hidden/config_window_override
    limiter_test.go:88: window = 15m0s, want 5m0s from config
--- FAIL: hidden/config_window_override (0.00s)
FAIL
exit status 1`

func regrade(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{"jobs": []map[string]string{{"id": "jobregrade00001", "kind": "rules", "status": "queued"}, {"id": "jobregrade00002", "kind": "tests", "status": "queued"}}})
}

func rejudge(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{"jobs": []map[string]string{{"id": "jobrejudge00001", "kind": "judge", "status": "queued"}}})
}

func putOverride(e *core.RequestEvent) error {
	var body struct {
		Total  *float64 `json:"total"`
		Reason string   `json:"reason"`
	}
	if err := e.BindBody(&body); err != nil || body.Total == nil || *body.Total < 0 || *body.Total > 100 || len(strings.TrimSpace(body.Reason)) < 10 {
		return e.JSON(http.StatusUnprocessableEntity, map[string]string{"error": "invalid_payload", "message": "total 0–100 and a reason of at least 10 characters are required"})
	}
	return e.JSON(http.StatusOK, map[string]any{"assignment_task_id": e.Request.PathValue("id"), "total": *body.Total, "adjusted": true,
		"override": map[string]any{"total": *body.Total, "reason": body.Reason}})
}

func deleteOverride(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{"assignment_task_id": e.Request.PathValue("id"), "adjusted": false, "override": nil})
}
