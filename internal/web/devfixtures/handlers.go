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

func sessionView(app core.App, s *core.Record) map[string]any {
	participants, _ := app.CountRecords("participants", dbx.HashExp{"session": s.Id, "deleted": false})
	runs, _ := app.FindRecordsByFilter("runs", "session = {:s} && status != 'reset'", "", 0, 0, dbx.Params{"s": s.Id})
	finished := 0
	for _, run := range runs {
		if status := run.GetString("status"); status == "finished" || status == "expired" {
			finished++
		}
	}
	return map[string]any{
		"id": s.Id, "code": s.GetString("code"), "title": s.GetString("title"), "status": s.GetString("status"),
		"n_tasks": s.GetInt("n_tasks"), "time_box_min": s.GetInt("time_box_min"), "seed": s.GetString("seed"),
		"tier_mix": s.Get("tier_mix"), "tag_filter": s.Get("tag_filter"), "track_choice": s.GetBool("track_choice"),
		"tracks": s.Get("tracks"), "interrupts": s.Get("interrupts"), "opens_at": s.GetString("opens_at"),
		"closes_at": s.GetString("closes_at"), "judge_model": s.GetString("judge_model"), "public_board": s.GetBool("public_board"),
		"retention_days": s.GetInt("retention_days"), "task_pool": s.GetStringSlice("task_pool"), "created": s.GetString("created"),
		"counts": map[string]int{"participants": int(participants), "started": len(runs), "finished": finished},
		"locked": len(runs) > 0,
	}
}

func listSessions(e *core.RequestEvent) error {
	records, err := e.App.FindRecordsByFilter("sessions", "", "-created", 0, 0)
	if err != nil {
		return err
	}
	list := make([]map[string]any, 0, len(records))
	for _, r := range records {
		list = append(list, sessionView(e.App, r))
	}
	return e.JSON(http.StatusOK, map[string]any{"sessions": list})
}

var sessionFields = []string{"code", "title", "n_tasks", "time_box_min", "seed", "tier_mix", "tag_filter", "track_choice", "tracks", "interrupts", "opens_at", "closes_at", "judge_model", "public_board", "retention_days", "task_pool"}

func applySession(e *core.RequestEvent, record *core.Record) error {
	body := map[string]any{}
	if err := e.BindBody(&body); err != nil {
		return e.JSON(http.StatusUnprocessableEntity, map[string]string{"error": "invalid_payload", "message": err.Error()})
	}
	for _, field := range sessionFields {
		if value, ok := body[field]; ok {
			record.Set(field, value)
		}
	}
	if code, ok := body["code"].(string); ok {
		record.Set("code", strings.ToUpper(strings.TrimSpace(code)))
	}
	if err := e.App.Save(record); err != nil {
		return e.JSON(http.StatusUnprocessableEntity, map[string]string{"error": "invalid_payload", "message": err.Error()})
	}
	return e.JSON(http.StatusOK, sessionView(e.App, record))
}

func createSession(e *core.RequestEvent) error {
	collection, err := e.App.FindCollectionByNameOrId("sessions")
	if err != nil {
		return err
	}
	record := core.NewRecord(collection)
	record.Set("status", "draft")
	record.Set("n_tasks", 3)
	record.Set("time_box_min", 75)
	record.Set("retention_days", 30)
	return applySession(e, record)
}

func getSession(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	return e.JSON(http.StatusOK, sessionView(e.App, record))
}

func patchSession(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	return applySession(e, record)
}

func sessionStatus(status string) func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		record, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
		if err != nil {
			return notFound(e)
		}
		record.Set("status", status)
		if err := e.App.Save(record); err != nil {
			return err
		}
		return e.JSON(http.StatusOK, sessionView(e.App, record))
	}
}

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

func monitor(e *core.RequestEvent) error {
	session, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	participants, err := e.App.FindRecordsByFilter("participants", "session = {:s} && deleted = false", "display_name", 0, 0, dbx.Params{"s": session.Id})
	if err != nil {
		return err
	}
	flags := flagsByAssignment(e.App)
	rows := make([]map[string]any, 0, len(participants))
	now := time.Now().UTC()
	for i, p := range participants {
		devices, _ := e.App.FindRecordsByFilter("devices", "participant = {:p}", "", 0, 0, dbx.Params{"p": p.Id})
		row := map[string]any{"id": p.Id, "display_name": p.GetString("display_name"), "claimed": !p.GetDateTime("claimed_at").IsZero(),
			"devices": len(devices), "run_status": "not_started", "tasks": []any{}, "last_event_at": now.Add(-time.Duration(i*37+12) * time.Second).Format(time.RFC3339)}
		run, err := e.App.FindFirstRecordByFilter("runs", "participant = {:p} && status != 'reset'", dbx.Params{"p": p.Id})
		if err == nil {
			row["run_status"] = run.GetString("status")
			byTask := map[string]reportTask{}
			for _, t := range reportTasks(e.App, run) {
				byTask[t.TaskID] = t
			}
			ats, _ := e.App.FindRecordsByFilter("assignment_tasks", "run = {:r}", "position", 0, 0, dbx.Params{"r": run.Id})
			tasks := make([]map[string]any, 0, len(ats))
			for j, at := range ats {
				task, _ := e.App.FindRecordById("tasks", at.GetString("task"))
				taskID := ""
				if task != nil {
					taskID = task.GetString("task_id")
				}
				doc := byTask[taskID]
				item := map[string]any{"assignment_task_id": at.Id, "task_id": taskID, "status": at.GetString("status"), "cost_usd": doc.CostUSD,
					"active_agents": activeAgents(at.GetString("status"), i+j), "flags": orEmpty(flags[at.Id])}
				if doc.Status == "graded" || (doc.Status == "grading" && doc.Total > 0) {
					item["score"] = doc.Total
				}
				tasks = append(tasks, item)
			}
			row["tasks"] = tasks
		}
		rows = append(rows, row)
	}
	return e.JSON(http.StatusOK, map[string]any{"participants": rows, "server_now": now.Format(time.RFC3339)})
}

func activeAgents(status string, seed int) int {
	if status != "started" {
		return 0
	}
	return 1 + seed%3
}

func orEmpty(list []map[string]string) []map[string]string {
	if list == nil {
		return []map[string]string{}
	}
	return list
}

func roster(e *core.RequestEvent) error {
	participants, err := e.App.FindRecordsByFilter("participants", "session = {:s}", "display_name", 0, 0, dbx.Params{"s": e.Request.PathValue("id")})
	if err != nil {
		return err
	}
	list := make([]map[string]any, 0, len(participants))
	for _, p := range participants {
		devices, _ := e.App.FindRecordsByFilter("devices", "participant = {:p}", "created", 0, 0, dbx.Params{"p": p.Id})
		deviceViews := make([]map[string]any, 0, len(devices))
		for _, d := range devices {
			deviceViews = append(deviceViews, map[string]any{"id": d.Id, "name": d.GetString("name"), "last_seen": d.GetString("last_seen"), "revoked": d.GetBool("revoked")})
		}
		runStatus := "not_started"
		if run, err := e.App.FindFirstRecordByFilter("runs", "participant = {:p} && status != 'reset'", dbx.Params{"p": p.Id}); err == nil {
			runStatus = run.GetString("status")
		}
		list = append(list, map[string]any{"id": p.Id, "email": p.GetString("email"), "display_name": p.GetString("display_name"),
			"claimed_at": p.GetString("claimed_at"), "deleted": p.GetBool("deleted"), "devices": deviceViews, "run_status": runStatus, "pending_device": p.GetString("display_name") == "Lena R."})
	}
	return e.JSON(http.StatusOK, map[string]any{"participants": list})
}

func importRoster(e *core.RequestEvent) error {
	var body struct {
		Paste string `json:"paste"`
	}
	_ = e.BindBody(&body)
	added, rejected := 0, []map[string]any{}
	for i, line := range strings.Split(strings.TrimSpace(body.Paste), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || (i == 0 && strings.HasPrefix(strings.ToLower(line), "email")) {
			continue
		}
		email := strings.TrimSpace(strings.Split(line, ",")[0])
		if !strings.Contains(email, "@") {
			rejected = append(rejected, map[string]any{"line": i + 1, "reason": "invalid email"})
			continue
		}
		added++
	}
	return e.JSON(http.StatusOK, map[string]any{"added": added, "updated": 0, "rejected": rejected})
}

func interrupt(e *core.RequestEvent) error {
	count, _ := e.App.CountRecords("runs", dbx.HashExp{"session": e.Request.PathValue("id"), "status": "running"})
	return e.JSON(http.StatusOK, map[string]any{"delivered": count})
}

func participantAction(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("participants", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	return e.JSON(http.StatusOK, record)
}

func deleteParticipant(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("participants", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	var body struct {
		Confirm string `json:"confirm"`
		Reason  string `json:"reason"`
	}
	_ = e.BindBody(&body)
	if body.Confirm != record.GetString("display_name") {
		return e.JSON(http.StatusUnprocessableEntity, map[string]string{"error": "confirm_mismatch", "message": "type the display name exactly"})
	}
	return e.JSON(http.StatusAccepted, map[string]any{"purge_job": "job" + record.Id[:10]})
}

func revokeDevice(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById("devices", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	record.Set("revoked", true)
	if err := e.App.Save(record); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"id": record.Id, "name": record.GetString("name"), "revoked": true})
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

func settingsRecord(app core.App) (*core.Record, error) {
	return app.FindFirstRecordByFilter("settings", "")
}

func settingsView(r *core.Record) map[string]any {
	return map[string]any{"judge_model": r.GetString("judge_model"), "judge_confirm_model": r.GetString("judge_confirm_model"),
		"judge_temperature": r.Get("judge_temperature"), "workers_tests": r.GetInt("workers_tests"), "workers_judge": r.GetInt("workers_judge"),
		"default_retention_days": r.GetInt("default_retention_days"), "model_epoch": r.GetString("model_epoch")}
}

func getSettings(e *core.RequestEvent) error {
	record, err := settingsRecord(e.App)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, settingsView(record))
}

func patchSettings(e *core.RequestEvent) error {
	record, err := settingsRecord(e.App)
	if err != nil {
		return err
	}
	var body map[string]any
	_ = e.BindBody(&body)
	for _, field := range []string{"judge_model", "judge_confirm_model", "judge_temperature", "workers_tests", "workers_judge", "default_retention_days"} {
		if value, ok := body[field]; ok {
			record.Set(field, value)
		}
	}
	if err := e.App.Save(record); err != nil {
		return e.JSON(http.StatusUnprocessableEntity, map[string]string{"error": "invalid_payload", "message": err.Error()})
	}
	return e.JSON(http.StatusOK, settingsView(record))
}

func audit(e *core.RequestEvent) error {
	query := e.Request.URL.Query()
	clauses := []string{}
	params := dbx.Params{}
	if target := query.Get("target"); target != "" {
		clauses = append(clauses, "target ~ {:target}")
		params["target"] = target
	}
	if action := query.Get("action"); action != "" {
		clauses = append(clauses, "action ~ {:action}")
		params["action"] = action
	}
	if before := query.Get("before"); before != "" {
		clauses = append(clauses, "created < {:before}")
		params["before"] = before
	}
	records, err := e.App.FindRecordsByFilter("audit_log", strings.Join(clauses, " && "), "-created", 100, 0, params)
	if err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(records))
	for _, r := range records {
		rows = append(rows, map[string]any{"id": r.Id, "actor": r.GetString("actor"), "action": r.GetString("action"), "target": r.GetString("target"),
			"before": r.Get("before"), "after": r.Get("after"), "reason": r.GetString("reason"), "created": r.GetString("created")})
	}
	return e.JSON(http.StatusOK, map[string]any{"rows": rows})
}
