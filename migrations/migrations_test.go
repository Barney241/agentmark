package migrations_test

import (
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/dbutils"

	"github.com/Barney241/agentmark/internal/apptest"
)

type expectation struct {
	unique   []string
	listRule *string
	viewRule *string
}

func ptr(s string) *string { return &s }

var expected = map[string]expectation{
	"sessions":         {unique: []string{"code"}},
	"participants":     {unique: []string{"session,email WHERE email != ''", "session,github_id WHERE github_id != ''", "session,name_key WHERE name_key != '' AND deleted = FALSE"}},
	"devices":          {unique: []string{"token_hash"}},
	"link_codes":       {unique: []string{"code_hash"}},
	"auth_failures":    {},
	"tasks":            {unique: []string{"task_id"}},
	"runs":             {unique: []string{"session,participant WHERE status != 'reset'"}},
	"assignment_tasks": {unique: []string{"run,task", "task_token", "canary_token", "root_commit WHERE root_commit != ''"}},
	"submissions":      {unique: []string{"assignment_task"}},
	"results":          {unique: []string{"assignment_task"}},
	"findings":         {},
	"flags":            {},
	"live_metrics":     {unique: []string{"assignment_task"}},
	"mcp_calls":        {},
	"canary_hits":      {},
	"model_prices":     {unique: []string{"model"}},
	"jobs":             {},
	"board_rows":       {unique: []string{"run WHERE run != ''"}, listRule: ptr("session.public_board = true"), viewRule: ptr("session.public_board = true")},
	"feed_events":      {listRule: ptr("session.public_board = true"), viewRule: ptr("session.public_board = true")},
	"reports":          {viewRule: ptr("deleted = false")},
	"admin_sessions":   {unique: []string{"token_hash"}},
	"web_signins":      {unique: []string{"code_hash"}},
	"web_pairings":     {unique: []string{"browser_hash"}},
	"web_pair_codes":   {unique: []string{"code_hash"}},
	"web_sessions":     {unique: []string{"token_hash"}},
	"audit_log":        {},
	"settings":         {},
}

func TestEveryCollectionIndexAndRule(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	for name, want := range expected {
		collection, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !samePtr(collection.ListRule, want.listRule) || !samePtr(collection.ViewRule, want.viewRule) {
			t.Errorf("%s rules: list=%v view=%v", name, show(collection.ListRule), show(collection.ViewRule))
		}
		if collection.CreateRule != nil || collection.UpdateRule != nil || collection.DeleteRule != nil {
			t.Errorf("%s: write rules must be superuser-only", name)
		}
		for _, field := range []string{"created", "updated"} {
			if collection.Fields.GetByName(field) == nil {
				t.Errorf("%s: missing %s", name, field)
			}
		}
		got := uniqueIndexes(collection)
		for _, idx := range want.unique {
			if !got[idx] {
				t.Errorf("%s: missing unique index %q (have %v)", name, idx, got)
			}
		}
		if len(got) != len(want.unique) {
			t.Errorf("%s: unique indexes = %v, want %v", name, got, want.unique)
		}
	}
}

func TestReportRunIsHidden(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	reports, err := app.FindCollectionByNameOrId("reports")
	if err != nil {
		t.Fatal(err)
	}
	if field := reports.Fields.GetByName("run"); field == nil || !field.GetHidden() {
		t.Fatalf("reports.run must be hidden, got %+v", field)
	}
}

func TestSessionTaskPoolHoldsManyTasks(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	sessions, err := app.FindCollectionByNameOrId("sessions")
	if err != nil {
		t.Fatal(err)
	}
	pool, ok := sessions.Fields.GetByName("task_pool").(*core.RelationField)
	if !ok || !pool.IsMultiple() {
		t.Fatalf("sessions.task_pool must accept many tasks, got %+v", pool)
	}
}

func TestOneRunIndexIgnoresResetRuns(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	session := save(t, app, "sessions", map[string]any{"code": "TEST-0001", "n_tasks": 1})
	participant := save(t, app, "participants", map[string]any{"session": session.Id, "email": "ada@example.com"})
	first := save(t, app, "runs", map[string]any{"session": session.Id, "participant": participant.Id, "status": "running"})
	if err := saveErr(app, "runs", map[string]any{"session": session.Id, "participant": participant.Id, "status": "running"}); err == nil {
		t.Fatal("second running run for one participant was accepted")
	}
	first.Set("status", "reset")
	if err := app.Save(first); err != nil {
		t.Fatal(err)
	}
	save(t, app, "runs", map[string]any{"session": session.Id, "participant": participant.Id, "status": "running"})
}

func TestParticipantsMayShareAnEmptyEmailButNotALiveName(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	session := save(t, app, "sessions", map[string]any{"code": "TEST-0001", "n_tasks": 1})
	save(t, app, "participants", map[string]any{"session": session.Id, "display_name": "Ada", "name_key": "ada"})
	save(t, app, "participants", map[string]any{"session": session.Id, "display_name": "Bob", "name_key": "bob"})
	if err := saveErr(app, "participants", map[string]any{"session": session.Id, "display_name": "ADA", "name_key": "ada"}); err == nil {
		t.Fatal("a second live participant with the same name key was accepted")
	}
	save(t, app, "participants", map[string]any{"session": session.Id, "email": "ada@example.com", "display_name": "Ada", "name_key": "ada", "deleted": true})
	if err := saveErr(app, "participants", map[string]any{"session": session.Id, "email": "ada@example.com"}); err == nil {
		t.Fatal("a second participant with the same email was accepted")
	}
}

func TestNameKeysAreBackfilledFromDisplayNames(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	session := save(t, app, "sessions", map[string]any{"code": "TEST-0001", "n_tasks": 1})
	first := save(t, app, "participants", map[string]any{"session": session.Id, "email": "a@example.com", "display_name": "  Ada   Lovelace "})
	twin := save(t, app, "participants", map[string]any{"session": session.Id, "email": "b@example.com", "display_name": "ada lovelace"})
	if _, err := app.DB().NewQuery("DELETE FROM _migrations WHERE file LIKE '%_participant_name_key.go'").Execute(); err != nil {
		t.Fatal(err)
	}
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, id := range []string{first.Id, twin.Id} {
		record, err := app.FindRecordById("participants", id)
		if err != nil {
			t.Fatal(err)
		}
		keys[id] = record.GetString("name_key")
	}
	if keys[first.Id] != "ada lovelace" || keys[twin.Id] != "" {
		t.Fatalf("backfilled keys = %v, want the first row keyed and its twin left empty", keys)
	}
}

func TestBoardRowsWithoutARunAreDroppedForTheProjectionToRebuild(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	session := save(t, app, "sessions", map[string]any{"code": "TEST-0001", "n_tasks": 1})
	participant := save(t, app, "participants", map[string]any{"session": session.Id, "email": "ada@example.com"})
	run := save(t, app, "runs", map[string]any{"session": session.Id, "participant": participant.Id, "status": "running"})
	keyed := save(t, app, "board_rows", map[string]any{"session": session.Id, "run": run.Id, "display_name": "Ada"})
	save(t, app, "board_rows", map[string]any{"session": session.Id, "display_name": "Ada"})
	save(t, app, "board_rows", map[string]any{"session": session.Id, "display_name": "Ada"})
	if _, err := app.DB().NewQuery("DELETE FROM _migrations WHERE file LIKE '%_board_rows_run.go'").Execute(); err != nil {
		t.Fatal(err)
	}
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	rows, err := app.FindAllRecords("board_rows")
	if err != nil || len(rows) != 1 || rows[0].Id != keyed.Id {
		t.Fatalf("board rows after migration = %d err=%v", len(rows), err)
	}
}

func TestSettingsRowIsSeeded(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	rows, err := app.FindAllRecords("settings")
	if err != nil || len(rows) != 1 {
		t.Fatalf("settings rows = %d err=%v", len(rows), err)
	}
	if rows[0].GetInt("workers_tests") != 2 || rows[0].GetInt("workers_judge") != 4 || rows[0].GetInt("default_retention_days") != 30 {
		t.Fatalf("settings = %v", rows[0].FieldsData())
	}
	if rows[0].GetString("sandbox_max_tmp") != "3g" || rows[0].GetString("sandbox_max_memory") != "4g" || rows[0].GetFloat("sandbox_max_cpus") != 4 || rows[0].GetInt("sandbox_max_timeout_s") != 600 || rows[0].GetString("tests_memory_budget") != "8g" {
		t.Fatalf("sandbox settings = %v", rows[0].FieldsData())
	}
}

func uniqueIndexes(collection *core.Collection) map[string]bool {
	found := map[string]bool{}
	for _, raw := range collection.Indexes {
		idx := dbutils.ParseIndex(raw)
		if !idx.Unique {
			continue
		}
		var cols []string
		for _, col := range idx.Columns {
			cols = append(cols, col.Name)
		}
		key := strings.Join(cols, ",")
		if idx.Where != "" {
			key += " WHERE " + idx.Where
		}
		found[key] = true
	}
	return found
}

func save(t *testing.T, app core.App, collection string, data map[string]any) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	record := core.NewRecord(c)
	record.Load(data)
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
	return record
}

func saveErr(app core.App, collection string, data map[string]any) error {
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		return err
	}
	record := core.NewRecord(c)
	record.Load(data)
	return app.Save(record)
}

func samePtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func show(s *string) string {
	if s == nil {
		return "null"
	}
	return *s
}
